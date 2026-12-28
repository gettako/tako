package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/client"
)

func TestComposeVolumes(t *testing.T) {
	take := volumeSizesTake
	t.Cleanup(func() { volumeSizesTake = take })
	volumeSizesTake = 200 * time.Millisecond

	labels := func(service string) map[string]string {
		return map[string]string{"com.docker.compose.project": "tako-app-shop", "com.docker.compose.service": service}
	}
	oneoff := labels("db")
	oneoff["com.docker.compose.oneoff"] = "True"
	data := map[string]any{"Type": "volume", "Name": "shop_data", "Source": "/var/lib/docker/volumes/shop_data/_data", "Destination": "/data"}
	containers := []map[string]any{
		{"Id": "2", "Labels": labels("web"), "Mounts": []any{
			data,
			map[string]any{"Type": "bind", "Source": "/srv/conf", "Destination": "/conf"},
			map[string]any{"Type": "tmpfs", "Destination": "/tmp"},
		}},
		{"Id": "3", "Labels": labels("web"), "Mounts": []any{data}}, // a replica
		{"Id": "1", "Labels": labels("db"), "State": "exited", "Mounts": []any{
			map[string]any{"Type": "volume", "Name": "shop_db", "Destination": "/var/lib/mysql"},
		}},
		{"Id": "4", "Labels": oneoff, "Mounts": []any{data}},
	}
	usage := "answers"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			if !strings.Contains(r.URL.Query().Get("filters"), "com.docker.compose.project=tako-app-shop") {
				t.Errorf("only this stack is asked for, got %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(containers)
		case strings.HasSuffix(r.URL.Path, "/system/df") && usage == "answers":
			_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": []any{
				map[string]any{"Name": "shop_data", "UsageData": map[string]any{"Size": 0, "RefCount": 1}},
				map[string]any{"Name": "shop_db", "UsageData": map[string]any{"Size": -1, "RefCount": 1}},
			}})
		case strings.HasSuffix(r.URL.Path, "/system/df"):
			<-r.Context().Done()
		default:
			http.Error(w, `{"message":"unexpected"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost(srv.URL), client.WithVersion("1.45"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := (&Client{cli: cli}).ComposeVolumes(context.Background(), "tako-app-shop")
		raw, _ := json.Marshal(got)
		if err != nil || string(raw) != want {
			t.Errorf("got  %s %v\nwant %s", raw, err, want)
		}
	}
	db := `{"service":"db","type":"volume","name":"shop_db","target":"/var/lib/mysql"}`
	conf := `{"service":"web","type":"bind","name":"/srv/conf","target":"/conf"}`
	check(`[` + db + `,` + conf + `,{"service":"web","type":"volume","name":"shop_data","target":"/data","sizeBytes":0}]`)
	usage = "takes forever"
	check(`[` + db + `,` + conf + `,{"service":"web","type":"volume","name":"shop_data","target":"/data"}]`)
	containers = []map[string]any{}
	check(`[]`)

	srv.Close()
	if _, err := (&Client{cli: cli}).ComposeVolumes(context.Background(), "tako-app-shop"); err == nil {
		t.Error("a Docker that does not answer looks like a stack without volumes")
	}
}
