package github

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMarshalSealedEncryptsOnceAndKeepsTheRest(t *testing.T) {
	c := AppConfig{AppID: 3, Slug: "s", ClientSecret: "cs", WebhookSecret: "ws", PrivateKey: "pk"}
	first, err := c.MarshalSealed()
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{`"cs"`, `"ws"`, `"pk"`} {
		if strings.Contains(string(first), leak) {
			t.Fatalf("plaintext %s in %s", leak, first)
		}
	}
	// Saving a config that was read back without decrypting must not encrypt twice.
	var back AppConfig
	if err := json.Unmarshal(first, &back); err != nil {
		t.Fatal(err)
	}
	second, _ := back.MarshalSealed()
	if string(first) != string(second) {
		t.Fatalf("re-sealing changed the value:\n%s\n%s", first, second)
	}
	// Empty secrets stay empty.
	if out, _ := (AppConfig{AppID: 1}).MarshalSealed(); strings.Contains(string(out), "enc:v1") {
		t.Fatalf("empty secrets must stay empty: %s", out)
	}
}
