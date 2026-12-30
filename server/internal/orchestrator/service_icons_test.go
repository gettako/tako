package orchestrator

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
)

func TestServiceIconFollowsThePrimaryDomain(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := New(database, events.NewBus(), "secret")
	exec := func(q string) {
		t.Helper()
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO nodes (id, name, ip_address, status) VALUES ('n', 'n', '10.0.0.1', 'online')`)
	exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'p', 'p')`)
	exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n', 's', 's', 'healthy')`)

	asked, down := "", false
	old := fetchFavicon
	defer func() { fetchFavicon = old }()
	fetchFavicon = func(_ context.Context, url string) ([]byte, string, error) {
		asked = url
		if down {
			return nil, "", errors.New("down")
		}
		return []byte(url), "image/png", nil
	}
	stored := func() (data string) {
		_ = database.QueryRow(`SELECT data FROM service_icons WHERE service_id = 's' AND source = 'favicon'`).Scan(&data)
		return data
	}

	if err := orch.RefreshServiceIcon(ctx, "s"); !errors.Is(err, ErrNoIconDomain) {
		t.Fatalf("no domain: %v", err)
	}
	exec(`INSERT INTO service_domains (id, service_id, domain, ssl, is_primary, path) VALUES ('w', 's', '*.a.test', 1, 0, '/'), ('a', 's', 'a.test', 1, 1, '/app'), ('b', 's', 'b.test', 0, 0, '/')`)
	if err := orch.RefreshServiceIcon(ctx, "s"); err != nil || asked != "https://a.test/app" || stored() != asked {
		t.Fatalf("asked %q, stored %q, %v", asked, stored(), err)
	}
	down = true
	if err := orch.RefreshServiceIcon(ctx, "s"); err == nil || stored() == "" {
		t.Fatalf("a site that is down must keep its icon: %q, %v", stored(), err)
	}
	exec(`UPDATE service_domains SET is_primary = (id = 'b')`)
	if err := orch.RefreshServiceIcon(ctx, "s"); err == nil || asked != "http://b.test/" || stored() != "" {
		t.Fatalf("the icon of the old domain stayed: asked %q, stored %q, %v", asked, stored(), err)
	}

	down = false
	if err := orch.RefreshServiceIcon(ctx, "s"); err != nil {
		t.Fatal(err)
	}
	if icon := orch.ServiceIcons(ctx)["s"]; icon == nil || icon.Uploaded {
		t.Fatalf("icon = %+v", icon)
	}
	if err := orch.SaveServiceIcon(ctx, "s", IconUpload, "", "image/png", []byte("logo")); err != nil {
		t.Fatal(err)
	}
	if icon := orch.ServiceIcons(ctx)["s"]; icon == nil || !icon.Uploaded {
		t.Fatalf("the upload does not win: %+v", icon)
	}
	exec(`DELETE FROM service_domains`)
	_ = orch.RefreshServiceIcon(ctx, "s")
	if stored() != "" {
		t.Error("the favicon outlived the last domain")
	}
}
