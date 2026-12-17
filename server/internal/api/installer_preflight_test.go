package api

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRootFromServerAPI(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	// server/internal/api -> repo root is ../../..
	root := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "install.sh")); err != nil {
		t.Fatalf("could not locate install.sh at %s: %v", root, err)
	}
	return root
}

func TestInstallerSyntaxAndDefaultLocalhostBindings(t *testing.T) {
	root := repoRootFromServerAPI(t)
	installScript := filepath.Join(root, "install.sh")

	// 1. bash -n syntax check
	cmd := exec.Command("bash", "-n", installScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n install.sh failed: %v\n%s", err, string(out))
	}

	// 2. Verify localhost-by-default bindings and override support in install.sh
	installBytes, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatalf("ReadFile install.sh failed: %v", err)
	}
	installText := string(installBytes)
	for _, required := range []string{
		"TAKO_GRPC_BIND",
		"TAKO_HTTP_BIND",
		"TAKO_CONSOLE_BIND",
		"--expose-grpc",
		"127.0.0.1:50051",
		"127.0.0.1:8080",
		"127.0.0.1:3000",
		`"80:80"`,
		`"443:443"`,
		"preflight_port_check",
	} {
		if !strings.Contains(installText, required) {
			t.Errorf("install.sh missing expected setting/token %q", required)
		}
	}

	// 3. Verify deploy/compose.server.yml binds console/API/gRPC to 127.0.0.1 by default
	composeBytes, err := os.ReadFile(filepath.Join(root, "deploy", "compose.server.yml"))
	if err != nil {
		t.Fatalf("ReadFile compose.server.yml failed: %v", err)
	}
	composeText := string(composeBytes)
	for _, required := range []string{
		"${TAKO_GRPC_BIND:-127.0.0.1:50051}:50051",
		"${TAKO_HTTP_BIND:-127.0.0.1:8080}:8080",
		"${TAKO_CONSOLE_BIND:-127.0.0.1:3000}:3000",
		`"80:80"`,
		`"443:443"`,
	} {
		if !strings.Contains(composeText, required) {
			t.Errorf("deploy/compose.server.yml missing expected port binding %q", required)
		}
	}

	// 4. Verify deploy/.env.example defaults to loopback
	envBytes, err := os.ReadFile(filepath.Join(root, "deploy", ".env.example"))
	if err != nil {
		t.Fatalf("ReadFile deploy/.env.example failed: %v", err)
	}
	envText := string(envBytes)
	for _, required := range []string{
		"TAKO_CONSOLE_BIND=127.0.0.1:3000",
		"TAKO_HTTP_BIND=127.0.0.1:8080",
		"TAKO_GRPC_BIND=127.0.0.1:50051",
	} {
		if !strings.Contains(envText, required) {
			t.Errorf("deploy/.env.example missing expected default %q", required)
		}
	}
}

func TestInstallerPreflightPortCheckDetectsOccupiedPort(t *testing.T) {
	root := repoRootFromServerAPI(t)
	installScript := filepath.Join(root, "install.sh")

	// Occupy an ephemeral TCP port on loopback
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	// Also reserve and immediately release a port to get a free port
	freeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen free port failed: %v", err)
	}
	freePort := freeLn.Addr().(*net.TCPAddr).Port
	_ = freeLn.Close()

	// 1. Preflight MUST fail on the busy port with clear error mentioning the port
	busyCmd := exec.Command("bash", "-c", fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q && preflight_port_check %d`, installScript, busyPort))
	busyOut, err := busyCmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected preflight_port_check to fail on occupied port %d, but it succeeded:\n%s", busyPort, string(busyOut))
	}
	outStr := string(busyOut)
	if !strings.Contains(outStr, fmt.Sprintf("%d", busyPort)) || !strings.Contains(strings.ToLower(outStr), "already in use") {
		t.Errorf("expected error output to mention port %d and 'already in use', got:\n%s", busyPort, outStr)
	}

	// 2. Preflight MUST succeed on a free port
	freeCmd := exec.Command("bash", "-c", fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q && preflight_port_check %d`, installScript, freePort))
	freeOut, err := freeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("expected preflight_port_check to pass on free port %d, got err=%v:\n%s", freePort, err, string(freeOut))
	}
}
