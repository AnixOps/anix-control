package meshregion

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
)

// The network key of a legacy network is sealed with AES-256-GCM under a
// key derived from the root key (rootkey.LabelMeshLegacySecret), with the
// additional data "legacy:<code>" (the code never changes). The sealed form
// is the base64 of the nonce and the ciphertext. The key is never written to
// a log, an audit record or an error message.

// legacyKEK answers the key-encryption key text (module_runtime.ca_kek,
// which the server sets to the root key at start). Tests replace it.
var legacyKEK = func() string {
	if cfg := config.Get(); cfg != nil {
		return cfg.ModuleRuntime.CAKEK
	}
	return ""
}

// errNoLegacyKEK is the refusal to save a network key without a usable
// key-encryption key.
func errNoLegacyKEK() error {
	return invalid("the network key cannot be saved: module_runtime.ca_kek is not configured or is invalid")
}

// legacyAEAD builds the sealing cipher; ok is false when no usable
// key-encryption key is configured.
func legacyAEAD() (cipher.AEAD, bool) {
	raw := legacyKEK()
	if strings.TrimSpace(raw) == "" {
		return nil, false
	}
	key, err := rootkey.ParseKEK(raw)
	if err != nil {
		return nil, false
	}
	// The derived key bytes are zeroed once the cipher is built; the cipher
	// keeps its own key schedule.
	derived := key.Derive(rootkey.LabelMeshLegacySecret)
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, false
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false
	}
	return aead, true
}

func legacyAdditionalData(code string) []byte { return []byte("legacy:" + code) }

// sealLegacySecret seals secret for the network of code.
func sealLegacySecret(code, secret string) (string, error) {
	aead, ok := legacyAEAD()
	if !ok {
		return "", errNoLegacyKEK()
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(secret), legacyAdditionalData(code))), nil
}

// openLegacySecret opens a sealed network key. Its error never holds the
// key or the sealed text.
func openLegacySecret(code, sealed string) (string, error) {
	aead, ok := legacyAEAD()
	if !ok {
		return "", fmt.Errorf("legacy network %q: no usable key-encryption key", code)
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < aead.NonceSize() {
		return "", fmt.Errorf("legacy network %q: the sealed network key is corrupt", code)
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], legacyAdditionalData(code))
	if err != nil {
		return "", fmt.Errorf("legacy network %q: the network key cannot be unsealed", code)
	}
	// The caller gets a Go string, which cannot be zeroed (a known
	// limitation of the delivery path); the opened bytes are.
	secret := string(plain)
	clear(plain)
	return secret, nil
}

// checkLegacySecret tells whether the sealed network key opens, without
// keeping the opened bytes: they are zeroed at once (the list only needs to
// know whether the network can be delivered).
func checkLegacySecret(code, sealed string) error {
	aead, ok := legacyAEAD()
	if !ok {
		return fmt.Errorf("legacy network %q: no usable key-encryption key", code)
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < aead.NonceSize() {
		return fmt.Errorf("legacy network %q: the sealed network key is corrupt", code)
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], legacyAdditionalData(code))
	clear(plain)
	if err != nil {
		return fmt.Errorf("legacy network %q: the network key cannot be unsealed", code)
	}
	return nil
}
