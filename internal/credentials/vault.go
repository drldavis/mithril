package credentials

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/uuid"
)

var (
	ErrAuthenticationFailed = errors.New("credential authentication failed")
	ErrInvalidCredential    = errors.New("credential is invalid")
	ErrUnknownKeyVersion    = errors.New("credential key version is unavailable")
)

type Sealed struct {
	Ciphertext []byte
	Nonce      []byte
	KeyID      string
}

type Vault struct {
	keyring Keyring
}

func NewVault(keyring Keyring) *Vault {
	return &Vault{keyring: keyring}
}

func (vault *Vault) Seal(tenantID uuid.UUID, provider string, credential any) (Sealed, error) {
	plaintext, err := json.Marshal(credential)
	if err != nil {
		return Sealed{}, ErrInvalidCredential
	}
	defer clear(plaintext)
	if serialized := bytes.TrimSpace(plaintext); len(serialized) == 0 || serialized[0] != '{' {
		return Sealed{}, ErrInvalidCredential
	}

	keyID, key := vault.keyring.activeKey()
	aead, err := newAEAD(key)
	if err != nil {
		return Sealed{}, ErrInvalidCredential
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, fmt.Errorf("generate credential nonce: %w", err)
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, authenticatedContext(tenantID, provider, keyID))
	return Sealed{Ciphertext: ciphertext, Nonce: nonce, KeyID: keyID}, nil
}

func (vault *Vault) Open(tenantID uuid.UUID, provider string, sealed Sealed, destination any) error {
	key, exists := vault.keyring.key(sealed.KeyID)
	if !exists {
		return ErrUnknownKeyVersion
	}
	aead, err := newAEAD(key)
	if err != nil {
		return ErrInvalidCredential
	}
	if len(sealed.Nonce) != aead.NonceSize() || len(sealed.Ciphertext) < aead.Overhead() {
		return ErrAuthenticationFailed
	}
	plaintext, err := aead.Open(nil, sealed.Nonce, sealed.Ciphertext, authenticatedContext(tenantID, provider, sealed.KeyID))
	if err != nil {
		return ErrAuthenticationFailed
	}
	defer clear(plaintext)

	destinationValue := reflect.ValueOf(destination)
	if destinationValue.Kind() != reflect.Pointer || destinationValue.IsNil() {
		return ErrInvalidCredential
	}
	decoded := reflect.New(destinationValue.Elem().Type())
	if err := json.Unmarshal(plaintext, decoded.Interface()); err != nil {
		return ErrInvalidCredential
	}
	destinationValue.Elem().Set(decoded.Elem())
	return nil
}

func newAEAD(key [encryptionKeySize]byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func authenticatedContext(tenantID uuid.UUID, provider, keyID string) []byte {
	context, _ := json.Marshal([3]string{tenantID.String(), provider, keyID})
	return context
}
