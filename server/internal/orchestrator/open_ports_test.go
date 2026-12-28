package orchestrator

import (
	"slices"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

// #541: ports that reach a service without Traefik, so without Fugu, its rate limit and its password.
func TestOpenPorts(t *testing.T) {
	const stack = `services:
  web:
    image: nginx
    ports:
      - "8080:80"
      - "127.0.0.1:8081:80"
      - "[::1]:8082:80"
      - "0.0.0.0:8083:80"
      - "${PORT:-9000}:80"
      - "5353:53/udp"
      - "8000-8001:80-81"
      - "81"
      - 8084:82
      - {target: 80, published: "8090", protocol: tcp}
      - {target: 80, published: 8091, host_ip: 127.0.0.1}
  db:
    image: postgres
    ports: ["5432:5432"]
  agent:
    image: agent
    network_mode: host
`
	web := []string{"8080", "8083", "${PORT:-9000}", "8000-8001", "random (81)", "8084", "8090"}
	for name, c := range map[string]struct {
		srv     db.Service
		targets []string
		want    []string
	}{
		"nothing published":   {db.Service{Type: "app", Ports: "[3000]"}, nil, nil},
		"mappings":            {db.Service{Type: "app", PortMappings: `[{"hostPort":8080,"containerPort":80},{"hostPort":8081,"containerPort":80,"hostIp":"127.0.0.1"},{"hostPort":53,"containerPort":53,"protocol":"udp"}]`}, nil, []string{"8080"}},
		"published":           {db.Service{Type: "app", Ports: "[3000]", PublishToHost: 1}, nil, []string{"3000"}},
		"published elsewhere": {db.Service{Type: "app", Ports: "[80]", PublishToHost: 1, PortMappings: `[{"hostPort":8080,"containerPort":80}]`}, nil, []string{"8080"}},
		"published on loopback only by a mapping": {db.Service{Type: "app", Ports: "[80]", PublishToHost: 1, PortMappings: `[{"hostPort":8080,"containerPort":80,"hostIp":"::1"}]`}, nil, nil},
		"the service of a domain":                 {db.Service{Type: "compose", ComposeFile: stack}, []string{"web"}, web},
		"two domains, one service":                {db.Service{Type: "compose", ComposeFile: stack}, []string{"web", "web"}, web},
		"another service of the stack":            {db.Service{Type: "compose", ComposeFile: stack}, []string{"db"}, []string{"5432"}},
		"two services with domains":               {db.Service{Type: "compose", ComposeFile: stack}, []string{"db", "agent"}, []string{"all (network_mode: host)", "5432"}},
		"the network of the host":                 {db.Service{Type: "compose", ComposeFile: stack}, []string{"agent"}, []string{"all (network_mode: host)"}},
		"one service, no target":                  {db.Service{Type: "compose", ComposeFile: "services: {web: {ports: ['1:2']}}"}, []string{""}, []string{"1"}},
		"no domain":                               {db.Service{Type: "compose", ComposeFile: stack}, nil, nil},
		"only in the repository":                  {db.Service{Type: "compose", Repository: "https://example.com/a.git"}, []string{"web"}, nil},
		"not yaml":                                {db.Service{Type: "compose", ComposeFile: "{"}, []string{"web"}, nil},
	} {
		if got := OpenPorts(c.srv, c.targets); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
