package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/buildinfo"
)

// addonRig is a registry and what each node has of it.
type addonRig struct {
	*proRig
	mu        sync.Mutex
	latest    string            // in the registry
	here      map[string]string // node and container -> the image that was downloaded
	runs      map[string]string // node and container -> the image that runs
	fail      string
	checks    int
	downloads int
}

func newAddonRig(t *testing.T) *addonRig {
	was := buildinfo.Channel
	t.Cleanup(func() { buildinfo.Channel = was })
	buildinfo.Channel = "nightly"
	r := &addonRig{proRig: newProRig(t), latest: "one", here: map[string]string{}, runs: map[string]string{}}
	before := r.moveRig.fugu
	r.moveRig.fugu = func(node, action string) (string, bool) {
		kind, raw, _ := strings.Cut(action, ":")
		if kind != "addon" {
			msg, ok := before(node, action)
			r.mu.Lock()
			defer r.mu.Unlock()
			if name := map[string]string{"fugu": "tako-fugu", "tako-pro": "tako-pro"}[kind]; ok && name != "" {
				key := node + " " + name
				if r.here[key] == "" {
					r.here[key] = r.latest
				}
				r.runs[key] = r.here[key]
			}
			return msg, ok
		}
		var req addonRequest
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Error(err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if !strings.HasPrefix(req.Image, "ghcr.io/gettako/") || !strings.HasSuffix(req.Image, ":nightly") {
			t.Errorf("asked about %s", req.Image)
		}
		if req.Download {
			r.downloads++
		} else {
			r.checks++
		}
		if r.fail != "" {
			return r.fail, false
		}
		key := node + " " + req.Container
		if req.Download {
			r.here[key] = r.latest
			return "", true
		}
		return fmt.Sprintf(`{"build":%q,"newest":%v}`, r.runs[key], r.runs[key] == r.latest), true
	}
	return r
}

func (r *addonRig) set(latest, fail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest, r.fail = latest, fail
}

func (r *addonRig) counts() (checks, downloads int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.checks, r.downloads
}

// look checks now, as if the last check was long ago, and returns what came of it.
func (r *addonRig) look(a *addon, check func(), read func() *AddonUpdate) AddonUpdate {
	r.t.Helper()
	a.change(func(s *AddonUpdate) { s.CheckedAt = nil })
	check()
	return r.done(read)
}

func (r *addonRig) done(read func() *AddonUpdate) AddonUpdate {
	r.t.Helper()
	var u AddonUpdate
	r.wait("the addon does not settle", func() bool { u = *read(); return !u.Checking && !u.Updating })
	return u
}

func TestAnAddonIsUpdatedWithoutTako(t *testing.T) {
	r := newAddonRig(t)
	ctx := context.Background()
	r.orch.CheckFuguUpdate(ctx, "a")
	r.orch.CheckTakoProUpdate(ctx)
	if checks, _ := r.counts(); checks != 0 {
		t.Fatal("something was checked although nothing is installed")
	}
	if err := r.orch.UpdateFugu(ctx, "a"); !errors.Is(err, ErrNoFugu) {
		t.Errorf("%v", err)
	}
	if err := r.orch.UpdateTakoPro(ctx); !errors.Is(err, ErrNoTakoPro) {
		t.Errorf("%v", err)
	}
	r.fuguRig.install("a")
	r.proRig.install()

	for _, c := range []struct {
		name, key string
		addon     *addon
		check     func()
		update    func() error
		read      func() *AddonUpdate
	}{
		{"Fugu", "a tako-fugu", &r.orch.fuguSync("a").addon, func() { r.orch.CheckFuguUpdate(ctx, "a") },
			func() error { return r.orch.UpdateFugu(ctx, "a") },
			func() *AddonUpdate { n, _ := r.orch.FuguNode(ctx, "a"); return n.Update }},
		{"Tako Pro", "a tako-pro", &r.orch.takoPro.addon, func() { r.orch.CheckTakoProUpdate(ctx) },
			func() error { return r.orch.UpdateTakoPro(ctx) },
			func() *AddonUpdate { p, _ := r.orch.TakoPro(ctx); return p.Update }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r.set("one", "")
			if u := r.look(c.addon, c.check, c.read); u.Available || u.Build != "one" || u.CheckedAt == nil {
				t.Errorf("the newest: %+v", u)
			}
			before, _ := r.counts()
			c.check()
			if checks, _ := r.counts(); checks != before || c.read().Checking {
				t.Error("it was checked again at once")
			}

			r.set("two", "")
			if u := r.look(c.addon, c.check, c.read); !u.Available || u.Build != "one" {
				t.Errorf("a newer one: %+v", u)
			}
			r.set("two", "no such host")
			if u := r.look(c.addon, c.check, c.read); !u.Available || !strings.Contains(u.Error, "Could not look for an update: no such host") {
				t.Errorf("without the registry: %+v", u)
			}
			if err := c.update(); err != nil {
				t.Fatal(err)
			}
			if u := r.done(c.read); !u.Available || u.Build != "one" || u.Error != "The update failed: no such host" {
				t.Errorf("a failed download: %+v", u)
			}
			if r.runs[c.key] != "one" {
				t.Errorf("a failed download left %s", r.runs[c.key])
			}

			r.set("two", "")
			if err := c.update(); err != nil {
				t.Fatal(err)
			}
			if u := r.done(c.read); u.Available || u.Build != "two" || u.Error != "" {
				t.Errorf("updated: %+v", u)
			}
		})
	}
	if _, downloads := r.counts(); downloads != 4 {
		t.Errorf("%d downloads", downloads)
	}

	buildinfo.Channel = "stable"
	n, _ := r.orch.FuguNode(ctx, "a")
	p, _ := r.orch.TakoPro(ctx)
	if n.Update != nil || p.Update != nil {
		t.Errorf("a release shows %+v and %+v", n.Update, p.Update)
	}
	if err := r.orch.UpdateFugu(ctx, "a"); !errors.Is(err, ErrAddonPinned) {
		t.Errorf("%v", err)
	}
	if err := r.orch.UpdateTakoPro(ctx); !errors.Is(err, ErrAddonPinned) {
		t.Errorf("%v", err)
	}
}

func TestAnAgentFromBeforeAddonsSaysSo(t *testing.T) {
	r := newAddonRig(t)
	r.fuguRig.install("a")
	r.set("one", "unsupported action: addon")
	u := r.look(&r.orch.fuguSync("a").addon, func() { r.orch.CheckFuguUpdate(context.Background(), "a") },
		func() *AddonUpdate { n, _ := r.orch.FuguNode(context.Background(), "a"); return n.Update })
	if u.Available || !strings.Contains(u.Error, "update the node first") {
		t.Errorf("%+v", u)
	}
}

func TestOnlyATagThatMovesIsChecked(t *testing.T) {
	for image, want := range map[string]bool{
		"ghcr.io/gettako/fugu:nightly": true, "ghcr.io/gettako/fugu:0.2.0": false,
		"tako-fugu:nightly": false, "ghcr.io/gettako/fugu:nightly@sha256:abc": false,
	} {
		if got := new(addon).update(image) != nil; got != want {
			t.Errorf("%s: %v", image, got)
		}
	}
}
