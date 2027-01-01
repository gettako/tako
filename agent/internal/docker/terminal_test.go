package docker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

// #656: an image without a shell showed the raw error of the container runtime.
func TestOpenTerminalSaysWhyThereIsNoShell(t *testing.T) {
	const noShell = `OCI runtime exec failed: exec failed: unable to start container process: exec: "/bin/sh": stat /bin/sh: no such file or directory`
	const denied = `OCI runtime exec failed: exec failed: unable to start container process: exec: "/bin/sh": permission denied`
	for _, tc := range []struct {
		name, output string
		stat         int
		want         string
	}{
		{"no shell in the image", noShell, http.StatusNotFound, "this image has no shell, so the terminal is not available"},
		{"another problem", denied, http.StatusOK, "could not start a shell: " + denied},
		{"Docker cannot tell", noShell, http.StatusInternalServerError, "could not start a shell: " + noShell},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch path := r.URL.Path; {
				case strings.HasSuffix(path, "/containers/tako-app-web/json"):
					_, _ = io.WriteString(w, `{"Id":"web","Name":"/tako-app-web","State":{"Running":true}}`)
				case strings.HasSuffix(path, "/containers/tako-app-web/exec"):
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, `{"Id":"e1"}`)
				case strings.HasSuffix(path, "/exec/e1/start"):
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					defer conn.Close()
					_, _ = io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n"+tc.output+"\r\n")
				case r.Method == http.MethodHead && strings.HasSuffix(path, "/containers/tako-app-web/archive") && r.URL.Query().Get("path") == "/bin/sh":
					w.Header().Set("X-Docker-Container-Path-Stat", "e30=") // {}
					w.WriteHeader(tc.stat)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithVersion("1.45"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := (&Client{cli: cli}).OpenTerminal(context.Background(), "tako-app-web", 80, 24); err == nil || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
