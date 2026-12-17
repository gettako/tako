package deploy

import (
	"strings"
	"testing"
)

func TestBuildContainerHealthConfig_DatabasesNeverUseHTTP(t *testing.T) {
	cases := []struct {
		name        string
		image       string
		envVars     map[string]string
		port        int
		wantContain string
	}{
		{
			name:        "postgres ignores TAKO_HEALTHCHECK_PATH and uses pg_isready",
			image:       "postgres:16-alpine",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/", "_TAKO_SERVICE_TYPE": "database"},
			port:        5432,
			wantContain: "pg_isready",
		},
		{
			name:        "mysql uses mysqladmin ping",
			image:       "mysql:8.0",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/"},
			port:        3306,
			wantContain: "mysqladmin ping",
		},
		{
			name:        "mariadb uses mysqladmin ping",
			image:       "mariadb:11",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/"},
			port:        3306,
			wantContain: "mysqladmin ping",
		},
		{
			name:        "redis with password passes auth flag",
			image:       "redis:7-alpine",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/", "REDIS_PASSWORD": "secret"},
			port:        6379,
			wantContain: "redis-cli -a \"$REDIS_PASSWORD\"",
		},
		{
			name:        "redis without password uses redis-cli ping",
			image:       "redis:7-alpine",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/"},
			port:        6379,
			wantContain: "redis-cli",
		},
		{
			name:        "mongodb uses mongosh with mongo fallback",
			image:       "mongo:7",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/"},
			port:        27017,
			wantContain: "mongosh",
		},
		{
			name:        "generic database service uses TCP check",
			image:       "custom-db:latest",
			envVars:     map[string]string{"TAKO_HEALTHCHECK_PATH": "/", "_TAKO_SERVICE_TYPE": "database"},
			port:        9000,
			wantContain: "nc -z 127.0.0.1 9000",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hc, desc := buildContainerHealthConfig(tc.image, tc.envVars, tc.port)
			if hc == nil {
				t.Fatalf("expected non-nil HealthConfig")
			}
			cmd := strings.Join(hc.Test, " ")
			if strings.Contains(cmd, "http://") || strings.Contains(cmd, "https://") {
				t.Fatalf("database healthcheck must never use HTTP, got: %s", cmd)
			}
			if !strings.Contains(cmd, tc.wantContain) {
				t.Fatalf("expected healthcheck command to contain %q, got %q", tc.wantContain, cmd)
			}
			if desc == "" {
				t.Fatalf("expected non-empty healthcheck description")
			}
		})
	}
}

func TestBuildContainerHealthConfig_AppUsesHTTP(t *testing.T) {
	hc, _ := buildContainerHealthConfig("nginx:alpine", map[string]string{
		"TAKO_HEALTHCHECK_PATH": "/healthz",
		"TAKO_HEALTHCHECK_PORT": "8080",
	}, 80)
	if hc == nil {
		t.Fatalf("expected non-nil HealthConfig for app")
	}
	cmd := strings.Join(hc.Test, " ")
	if !strings.Contains(cmd, "http://127.0.0.1:8080/healthz") {
		t.Fatalf("expected HTTP probe for app, got: %s", cmd)
	}
}
