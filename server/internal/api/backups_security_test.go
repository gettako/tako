package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestSettingsEncryptionAtRestAndSnapshotScrubbing(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TAKO_BACKUP_DIR", tempDir)

	dbPath := filepath.Join(tempDir, "cluster.db")
	database, err := store.OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer database.Close()

	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(database, bus, "test-master-token")
	router := newTestRouter(t, database, orch)
	ctx := context.Background()

	const (
		plainAccessKey = "AKIA-TEST-ACCESS-KEY-12345"
		plainSecretKey = "super-secret-s3-key-987654321"
		plainCFToken   = "cf-dns-token-top-secret-xyz"
		plainBotToken  = "123456:ABC-telegram-bot-secret"
		plainWebhook   = "https://discord.com/api/webhooks/111/secret-webhook-token"
	)

	// 1. Save S3 buckets via PUT /api/v1/settings/s3_buckets
	s3Payload, _ := json.Marshal(map[string]any{
		"value": []map[string]any{
			{
				"id":              "bucket-1",
				"name":            "R2 Primary",
				"endpoint":        "https://example.r2.cloudflarestorage.com",
				"region":          "auto",
				"bucket":          "tako-backups",
				"accessKeyId":     plainAccessKey,
				"secretAccessKey": plainSecretKey,
				"isDefault":       true,
			},
		},
	})
	reqPutS3 := httptest.NewRequest(http.MethodPut, "/api/v1/settings/s3_buckets", bytes.NewReader(s3Payload))
	reqPutS3.Header.Set("Content-Type", "application/json")
	wPutS3 := httptest.NewRecorder()
	router.ServeHTTP(wPutS3, reqPutS3)
	if wPutS3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT s3_buckets, got %d: %s", wPutS3.Code, wPutS3.Body.String())
	}

	// Verify raw SQLite row does NOT contain plaintext S3 credentials
	rawS3, err := orch.Queries().GetSetting(ctx, "s3_buckets")
	if err != nil {
		t.Fatalf("GetSetting(s3_buckets) failed: %v", err)
	}
	if strings.Contains(rawS3.Value, plainSecretKey) {
		t.Fatalf("raw SQLite s3_buckets row leaked plaintext secretAccessKey: %s", rawS3.Value)
	}
	if strings.Contains(rawS3.Value, plainAccessKey) {
		t.Fatalf("raw SQLite s3_buckets row leaked plaintext accessKeyId: %s", rawS3.Value)
	}
	if !strings.Contains(rawS3.Value, "enc:v1:") {
		t.Fatalf("expected enc:v1: encrypted values in s3_buckets, got: %s", rawS3.Value)
	}

	// Verify loadS3Buckets transparently decrypts credentials
	buckets, err := loadS3Buckets(ctx, orch)
	if err != nil {
		t.Fatalf("loadS3Buckets failed: %v", err)
	}
	if len(buckets) != 1 {
		t.Fatalf("expected 1 bucket, got %d", len(buckets))
	}
	if buckets[0].AccessKeyID != plainAccessKey {
		t.Errorf("expected decrypted accessKeyId %q, got %q", plainAccessKey, buckets[0].AccessKeyID)
	}
	if buckets[0].SecretAccessKey != plainSecretKey {
		t.Errorf("expected decrypted secretAccessKey %q, got %q", plainSecretKey, buckets[0].SecretAccessKey)
	}

	// Verify GET /api/v1/settings/s3_buckets does not expose enc:v1: ciphertext and masks secretAccessKey
	reqGetS3 := httptest.NewRequest(http.MethodGet, "/api/v1/settings/s3_buckets", nil)
	wGetS3 := httptest.NewRecorder()
	router.ServeHTTP(wGetS3, reqGetS3)
	if wGetS3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET s3_buckets, got %d", wGetS3.Code)
	}
	if strings.Contains(wGetS3.Body.String(), "enc:v1:") {
		t.Fatalf("GET s3_buckets leaked raw enc:v1: ciphertext: %s", wGetS3.Body.String())
	}
	if strings.Contains(wGetS3.Body.String(), plainSecretKey) {
		t.Fatalf("GET s3_buckets leaked plaintext secretAccessKey: %s", wGetS3.Body.String())
	}

	// 2. Save domain_settings and platform_settings via batch POST /api/v1/settings
	batchPayload, _ := json.Marshal(map[string]any{
		"domain_settings": map[string]any{
			"domain":             "console.example.com",
			"cloudflareApiToken": plainCFToken,
		},
		"platform_settings": map[string]any{
			"clusterName":          "prod-cluster",
			"notificationsEnabled": true,
			"telegramBotToken":     plainBotToken,
			"discordWebhook":       plainWebhook,
		},
	})
	reqBatch := httptest.NewRequest(http.MethodPost, "/api/v1/settings", bytes.NewReader(batchPayload))
	reqBatch.Header.Set("Content-Type", "application/json")
	wBatch := httptest.NewRecorder()
	router.ServeHTTP(wBatch, reqBatch)
	if wBatch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for batch POST settings, got %d: %s", wBatch.Code, wBatch.Body.String())
	}

	rawDomain, _ := orch.Queries().GetSetting(ctx, "domain_settings")
	if strings.Contains(rawDomain.Value, plainCFToken) {
		t.Fatalf("raw SQLite domain_settings leaked plaintext cloudflareApiToken: %s", rawDomain.Value)
	}
	rawPlatform, _ := orch.Queries().GetSetting(ctx, "platform_settings")
	if strings.Contains(rawPlatform.Value, plainBotToken) || strings.Contains(rawPlatform.Value, plainWebhook) {
		t.Fatalf("raw SQLite platform_settings leaked plaintext notification credentials: %s", rawPlatform.Value)
	}

	// Also seed a legacy plaintext row for dns_provider & backup_s3_config directly in SQLite
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "dns_provider",
		Value: `{"provider":"cloudflare","apiToken":"legacy-dns-token-123"}`,
	})
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "backup_s3_config",
		Value: `{"accessKeyId":"legacy-ak","secretAccessKey":"legacy-sk"}`,
	})

	// Seed a real project so we verify non-secret state survives in the snapshot
	_, err = orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-survives-snapshot",
		Name:        "Surviving Project",
		Description: "Must remain in snapshot archive",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	// 3. ExecuteSnapshot and inspect extracted SQLite DB inside the .tar.gz archive
	snap, err := ExecuteSnapshot(ctx, orch)
	if err != nil {
		t.Fatalf("ExecuteSnapshot failed: %v", err)
	}

	archivePath := filepath.Join(tempDir, snap.Filename)
	extractedDBPath := filepath.Join(tempDir, "extracted-tako.db")
	extractTakoDBFromArchive(t, archivePath, extractedDBPath)

	snapDB, err := store.OpenDB(extractedDBPath)
	if err != nil {
		t.Fatalf("failed to open extracted snapshot DB: %v", err)
	}
	defer snapDB.Close()

	snapQueries := db.New(snapDB)

	// Project must exist in snapshot
	proj, err := snapQueries.GetProjectByID(ctx, "proj-survives-snapshot")
	if err != nil || proj.Name != "Surviving Project" {
		t.Fatalf("expected project to exist in snapshot DB, got err=%v proj=%+v", err, proj)
	}

	// Credential-bearing setting keys must be completely scrubbed from snapshot DB
	for _, scrubbedKey := range []string{"s3_buckets", "backup_s3_config", "dns_provider"} {
		if row, err := snapQueries.GetSetting(ctx, scrubbedKey); err == nil && row.Value != "" {
			t.Errorf("expected setting %q to be scrubbed from snapshot archive, but found: %s", scrubbedKey, row.Value)
		}
	}

	// domain_settings should keep domain but drop cloudflareApiToken
	if domRow, err := snapQueries.GetSetting(ctx, "domain_settings"); err == nil {
		var dom map[string]any
		_ = json.Unmarshal([]byte(domRow.Value), &dom)
		if dom["domain"] != "console.example.com" {
			t.Errorf("expected domain_settings.domain preserved in snapshot, got %v", dom["domain"])
		}
		if tok, ok := dom["cloudflareApiToken"]; ok && tok != "" {
			t.Errorf("expected cloudflareApiToken scrubbed from snapshot domain_settings, got %v", tok)
		}
	}

	// platform_settings should keep clusterName but drop notification secrets
	if platRow, err := snapQueries.GetSetting(ctx, "platform_settings"); err == nil {
		var plat map[string]any
		_ = json.Unmarshal([]byte(platRow.Value), &plat)
		if plat["clusterName"] != "prod-cluster" {
			t.Errorf("expected platform_settings.clusterName preserved in snapshot, got %v", plat["clusterName"])
		}
		if tok, ok := plat["telegramBotToken"]; ok && tok != "" {
			t.Errorf("expected telegramBotToken scrubbed from snapshot platform_settings, got %v", tok)
		}
		if wh, ok := plat["discordWebhook"]; ok && wh != "" {
			t.Errorf("expected discordWebhook scrubbed from snapshot platform_settings, got %v", wh)
		}
	}

	// Verify raw extracted DB bytes don't contain plaintext or encrypted S3 credentials
	rawDBBytes, err := os.ReadFile(extractedDBPath)
	if err != nil {
		t.Fatalf("ReadFile extracted DB failed: %v", err)
	}
	for _, secret := range []string{plainSecretKey, plainAccessKey, plainCFToken, plainBotToken, "legacy-sk", "legacy-dns-token-123"} {
		if bytes.Contains(rawDBBytes, []byte(secret)) {
			t.Errorf("extracted snapshot DB contains secret %q", secret)
		}
	}

	// Verify legacy plaintext S3 row is transparently readable by loadS3Buckets
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "s3_buckets",
		Value: `[{"id":"legacy-1","endpoint":"https://s3.example.com","bucket":"legacy-b","accessKeyId":"legacy-plain-ak","secretAccessKey":"legacy-plain-sk","isDefault":true}]`,
	})
	legacyBuckets, err := loadS3Buckets(ctx, orch)
	if err != nil || len(legacyBuckets) != 1 {
		t.Fatalf("expected legacy plaintext bucket to load cleanly, err=%v len=%d", err, len(legacyBuckets))
	}
	if legacyBuckets[0].AccessKeyID != "legacy-plain-ak" || legacyBuckets[0].SecretAccessKey != "legacy-plain-sk" {
		t.Errorf("unexpected legacy bucket credentials: %+v", legacyBuckets[0])
	}

	// Sanity check security.Decrypt roundtrip
	enc, _ := security.Encrypt("hello-secret")
	dec, _ := security.Decrypt(enc)
	if dec != "hello-secret" {
		t.Fatalf("security roundtrip failed: %q", dec)
	}
}

func extractTakoDBFromArchive(t *testing.T, archivePath, destPath string) {
	t.Helper()
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatalf("open archive failed: %v", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar read failed: %v", err)
		}
		if hdr.Name == "tako.db" {
			out, err := os.Create(destPath)
			if err != nil {
				t.Fatalf("create dest db failed: %v", err)
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				t.Fatalf("copy tako.db failed: %v", err)
			}
			_ = out.Close()
			return
		}
	}
	t.Fatalf("tako.db not found in archive %s", archivePath)
}
