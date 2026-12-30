package placeholder

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMaintenanceAccessExchangesLinkAndKeepsOtherCookies(t *testing.T) {
	token := strings.Repeat("a", 32) + "." + strings.Repeat("b", 43)
	cookieValue := strings.Repeat("a", 32) + "." + strings.Repeat("c", 43)
	expires := time.Now().Add(5 * time.Hour)
	calls, revoked := 0, false
	handler := New().WithMaintenanceAccess(func(_ context.Context, service, host, credential string, redeem bool) (string, time.Time, error) {
		calls++
		if revoked || service != "shop" || host != "shop.example.com" ||
			redeem && credential != token || !redeem && credential != cookieValue {
			return "", time.Time{}, nil
		}
		return cookieValue, expires, nil
	})
	request := func(host, proto, method, uri, link, cookies string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, MaintenanceGatePath+"shop", nil)
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("X-Forwarded-Proto", proto)
		r.Header.Set("X-Forwarded-Method", method)
		r.Header.Set("X-Forwarded-Uri", uri)
		r.Header.Set("Origin", "https://shop.example.com")
		r.Header.Set(MaintenanceLinkHeader, link)
		r.Header.Set("Cookie", cookies)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const host = "shop.example.com"
	if w := request(host, "https", "GET", "/shop", "", ""); w.Code != 503 || calls != 0 {
		t.Fatalf("visitor got %d, master called %d times", w.Code, calls)
	}
	for _, entry := range []string{"/.tako/bypass", "/shop/.tako/bypass", "/shop?tako-maintenance=1"} {
		if w := request(host, "https", "GET", entry, "", ""); w.Code != 503 ||
			!strings.Contains(w.Body.String(), "history.replaceState") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'sha256-") {
			t.Fatalf("%s got %d %v", entry, w.Code, w.Header())
		}
	}
	if w := request(host, "http", "POST", "/shop", token, ""); w.Code != 503 || calls != 0 {
		t.Fatalf("HTTP exchange got %d, master called %d times", w.Code, calls)
	}
	if w := request("other.example.com", "https", "POST", "/shop", token, ""); w.Code != 503 || calls != 0 {
		t.Fatalf("wrong origin got %d, master called %d times", w.Code, calls)
	}
	w := request(host, "https", "POST", "/shop", token, "")
	cookies := w.Result().Cookies()
	if w.Code != 303 || w.Header().Get("Location") != "/shop" || len(cookies) != 1 ||
		cookies[0].Value != cookieValue || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" {
		t.Fatalf("exchange got %d %v", w.Code, w.Header())
	}
	header := "app_session=keep; " + cookies[0].Name + "=" + cookieValue
	if w := request(host, "https", "GET", "/shop/cart", "", header); w.Code != 204 || w.Header().Get("Cookie") != "app_session=keep" {
		t.Fatalf("authorized request got %d %v", w.Code, w.Header())
	}
	revoked = true
	if w := request(host, "https", "GET", "/shop/cart", "", header); w.Code != 503 {
		t.Fatalf("revoked cookie got %d", w.Code)
	}
}
