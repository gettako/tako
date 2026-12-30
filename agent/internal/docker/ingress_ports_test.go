package docker

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/docker/docker/api/types"
)

func TestPortOwners(t *testing.T) {
	id := strings.Repeat("ab", 32)
	dokploy := types.Container{ID: "1", Names: []string{"/dokploy-traefik"}, Ports: []types.Port{
		{PublicPort: 80, Type: "tcp", IP: "0.0.0.0"}, {PublicPort: 80, Type: "tcp", IP: "::"}, {PublicPort: 443, Type: "tcp"}, {PublicPort: 443, Type: "udp"}, {PrivatePort: 8080, Type: "tcp"},
	}}
	for name, tt := range map[string]struct {
		running   []types.Container
		listeners string
		want      []PortOwner
	}{
		"free":                       {nil, "", []PortOwner{}},
		"a published port":           {[]types.Container{dokploy}, "443 - docker-proxy\n80 - docker-proxy\n", []PortOwner{{80, "dokploy-traefik", true}, {443, "dokploy-traefik", true}}},
		"a container on the host":    {[]types.Container{{ID: id, Names: []string{"/caddy"}}}, "80 " + id + " caddy\n", []PortOwner{{80, "caddy", true}}},
		"not a container of Docker":  {nil, "80 " + id + " conmon\n", []PortOwner{{80, "conmon", false}}},
		"a program, its name spaced": {nil, "443 - my server\n443 - my server\n80 - nginx\n", []PortOwner{{80, "nginx", false}, {443, "my server", false}}},
		"no process to be seen":      {nil, "80 -\nnetstat: broken\n", []PortOwner{}},
	} {
		if got := portOwners(tt.running, tt.listeners); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
}

func TestIngressPortsScript(t *testing.T) {
	bin := t.TempDir()
	netstat := `#!/bin/sh
cat <<EOF
Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:80              0.0.0.0:*               LISTEN      $PPID/sh
tcp        0      0 :::80                   :::*                    LISTEN      $PPID/sh
tcp        0      0 0.0.0.0:8080            0.0.0.0:*               LISTEN      $PPID/sh
EOF
`
	must(t, os.WriteFile(filepath.Join(bin, "netstat"), []byte(netstat), 0o755))
	cmd := exec.Command("sh", "-c", ingressPortsScript)
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if f := strings.Fields(string(out)); err != nil || len(f) != 3 || f[0] != "80" {
		t.Errorf("one listener has to come out: %v\n%s", err, out)
	}
}
