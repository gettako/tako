// Package security provides AES-256-GCM envelope encryption and decryption for sensitive
// cluster credentials such as environment secrets, GitHub webhooks, and registry passwords.
package security

import (
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
)

// publicKeys can be read in the source, the examples or the Compose file of some version, so they
// protect nothing. The first one was used when no secret was set.
var publicKeys = []string{
	"tako-default-cluster-encryption-seed-v1",
	"tako-secret-key-change-me",
	"change-me-to-a-secure-random-secret",
	"dev-secret-key-change-me-in-production",
}

var (
	keySource  string
	defaultKey []byte
)

func init() {
	useKey(cmp.Or(os.Getenv("TAKO_ENCRYPTION_KEY"), os.Getenv("TAKO_AUTH_SECRET"), os.Getenv("TAKO_AGENT_SECRET")))
}

func useKey(source string) {
	keySource = source
	defaultKey = deriveKey(cmp.Or(source, publicKeys[0]))
}

func deriveKey(source string) []byte {
	h := sha256.Sum256([]byte(source))
	return h[:]
}

// CheckKey refuses to protect secrets with a key that anyone can know.
func CheckKey() error {
	problem := "still has the value of an example"
	if keySource == "" {
		problem = "is not set"
	} else if !slices.Contains(publicKeys, keySource) {
		return nil
	}
	return errors.New("the encryption secret " + problem + ", so anyone with a copy of the database could read its secrets. " +
		"Set TAKO_AUTH_SECRET to the output of `openssl rand -hex 32` and start again. " +
		"Secrets stored until now stay readable; replace them, because old copies of the database are not safe")
}

// Encrypt encrypts plaintext using AES-256-GCM.
func Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(defaultKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "enc:v1:" + base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts an "enc:v1:..." string. If not prefixed, returns as-is.
func Decrypt(data string) (string, error) {
	if !strings.HasPrefix(data, "enc:v1:") {
		return data, nil
	}
	raw := strings.TrimPrefix(data, "enc:v1:")
	ciphertext, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return data, err
	}
	plain, err := open(defaultKey, ciphertext)
	if err != nil {
		// Written before the operator set a secret of their own, see CheckKey.
		for _, public := range publicKeys {
			if old, oldErr := open(deriveKey(public), ciphertext); oldErr == nil {
				return old, nil
			}
		}
		return data, err
	}
	return plain, nil
}

func open(key, ciphertext []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return "", errors.New("malformed ciphertext")
	}
	plain, err := gcm.Open(nil, ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():], nil)
	return string(plain), err
}
