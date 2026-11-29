// Package meshsecret seals the network keys of the intranet mesh: the keys
// of the region networks (v5_mesh_region.secret_sealed) and of the legacy
// networks (v5_mesh_legacy_network.secret_sealed), and the references to
// them that the nodes' desired configurations hold instead of the keys
// (reference.go).
//
// A sealed value is "v1:<kek_id>:<base64(nonce||ciphertext)>": the
// XChaCha20-Poly1305 seal, with a random 24-byte nonce, under the key
// HKDF-SHA256 derives from the root key for the value's label
// (rootkey.LabelMeshRegionSecret or rootkey.LabelMeshLegacySecret), with the
// additional data "region:<row id>" or "legacy:<code>". kek_id
// (rootkey.Key.KEKID) names the root key, so that a value sealed under
// another root key is told from a corrupt one. The legacy values of
// migration 0059 are unprefixed AES-256-GCM and still open (Open); migration
// 0061 and Reseal write them again in the v1 form.
//
// The key-encryption key is the root key as module_runtime.ca_kek holds it;
// KEK answers it and tests replace it (meshsecrettest). The derived keys and
// the opened bytes are zeroed once used. A Go string cannot be zeroed: the
// plaintext Open answers lives until the garbage collector frees it (the
// delivery path's known limitation, TODO.md). No error holds a key, a
// sealed value or a derived key.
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
// zeroed at once: a caller that only asks whether a value can be delivered
// keeps nothing.
func Check(label, aad, sealed string) error { return CheckWith(KEK(), label, aad, sealed) }

// SealWith seals plain under the key-encryption key kek (the text of
// module_runtime.ca_kek).
func SealWith(kek, label, aad, plain string) (string, error) {
	key, err := parseKEK(kek)
	if err != nil {
		return "", err
	}
	derived := key.Derive(label)
	defer clear(derived)
	aead, err := chacha20poly1305.NewX(derived)
	if err != nil {
		return "", ErrNoKEK
	}
	message := []byte(plain)
	defer clear(message)
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(message)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("meshsecret: random nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, message, []byte(aad))
	return sealedPrefix + key.KEKID() + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// OpenWith opens a sealed value under the key-encryption key kek. The legacy
// network values of migration 0059 (no "v1:" prefix, AES-256-GCM) open with
// the legacy label.
func OpenWith(kek, label, aad, sealed string) (string, error) {
	plain, err := openBytes(kek, label, aad, sealed)
	if err != nil {
		return "", err
	}
	// The caller gets a Go string, which cannot be zeroed; the opened bytes
	// are.
	secret := string(plain)
	clear(plain)
	return secret, nil
}

// CheckWith is Check under the key-encryption key kek.
func CheckWith(kek, label, aad, sealed string) error {
	plain, err := openBytes(kek, label, aad, sealed)
	clear(plain)
	return err
}

// openBytes opens sealed; the caller zeroes the answer.
func openBytes(kek, label, aad, sealed string) ([]byte, error) {
	key, err := parseKEK(kek)
	if err != nil {
		return nil, err
	}
	if !IsSealed(sealed) {
		return openUnprefixed(key, label, aad, sealed)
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
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(aad))
	if err != nil {
		return nil, ErrUnseal
	}
	return plain, nil
}

// openUnprefixed opens a legacy network key of migration 0059: AES-256-GCM,
// the base64 of the 12-byte nonce and the ciphertext, under the key derived
// with the legacy label. No other label ever had the form.
func openUnprefixed(key rootkey.Key, label, aad, sealed string) ([]byte, error) {
	if label != rootkey.LabelMeshLegacySecret {
		return nil, ErrCorrupt
	}
	derived := key.Derive(label)
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, ErrNoKEK
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrNoKEK
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < aead.NonceSize() {
		return nil, ErrCorrupt
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(aad))
	if err != nil {
		return nil, ErrUnseal
	}
	return plain, nil
}
