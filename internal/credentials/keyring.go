package credentials

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const encryptionKeySize = 32

type Keyring struct {
	activeKeyID string
	keys        map[string][encryptionKeySize]byte
}

func (Keyring) String() string {
	return "[redacted credential keyring]"
}

func ParseKeyring(activeKeyID, encodedKeys string) (Keyring, error) {
	if strings.TrimSpace(activeKeyID) == "" {
		return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID is required")
	}
	if strings.TrimSpace(encodedKeys) == "" {
		return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS is required")
	}

	decoder := json.NewDecoder(strings.NewReader(encodedKeys))
	openingToken, err := decoder.Token()
	if err != nil || openingToken != json.Delim('{') {
		return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS must be a JSON object")
	}

	keys := make(map[string][encryptionKeySize]byte)
	for decoder.More() {
		keyIDToken, err := decoder.Token()
		if err != nil {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS is malformed")
		}
		keyID, ok := keyIDToken.(string)
		if !ok || strings.TrimSpace(keyID) == "" {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS contains an empty key ID")
		}
		if _, exists := keys[keyID]; exists {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS contains a duplicate key ID")
		}

		var encodedKey string
		if err := decoder.Decode(&encodedKey); err != nil {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS contains an invalid key value")
		}
		decodedKey, err := base64.StdEncoding.DecodeString(encodedKey)
		if err != nil {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS contains invalid base64")
		}
		if len(decodedKey) != encryptionKeySize {
			return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS keys must decode to 32 bytes")
		}
		var key [encryptionKeySize]byte
		copy(key[:], decodedKey)
		keys[keyID] = key
	}

	closingToken, err := decoder.Token()
	if err != nil || closingToken != json.Delim('}') {
		return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_KEYS is malformed")
	}
	if err := ensureEndOfJSON(decoder); err != nil {
		return Keyring{}, err
	}
	if _, exists := keys[activeKeyID]; !exists {
		return Keyring{}, errors.New("CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID is not present in CREDENTIAL_ENCRYPTION_KEYS")
	}

	return Keyring{activeKeyID: activeKeyID, keys: keys}, nil
}

func ensureEndOfJSON(decoder *json.Decoder) error {
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("CREDENTIAL_ENCRYPTION_KEYS contains trailing data")
	}
	return nil
}

func (keyring Keyring) activeKey() (string, [encryptionKeySize]byte) {
	return keyring.activeKeyID, keyring.keys[keyring.activeKeyID]
}

func (keyring Keyring) key(keyID string) ([encryptionKeySize]byte, bool) {
	key, exists := keyring.keys[keyID]
	return key, exists
}
