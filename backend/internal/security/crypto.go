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
)

// CredentialPayload holds exchange API credentials. Never log or serialize in API responses.
type CredentialPayload struct {
	APIKey     string `json:"api_key"`
	APISecret  string `json:"api_secret"`
	Passphrase string `json:"passphrase,omitempty"`
}

type EncryptedEnvelope struct {
	Ciphertext   []byte
	EncryptedDEK []byte
	Nonce        []byte
	KeyVersion   int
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

	ciphertext, dataNonce, err := sealGCM(dek, plaintext)
	if err != nil {
		return nil, err
	}

	wrappedDEK, dekNonce, err := sealGCM(e.masterKEK, dek)
	if err != nil {
		return nil, err
	}
	// Prepend dekNonce to wrappedDEK for self-contained unwrapping
	fullWrappedDEK := append(dekNonce, wrappedDEK...)

	return &EncryptedEnvelope{
		Ciphertext:   ciphertext,
		EncryptedDEK: fullWrappedDEK,
		Nonce:        dataNonce,
		KeyVersion:   e.keyVersion,
	}, nil
}

func (e *EnvelopeEncryptor) Decrypt(env *EncryptedEnvelope) (*CredentialPayload, error) {
	if env == nil || len(env.EncryptedDEK) < 13 {
		return nil, errors.New("invalid encrypted envelope")
	}
	dekNonce := env.EncryptedDEK[:12]
	wrappedDEK := env.EncryptedDEK[12:]

	dek, err := openGCM(e.masterKEK, dekNonce, wrappedDEK)
	if err != nil {
		return nil, fmt.Errorf("unwrap DEK: %w", err)
	}
	defer zeroBytes(dek)

	plaintext, err := openGCM(dek, env.Nonce, env.Ciphertext)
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

func sealGCM(key, plaintext []byte) (ciphertext, nonce []byte, err error) {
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
	return gcm.Seal(nil, nonce, plaintext, nil), nonce, nil
}

func openGCM(key, nonce, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nonce, ciphertext, nil)
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
