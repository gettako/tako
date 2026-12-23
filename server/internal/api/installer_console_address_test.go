package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #374: the installer printed http://<public-ip>, which Traefik answers with 404.
func TestInstallerPrintsAConsoleAddressThatMatchesTheBind(t *testing.T) {
	for _, c := range []struct {
		bind, want, not string
	}{
		{"127.0.0.1:3000", "ssh -L 3000:127.0.0.1:3000 root@203.0.113.7", "http://203.0.113.7"},
		{"localhost:3000", "ssh -L 3000:localhost:3000 root@203.0.113.7", "http://203.0.113.7"},
		{"127.0.0.1:3300", "http://localhost:3300", "http://203.0.113.7"},
		{"0.0.0.0:3000", "http://203.0.113.7:3000", "ssh -L"},
		{"10.0.0.5:3100", "http://10.0.0.5:3100", "ssh -L"},
	} {
		out, err := installerLib(t, "unset SUDO_USER; print_console_address 203.0.113.7 "+c.bind)
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.bind, err, out)
		}
		if !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Errorf("%s: want %q and no %q, got:\n%s", c.bind, c.want, c.not, out)
		}
	}
}

// The server owns the console route. The installer must not open the console on every host
// before the server starts, nor overwrite the domain route when it runs again.
func TestInstallerLeavesTheConsoleRouteToTheServer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tako.yml")
	if out, err := installerLib(t, "write_console_route "+file); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	fresh, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fresh), "routers:") || !strings.Contains(string(fresh), "http://tako-console:3000") {
		t.Errorf("a fresh route file must define the service and no router, got:\n%s", fresh)
	}

	domain := generateConsoleTraefikYaml("console.example.com")
	if err := os.WriteFile(file, []byte(domain), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := installerLib(t, "write_console_route "+file); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if kept, _ := os.ReadFile(file); string(kept) != domain {
		t.Errorf("running the installer again replaced the domain route:\n%s", kept)
	}
}
