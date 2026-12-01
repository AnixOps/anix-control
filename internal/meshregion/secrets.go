package meshregion

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
)

// The network keys are sealed (internal/meshsecret, migrations 0061 and
// 0062): a region's under rootkey.LabelMeshRegionSecret with the additional
// data "region:<row id>" (the code can change, the id does not), a legacy
// network's under rootkey.LabelMeshLegacySecret with "legacy:<code>" (the
// code never changes); meshsecret adds the format version and the kek_id to
// the additional data (meshsecret.AssociatedData). The key-encryption key is the root key
// (module_runtime.ca_kek, meshsecret.KEK). A key is never written to a log,
// an audit record, an error message or a stored desired configuration: that
// holds a reference to the sealed key (meshsecret.Reference), and the key is
// put back into the document in memory, when it is sent to the node
// (kernelnodeops). Zeroing the opened bytes is best effort: Go strings and
// the runtime may keep copies (meshsecret).

// errNoKEK is the refusal to save a network key without a usable
// key-encryption key.
func errNoKEK() error {
	return invalid("the network key cannot be saved: module_runtime.ca_kek is not configured or is invalid")
}

// sealWithLabel answers the sealed value, or the refusal for a missing key.
func sealWithLabel(label, aad, plain string) (string, error) {
	value, err := meshsecret.Seal(label, aad, plain)
	if errors.Is(err, meshsecret.ErrNoKEK) {
		return "", errNoKEK()
	}
	return value, err
}

func regionRef(id uint) string { return strconv.FormatUint(uint64(id), 10) }

// sealRegionSecret seals secret for the region with id.
func sealRegionSecret(id uint, secret string) (string, error) {
	return sealWithLabel(rootkey.LabelMeshRegionSecret, "region:"+regionRef(id), secret)
}

// openRegionSecret opens a region's network key, for the devices (the
// nodes get a reference, kernelnodeops puts the key in when it sends the
// document). Its error never holds the key or the sealed text.
func openRegionSecret(region model.MeshRegion) (string, error) {
	if region.SecretSealed == "" {
		return "", fmt.Errorf("region %q has no network key", region.Code)
	}
	secret, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:"+regionRef(region.ID), region.SecretSealed)
	if err != nil {
		return "", fmt.Errorf("region %q: %w", region.Code, err)
	}
	return secret, nil
}

// checkRegionSecret tells whether a region's network key opens, keeping
// nothing of it.
func checkRegionSecret(region model.MeshRegion) error {
	if region.SecretSealed == "" {
		return fmt.Errorf("region %q has no network key", region.Code)
	}
	if err := meshsecret.Check(rootkey.LabelMeshRegionSecret, "region:"+regionRef(region.ID), region.SecretSealed); err != nil {
		return fmt.Errorf("region %q: %w", region.Code, err)
	}
	return nil
}

// ErrConfigHeld reports a node whose mesh configuration is held: a network
// key the node should get (a region's or a legacy network's) cannot be
// unsealed. NodeMember answers it instead of a member without that network,
// because the Agent records a network that is dropped from its
// configuration as retired and never brings it back (agent-contract.md,
// "Held configuration"). The builder of the desired configuration passes the
// error on and stores nothing, so the node keeps the configuration it has.
// The error names a region or network code and never holds a key.
var ErrConfigHeld = errors.New("the mesh configuration is held: a network key cannot be unsealed")

// regionSecretReference is what a node's desired configuration holds as the
// region network's secret.
func regionSecretReference(region model.MeshRegion) string {
	return meshsecret.Reference(meshsecret.KindRegion, regionRef(region.ID), region.SecretSealed)
}

// sealLegacySecret seals secret for the network of code.
func sealLegacySecret(code, secret string) (string, error) {
	return sealWithLabel(rootkey.LabelMeshLegacySecret, "legacy:"+code, secret)
}

// openLegacySecret opens a sealed network key (only the current sealed form
// opens). Its error never holds the key or the sealed text.
func openLegacySecret(code, sealedValue string) (string, error) {
	secret, err := meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:"+code, sealedValue)
	if err != nil {
		return "", fmt.Errorf("legacy network %q: %w", code, err)
	}
	return secret, nil
}

// checkLegacySecret tells whether the sealed network key opens, without
// keeping the opened bytes (the list only needs to know whether the network
// can be delivered).
func checkLegacySecret(code, sealedValue string) error {
	if err := meshsecret.Check(rootkey.LabelMeshLegacySecret, "legacy:"+code, sealedValue); err != nil {
		return fmt.Errorf("legacy network %q: %w", code, err)
	}
	return nil
}

// legacySecretReference is what a bridge node's desired configuration holds
// as the legacy network item's secret.
func legacySecretReference(network model.MeshLegacyNetwork) string {
	return meshsecret.Reference(meshsecret.KindLegacy, network.Code, network.SecretSealed)
}
