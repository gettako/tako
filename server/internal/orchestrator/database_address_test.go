package orchestrator

import (
	"testing"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #383: the address of a database was the public IP of its node, where nothing listens.
func TestDatabaseConnections(t *testing.T) {
	node := db.Node{PublicIp: "203.0.113.7", IpAddress: "10.0.0.7", Status: "online"}
	const (
		pg      = "postgresql://tako:pw@203.0.113.7:5432/shop"
		loop    = "postgresql://tako:pw@127.0.0.1:5432/shop"
		stable  = "tako-app-shop"
		cluster = "postgresql://tako:pw@tako-app-shop:5432/shop"
	)
	running := func(stable string, ports ...string) []*takov1.ContainerTelemetry {
		return []*takov1.ContainerTelemetry{{Name: "tako-app-shop-12345678", ServiceId: "srv", ServiceSlug: "shop", State: "running", StableHost: stable, PublishedPorts: ports}}
	}
	for _, c := range []struct {
		name           string
		conn           string
		edit           func(*db.Service, *db.Node)
		containers     []*takov1.ContainerTelemetry
		host, internal string
	}{
		{name: "not deployed yet", conn: pg, host: loop, internal: cluster},
		{name: "not deployed yet, published", conn: loop, edit: func(s *db.Service, _ *db.Node) { s.PublishToHost = 1 }, host: pg, internal: cluster},
		{name: "not deployed yet, mapped", conn: pg, edit: func(s *db.Service, _ *db.Node) {
			s.PortMappings = `[{"hostPort":15432,"containerPort":5432,"protocol":"tcp","hostIp":"127.0.0.1"}]`
		}, host: "postgresql://tako:pw@127.0.0.1:15432/shop", internal: cluster},
		{name: "running", conn: pg, containers: running(stable, "127.0.0.1:5432->5432/tcp"), host: loop, internal: cluster},
		{name: "running, published", conn: pg, containers: running(stable, "0.0.0.0:5432->5432/tcp", "[::]:5432->5432/tcp"), host: pg, internal: cluster},
		{name: "publishing is on but not deployed", conn: pg, edit: func(s *db.Service, _ *db.Node) { s.PublishToHost = 1 }, containers: running(stable, "127.0.0.1:5432->5432/tcp"), host: loop, internal: cluster},
		// 127.0.0.1:5432 is the other database then.
		{name: "port held by another service", conn: pg, containers: running(stable), internal: cluster},
		{name: "container from an older version", conn: pg, containers: running("", "127.0.0.1:5432->5432/tcp"), host: loop},
		{name: "node offline", conn: pg, edit: func(_ *db.Service, n *db.Node) { n.Status = "offline" }, containers: running(""), host: loop, internal: cluster},
		{name: "old MySQL form", conn: "mysql://tako:p@w@tcp(203.0.113.7:3306)/shop", edit: func(s *db.Service, _ *db.Node) { s.Ports = "[3306]" },
			host: "mysql://tako:p@w@127.0.0.1:3306/shop", internal: "mysql://tako:p@w@tako-app-shop:3306/shop"},
		{name: "old Redis form", conn: "redis://:pw@203.0.113.7:6379", edit: func(s *db.Service, _ *db.Node) { s.Ports = "[6379]" },
			host: "redis://default:pw@127.0.0.1:6379", internal: "redis://default:pw@tako-app-shop:6379"},
		{name: "written by the user", conn: "postgresql://me:pw@db.example.com:5432/x", host: "postgresql://me:pw@db.example.com:5432/x"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := &Orchestrator{telemetry: NewTelemetryStore()}
			o.telemetry.RecordContainerSamples(c.containers)
			s, n := db.Service{ID: "srv", Slug: "shop", Type: "database", Ports: "[5432]", ConnectionString: c.conn}, node
			if c.edit != nil {
				c.edit(&s, &n)
			}
			if host, internal := o.DatabaseConnections(s, n); host != c.host || internal != c.internal {
				t.Errorf("host = %q, want %q\ninternal = %q, want %q", host, c.host, internal, c.internal)
			}
		})
	}
}

func TestDatabaseURLEscapesThePassword(t *testing.T) {
	if got, want := databaseURL("redis", "default", "a@b/c", 6379, ""), "redis://default:a%40b%2Fc@127.0.0.1:6379"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
