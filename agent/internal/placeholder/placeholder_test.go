package placeholder

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(p *Page, host, accept, method string) *httptest.ResponseRecorder {
	return getState(p, host, accept, method, "")
}

func getState(p *Page, host, accept, method, state string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+host+"/some/path?x=1", nil)
	req.Host = host
	if state != "" {
		req.Header.Set(stateHeader, state)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)
	return w
}

func TestPageIsHonestAboutStatusAndIndexing(t *testing.T) {
	w := get(New(), "shop.example.com", "text/html,*/*", http.MethodGet)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After")
	}
	if got := w.Header().Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("X-Robots-Tag = %q", got)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Error("the placeholder must not be cached")
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("content type = %q", w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Body.String(), "shop.example.com") {
		t.Error("the page must name the requested domain")
	}
}

func TestPageRevealsNothingInternal(t *testing.T) {
	body := get(New(), "shop.example.com", "text/html", http.MethodGet).Body.String()
	for _, leak := range []string{"tako-app", "node", "project", "service", "container", "traefik", "/some/path"} {
		if strings.Contains(strings.ToLower(body), leak) {
			t.Errorf("page mentions %q", leak)
		}
	}
}

func TestPageAnswersJSONClientsWithJSON(t *testing.T) {
	w := get(New(), "api.example.com", "application/json", http.MethodGet)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("content type = %q", w.Header().Get("Content-Type"))
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("not JSON: %v: %s", err, w.Body.String())
	}
	if body["domain"] != "api.example.com" || body["error"] == "" {
		t.Errorf("body = %v", body)
	}
	// A browser that lists HTML first still gets HTML.
	if w := get(New(), "api.example.com", "text/html,application/json;q=0.9", http.MethodGet); !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("browser accept got %q", w.Header().Get("Content-Type"))
	}
}

func TestPageDoesNotReflectAHostileHost(t *testing.T) {
	w := get(New(), `<script>alert(1)</script>.example.com`, "text/html", http.MethodGet)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Fatalf("host header reflected: %s", w.Body.String())
	}
}

func TestPageStripsPortFromHost(t *testing.T) {
	if !strings.Contains(get(New(), "shop.example.com:8443", "text/html", http.MethodGet).Body.String(), "shop.example.com") {
		t.Error("domain missing")
	}
}

func TestBrandingCanBeTurnedOff(t *testing.T) {
	p := New()
	if !strings.Contains(get(p, "a.example.com", "text/html", http.MethodGet).Body.String(), "Tako") {
		t.Fatal("branding is on by default")
	}
	p.SetBranding(false)
	if strings.Contains(get(p, "a.example.com", "text/html", http.MethodGet).Body.String(), "Tako") {
		t.Error("branding still shown after turning it off")
	}
}

func TestHeadHasNoBody(t *testing.T) {
	w := get(New(), "a.example.com", "text/html", http.MethodHead)
	if w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d, %d body bytes", w.Code, w.Body.Len())
	}
}

func TestStatusLineFollowsTheState(t *testing.T) {
	undeployed := getState(New(), "a.example.com", "text/html", http.MethodGet, "").Body.String()
	stopped := getState(New(), "a.example.com", "text/html", http.MethodGet, "stopped").Body.String()
	if !strings.Contains(undeployed, "Nothing has been deployed here yet.") || strings.Contains(undeployed, "stopped") {
		t.Errorf("undeployed page:\n%s", undeployed)
	}
	if !strings.Contains(stopped, "This site has been stopped.") || strings.Contains(stopped, "deployed here") {
		t.Errorf("stopped page:\n%s", stopped)
	}
	// An unknown value from a client is the plain default, not an echo.
	odd := getState(New(), "a.example.com", "text/html", http.MethodGet, "<b>x</b>").Body.String()
	if strings.Contains(odd, "<b>x</b>") || !strings.Contains(odd, "Nothing has been deployed here yet.") {
		t.Errorf("unknown state:\n%s", odd)
	}
	var j map[string]string
	_ = json.Unmarshal(getState(New(), "a.example.com", "application/json", http.MethodGet, "stopped").Body.Bytes(), &j)
	if j["state"] != "stopped" || j["domain"] != "a.example.com" {
		t.Errorf("json = %v", j)
	}
}

func TestPageIsPlainAndWhite(t *testing.T) {
	body := get(New(), "a.example.com", "text/html", http.MethodGet).Body.String()
	for _, banned := range []string{"<script", "<a ", "<button", "<form", "<input", "prefers-color-scheme", "animation", "transition", "@keyframes", "http://", "https://"} {
		if strings.Contains(body, banned) {
			t.Errorf("page contains %q", banned)
		}
	}
	if !strings.Contains(body, "background:#fff") || !strings.Contains(body, "<svg") {
		t.Error("white background and the inline mark are required")
	}
	if !strings.Contains(body, "monospace") {
		t.Error("the domain is set in a monospace font")
	}
}

// What the watermark lacks says why the domain is empty.
func TestWatermarkShowsTheState(t *testing.T) {
	undeployed := getState(New(), "a.example.com", "text/html", http.MethodGet, "").Body.String()
	stopped := getState(New(), "a.example.com", "text/html", http.MethodGet, "stopped").Body.String()
	if strings.Contains(undeployed, "<rect") || !strings.Contains(undeployed, "#d1fae5") {
		t.Error("undeployed: no centre square, pale green corner dot")
	}
	if !strings.Contains(stopped, "<rect") || strings.Contains(stopped, "#d1fae5") {
		t.Error("stopped: centre square, grey corner dot")
	}
	if !strings.Contains(undeployed, "#ff552e") || !strings.Contains(stopped, "#a8a29e") {
		t.Error("the status dot is orange when undeployed and grey when stopped")
	}
	for _, body := range []string{undeployed, stopped} {
		if strings.Contains(body, "{{") {
			t.Errorf("unfilled placeholder in page:\n%s", body)
		}
	}
}
