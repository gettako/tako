package fugu

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestReleaseImage(t *testing.T) {
	const ref = "tako-fugu:1.2.3"
	const archive = "release archive for the test"
	id := "sha256:" + strings.Repeat("a", 64)
	asset := releaseAsset{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(archive))), ImageID: id}
	for _, test := range []struct {
		name, body, architecture, wantErr string
		cached, wantDownload, wantLoad    bool
	}{
		{name: "load and use the pinned image ID", body: archive, architecture: runtime.GOARCH, wantDownload: true, wantLoad: true},
		{name: "reject wrong checksum before Docker", body: "different archive", wantErr: "checksum", wantDownload: true},
		{name: "reject wrong architecture", body: archive, architecture: "different", wantErr: "platform", wantDownload: true, wantLoad: true},
		{name: "reuse pinned image ID", cached: true, architecture: runtime.GOARCH},
	} {
		t.Run(test.name, func(t *testing.T) {
			loads := make(chan string, 2)
			docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/images/load"):
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Errorf("read image load: %v", err)
					}
					loads <- string(body)
					_, _ = fmt.Fprintln(w, `{"stream":"image loaded"}`)
				case req.Method == http.MethodGet && (strings.HasSuffix(req.URL.Path, "/images/"+ref+"/json") || test.cached && strings.HasSuffix(req.URL.Path, "/images/"+id+"/json")):
					_, _ = fmt.Fprintf(w, `{"Id":%q,"Os":"linux","Architecture":%q}`, id, test.architecture)
				default:
					w.WriteHeader(http.StatusNotFound)
					_, _ = fmt.Fprintln(w, `{"message":"image unavailable"}`)
				}
			}))
			defer docker.Close()
			cli, err := client.NewClientWithOpts(client.WithHost(docker.URL), client.WithVersion("1.46"))
			if err != nil {
				t.Fatal(err)
			}
			defer cli.Close()

			var downloaded bool
			httpClient := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
				downloaded = true
				want := "https://github.com/gettako/fugu/releases/download/v1.2.3/fugu-v1.2.3-linux-" + runtime.GOARCH + ".tar.gz"
				if req.URL.String() != want {
					t.Errorf("archive URL = %s, want %s", req.URL, want)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(test.body))}, nil
			})}
			m := &Manager{docker: cli}
			got, err := m.loadRelease(t.Context(), httpClient, ref, imageRelease{
				Version: "v1.2.3",
				Assets:  map[string]releaseAsset{runtime.GOARCH: asset},
			})
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Errorf("error = %v, want %q", err, test.wantErr)
				}
			} else if err != nil || got != id {
				t.Errorf("release image = %q, %v, want %q", got, err, id)
			}
			if downloaded != test.wantDownload {
				t.Errorf("downloaded = %t, want %t", downloaded, test.wantDownload)
			}
			select {
			case body := <-loads:
				if !test.wantLoad || body != archive {
					t.Errorf("unexpected archive sent to Docker: %q", body)
				}
			default:
				if test.wantLoad {
					t.Error("archive was never sent to Docker")
				}
			}
		})
	}
}
