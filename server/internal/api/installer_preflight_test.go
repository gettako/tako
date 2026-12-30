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

	// 3. Verify deploy/compose.server.yaml binds console/API/gRPC to 127.0.0.1 by default
	composeBytes, err := os.ReadFile(filepath.Join(root, "deploy", "compose.server.yaml"))
	if err != nil {
		t.Fatalf("ReadFile compose.server.yaml failed: %v", err)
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
			t.Errorf("deploy/compose.server.yaml missing expected port binding %q", required)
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

// #489: enrolling a worker again runs the installer while its own Traefik holds the ports.
func TestInstallerPreflightAcceptsTheTraefikOfThisWorker(t *testing.T) {
	installScript := filepath.Join(repoRootFromServerAPI(t), "install.sh")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	for _, tc := range []struct {
		name, isAgent, container string
		published                int
		onMaster, wantPass       bool
	}{
		{name: "own Traefik on a worker", isAgent: "1", container: "tako-traefik", published: port, wantPass: true},
		{name: "another container", isAgent: "1", container: "nginx", published: port},
		{name: "Traefik is there but something else has the port", isAgent: "1", container: "tako-traefik", published: port + 1},
		{name: "worker command on the master", isAgent: "1", container: "tako-traefik", published: port, onMaster: true},
		{name: "master install", isAgent: "0", container: "tako-traefik", published: port},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			docker := fmt.Sprintf(`#!/usr/bin/env bash
case "$1 $2" in
  "port %s") echo "80/tcp -> 0.0.0.0:%d"; echo "80/tcp -> [::]:%d" ;;
  "inspect tako-server") %t ;;
  *) echo "Error: No such container" >&2; exit 1 ;;
esac
`, tc.container, tc.published, tc.published, tc.onMaster)
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-c", fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; IS_AGENT=%s; preflight_port_check %d`, installScript, tc.isAgent, port))
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.wantPass {
				t.Fatalf("pass = %v, want %v:\n%s", err == nil, tc.wantPass, out)
			}
		})
	}
}
