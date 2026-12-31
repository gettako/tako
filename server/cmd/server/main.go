package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/config"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/geoip"
	internalgrpc "gettako.dev/tako/internal/grpc"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/pki"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
)

// main is the entrypoint for tako-server, the master control plane.
// It initializes SQLite database storage, executes database migrations,
// boots background orchestrator routines, and starts both the REST HTTP API
// and the gRPC management server for worker node agents.
func main() {
	if len(os.Args) > 1 {
		os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
	}
	cfg := config.Load()

	if err := security.CheckKey(); err != nil {
		log.Fatalf("[tako-server] refusing to start: %v", err)
	}

	if err := api.ConfigureTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("[tako-server] TAKO_TRUSTED_PROXIES: %v", err)
	}

	log.Printf("[tako-server] initializing database at %s...", cfg.DBPath)
	db, err := store.OpenDB(cfg.DBPath)
	if err != nil {
		log.Fatalf("[tako-server] failed to connect to database: %v", err)
	}
	defer db.Close()

	log.Printf("[tako-server] running database migrations...")
	if err := store.Migrate(db); err != nil {
		log.Fatalf("[tako-server] migration failed: %v", err)
	}
	log.Printf("[tako-server] migrations completed successfully")

	// Seed default admin and nodes if not already present
	if err := store.SeedDefaultAdmin(context.Background(), db, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		log.Fatalf("[tako-server] failed to create the first admin: %v", err)
	}

	if err := store.SeedDefaultNodes(context.Background(), db); err != nil {
		log.Printf("[tako-server] warning: failed to seed default nodes: %v", err)
	}

	eventBus := events.NewBus()
	orch := orchestrator.New(db, eventBus, "", cfg.NodeName)
	orch.EnablePlaceholderSync()

	// Ensure master node exists in cluster topology
	masterIP := os.Getenv("TAKO_PRIVATE_IP")
	if masterIP == "" {
		masterIP = os.Getenv("TAKO_PUBLIC_IP")
	}
	if err := orch.EnsureMasterNode(context.Background(), masterIP, os.Getenv("TAKO_PUBLIC_IP")); err != nil {
		log.Printf("[tako-server] warning: failed to ensure master node: %v", err)
	}

	if sealed, err := orch.SealGitHubAppConfig(context.Background()); err != nil {
		log.Printf("[tako-server] warning: could not encrypt the GitHub App credentials: %v", err)
	} else if sealed {
		log.Printf("[tako-server] encrypted the stored GitHub App credentials")
	}

	authority, err := pki.Load(context.Background(), db, serverCertSANs(cfg, masterIP))
	if err != nil {
		log.Fatalf("[tako-server] failed to initialize certificate authority: %v", err)
	}
	orch.SetPKI(authority)
	log.Printf("[tako-server] agent CA fingerprint (sha256): %s", authority.Fingerprint())
	if cfg.BootstrapDir != "" {
		if err := orch.WriteBootstrap(context.Background(), cfg.BootstrapDir); err != nil {
			log.Fatalf("[tako-server] failed to write agent bootstrap files: %v", err)
		}
	}

	// Synchronize Traefik dynamic routing configuration for Tako console on boot
	if err := api.SyncConsoleTraefikConfig(context.Background(), orch); err != nil {
		log.Printf("[tako-server] warning: failed to sync console traefik config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Reconcile Traefik static config on upgraded clusters so unbuffered JSON access logs are enabled
	if err := api.EnsureTraefikAccessLogConfig(ctx, orch); err != nil {
		log.Printf("[tako-server] warning: failed to reconcile traefik access log config: %v", err)
	}

	// Start background orchestrator supervisors
	orch.StartLivenessWatcher(ctx, 5*time.Second, 15)
	orch.StartAutoScaler(ctx, 15*time.Second)
	orch.StartHealthRecorder(ctx, 10*time.Second)
	orch.StartUpstreamChecks(ctx, 30*time.Second)
	orch.StartRetentionCleaner(ctx, time.Hour, 90)
	orch.StartCertificateWatcher(ctx, 5*time.Minute)
	api.StartBackupScheduler(ctx, orch, 1*time.Minute)
	api.StartVolumeBackupScheduler(ctx, orch, 1*time.Minute)
	api.StartServiceBackupScheduler(ctx, orch, 1*time.Minute)
	api.StartDomainDNSWatcher(ctx, orch, 5*time.Minute)
	api.StartAlertWatcher(ctx, orch, time.Minute)
	orch.StartTakoPro(ctx, 15*time.Second)
	api.StartConsoleDomainWatcher(ctx, orch, 10*time.Second)
	cronScheduler := orchestrator.NewCronScheduler(orch)
	cronScheduler.StartScheduler(ctx, 15*time.Second)

	countries, err := geoip.Open(cfg.GeoIPDBPath)
	if err == nil {
		defer countries.Close()
		api.SetCountryDB(countries)
		orch.SetCountryResolver(countries.Country)
		log.Printf("visitor country database loaded from %s", cfg.GeoIPDBPath)
	}

	networks, err := geoip.Open(cfg.GeoIPASNPath)
	if err == nil {
		defer networks.Close()
		api.SetNetworkDB(networks)
	}
	orch.SetFuguGeo(countries, networks)

	router := api.NewRouter(db, orch)

	httpSrv := &http.Server{
		Addr:        ":" + cfg.Port,
		Handler:     router,
		ReadTimeout: 15 * time.Second,
		// WriteTimeout is set to 0 to prevent cutting off long-lived Server-Sent Events (SSE)
		// and real-time container log/event streams after a fixed timeout.
		WriteTimeout: 0,
		IdleTimeout:  60 * time.Second,
	}

	grpcSrv := internalgrpc.NewServer(internalgrpc.ServerConfig{
		TLSConfig:    authority.ServerTLSConfig(),
		Orchestrator: orch,
		MasterNodeID: cfg.NodeName,
	})

	grpcLis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		log.Fatalf("[tako-server] failed to listen on gRPC port :%s: %v", cfg.GRPCPort, err)
	}

	go func() {
		log.Printf("[tako-server] HTTP server listening on port :%s (env: %s)", cfg.Port, cfg.Env)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[tako-server] HTTP listen error: %v", err)
		}
	}()

	go func() {
		log.Printf("[tako-server] gRPC server listening on port :%s", cfg.GRPCPort)
		if err := grpcSrv.Serve(grpcLis); err != nil {
			log.Printf("[tako-server] gRPC server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("[tako-server] shutting down gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[tako-server] HTTP shutdown error: %v", err)
	}

	grpcSrv.GracefulStop()

	log.Println("[tako-server] server stopped cleanly")
}

// serverCertSANs lists every name/IP the gRPC server certificate should cover.
func serverCertSANs(cfg *config.Config, masterIP string) []string {
	sans := []string{"localhost", "127.0.0.1", "::1", "tako-server", cfg.NodeName, masterIP, os.Getenv("TAKO_PUBLIC_IP")}
	sans = append(sans, strings.Split(cfg.GRPCSANs, ",")...)
	out := sans[:0]
	for _, s := range sans {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
