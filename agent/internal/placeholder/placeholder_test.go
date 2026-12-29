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
	_, body, _ = strings.Cut(body, "</style>") // Tailwind calls some of its sizes "container"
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
	var body map[string]any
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

func TestTheAnswerFollowsTheState(t *testing.T) {
	for state, want := range map[string]struct {
		status int
		title  string
	}{
		"":               {503, "Nothing is here yet"},
		"undeployed":     {503, "Nothing is here yet"},
		"deploying":      {503, "This site is being deployed"},
		"stopped":        {503, "This site has been stopped"},
		"maintenance":    {503, "This site is under maintenance"},
		"password":       {401, "This site needs a password"},
		"unknown_domain": {404, "This domain is not in use"},
		"<b>x</b>":       {503, "Nothing is here yet"}, // the plain default, not an echo
	} {
		w := getState(New(), "a.example.com", "text/html", http.MethodGet, state)
		body := w.Body.String()
		if w.Code != want.status || strings.Count(body, want.title) != 2 || strings.Contains(body, "<b>x</b>") {
			t.Errorf("%q: %d\n%s", state, w.Code, body)
		}
		if retry := w.Header().Get("Retry-After") != ""; retry != (want.status == 503) {
			t.Errorf("%q: Retry-After is %v", state, retry)
		}
		var j struct {
			Status               int
			State, Error, Domain string
		}
		if err := json.Unmarshal(getState(New(), "a.example.com", "application/json", http.MethodGet, state).Body.Bytes(), &j); err != nil {
			t.Fatal(err)
		}
		if j.Status != want.status || !strings.HasPrefix(j.Error, want.title) || j.Domain != "a.example.com" {
			t.Errorf("%q: %+v", state, j)
		}
	}
}

func TestARateLimitedVisitorSeesTheAddressThatWasCounted(t *testing.T) {
	for sent, want := range map[string]string{"192.0.2.7": "192.0.2.7", "2001:db8::1": "2001:db8::1", "<b>x</b>": "", "fe80::1%<b>": "", "": ""} {
		for _, accept := range []string{"text/html", "application/json"} {
			r := httptest.NewRequest(http.MethodGet, "http://a.example.com/", nil)
			r.Header.Set("Accept", accept)
			r.Header.Set("X-Tako-Placeholder", "rate_limited")
			r.Header.Set("X-Real-Ip", sent)
			w := httptest.NewRecorder()
			New().ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != 429 || w.Header().Get("Retry-After") != "1" || !strings.Contains(body, "Too many requests") ||
				!strings.Contains(body, want) || strings.Contains(body, "<b>") || strings.Contains(body, "Your IP") != (want != "" && accept == "text/html") {
				t.Errorf("%q %s: %d %v\n%s", sent, accept, w.Code, w.Header(), body[max(0, len(body)-600):])
			}
		}
	}
}

func TestPageLoadsNothing(t *testing.T) {
	body := get(New(), "a.example.com", "text/html", http.MethodGet).Body.String()
	for _, banned := range []string{"<script", "<link", "src=", "@import", "<form", "{title}", "{hint}", "{rows}", "{style}"} {
		if strings.Contains(body, banned) {
			t.Errorf("page contains %q", banned)
		}
	}
	if n := strings.Count(body, "url("); n != 2 || n != strings.Count(body, "url(data:font/woff2;base64,") {
		t.Errorf("%d urls, want the two embedded fonts", n)
	}
	if strings.Count(body, "href=") != 1 || !strings.Contains(strings.Join(strings.Fields(body), " "), `href="https://gettako.dev" rel="noreferrer"`) {
		t.Error("the one link goes to Tako and does not say where from")
	}
}
