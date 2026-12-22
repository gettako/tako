package favicon

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: 200, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// site serves path -> content type and body, and lists what was asked for.
func site(t *testing.T, files map[string][2]string) (*httptest.Server, *[]string) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		f, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", f[0])
		_, _ = w.Write([]byte(f[1]))
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

func TestFetchPrefersTheLargestIcon(t *testing.T) {
	big, small := string(pngOf(t, 192, 192)), string(pngOf(t, 16, 16))
	srv, asked := site(t, map[string][2]string{
		"/": {"text/html; charset=utf-8", `<html><head>
			<link rel="stylesheet" href="/a.css">
			<link rel="shortcut icon" sizes="16x16" href="/small.png">
			<link rel="icon" sizes="32x32 192x192" href="big.png"></head>`},
		"/small.png": {"image/png", small}, "/big.png": {"image/png", big},
	})
	data, contentType, err := Fetch(context.Background(), srv.Client(), srv.URL+"/")
	if err != nil || contentType != "image/png" || string(data) != big {
		t.Fatalf("got %s, %d bytes, %v; asked %v", contentType, len(data), err, *asked)
	}
}

func TestFetchFallsBack(t *testing.T) {
	icon := string(pngOf(t, 32, 32))
	for name, files := range map[string]map[string][2]string{
		"no page":      {"/favicon.ico": {"image/png", icon}},
		"nothing said": {"/": {"text/html", "<html>"}, "/favicon.ico": {"image/x-icon", icon}},
		"broken links": {"/": {"text/html", `<link rel=icon href=/1.png><link rel=icon href=/2.png><link rel=icon href=/3.png><link rel=icon href=/4.png>
			<link rel=icon href=/5.png><link rel=icon href=/6.png><link rel=icon href=/7.png>`}, "/favicon.ico": {"image/png", icon}},
		"a page in place of an icon": {"/": {"text/html", `<link rel=apple-touch-icon href=/x.png>`}, "/x.png": {"text/html", "<html>"}, "/favicon.ico": {"image/png", icon}},
		"html labelled as an image":  {"/": {"text/html", `<link rel=icon href=/x.png>`}, "/x.png": {"image/png", "<html>"}, "/favicon.ico": {"image/png", icon}},
		"too large":                  {"/": {"text/html", `<link rel=icon href=/x.svg>`}, "/x.svg": {"image/svg+xml", "<svg>" + strings.Repeat(" ", maxIcon) + "</svg>"}, "/favicon.ico": {"image/png", icon}},
	} {
		srv, asked := site(t, files)
		if data, _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/"); err != nil || string(data) != icon {
			t.Errorf("%s: %v; asked %v", name, err, *asked)
		}
	}
	srv, _ := site(t, nil)
	if _, _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/"); err == nil {
		t.Error("a site without an icon gave one")
	}
}

func TestClientRefusesInternalAddresses(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	for _, u := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if _, _, err := Fetch(context.Background(), NewClient(), u); err == nil || !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("%s: %v", u, err)
		}
	}
	if hits != 0 {
		t.Fatalf("%d requests reached an internal address", hits)
	}

	for addr, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "127.0.0.1": false, "169.254.169.254": false,
		"0.0.0.0": false, "0.1.2.3": false, "100.64.0.1": false, "255.255.255.255": false, "224.0.0.1": false,
		"::1": false, "::": false, "fc00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
		"64:ff9b::7f00:1": false, "2002:7f00:1::": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != public {
			t.Errorf("isPublic(%s) = %v", addr, got)
		}
	}
	if refusePrivate("tcp", "8.8.8.8:22", nil) == nil {
		t.Error("a port that is not the web's was allowed")
	}
}

func TestRedirectIsCheckedToo(t *testing.T) {
	client := NewClient()
	req := httptest.NewRequest("GET", "http://example.com", nil)
	req.URL.Scheme = "file"
	if client.CheckRedirect(req, nil) == nil {
		t.Error("a redirect to file:// was followed")
	}
	// Every hop dials through the same check, so a redirect cannot reach what a first request cannot.
	internal := httptest.NewServer(http.NotFoundHandler())
	defer internal.Close()
	client.Transport = redirectOnce{to: internal.URL, next: client.Transport}
	if _, _, err := Fetch(context.Background(), client, "http://example.com/"); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Errorf("err = %v", err)
	}
}

type redirectOnce struct {
	to   string
	next http.RoundTripper
}

func (r redirectOnce) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "example.com" {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {r.to}}, Body: http.NoBody, Request: req}, nil
	}
	return r.next.RoundTrip(req)
}

func TestNormalizeLogo(t *testing.T) {
	data, contentType, err := NormalizeLogo(pngOf(t, 600, 300))
	if err != nil || contentType != "image/png" {
		t.Fatal(contentType, err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
		t.Fatalf("size = %v, %v", img.Bounds(), err)
	}
	if r, _, _, a := img.At(60, 30).RGBA(); r>>8 != 200 || a>>8 != 255 {
		t.Errorf("colour changed: r=%d a=%d", r>>8, a>>8)
	}
	if data, _, err := NormalizeLogo(pngOf(t, 20, 10)); err != nil {
		t.Error(err)
	} else if img, _ := png.Decode(bytes.NewReader(data)); img.Bounds().Dx() != 20 {
		t.Errorf("a small logo was scaled to %v", img.Bounds())
	}
	if _, ct, err := NormalizeLogo([]byte("\ufeff<?xml version=\"1.0\"?>\n<!-- x --><svg xmlns=\"http://www.w3.org/2000/svg\"/>")); err != nil || ct != "image/svg+xml" {
		t.Errorf("svg = %s, %v", ct, err)
	}
	for name, raw := range map[string][]byte{
		"html": []byte("<html><svg/></html>"), "text": []byte("hello <svg>"), "empty": nil,
		"cut off": pngOf(t, 300, 300)[:60], "too large": pngOf(t, maxSide+1, 1),
	} {
		if _, _, err := NormalizeLogo(raw); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
