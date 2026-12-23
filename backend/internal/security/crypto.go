package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// CredentialContext binds an encrypted credential envelope to its exact tenant, account,
// owner, exchange, revision, and purpose via AES-256-GCM Additional Authenticated Data (AAD).
type CredentialContext struct {
	OrganizationID string
	AccountID      string
	OwnerUserID    string
	ExchangeCode   string
	Revision       int
	Purpose        string
	FormatVersion  int
}

func (c CredentialContext) AAD() []byte {
	ver := c.FormatVersion
	if ver <= 0 {
		ver = 2
	}
	return []byte(fmt.Sprintf("v%d|%s|%s|%s|%s|%d|%s",
		ver, c.OrganizationID, c.AccountID, c.OwnerUserID, c.ExchangeCode, c.Revision, c.Purpose))
}

// CredentialPayload holds exchange API credentials. Never log or serialize in API responses.
type CredentialPayload struct {
	APIKey     string `json:"api_key"`
	APISecret  string `json:"api_secret"`
	Passphrase string `json:"passphrase,omitempty"`
}

type EncryptedEnvelope struct {
	Ciphertext    []byte
	EncryptedDEK  []byte
	Nonce         []byte
	KeyVersion    int
	FormatVersion int
	Revision      int
}

// EnvelopeEncryptor implements AES-256-GCM envelope encryption using a 32-byte KEK.
type EnvelopeEncryptor struct {
	masterKEK  []byte
	keyVersion int
}

func NewEnvelopeEncryptor(masterKeyB64 string) (*EnvelopeEncryptor, error) {
	if masterKeyB64 == "" {
		return nil, errors.New("master key base64 is required")
	}
	kek, err := base64.StdEncoding.DecodeString(masterKeyB64)
	if err != nil {
		return nil, fmt.Errorf("decode master key: %w", err)
	}
	if len(kek) != 32 {
		return nil, fmt.Errorf("master KEK must be 32 bytes for AES-256, got %d", len(kek))
	}
	return &EnvelopeEncryptor{masterKEK: kek, keyVersion: 1}, nil
}

func (e *EnvelopeEncryptor) Encrypt(payload CredentialPayload) (*EncryptedEnvelope, error) {
	return e.encryptInternal(payload, nil, 1)
}

// EncryptWithContext encrypts credentials with AES-256-GCM AAD bound to CredentialContext (format v2).
func (e *EnvelopeEncryptor) EncryptWithContext(payload CredentialPayload, ctx CredentialContext) (*EncryptedEnvelope, error) {
	if ctx.FormatVersion <= 0 {
		ctx.FormatVersion = 2
	}
	if ctx.Revision <= 0 {
		ctx.Revision = 1
	}
	env, err := e.encryptInternal(payload, ctx.AAD(), ctx.FormatVersion)
	if err != nil {
		return nil, err
	}
	env.Revision = ctx.Revision
	return env, nil
}

func (e *EnvelopeEncryptor) encryptInternal(payload CredentialPayload, aad []byte, formatVer int) (*EncryptedEnvelope, error) {
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	defer zeroBytes(plaintext)

	// Generate random 32-byte Data Encryption Key (DEK)
	dek := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, err
	}
	defer zeroBytes(dek)

	ciphertext, dataNonce, err := sealGCM(dek, plaintext, aad)
	if err != nil {
		return nil, err
	}

	wrappedDEK, dekNonce, err := sealGCM(e.masterKEK, dek, aad)
	if err != nil {
		return nil, err
	}
	// Prepend dekNonce to wrappedDEK for self-contained unwrapping
	fullWrappedDEK := append(dekNonce, wrappedDEK...)

	return &EncryptedEnvelope{
		Ciphertext:    ciphertext,
		EncryptedDEK:  fullWrappedDEK,
		Nonce:         dataNonce,
		KeyVersion:    e.keyVersion,
		FormatVersion: formatVer,
	}, nil
}

func (e *EnvelopeEncryptor) Decrypt(env *EncryptedEnvelope) (*CredentialPayload, error) {
	return e.decryptInternal(env, nil)
}

// DecryptWithContext decrypts format v2 envelopes using CredentialContext AAD,
// falling back to v1 (no AAD) only when env.FormatVersion <= 1 for backward compatibility.
func (e *EnvelopeEncryptor) DecryptWithContext(env *EncryptedEnvelope, ctx CredentialContext) (*CredentialPayload, error) {
	if env == nil {
		return nil, errors.New("invalid encrypted envelope")
	}
	if env.FormatVersion >= 2 {
		return e.decryptInternal(env, ctx.AAD())
	}
	return e.decryptInternal(env, nil)
}

func (e *EnvelopeEncryptor) decryptInternal(env *EncryptedEnvelope, aad []byte) (*CredentialPayload, error) {
	if env == nil || len(env.EncryptedDEK) < 13 {
		return nil, errors.New("invalid encrypted envelope")
	}
	dekNonce := env.EncryptedDEK[:12]
	wrappedDEK := env.EncryptedDEK[12:]

	dek, err := openGCM(e.masterKEK, dekNonce, wrappedDEK, aad)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK: %w", err)
	}
	defer zeroBytes(dek)

	plaintext, err := openGCM(dek, env.Nonce, env.Ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("decrypt credential: %w", err)
	}
	defer zeroBytes(plaintext)

	var out CredentialPayload
	if err := json.Unmarshal(plaintext, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MaskAPIKey returns a safe display representation (e.g. "shrk_****_9a2f").
func MaskAPIKey(apiKey string) string {
	n := len(apiKey)
	if n <= 8 {
		return "****"
	}
	return apiKey[:4] + "_****_" + apiKey[n-4:]
}

// RedactSecrets replaces any known secret values in log/error strings with [REDACTED].
func RedactSecrets(msg string, secrets ...string) string {
	out := msg
	for _, s := range secrets {
		if len(s) >= 4 {
			out = strings.ReplaceAll(out, s, "[REDACTED]")
		}
	}
	return out
}

func sealGCM(key, plaintext, aad []byte) (ciphertext, nonce []byte, err error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nonce, nil
}

func openGCM(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nonce, ciphertext, aad)
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
