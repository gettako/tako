package api

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
)

func TestServiceLogoUploadAndReset(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'healthy')`)
	const path = "/services/s/icon"

	if rec := rig.request("GET", path, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("no icon = %d", rec.Code)
	}
	if rec := rig.request("PUT", path, "not an image"); rec.Code != http.StatusBadRequest {
		t.Fatalf("text = %d", rec.Code)
	}
	if rec := rig.request("PUT", path, strings.Repeat("x", maxLogoUpload+1)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large = %d", rec.Code)
	}
	if rec := rig.request("PUT", "/services/nope/icon", "x"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown service = %d", rec.Code)
	}
	if rec := rig.request("POST", path+"/refresh", ""); rec.Code != http.StatusConflict {
		t.Fatalf("refresh without a domain = %d %s", rec.Code, rec.Body)
	}

	if err := rig.orch.SaveServiceIcon(context.Background(), "s", orchestrator.IconFavicon, "a.test", "image/svg+xml", []byte("<svg><script>alert(1)</script></svg>")); err != nil {
		t.Fatal(err)
	}
	rec := rig.request("GET", path, "")
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("an SVG is served without a sandbox: %q", csp)
	}

	var logo bytes.Buffer
	_ = png.Encode(&logo, image.NewNRGBA(image.Rect(0, 0, 300, 300)))
	if rec := rig.request("PUT", path, logo.String()); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"uploaded":true`) {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	rec = rig.request("GET", path, "")
	if cfg, err := png.DecodeConfig(rec.Body); err != nil || cfg.Width != 128 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("served logo = %+v, %v", cfg, err)
	}
	req := httptest.NewRequest("GET", "/api/v1"+path, nil)
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	again := httptest.NewRecorder()
	rig.router.ServeHTTP(again, req)
	if again.Code != http.StatusNotModified {
		t.Errorf("unchanged logo = %d, want 304", again.Code)
	}
	if body := rig.request("GET", "/services", "").Body.String(); !strings.Contains(body, `"icon":{"url":"/api/v1/services/s/icon?v=`) {
		t.Errorf("the list has no icon: %s", body)
	}

	if rec := rig.request("DELETE", path, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"uploaded":false`) {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body)
	}
	if ct := rig.request("GET", path, "").Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("after the reset %q is served, want the favicon", ct)
	}
}
