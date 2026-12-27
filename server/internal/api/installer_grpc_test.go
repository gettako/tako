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

// #511: a worker that cannot reach the master stops and says what to run there.
func TestInstallerChecksThatTheMasterIsReachable(t *testing.T) {
	installScript := filepath.Join(repoRootFromServerAPI(t), "install.sh")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	for master, reachable := range map[string]bool{addr: true, "https://" + addr: true, closedAddr: false} {
		out, err := exec.Command("bash", "-c", fmt.Sprintf(`TAKO_INSTALLER_LIB_ONLY=1 source %q; check_master_reachable %q`, installScript, master)).CombinedOutput()
		if (err == nil) != reachable {
			t.Errorf("%s: reachable = %v, want %v:\n%s", master, err == nil, reachable, out)
		}
		if !reachable && (!strings.Contains(string(out), closedAddr) || !strings.Contains(string(out), "--expose-grpc")) {
			t.Errorf("the error must name the address and the command:\n%s", out)
		}
	}
}

func TestInstallerOpensTheGRPCPortOfAnInstalledMaster(t *testing.T) {
	installScript := filepath.Join(repoRootFromServerAPI(t), "install.sh")
	dir := t.TempDir()
	run := func(script string) string {
		t.Helper()
		out, err := exec.Command("bash", "-c", fmt.Sprintf(`set -e; TAKO_INSTALLER_LIB_ONLY=1 source %q; `, installScript)+script).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	run(fmt.Sprintf(`cd %q; CHANNEL=stable TAKO_VERSION_TAG=v1.0.0 AUTH_SECRET='a$b' ADMIN_EMAIL=a@example.com ADMIN_PASSWORD=p SERVER_IP=1.1.1.1 SERVER_PRIVATE_IP=10.0.0.1
CONSOLE_BIND=127.0.0.1:3000 HTTP_BIND=127.0.0.1:8080 GRPC_BIND=127.0.0.1:50051
write_server_env .env; write_server_compose docker-compose.yml`, dir))
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	compose, env := read("docker-compose.yml"), read(".env")
	run(fmt.Sprintf(`set_grpc_bind %q 0.0.0.0:50051`, dir))

	if want := strings.Replace(compose, `"127.0.0.1:50051:50051"`, `"0.0.0.0:50051:50051"`, 1); want == compose || read("docker-compose.yml") != want {
		t.Errorf("only the gRPC port may change:\n%s", read("docker-compose.yml"))
	}
	if want := strings.Replace(env, "127.0.0.1:50051", "0.0.0.0:50051", 1); read(".env") != want {
		t.Errorf(".env = %q, want %q", read(".env"), want)
	}
	if got := run(fmt.Sprintf(`env_value %q TAKO_GRPC_BIND`, filepath.Join(dir, ".env"))); got != "0.0.0.0:50051" {
		t.Errorf("TAKO_GRPC_BIND = %q", got)
	}
}
