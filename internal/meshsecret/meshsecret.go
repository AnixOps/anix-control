// Package meshsecret seals the network keys of the intranet mesh: the keys
// of the region networks (v5_mesh_region.secret_sealed) and of the legacy
// networks (v5_mesh_legacy_network.secret_sealed), and the references to
// them that the nodes' desired configurations hold instead of the keys
// (reference.go).
//
// A sealed value is "v1:<kek_id>:<base64(nonce||ciphertext)>": the
// XChaCha20-Poly1305 seal, with a random 24-byte nonce, under the key
// HKDF-SHA256 derives from the root key for the value's label
// (rootkey.LabelMeshRegionSecret or rootkey.LabelMeshLegacySecret). The
// additional data is "v1|<kek_id>|<aad>" (AssociatedData), with <aad> being
// "region:<row id>" or "legacy:<code>": it covers the format version and the
// root key's version as well as the row, so that a value whose version or
// kek_id text is changed does not open even though the ciphertext is not.
// kek_id (rootkey.Key.KEKID) names the root key, so that a value sealed
// under another root key is told from a corrupt one (ErrOtherKEK).
//
// Only this form opens at runtime. The values of earlier releases (the
// additional data without the version and the kek_id, and the unprefixed
// AES-256-GCM values of migration 0059) are read by migrations alone
// (OpenOldAAD, OpenUnprefixed) and written again in this form.
//
// The key-encryption key is the root key as module_runtime.ca_kek holds it;
// KEK answers it and tests replace it (meshsecrettest). The derived keys and
// the opened bytes are zeroed once used, on a best effort basis: Go strings
// and the runtime may keep copies (a Go string cannot be zeroed, and the
// garbage collector, the stack and the allocator may have copied a buffer
// before it is cleared), so zeroing narrows the exposure and does not
// guarantee that no copy is left in memory. The plaintext Open answers lives
// until the garbage collector frees it (the delivery path's known limitation,
// TODO.md). No error holds a key, a sealed value or a derived key.
package meshsecret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"golang.org/x/crypto/chacha20poly1305"
)

// Version is the format version of a sealed value.
const Version = "v1"

const sealedPrefix = Version + ":"

// KEK answers the key-encryption key text (module_runtime.ca_kek, which the
// server sets to the root key at start, before it migrates). Tests replace
// it.
var KEK = func() string {
	if cfg := config.Get(); cfg != nil {
		return cfg.ModuleRuntime.CAKEK
	}
	return ""
}

// The failures of sealing and opening. Their messages say nothing about
// the value.
var (
	// ErrNoKEK: no usable key-encryption key is configured.
	ErrNoKEK = errors.New("no usable key-encryption key: module_runtime.ca_kek is not configured or is invalid")
	// ErrCorrupt: the sealed value is not in the sealed form.
	ErrCorrupt = errors.New("the sealed value is corrupt")
	// ErrOtherKEK: the value was sealed under another root key.
	ErrOtherKEK = errors.New("the sealed value was sealed under another root key")
	// ErrUnseal: the value does not open: a wrong key, label or additional
	// data, or a changed value.
	ErrUnseal = errors.New("the sealed value cannot be opened")
)

// parseKEK reads the key-encryption key text.
func parseKEK(raw string) (rootkey.Key, error) {
	if strings.TrimSpace(raw) == "" {
		return rootkey.Key{}, ErrNoKEK
	}
	key, err := rootkey.ParseKEK(raw)
	if err != nil {
		return rootkey.Key{}, ErrNoKEK
	}
	return key, nil
}

// ValidKEK tells whether raw is a usable key-encryption key.
func ValidKEK(raw string) bool {
	_, err := parseKEK(raw)
	return err == nil
}

// IsSealed tells whether value is in the v1 sealed form.
func IsSealed(value string) bool { return strings.HasPrefix(value, sealedPrefix) }

// Seal seals plain for label and aad under KEK.
func Seal(label, aad, plain string) (string, error) { return SealWith(KEK(), label, aad, plain) }

// Open opens a sealed value under KEK.
func Open(label, aad, sealed string) (string, error) { return OpenWith(KEK(), label, aad, sealed) }

// Check tells whether the sealed value opens under KEK. The opened bytes are
// zeroed at once (best effort: Go strings and the runtime may keep copies): a
// caller that only asks whether a value can be delivered keeps nothing it
// holds itself.
func Check(label, aad, sealed string) error { return CheckWith(KEK(), label, aad, sealed) }

// SealWith seals plain under the key-encryption key kek (the text of
// module_runtime.ca_kek).
func SealWith(kek, label, aad, plain string) (string, error) {
	key, err := parseKEK(kek)
	if err != nil {
		return "", err
	}
	derived := key.Derive(label)
	defer clear(derived) // best effort: Go strings and the runtime may keep copies
	aead, err := chacha20poly1305.NewX(derived)
	if err != nil {
		return "", ErrNoKEK
	}
	message := []byte(plain)
	defer clear(message) // best effort: Go strings and the runtime may keep copies
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(message)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("meshsecret: random nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, message, []byte(AssociatedData(key.KEKID(), aad)))
	return sealedPrefix + key.KEKID() + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// AssociatedData is the additional data a value sealed under the root key
// with kek_id is authenticated with: the format version, the kek_id and the
// row's data aad ("region:<id>", "legacy:<code>", "orphan:<node>:<id>").
func AssociatedData(kekID, aad string) string { return Version + "|" + kekID + "|" + aad }

// OpenWith opens a sealed value under the key-encryption key kek. Only the
// current form opens: a value without the "v1:" prefix is ErrCorrupt, and
// one sealed with the additional data of an earlier release is ErrUnseal.
func OpenWith(kek, label, aad, sealed string) (string, error) {
	plain, err := openBytes(kek, label, aad, sealed)
	if err != nil {
		return "", err
	}
	// The caller gets a Go string, which cannot be zeroed; the opened bytes
	// are. Zeroing is best effort: Go strings and the runtime may keep
	// copies (string(plain) is one).
	secret := string(plain)
	clear(plain) // best effort: Go strings and the runtime may keep copies
	return secret, nil
}

// CheckWith is Check under the key-encryption key kek.
func CheckWith(kek, label, aad, sealed string) error {
	plain, err := openBytes(kek, label, aad, sealed)
	clear(plain) // best effort: Go strings and the runtime may keep copies
	return err
}

// openBytes opens sealed; the caller zeroes the answer.
func openBytes(kek, label, aad, sealed string) ([]byte, error) {
	return openWithData(kek, label, aad, sealed, true)
}

// openWithData opens a "v1:" value. With current the additional data is
// AssociatedData(kek_id, aad); without it, the plain aad of the releases
// before migration 0062.
func openWithData(kek, label, aad, sealed string, current bool) ([]byte, error) {
	key, err := parseKEK(kek)
	if err != nil {
		return nil, err
	}
	if !IsSealed(sealed) {
		return nil, ErrCorrupt
	}
	id, encoded, ok := strings.Cut(strings.TrimPrefix(sealed, sealedPrefix), ":")
	if !ok || id == "" {
		return nil, ErrCorrupt
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < chacha20poly1305.NonceSizeX+chacha20poly1305.Overhead {
		return nil, ErrCorrupt
	}
	if id != key.KEKID() {
		return nil, ErrOtherKEK
	}
	derived := key.Derive(label)
	defer clear(derived)
	aead, err := chacha20poly1305.NewX(derived)
	if err != nil {
		return nil, ErrNoKEK
	}
	data := aad
	if current {
		data = AssociatedData(id, aad)
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(data))
	if err != nil {
		return nil, ErrUnseal
	}
	return plain, nil
}

// OpenOldAAD opens a "v1:" value sealed with the additional data of the
// releases before migration 0062 (the row's data alone, without the version
// and the kek_id). It is for migration 0062 and its tests only: the runtime
// opens the current form alone (Open).
func OpenOldAAD(kek, label, aad, sealed string) (string, error) {
	plain, err := openWithData(kek, label, aad, sealed, false)
	if err != nil {
		return "", err
	}
	secret := string(plain)
	clear(plain) // best effort: Go strings and the runtime may keep copies
	return secret, nil
}

// OpenUnprefixed opens a legacy network key of migration 0059: AES-256-GCM,
// the base64 of the 12-byte nonce and the ciphertext, under the key derived
// with the legacy label, with the additional data "legacy:<code>" (aad). It
// is for migration 0061 only: the runtime refuses the form (ErrCorrupt).
func OpenUnprefixed(kek, aad, sealed string) (string, error) {
	key, err := parseKEK(kek)
	if err != nil {
		return "", err
	}
	derived := key.Derive(rootkey.LabelMeshLegacySecret)
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return "", ErrNoKEK
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", ErrNoKEK
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < aead.NonceSize() {
		return "", ErrCorrupt
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(aad))
	if err != nil {
		return "", ErrUnseal
	}
	secret := string(plain)
	clear(plain) // best effort: Go strings and the runtime may keep copies
	return secret, nil
}
