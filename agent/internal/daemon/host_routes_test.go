package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #272
func TestRouteSyncWritesThePortAndSSLOfEachDomain(t *testing.T) {
	dir := t.TempDir()
	action := SyncRoutesActionPrefix + `{"serviceName":"web","domains":["app.test","plain.test"],"targetPort":8080,"enableTls":true,"hosts":{"plain.test":{"port":9090,"plain":true}}}`
	if err := ApplyRouteSyncAction(context.Background(), nil, dir, "", action); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "web.yml"))
	for _, want := range []string{"web-port9090-preview:\n      rule: \"Host(`plain.test`)\"", "http://tako-app-web:9090", "http://tako-app-web:8080", "web-secure:\n      rule: \"Host(`app.test`)\""} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
}
