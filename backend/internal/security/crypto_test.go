package security_test

import (
	"encoding/base64"
	"testing"

	"github.com/trading-platform/backend/internal/security"
)

func TestEnvelopeEncryptionRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	enc, err := security.NewEnvelopeEncryptor(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatalf("init encryptor: %v", err)
	}

	payload := security.CredentialPayload{
		APIKey:    "shrk_live_1234567890abcdef",
		APISecret: "super_secret_value_do_not_expose",
	}
	env, err := enc.Encrypt(payload)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	dec, err := enc.Decrypt(env)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if dec.APIKey != payload.APIKey || dec.APISecret != payload.APISecret {
		t.Fatal("decrypted credential mismatch")
	}
	if masked := security.MaskAPIKey(payload.APIKey); masked != "shrk_****_cdef" {
		t.Fatalf("unexpected mask: %s", masked)
	}
}
