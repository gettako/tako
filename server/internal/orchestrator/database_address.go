package orchestrator

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gettako.dev/tako/internal/store/db"
)

const loopback = "127.0.0.1"

// databaseURL is the connection string stored for a database. DatabaseConnections puts in the
// address it can be reached at when it is shown.
func databaseURL(scheme, user, password string, port int32, name string) string {
	u := url.URL{Scheme: scheme, User: url.UserPassword(user, password), Host: net.JoinHostPort(loopback, strconv.Itoa(int(port)))}
	if name != "" {
		u.Path = "/" + name
	}
	return u.String()
}

// DatabaseConnections returns the connection strings of a database service: from the host of its
// node, or from anywhere if it is published, and from other containers on that node. Once it runs,
// both follow what the agent reports, and one that would not connect is empty: a host port that
// another service holds is not bound, and a container from before stable names has none.
func (o *Orchestrator) DatabaseConnections(s db.Service, node db.Node) (host, internal string) {
	var ports []int32
	_ = json.Unmarshal([]byte(s.Ports), &ports)
	if s.Type != "database" || len(ports) == 0 || !generatedConnection(s.ConnectionString) {
		return s.ConnectionString, "" // written by the user
	}
	// Older versions left the user out, which redis-cli sends as an empty name and Redis refuses.
	if rest, ok := strings.CutPrefix(s.ConnectionString, "redis://:"); ok {
		s.ConnectionString = "redis://default:" + rest
	}
	port := strconv.Itoa(int(ports[0]))
	bindIP, hostPort, stable := plannedBindIP(s), port, "tako-app-"+s.Slug
	if ip, mapped, ok := mappedAddress(s.PortMappings, ports[0]); ok {
		bindIP, hostPort = ip, mapped
	}
	if containers := o.GetServiceContainerRuntimes(s.ID, s.Slug); len(containers) > 0 && node.Status != "offline" {
		bindIP, hostPort, stable = "", "", ""
		for _, c := range containers {
			if c.StableHost != "" {
				stable = c.StableHost
			}
			for _, p := range c.PublishedPorts {
				addr, target, _ := strings.Cut(p, "->")
				if ip, hp, err := net.SplitHostPort(addr); err == nil && target == port+"/tcp" && (bindIP == "" || !strings.Contains(ip, ":")) {
					bindIP, hostPort = ip, hp
				}
			}
		}
	}
	if bindIP != "" {
		if ip := net.ParseIP(bindIP); ip != nil && ip.IsUnspecified() {
			bindIP = loopback
			if node.PublicIp != "" {
				bindIP = node.PublicIp
			} else if node.IpAddress != "" {
				bindIP = node.IpAddress
			}
		}
		host = withAddress(s.ConnectionString, net.JoinHostPort(bindIP, hostPort))
	}
	if stable != "" {
		internal = withAddress(s.ConnectionString, net.JoinHostPort(stable, port))
	}
	return host, internal
}

func plannedBindIP(s db.Service) string {
	if s.PublishToHost != 0 {
		return "0.0.0.0"
	}
	return loopback
}

// mappedAddress is where a port mapping of the service publishes a container port.
func mappedAddress(raw string, port int32) (ip, hostPort string, ok bool) {
	var mappings []ServicePortMapping
	_ = json.Unmarshal([]byte(raw), &mappings)
	for _, m := range mappings {
		if m.ContainerPort == port && !strings.EqualFold(m.Protocol, "udp") {
			if ip = m.HostIP; ip == "" {
				ip = "0.0.0.0"
			}
			return ip, fmt.Sprint(m.HostPort), true
		}
	}
	return "", "", false
}

// splitAddress cuts a connection string around its address. MySQL ones used to have the
// tcp(host:port) form of the Go driver, which other clients do not read.
func splitAddress(conn string) (before, addr, after string) {
	at := strings.LastIndex(conn, "@")
	if at < 0 {
		return conn, "", ""
	}
	rest := conn[at+1:]
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	return conn[:at+1], strings.TrimSuffix(strings.TrimPrefix(rest[:end], "tcp("), ")"), rest[end:]
}

// generatedConnection reports whether Tako made the connection string: it always used an IP
// address, that of the node in older versions.
func generatedConnection(conn string) bool {
	_, addr, _ := splitAddress(conn)
	host, _, err := net.SplitHostPort(addr)
	return err == nil && net.ParseIP(host) != nil
}

func withAddress(conn, addr string) string {
	before, _, after := splitAddress(conn)
	return before + addr + after
}
