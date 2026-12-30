// Package config parses environment variables into structured master server configurations.
package config

import (
	"os"
	"path/filepath"
)

// Config represents runtime configurations for HTTP/gRPC ports, database paths,
// cluster credentials, and bootstrap administrator accounts.
type Config struct {
	Port          string
	GRPCPort      string
	DBPath        string
	Env           string
	AdminEmail    string
	AdminPassword string
	NodeName      string
	// GRPCSANs are extra DNS names/IPs for the gRPC server certificate.
	GRPCSANs string
	// BootstrapDir, when set, receives the CA certificate and a one-time master-agent enrollment token.
	BootstrapDir string
	// TrustedProxies is a comma separated list of CIDRs/IPs allowed to set
	// X-Forwarded-For / X-Real-IP. Empty means loopback + private ranges.
	TrustedProxies string
	// GeoIPDBPath is a DB-IP Lite Country .mmdb file. Missing is fine: visitor
	// countries are then unavailable.
	GeoIPDBPath string
	// GeoIPASNPath is the DB-IP Lite ASN .mmdb file, for the network of an attacker.
	GeoIPASNPath string
}

// getEnv returns the environment variable for key or defaultVal if empty.
func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

// getEnvAny returns the first non-empty environment variable in keys, or
// defaultVal when none are set. It keeps older variable names working while
// the deployment templates move to the canonical names.
func getEnvAny(keys []string, defaultVal string) string {
	for _, key := range keys {
		if val := os.Getenv(key); val != "" {
			return val
		}
	}
	return defaultVal
}

// Configuration default values.
const (
	DefaultHTTPPort   = "8080"
	DefaultGRPCPort   = "50051"
	DefaultDBPath     = "tako.db"
	DefaultEnv        = "development"
	DefaultAdminEmail = "admin@gettako.dev"
)

// DefaultTraefikDynamicDir is mounted into both the server and the master's agent in every install
// layout (including pre-mTLS ones), so it is the one place an upgraded install can hand the agent its bootstrap files.
const DefaultTraefikDynamicDir = "/etc/tako/traefik/dynamic"

// defaultBootstrapDir returns a hidden bootstrap folder inside the shared Traefik dynamic directory
// when that directory exists, otherwise "" (bootstrap disabled).
func defaultBootstrapDir(dynamicDir string) string {
	if st, err := os.Stat(dynamicDir); err == nil && st.IsDir() {
		return filepath.Join(dynamicDir, ".tako-bootstrap")
	}
	return ""
}

// Load reads all Tako server configurations from environment variables.
func Load() *Config {
	return &Config{
		Port:           getEnvAny([]string{"TAKO_HTTP_PORT", "TAKO_PORT"}, DefaultHTTPPort),
		GRPCPort:       getEnv("TAKO_GRPC_PORT", DefaultGRPCPort),
		DBPath:         getEnv("TAKO_DB_PATH", DefaultDBPath),
		Env:            getEnv("TAKO_ENV", DefaultEnv),
		AdminEmail:     getEnvAny([]string{"TAKO_INITIAL_ADMIN_EMAIL", "TAKO_ADMIN_EMAIL"}, DefaultAdminEmail),
		AdminPassword:  getEnvAny([]string{"TAKO_INITIAL_ADMIN_PASSWORD", "TAKO_ADMIN_PASSWORD"}, ""),
		NodeName:       getEnvAny([]string{"TAKO_NODE_NAME", "TAKO_NODE_ID"}, "tako-master-01"),
		GRPCSANs:       os.Getenv("TAKO_GRPC_SANS"),
		GeoIPDBPath:    getEnv("TAKO_GEOIP_DB", "/app/geoip/country.mmdb"),
		GeoIPASNPath:   getEnv("TAKO_GEOIP_ASN_DB", "/app/geoip/asn.mmdb"),
		BootstrapDir:   getEnv("TAKO_BOOTSTRAP_DIR", defaultBootstrapDir(DefaultTraefikDynamicDir)),
		TrustedProxies: os.Getenv("TAKO_TRUSTED_PROXIES"),
	}
}
