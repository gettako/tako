package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

func maintenanceMAC(kind, id, service, host string) string {
	key := hmac.New(sha256.New, defaultKey)
	key.Write([]byte("tako/maintenance/key/v1"))
	mac := hmac.New(sha256.New, key.Sum(nil))
	for _, part := range []string{"tako/maintenance/v1", kind, id, service, host} {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func SignMaintenanceAccess(kind, id, service, host string) string {
	return id + "." + maintenanceMAC(kind, id, service, host)
}

func VerifyMaintenanceAccess(kind, token, service, host string) bool {
	id, signature, ok := strings.Cut(token, ".")
	if !ok || CheckKey() != nil {
		return false
	}
	return hmac.Equal([]byte(signature), []byte(maintenanceMAC(kind, id, service, host)))
}
