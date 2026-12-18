package github

import (
	"encoding/json"
	"strings"

	"gettako.dev/tako/internal/security"
)

const sealedPrefix = "enc:v1:"

func seal(v string) (string, error) {
	if v == "" || strings.HasPrefix(v, sealedPrefix) {
		return v, nil
	}
	return security.Encrypt(v)
}

// MarshalSealed is the JSON that goes into the database: the client secret, webhook secret and
// private key are encrypted with the instance key, everything else is as is. A value that is
// already encrypted is kept, so it is safe to save a config that was read without decrypting.
func (c AppConfig) MarshalSealed() ([]byte, error) {
	var err error
	if c.ClientSecret, err = seal(c.ClientSecret); err != nil {
		return nil, err
	}
	if c.WebhookSecret, err = seal(c.WebhookSecret); err != nil {
		return nil, err
	}
	if c.PrivateKey, err = seal(c.PrivateKey); err != nil {
		return nil, err
	}
	return json.Marshal(c)
}
