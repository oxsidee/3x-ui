package cascade

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

const (
	secretPrefix  = "v1:"
	secretKeyFile = "ssh-access.key"
	secretKeyLen  = 32
)

var secretKeyMu sync.Mutex

func secretKey() ([]byte, error) {
	secretKeyMu.Lock()
	defer secretKeyMu.Unlock()
	path := filepath.Join(config.GetDBFolderPath(), secretKeyFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		if len(raw) != secretKeyLen {
			return nil, fmt.Errorf("ssh access key %s is damaged", path)
		}
		return raw, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, secretKeyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = file.Write(key)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return key, nil
}

func secretCipher() (cipher.AEAD, error) {
	key, err := secretKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealSecret(plain, field string) (string, error) {
	if plain == "" {
		return "", nil
	}
	gcm, err := secretCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), []byte(field))
	return secretPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func openSecret(stored, field string) (string, error) {
	if stored == "" {
		return "", nil
	}
	encoded, ok := strings.CutPrefix(stored, secretPrefix)
	if !ok {
		return "", errors.New("stored SSH secret has an unknown format")
	}
	blob, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	gcm, err := secretCipher()
	if err != nil {
		return "", err
	}
	if len(blob) < gcm.NonceSize() {
		return "", errors.New("stored SSH secret is truncated")
	}
	plain, err := gcm.Open(nil, blob[:gcm.NonceSize()], blob[gcm.NonceSize():], []byte(field))
	if err != nil {
		return "", errors.New("cannot decrypt the stored SSH secret: enter the password or key again")
	}
	return string(plain), nil
}
