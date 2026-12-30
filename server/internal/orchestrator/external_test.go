package orchestrator

import "testing"

func TestNormalizeUpstream(t *testing.T) {
	for in, want := range map[string]string{
		" https://Panel.Example.com/ ": "https://panel.example.com",
		"http://192.168.1.20:8080":     "http://192.168.1.20:8080",
		"http://[2001:db8::1]:80":      "http://[2001:db8::1]:80",
		"https://nas.home.lan:5001":    "https://nas.home.lan:5001",
	} {
		if got, err := NormalizeUpstream(in); err != nil || got != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{
		"", "panel.example.com", "ftp://panel.example.com", "file:///etc/passwd", "http://", "http://:80",
		"http://me:secret@panel.example.com", "http://panel.example.com/admin", "http://panel.example.com?a=1", "http://panel.example.com#a",
		"http://panel.example.com:0", "http://panel.example.com:70000", "https://192.168.1.20", "http://[fe80::1%25eth0]",
		// Names of containers and of this machine, and what would end the line in Traefik's file.
		"http://tako-app-shop", "http://localhost", "http://a.localhost", "http://2130706433", "http://0x7f.0.0.1", "http://127.1",
		"http://panel.example.com'", "http://pa nel.example.com",
	} {
		if got, err := NormalizeUpstream(in); err == nil {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}
