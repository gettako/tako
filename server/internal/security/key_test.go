package security

import "testing"

// #418: with a key anyone can read in the source, a copy of the database gives up its secrets.
func TestPublicKeysAreRefused(t *testing.T) {
	keep := keySource
	t.Cleanup(func() { useKey(keep) })
	for _, public := range []string{"", "tako-secret-key-change-me", "change-me-to-a-secure-random-secret", "dev-secret-key-change-me-in-production"} {
		useKey(public)
		if CheckKey() == nil {
			t.Errorf("key %q was accepted", public)
		}
		old, err := Encrypt("password")
		if err != nil {
			t.Fatal(err)
		}

		// The way out: set a secret of your own. What was stored before stays readable.
		useKey("a-random-secret")
		if err := CheckKey(); err != nil {
			t.Errorf("own key: %v", err)
		}
		if got, err := Decrypt(old); err != nil || got != "password" {
			t.Errorf("value stored under %q = %q, %v", public, got, err)
		}
		sealed, _ := Encrypt("password")
		useKey(public)
		if got, err := Decrypt(sealed); err == nil {
			t.Errorf("a public key opened a value of the new key: %q", got)
		}
	}
}
