package meshsecret

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/rootkey"
)

// The kinds of network key a reference names.
const (
	// KindRegion: the key of a region network; the reference is the row id.
	KindRegion = "region"
	// KindLegacy: the key of a legacy network; the reference is its code.
	KindLegacy = "legacy"
	// KindOrphan: a plaintext key found by migration 0061 in a stored desired
	// configuration whose network no longer exists, sealed so that no
	// plaintext stays; the reference is OrphanRef(node, network id). It is
	// only held and re-sealed (Reseal), never opened for delivery: see
	// OpenReferenceWith.
	KindOrphan = "orphan"
)

// ErrOrphan reports an orphan reference being opened for delivery, which is
// never done: the node's stored row is held until a rebuild replaces it.
var ErrOrphan = errors.New("meshsecret: the key of a network that no longer exists is not delivered")

// OrphanRef is the colon-free reference of the orphan key of network id in
// the stored configuration of node (such as "proxy-1"): the base64url
// encoding of node, a NUL byte and id.
func OrphanRef(node, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(node + "\x00" + id))
}

// orphanParts is OrphanRef undone.
func orphanParts(ref string) (node, id string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(ref)
	if err != nil {
		return "", "", ErrCorrupt
	}
	node, id, ok := strings.Cut(string(raw), "\x00")
	if !ok || node == "" || id == "" {
		return "", "", ErrCorrupt
	}
	return node, id, nil
}

// ReferencePrefix starts the secret of a network item in a stored desired
// configuration: "sealed:v1:<kind>:<ref>:<blob>", blob being the row's
// sealed value ("v1:<kek_id>:..."). The stored document, and so its hash,
// holds this form and never the key; the key is put back only in memory,
// when the document is sent to the node (OpenReference).
const ReferencePrefix = "sealed:" + Version + ":"

// LabelAndAAD answers the derivation label and the additional data of the
// key of kind and ref. KindOrphan is answered for the hold and re-seal paths
// only (the additional data "orphan:<node>:<network id>"); delivery never
// opens it (OpenReferenceWith).
func LabelAndAAD(kind, ref string) (label, aad string, err error) {
	if ref == "" || strings.Contains(ref, ":") {
		return "", "", fmt.Errorf("meshsecret: the reference of a %s key is not valid", kind)
	}
	switch kind {
	case KindRegion:
		return rootkey.LabelMeshRegionSecret, "region:" + ref, nil
	case KindLegacy:
		return rootkey.LabelMeshLegacySecret, "legacy:" + ref, nil
	case KindOrphan:
		node, id, err := orphanParts(ref)
		if err != nil {
			return "", "", fmt.Errorf("meshsecret: the reference of a %s key is not valid", kind)
		}
		return rootkey.LabelMeshOrphanSecret, "orphan:" + node + ":" + id, nil
	}
	return "", "", errors.New("meshsecret: unknown kind of network key")
}

// Reference is the stored form of the key of kind and ref, whose sealed
// value is blob.
func Reference(kind, ref, blob string) string {
	return ReferencePrefix + kind + ":" + ref + ":" + blob
}

// IsReference tells whether value is a reference.
func IsReference(value string) bool { return strings.HasPrefix(value, ReferencePrefix) }

// ParseReference splits a reference.
func ParseReference(value string) (kind, ref, blob string, err error) {
	if !IsReference(value) {
		return "", "", "", ErrCorrupt
	}
	parts := strings.SplitN(strings.TrimPrefix(value, ReferencePrefix), ":", 3)
	if len(parts) != 3 || parts[2] == "" {
		return "", "", "", ErrCorrupt
	}
	if _, _, err := LabelAndAAD(parts[0], parts[1]); err != nil {
		return "", "", "", ErrCorrupt
	}
	return parts[0], parts[1], parts[2], nil
}

// OpenReference opens the key a reference names, under KEK. It never opens
// an orphan reference (ErrOrphan).
func OpenReference(value string) (string, error) { return OpenReferenceWith(KEK(), value) }

// OpenReferenceWith is OpenReference under the key-encryption key kek.
func OpenReferenceWith(kek, value string) (string, error) {
	kind, ref, blob, err := ParseReference(value)
	if err != nil {
		return "", err
	}
	if kind == KindOrphan {
		// Never opened for delivery, whatever the root key: the node is held.
		return "", ErrOrphan
	}
	label, aad, err := LabelAndAAD(kind, ref)
	if err != nil {
		return "", err
	}
	return OpenWith(kek, label, aad, blob)
}

// networksMember is the member of a desired configuration that holds the
// network items (meshregion.Member).
const networksMember = "mesh"

// RewriteNetworks calls visit for each network item of the member "mesh" of
// a stored desired configuration whose "secret" is not empty, and applies
// its answer: the secret the item gets, or keep false to leave the item
// out. visit is given the item's "id" and "kind" (strings, when it has them)
// and its secret. A document without such an item, and one visit leaves as
// it is, come back byte for byte. A changed one differs in the changed
// secrets and left-out items only: the rest of each level is kept as raw
// JSON and the levels on the way (the document, "mesh", the item) are maps
// the builder encoded with sorted keys, so the result is what the builder
// would have encoded for the changed document, and its hash is the hash a
// rebuild finds. The error never holds a secret.
func RewriteNetworks(document string, visit func(item map[string]any, secret string) (string, bool, error)) (string, bool, error) {
	if !strings.Contains(document, `"secret"`) {
		return document, false, nil
	}
	errInvalid := errors.New("the desired configuration is not a JSON object")
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(document), &root); err != nil || root == nil {
		return "", false, errInvalid
	}
	var mesh map[string]json.RawMessage
	if raw, ok := root[networksMember]; !ok || json.Unmarshal(raw, &mesh) != nil || mesh == nil {
		return document, false, nil
	}
	var items []json.RawMessage
	if raw, ok := mesh["networks"]; !ok || json.Unmarshal(raw, &items) != nil {
		return document, false, nil
	}
	changed := false
	kept := make([]json.RawMessage, 0, len(items))
	for _, raw := range items {
		var fields map[string]json.RawMessage
		var secret string
		if json.Unmarshal(raw, &fields) != nil || fields == nil || json.Unmarshal(fields["secret"], &secret) != nil || secret == "" {
			kept = append(kept, raw)
			continue
		}
		item := map[string]any{}
		for _, name := range []string{"id", "kind"} {
			var value string
			if json.Unmarshal(fields[name], &value) == nil {
				item[name] = value
			}
		}
		replacement, keep, err := visit(item, secret)
		if err != nil {
			return "", false, err
		}
		switch {
		case !keep:
			changed = true
		case replacement == secret:
			kept = append(kept, raw)
		default:
			encoded, err := json.Marshal(replacement)
			if err != nil {
				return "", false, errInvalid
			}
			fields["secret"] = encoded
			rewritten, err := json.Marshal(fields)
			if err != nil {
				return "", false, errInvalid
			}
			kept = append(kept, rewritten)
			changed = true
		}
	}
	if !changed {
		return document, false, nil
	}
	networks, err := json.Marshal(kept)
	if err != nil {
		return "", false, errInvalid
	}
	mesh["networks"] = networks
	meshEncoded, err := json.Marshal(mesh)
	if err != nil {
		return "", false, errInvalid
	}
	root[networksMember] = meshEncoded
	encoded, err := json.Marshal(root)
	if err != nil {
		return "", false, errInvalid
	}
	return string(encoded), true, nil
}
