package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

func TestCheckImageUpdate(t *testing.T) {
	const oldD, newD = "sha256:1111111111111111111111111111111111111111111111111111111111111111", "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	tests := []struct {
		name        string
		containers  []map[string]any
		repoDigests []string
		registry    int
		upToDate    bool
		running     string
		wantErr     string
	}{
		{name: "newer digest", repoDigests: []string{"nginx@" + oldD}, running: oldD},
		{name: "current", repoDigests: []string{"nginx@" + newD}, running: newD, upToDate: true},
		{name: "current under a second digest", repoDigests: []string{"nginx@" + oldD, "nginx@" + newD}, running: newD, upToDate: true},
		{name: "local image", wantErr: "not pulled from a registry"},
		{name: "refused", repoDigests: []string{"nginx@" + oldD}, registry: http.StatusUnauthorized, wantErr: "access denied"},
		{name: "never deployed", containers: []map[string]any{}, wantErr: "no container"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.containers == nil {
				tt.containers = []map[string]any{
					{"Id": "exited", "ImageID": "wrong", "State": "exited", "Created": 900},
					{"Id": "live", "ImageID": "img", "State": "running", "Created": 100},
				}
			}
			var auth string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/containers/json"):
					if !strings.Contains(r.URL.Query().Get("filters"), "tako.service.id=svc-1") {
						t.Errorf("containers must be filtered by service, got %q", r.URL.RawQuery)
					}
					_ = json.NewEncoder(w).Encode(tt.containers)
				case strings.HasSuffix(r.URL.Path, "/images/img/json"):
					_ = json.NewEncoder(w).Encode(map[string]any{"Id": "img", "RepoDigests": tt.repoDigests})
				case strings.Contains(r.URL.Path, "/distribution/"):
					auth = r.Header.Get("X-Registry-Auth")
					if tt.registry != 0 {
						w.WriteHeader(tt.registry)
						_, _ = w.Write([]byte(`{"message":"access denied"}`))
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Descriptor": map[string]any{"digest": newD}})
				default:
					http.Error(w, `{"message":"unexpected `+r.URL.Path+`"}`, http.StatusNotFound)
				}
			}))
			defer srv.Close()
			cli, err := client.NewClientWithOpts(client.WithHost(srv.URL), client.WithVersion("1.45"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := (&Client{cli: cli}).CheckImageUpdate(context.Background(), ImageCheckRequest{ServiceID: "svc-1", Image: "nginx:1", RegistryAuth: "cred"})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.UpToDate != tt.upToDate || got.RunningDigest != tt.running || got.LatestDigest != newD {
				t.Fatalf("got %+v, err %v", got, err)
			}
			if auth != "cred" {
				t.Fatalf("registry credentials were not sent, got %q", auth)
			}
		})
	}
}
