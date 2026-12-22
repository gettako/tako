// Package favicon finds the best icon of a public website and checks that image bytes are what
// they claim to be. Every address it connects to must be public, redirects included.
package favicon

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // registers the decoder
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
)

const (
	maxPage       = 1 << 20
	maxIcon       = 512 << 10
	maxSide       = 4096
	maxCandidates = 6
	logoSide      = 128
	scalable      = 1 << 20 // the size SVG icons rank with
)

// blocked are the ranges that are not reachable on the internet but that netip does not call private.
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier NAT, also Tailscale
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64 and 6to4 carry an IPv4 address inside
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
}

func isPublic(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() &&
		!slices.ContainsFunc(blocked, func(p netip.Prefix) bool { return p.Contains(a) })
}

// refusePrivate runs after DNS resolution and before connecting, so neither a redirect nor a name
// that resolves differently the second time gets past it.
func refusePrivate(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !isPublic(ap.Addr()) {
		return fmt.Errorf("%s is not a public address", ap.Addr())
	}
	if ap.Port() != 80 && ap.Port() != 443 {
		return fmt.Errorf("port %d is not a web port", ap.Port())
	}
	return nil
}

// NewClient returns the only client Fetch should be used with outside tests.
func NewClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			// No proxy: it would connect on our behalf, past the address check.
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second, Control: refusePrivate}).DialContext,
			TLSHandshakeTimeout: 5 * time.Second,
			DisableKeepAlives:   true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirected to a %s address", req.URL.Scheme)
			}
			return nil
		},
	}
}

type candidate struct {
	url  *url.URL
	size int
}

// Fetch returns the largest icon the page at pageURL offers, with its content type.
func Fetch(ctx context.Context, client *http.Client, pageURL string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, "", err
	}
	var candidates []candidate
	page, final, contentType, pageErr := get(ctx, client, base, "text/html", maxPage, true)
	if pageErr == nil {
		base = final
		if strings.HasPrefix(contentType, "text/html") {
			candidates = links(page, base)
		}
	}
	// The one every site may have without saying so. Its size is unknown, so it goes last.
	candidates = append(candidates, candidate{url: base.ResolveReference(&url.URL{Path: "/favicon.ico"})})

	lastErr := pageErr
	for i, c := range candidates {
		if i >= maxCandidates-1 && i != len(candidates)-1 {
			continue // enough declared icons failed, but still try /favicon.ico
		}
		data, _, contentType, err := get(ctx, client, c.url, "image/*", maxIcon, false)
		if err == nil && !strings.HasPrefix(contentType, "image/") {
			err = fmt.Errorf("%s is not an image", c.url.Path)
		}
		if err == nil {
			contentType, err = Detect(data)
		}
		if err == nil {
			return data, contentType, nil
		}
		if pageErr == nil {
			lastErr = err
		}
	}
	return nil, "", lastErr
}

func get(ctx context.Context, client *http.Client, u *url.URL, accept string, limit int64, truncate bool) ([]byte, *url.URL, string, error) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, "", fmt.Errorf("%s addresses are not fetched", u.Scheme)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, "", err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "Tako-Favicon")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, "", fmt.Errorf("%s answered HTTP %d", resp.Request.URL.Host, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, "", err
	}
	if int64(len(data)) > limit {
		if !truncate {
			return nil, nil, "", fmt.Errorf("the icon is larger than %d KB", limit>>10)
		}
		data = data[:limit]
	}
	return data, resp.Request.URL, strings.ToLower(resp.Header.Get("Content-Type")), nil
}

// links lists the icons a page declares, largest first.
func links(page []byte, base *url.URL) []candidate {
	var out []candidate
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			slices.SortStableFunc(out, func(a, b candidate) int { return b.size - a.size })
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data != "link" {
				continue
			}
			attr := map[string]string{}
			for _, a := range tok.Attr {
				attr[a.Key] = strings.TrimSpace(a.Val)
			}
			size := 0
			for _, rel := range strings.Fields(strings.ToLower(attr["rel"])) {
				switch rel {
				case "icon":
					size = 32
				case "apple-touch-icon", "apple-touch-icon-precomposed":
					size = 180
				}
			}
			if size == 0 || attr["href"] == "" {
				continue
			}
			u, err := base.Parse(attr["href"])
			if err != nil {
				continue
			}
			if largest := largestSize(attr["sizes"]); largest > 0 {
				size = largest
			}
			if strings.HasPrefix(attr["type"], "image/svg") || strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
				size = scalable
			}
			out = append(out, candidate{url: u, size: size})
		}
	}
}

func largestSize(sizes string) int {
	largest := 0
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		if s == "any" {
			return scalable
		}
		w, _, _ := strings.Cut(s, "x")
		if n, err := strconv.Atoi(w); err == nil && n <= maxSide {
			largest = max(largest, n)
		}
	}
	return largest
}

// Detect returns the content type of an image from its bytes, whatever it was labelled as.
func Detect(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\x00\x00\x01\x00")) && len(data) > 22 && binary.LittleEndian.Uint16(data[4:]) > 0:
		return "image/x-icon", nil
	case len(data) > 16 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WEBP":
		return "image/webp", nil
	case isSVG(data):
		return "image/svg+xml", nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", errors.New("the file is not an image")
	}
	// A tiny file can decode into a huge bitmap.
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide {
		return "", fmt.Errorf("the image must be at most %dx%d pixels", maxSide, maxSide)
	}
	return "image/" + format, nil
}

func isSVG(data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return t.Name.Local == "svg"
		case xml.CharData:
			if len(bytes.TrimSpace(bytes.TrimPrefix(t, []byte("\ufeff")))) > 0 {
				return false
			}
		}
	}
}

// NormalizeLogo checks an uploaded PNG, JPEG or SVG. Bitmaps come back as a PNG of at most 128
// pixels a side, which also drops metadata; an SVG has no pixels and comes back as it is.
func NormalizeLogo(raw []byte) ([]byte, string, error) {
	contentType, err := Detect(raw)
	if err != nil {
		return nil, "", err
	}
	switch contentType {
	case "image/svg+xml":
		return raw, contentType, nil
	case "image/png", "image/jpeg":
	default:
		return nil, "", errors.New("the logo must be a PNG, JPEG or SVG image")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("the image is damaged")
	}
	var out bytes.Buffer
	if err := png.Encode(&out, shrink(src, logoSide)); err != nil {
		return nil, "", err
	}
	return out.Bytes(), "image/png", nil
}

// shrink scales src down to fit a square, averaging the pixels that fall into each new one.
func shrink(src image.Image, side int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := max(w, h, side)
	dw, dh := max(1, w*side/longest), max(1, h*side/longest)
	dst := image.NewRGBA64(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := b.Min.Y+y*h/dh, b.Min.Y+(y+1)*h/dh
		for x := range dw {
			x0, x1 := b.Min.X+x*w/dw, b.Min.X+(x+1)*w/dw
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := src.At(sx, sy).RGBA() // premultiplied, so averaging is right
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			dst.SetRGBA64(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	return dst
}
