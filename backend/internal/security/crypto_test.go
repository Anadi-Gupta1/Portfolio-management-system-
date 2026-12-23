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

func TestEnvelopeEncryptionWithContextAADAndRedaction(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 9)
	}
	enc, err := security.NewEnvelopeEncryptor(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatalf("init encryptor: %v", err)
	}

	ctx := security.CredentialContext{
		OrganizationID: "org-1",
		AccountID:      "acct-1",
		OwnerUserID:    "user-1",
		ExchangeCode:   "shark",
		Revision:       2,
		Purpose:        "CLIENT_TRADING",
		FormatVersion:  2,
	}
	payload := security.CredentialPayload{APIKey: "shrk_key_1234", APISecret: "shrk_secret_xyz"}
	env, err := enc.EncryptWithContext(payload, ctx)
	if err != nil {
		t.Fatalf("encrypt with context: %v", err)
	}
	dec, err := enc.DecryptWithContext(env, ctx)
	if err != nil || dec.APISecret != payload.APISecret {
		t.Fatalf("decrypt with matching context failed: %v", err)
	}

	// Cross-account context mismatch MUST fail GCM authentication
	wrongCtx := ctx
	wrongCtx.AccountID = "acct-2"
	if _, err := enc.DecryptWithContext(env, wrongCtx); err == nil {
		t.Fatal("expected AAD mismatch to reject decryption")
	}

	redacted := security.RedactSecrets("failed auth for shrk_secret_xyz", payload.APISecret)
	if redacted != "failed auth for [REDACTED]" {
		t.Fatalf("expected secret redaction, got %q", redacted)
	}
}
