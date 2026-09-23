package credentials_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/google/uuid"
)

type testCredential struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func TestVaultRoundTripUsesFreshEncryptionAndBoundContext(t *testing.T) {
	vault := credentials.NewVault(testKeyring(t, "v1", map[string]byte{"v1": 1, "v2": 2}))
	tenantID := uuid.New()
	want := testCredential{AccessToken: "access-secret", RefreshToken: "refresh-secret"}

	first, err := vault.Seal(tenantID, "square", want)
	if err != nil {
		t.Fatalf("first Seal() error = %v", err)
	}
	second, err := vault.Seal(tenantID, "square", want)
	if err != nil {
		t.Fatalf("second Seal() error = %v", err)
	}
	if bytes.Equal(first.Nonce, second.Nonce) || bytes.Equal(first.Ciphertext, second.Ciphertext) {
		t.Fatal("sealing the same credential did not use fresh encryption")
	}

	for index, sealed := range []credentials.Sealed{first, second} {
		var got testCredential
		if err := vault.Open(tenantID, "square", sealed, &got); err != nil {
			t.Fatalf("Open() ciphertext %d error = %v", index, err)
		}
		if got != want {
			t.Fatalf("Open() ciphertext %d = %+v, want %+v", index, got, want)
		}
	}

	for name, candidate := range map[string]func() error{
		"different tenant": func() error {
			var got testCredential
			return vault.Open(uuid.New(), "square", first, &got)
		},
		"different provider": func() error {
			var got testCredential
			return vault.Open(tenantID, "meta", first, &got)
		},
		"tampered ciphertext": func() error {
			tampered := cloneSealed(first)
			tampered.Ciphertext[len(tampered.Ciphertext)-1] ^= 1
			var got testCredential
			return vault.Open(tenantID, "square", tampered, &got)
		},
		"tampered nonce": func() error {
			tampered := cloneSealed(first)
			tampered.Nonce[0] ^= 1
			var got testCredential
			return vault.Open(tenantID, "square", tampered, &got)
		},
		"changed key version": func() error {
			tampered := cloneSealed(first)
			tampered.KeyID = "v2"
			var got testCredential
			return vault.Open(tenantID, "square", tampered, &got)
		},
		"invalid nonce length": func() error {
			tampered := cloneSealed(first)
			tampered.Nonce = tampered.Nonce[:len(tampered.Nonce)-1]
			var got testCredential
			return vault.Open(tenantID, "square", tampered, &got)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := candidate(); !errors.Is(err, credentials.ErrAuthenticationFailed) {
				t.Fatalf("Open() error = %v, want ErrAuthenticationFailed", err)
			}
		})
	}
}

func TestKeyringFormattingRedactsKeyMaterial(t *testing.T) {
	const secretKey = "MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA="
	keyring, err := credentials.ParseKeyring("v1", `{"v1":"`+secretKey+`"}`)
	if err != nil {
		t.Fatalf("ParseKeyring() error = %v", err)
	}
	formatted := fmt.Sprintf("%+v", keyring)
	if bytes.Contains([]byte(formatted), []byte(secretKey)) {
		t.Fatalf("formatted keyring leaked key material: %s", formatted)
	}
}

func TestVaultSupportsAdditiveKeyRotation(t *testing.T) {
	tenantID := uuid.New()
	oldVault := credentials.NewVault(testKeyring(t, "old", map[string]byte{"old": 1}))
	sealed, err := oldVault.Seal(tenantID, "meta", testCredential{AccessToken: "old-secret"})
	if err != nil {
		t.Fatalf("Seal() error = %v", err)
	}

	rotatedVault := credentials.NewVault(testKeyring(t, "new", map[string]byte{"old": 1, "new": 2}))
	var got testCredential
	if err := rotatedVault.Open(tenantID, "meta", sealed, &got); err != nil {
		t.Fatalf("Open() with retained old key error = %v", err)
	}
	if got.AccessToken != "old-secret" {
		t.Fatalf("Open() access token = %q, want old-secret", got.AccessToken)
	}

	withoutOldKey := credentials.NewVault(testKeyring(t, "new", map[string]byte{"new": 2}))
	if err := withoutOldKey.Open(tenantID, "meta", sealed, &got); !errors.Is(err, credentials.ErrUnknownKeyVersion) {
		t.Fatalf("Open() without old key error = %v, want ErrUnknownKeyVersion", err)
	}
}

func TestVaultReturnsTypedFailuresWithoutPartiallyDecoding(t *testing.T) {
	vault := credentials.NewVault(testKeyring(t, "v1", map[string]byte{"v1": 1}))
	tenantID := uuid.New()
	sealed, err := vault.Seal(tenantID, "square", testCredential{AccessToken: "synthetic-secret"})
	if err != nil {
		t.Fatalf("Seal() error = %v", err)
	}

	destination := struct {
		AccessToken int `json:"access_token"`
	}{AccessToken: 42}
	err = vault.Open(tenantID, "square", sealed, &destination)
	if !errors.Is(err, credentials.ErrInvalidCredential) {
		t.Fatalf("Open() incompatible JSON error = %v, want ErrInvalidCredential", err)
	}
	if destination.AccessToken != 42 {
		t.Fatalf("Open() partially changed destination to %+v", destination)
	}

	err = vault.Open(tenantID, "square", sealed, nil)
	if !errors.Is(err, credentials.ErrInvalidCredential) {
		t.Fatalf("Open() nil destination error = %v, want ErrInvalidCredential", err)
	}
	if err != nil && bytes.Contains([]byte(err.Error()), []byte("synthetic-secret")) {
		t.Fatalf("Open() error leaked credential: %v", err)
	}
}

func TestVaultRejectsCredentialsThatAreNotJSONObjects(t *testing.T) {
	vault := credentials.NewVault(testKeyring(t, "v1", map[string]byte{"v1": 1}))
	for name, credential := range map[string]any{
		"null":   nil,
		"string": "access-secret",
		"array":  []string{"access-secret"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := vault.Seal(uuid.New(), "square", credential); !errors.Is(err, credentials.ErrInvalidCredential) {
				t.Fatalf("Seal() error = %v, want ErrInvalidCredential", err)
			}
		})
	}
}

func cloneSealed(value credentials.Sealed) credentials.Sealed {
	return credentials.Sealed{
		Ciphertext: append([]byte(nil), value.Ciphertext...),
		Nonce:      append([]byte(nil), value.Nonce...),
		KeyID:      value.KeyID,
	}
}

func testKeyring(t *testing.T, activeKeyID string, keyBytes map[string]byte) credentials.Keyring {
	t.Helper()
	encoded := make(map[string]string, len(keyBytes))
	for keyID, fill := range keyBytes {
		encoded[keyID] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
	}
	jsonObject := "{"
	separator := ""
	for keyID, key := range encoded {
		jsonObject += fmt.Sprintf("%s%q:%q", separator, keyID, key)
		separator = ","
	}
	jsonObject += "}"
	keyring, err := credentials.ParseKeyring(activeKeyID, jsonObject)
	if err != nil {
		t.Fatalf("ParseKeyring() error = %v", err)
	}
	return keyring
}
