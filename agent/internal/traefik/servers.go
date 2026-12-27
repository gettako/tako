package traefik

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var serverURLLine = regexp.MustCompile(`^(\s*)- url: "http://([^:"/]+):(\d+)"\s*$`)

// SyncServerHosts rewrites the backend server list of <configName>.yml so that it holds only the
// running members of candidates (a deployment's replicas, in the order given). A dead replica
// leaves the load balancer and returns when it runs again. The file is left alone when it does
// not route to any candidate (it belongs to another deployment), when no candidate is running
// (nothing better to route to), or when the list is already right. It reports whether it wrote.
func SyncServerHosts(dir, configName string, candidates []string, running func(host string) bool) (bool, error) {
	path := filepath.Join(dir, SanitizeName(configName)+".yml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	lines := strings.Split(string(raw), "\n")

	current := map[string]bool{}
	for _, l := range lines {
		if m := serverURLLine.FindStringSubmatch(l); m != nil {
			current[m[2]] = true
		}
	}
	routed := false
	for _, c := range candidates {
		if current[c] {
			routed = true
			break
		}
	}
	if !routed {
		return false, nil
	}

	var want []string
	for _, c := range candidates {
		if running(c) {
			want = append(want, c)
		}
	}
	if len(want) == 0 {
		return false, nil
	}
	if len(want) == len(current) {
		same := true
		for _, h := range want {
			if !current[h] {
				same = false
				break
			}
		}
		if same {
			return false, nil
		}
	}

	// The file has one server list per port.
	var out []string
	inList := false
	for _, l := range lines {
		m := serverURLLine.FindStringSubmatch(l)
		if f := fuguBackend.FindStringSubmatch(l); f != nil {
			port, _ := strconv.Atoi(f[2])
			out = append(out, fuguBackendLine(f[1], want, port))
		} else if m == nil {
			out = append(out, l)
		} else if !inList {
			for _, h := range want {
				out = append(out, fmt.Sprintf("%s- url: \"http://%s:%s\"", m[1], h, m[3]))
			}
		}
		inList = m != nil
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, path)
}

// ServerHosts returns the backend hosts <configName>.yml routes to, each once, in file order.
func ServerHosts(dir, configName string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, SanitizeName(configName)+".yml"))
	if err != nil {
		return nil
	}
	var hosts []string
	for _, l := range strings.Split(string(raw), "\n") {
		if m := serverURLLine.FindStringSubmatch(l); m != nil && !slices.Contains(hosts, m[2]) {
			hosts = append(hosts, m[2])
		}
	}
	return hosts
}
