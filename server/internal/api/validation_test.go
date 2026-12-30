package api

import (
	"bytes"
	"context"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestInputValidationAndUniqueConflicts(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	// Seed a valid project and node
	proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-val-1",
		Name:        "Validation Project",
		Slug:        "val-proj",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}
	_, err = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:    "node-val-1",
		Name:      "node-val-1",
		IpAddress: "10.0.0.10",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var r *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		} else {
			r = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("Service creation input validation", func(t *testing.T) {
		invalidCases := []struct {
			name    string
			payload CreateServiceRequest
		}{
			{
				name: "empty name",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "   ",
					Slug:      "valid-slug",
					Image:     "nginx:alpine",
				},
			},
			{
				name: "invalid slug uppercase and spaces",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "My App",
					Slug:      "Invalid Slug!",
					Image:     "nginx:alpine",
				},
			},
			{
				name: "invalid slug leading hyphen",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "My App",
					Slug:      "-bad-slug",
					Image:     "nginx:alpine",
				},
			},
			{
				name: "port below 1",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "Port Zero",
					Slug:      "port-zero",
					Image:     "nginx:alpine",
					Ports:     []int32{0},
				},
			},
			{
				name: "port above 65535",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "Port High",
					Slug:      "port-high",
					Image:     "nginx:alpine",
					Ports:     []int32{70000},
				},
			},
			{
				name: "app service without image repository or composeFile",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "No Source",
					Slug:      "no-source",
					Type:      "app",
				},
			},
			{
				name: "nonexistent projectId",
				payload: CreateServiceRequest{
					ProjectID: "proj-does-not-exist",
					NodeID:    "node-val-1",
					Name:      "Bad Project",
					Slug:      "bad-proj",
					Image:     "nginx:alpine",
				},
			},
			{
				name: "nonexistent nodeId",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-does-not-exist",
					Name:      "Bad Node",
					Slug:      "bad-node",
					Image:     "nginx:alpine",
				},
			},
			{
				name: "invalid domain in service creation",
				payload: CreateServiceRequest{
					ProjectID: proj.ID,
					NodeID:    "node-val-1",
					Name:      "Bad Domain",
					Slug:      "bad-domain",
					Image:     "nginx:alpine",
					Domains:   []string{"not a valid domain!"},
				},
			},
		}

		for _, tc := range invalidCases {
			t.Run(tc.name, func(t *testing.T) {
				rec := doJSON(http.MethodPost, "/api/v1/services", tc.payload)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
				}
			})
		}
	})

	// Create one valid service for duplicate slug + domain tests
	rec := doJSON(http.MethodPost, "/api/v1/services", CreateServiceRequest{
		ProjectID: proj.ID,
		NodeID:    "node-val-1",
		Name:      "Valid Service",
		Slug:      "valid-svc",
		Type:      "app",
		Image:     "nginx:alpine",
		Ports:     []int32{8080},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}
	var createdSrv ServiceResponse
	_ = json.NewDecoder(rec.Body).Decode(&createdSrv)

	t.Run("Duplicate service slug returns 409 without leaking SQLite error", func(t *testing.T) {
		dup := doJSON(http.MethodPost, "/api/v1/services", CreateServiceRequest{
			ProjectID: proj.ID,
			NodeID:    "node-val-1",
			Name:      "Duplicate Service",
			Slug:      "valid-svc",
			Type:      "app",
			Image:     "nginx:alpine",
		})
		if dup.Code != http.StatusConflict {
			t.Fatalf("expected 409 Conflict, got %d: %s", dup.Code, dup.Body.String())
		}
		if strings.Contains(dup.Body.String(), "UNIQUE constraint") {
			t.Fatalf("response leaked raw SQLite constraint error: %s", dup.Body.String())
		}
	})

	t.Run("Domain validation and duplicate domain 409", func(t *testing.T) {
		for _, badDom := range []string{"bad domain.com", "http://example.com", "invalid_host!", "-bad.example.com"} {
			r := doJSON(http.MethodPost, "/api/v1/services/"+createdSrv.ID+"/domains", map[string]any{
				"domain": badDom,
				"port":   80,
			})
			if r.Code != http.StatusBadRequest {
				t.Fatalf("domain %q: expected 400, got %d: %s", badDom, r.Code, r.Body.String())
			}
		}

		okDom := doJSON(http.MethodPost, "/api/v1/services/"+createdSrv.ID+"/domains", map[string]any{
			"domain": "app.example.com",
			"port":   8080,
		})
		if okDom.Code != http.StatusCreated {
			t.Fatalf("expected 201 for valid domain, got %d: %s", okDom.Code, okDom.Body.String())
		}

		dupDom := doJSON(http.MethodPost, "/api/v1/services/"+createdSrv.ID+"/domains", map[string]any{
			"domain": "app.example.com",
			"port":   8080,
		})
		if dupDom.Code != http.StatusConflict {
			t.Fatalf("expected 409 for duplicate domain, got %d: %s", dupDom.Code, dupDom.Body.String())
		}
		if strings.Contains(dupDom.Body.String(), "UNIQUE constraint") {
			t.Fatalf("response leaked raw SQLite constraint error: %s", dupDom.Body.String())
		}
	})

	t.Run("Settings allowlist rejects unknown keys", func(t *testing.T) {
		badKey := doJSON(http.MethodPut, "/api/v1/settings/arbitrary_unknown_key", map[string]any{"value": "nope"})
		if badKey.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unknown setting key, got %d: %s", badKey.Code, badKey.Body.String())
		}

		internalKey := doJSON(http.MethodPut, "/api/v1/settings/user_2fa", map[string]any{"value": map[string]any{"enabled": false}})
		if internalKey.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for internal security key user_2fa, got %d: %s", internalKey.Code, internalKey.Body.String())
		}

		goodKey := doJSON(http.MethodPut, "/api/v1/settings/platform_settings", map[string]any{"value": map[string]any{"clusterName": "tako"}})
		if goodKey.Code != http.StatusOK {
			t.Fatalf("expected 200 for allowlisted key, got %d: %s", goodKey.Code, goodKey.Body.String())
		}
	})

	t.Run("Duplicate project slug returns 409", func(t *testing.T) {
		dupProj := doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
			"name": "Duplicate Project",
			"slug": "val-proj",
		})
		if dupProj.Code != http.StatusConflict {
			t.Fatalf("expected 409 for duplicate project slug, got %d: %s", dupProj.Code, dupProj.Body.String())
		}
		if strings.Contains(dupProj.Body.String(), "UNIQUE constraint") {
			t.Fatalf("response leaked raw SQLite constraint error: %s", dupProj.Body.String())
		}
	})

	t.Run("Duplicate user email returns 409", func(t *testing.T) {
		first := doJSON(http.MethodPost, "/api/v1/auth/users", map[string]any{
			"name":     "Alice",
			"email":    "alice@example.com",
			"password": "password1234",
			"role":     "member",
		})
		if first.Code != http.StatusCreated {
			t.Fatalf("expected 201 for first user, got %d: %s", first.Code, first.Body.String())
		}

		dupUser := doJSON(http.MethodPost, "/api/v1/auth/users", map[string]any{
			"name":     "Alice Clone",
			"email":    "alice@example.com",
			"password": "password1234",
			"role":     "member",
		})
		if dupUser.Code != http.StatusConflict {
			t.Fatalf("expected 409 for duplicate user email, got %d: %s", dupUser.Code, dupUser.Body.String())
		}
		if strings.Contains(dupUser.Body.String(), "UNIQUE constraint") {
			t.Fatalf("response leaked raw SQLite constraint error: %s", dupUser.Body.String())
		}
	})
}

func TestResourceLimitValidation(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-lim-1",
		Name:        "Limits Project",
		Slug:        "lim-proj",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	// Node with known capacity: 4 cores, 8192 MB RAM
	_, err = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:        "node-cap-4c",
		Name:          "node-cap-4c",
		IpAddress:     "10.0.0.20",
		CpuTotalCores: 4,
		MemoryTotalMb: 8192,
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}

	// Node with 0 reported capacity (falls back to global ceiling 128 cores / 524288 MB)
	_, err = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:    "node-cap-zero",
		Name:      "node-cap-zero",
		IpAddress: "10.0.0.21",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Direct NaN / Inf checks
	nanVal := math.NaN()
	if err := validateResourceLimits(&nanVal, nil, nil, nil); err == nil {
		t.Fatalf("expected error for NaN cpu")
	}
	infVal := math.Inf(1)
	if err := validateResourceLimits(&infVal, nil, nil, nil); err == nil {
		t.Fatalf("expected error for +Inf cpu")
	}

	// Create with negative CPU -> 400
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-4c",
		"name":      "Neg CPU",
		"slug":      "neg-cpu",
		"image":     "nginx:alpine",
		"cpuCores":  -1.5,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative cpuCores, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create with negative memory -> 400
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-4c",
		"name":      "Neg Mem",
		"slug":      "neg-mem",
		"image":     "nginx:alpine",
		"memoryMb":  -512,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative memoryMb, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create exceeding assigned node capacity -> 400
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-4c",
		"name":      "Over Node CPU",
		"slug":      "over-node-cpu",
		"image":     "nginx:alpine",
		"cpuCores":  8.0,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cpu exceeding node capacity, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-4c",
		"name":      "Over Node Mem",
		"slug":      "over-node-mem",
		"image":     "nginx:alpine",
		"memoryMb":  16384,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for memory exceeding node capacity, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create exceeding global ceiling on node with 0 capacity -> 400
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-zero",
		"name":      "Absurd CPU",
		"slug":      "absurd-cpu",
		"image":     "nginx:alpine",
		"cpuCores":  256.0,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cpu exceeding ceiling, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-zero",
		"name":      "Absurd Mem",
		"slug":      "absurd-mem",
		"image":     "nginx:alpine",
		"memoryMb":  9999999,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for memory exceeding ceiling, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create with 0 (unlimited) -> 201
	recOK := doJSON(http.MethodPost, "/api/v1/services", map[string]any{
		"projectId": proj.ID,
		"nodeId":    "node-cap-4c",
		"name":      "Unlimited Svc",
		"slug":      "unlimited-svc",
		"image":     "nginx:alpine",
		"cpuCores":  0,
		"memoryMb":  0,
	})
	if recOK.Code != http.StatusCreated {
		t.Fatalf("expected 201 for 0 (unlimited) limits, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var srv ServiceResponse
	_ = json.NewDecoder(recOK.Body).Decode(&srv)
	if srv.Limits.CPUCores != 0 || srv.Limits.MemoryMB != 0 {
		t.Fatalf("expected 0 limits persisted, got %+v", srv.Limits)
	}

	// PATCH valid limits within node capacity -> 200
	recPatchOK := doJSON(http.MethodPatch, "/api/v1/services/"+srv.ID, map[string]any{
		"limits": map[string]any{"cpuCores": 2.0, "memoryMb": 2048},
	})
	if recPatchOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid PATCH limits, got %d: %s", recPatchOK.Code, recPatchOK.Body.String())
	}

	// PATCH back to 0 (unlimited) -> 200 and persisted as 0
	recPatchZero := doJSON(http.MethodPatch, "/api/v1/services/"+srv.ID, map[string]any{
		"limits": map[string]any{"cpuCores": 0, "memoryMb": 0},
	})
	if recPatchZero.Code != http.StatusOK {
		t.Fatalf("expected 200 for PATCH limits to 0, got %d: %s", recPatchZero.Code, recPatchZero.Body.String())
	}
	var patchedZero ServiceResponse
	_ = json.NewDecoder(recPatchZero.Body).Decode(&patchedZero)
	if patchedZero.Limits.CPUCores != 0 || patchedZero.Limits.MemoryMB != 0 {
		t.Fatalf("expected 0 limits after PATCH, got %+v", patchedZero.Limits)
	}

	// PATCH negative / exceeding capacity -> 400
	if rec := doJSON(http.MethodPatch, "/api/v1/services/"+srv.ID, map[string]any{
		"limits": map[string]any{"cpuCores": -0.5},
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative PATCH cpu, got %d", rec.Code)
	}
	if rec := doJSON(http.MethodPatch, "/api/v1/services/"+srv.ID, map[string]any{
		"limits": map[string]any{"memoryMb": 99999},
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for excessive PATCH memory, got %d", rec.Code)
	}
}

func TestDatabaseDefaultsRedisAuthAndMaskedList(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	proj, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-db-sec",
		Name:        "DB Security Project",
		Slug:        "db-sec-proj",
		Environment: "production",
		Status:      "healthy",
		Tags:        "[]",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}
	_, err = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{
		NodeId:    "node-db-sec",
		Name:      "node-db-sec",
		IpAddress: "10.0.0.70",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var r *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		} else {
			r = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create Redis DB without explicit publishToHost or REDIS_PASSWORD
	recRedis := doJSON(http.MethodPost, "/api/v1/services", CreateServiceRequest{
		ProjectID:       proj.ID,
		NodeID:          "node-db-sec",
		Name:            "Secure Redis",
		Slug:            "secure-redis",
		Type:            "database",
		DatabaseType:    "redis",
		DatabaseVersion: "7-alpine",
	})
	if recRedis.Code != http.StatusCreated {
		t.Fatalf("expected 201 for Redis DB, got %d: %s", recRedis.Code, recRedis.Body.String())
	}
	var redisSrv ServiceResponse
	_ = json.NewDecoder(recRedis.Body).Decode(&redisSrv)

	if redisSrv.PublishToHost {
		t.Fatalf("expected database service PublishToHost to default to false")
	}
	if !strings.HasPrefix(redisSrv.ConnectionString, "redis://default:") || !strings.Contains(redisSrv.ConnectionString, "@127.0.0.1:6379") {
		t.Fatalf("expected authenticated Redis connection string, got: %q", redisSrv.ConnectionString)
	}

	// Extract plaintext password from created connection string
	atIdx := strings.Index(redisSrv.ConnectionString, "@")
	plainPass := strings.TrimPrefix(redisSrv.ConnectionString[:atIdx], "redis://default:")
	if len(plainPass) < 16 {
		t.Fatalf("expected strong generated Redis password (>=16 chars), got %q", plainPass)
	}

	// 2. Create Postgres DB with explicit publishToHost=true
	pubTrue := true
	recPG := doJSON(http.MethodPost, "/api/v1/services", CreateServiceRequest{
		ProjectID:       proj.ID,
		NodeID:          "node-db-sec",
		Name:            "Public Postgres",
		Slug:            "public-pg",
		Type:            "database",
		DatabaseType:    "postgresql",
		DatabaseVersion: "16-alpine",
		PublishToHost:   &pubTrue,
	})
	if recPG.Code != http.StatusCreated {
		t.Fatalf("expected 201 for Postgres DB, got %d: %s", recPG.Code, recPG.Body.String())
	}
	var pgSrv ServiceResponse
	_ = json.NewDecoder(recPG.Body).Decode(&pgSrv)
	if !pgSrv.PublishToHost {
		t.Fatalf("expected explicit publishToHost=true to be respected")
	}

	// 3. GET /api/v1/services MUST mask connectionString passwords
	recList := doJSON(http.MethodGet, "/api/v1/services", nil)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /services, got %d", recList.Code)
	}
	if strings.Contains(recList.Body.String(), plainPass) {
		t.Fatalf("GET /api/v1/services leaked plaintext Redis password in list response: %s", recList.Body.String())
	}
	var listed []ServiceResponse
	_ = json.NewDecoder(recList.Body).Decode(&listed)
	foundRedisMasked := false
	foundPGMasked := false
	for _, s := range listed {
		if s.ID == redisSrv.ID {
			if s.ConnectionString != "redis://default:********@127.0.0.1:6379" {
				t.Fatalf("expected masked redis connection string, got %q", s.ConnectionString)
			}
			foundRedisMasked = true
		}
		if s.ID == pgSrv.ID {
			if !strings.Contains(s.ConnectionString, "postgresql://tako:********@10.0.0.70:5432/") {
				t.Fatalf("expected masked postgres connection string, got %q", s.ConnectionString)
			}
			foundPGMasked = true
		}
	}
	if !foundRedisMasked || !foundPGMasked {
		t.Fatalf("expected both DB services in list response")
	}

	// 4. GET /api/v1/services/{id} masks credentials for admins too (secrets are write-only)
	recDetail := doJSON(http.MethodGet, "/api/v1/services/"+redisSrv.ID, nil)
	if recDetail.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /services/{id}, got %d", recDetail.Code)
	}
	var detailSrv ServiceResponse
	_ = json.NewDecoder(recDetail.Body).Decode(&detailSrv)
	if detailSrv.ConnectionString != "redis://default:********@127.0.0.1:6379" || strings.Contains(recDetail.Body.String(), plainPass) {
		t.Fatalf("expected admin GET /services/{id} to mask connectionString, got %q", detailSrv.ConnectionString)
	}

	// Direct maskConnectionString checks across all 4 DB engines
	maskCases := map[string]string{
		"postgresql://tako:s3cr3t@10.0.0.1:5432/mydb":                "postgresql://tako:********@10.0.0.1:5432/mydb",
		"mysql://tako:s3cr3t@tcp(10.0.0.1:3306)/mydb":                "mysql://tako:********@tcp(10.0.0.1:3306)/mydb",
		"redis://:s3cr3t@10.0.0.1:6379":                              "redis://:********@10.0.0.1:6379",
		"mongodb://tako:s3cr3t@10.0.0.1:27017/mydb?authSource=admin": "mongodb://tako:********@10.0.0.1:27017/mydb?authSource=admin",
		"redis://10.0.0.1:6379":                                      "redis://10.0.0.1:6379",
	}
	for in, want := range maskCases {
		if got := maskConnectionString(in); got != want {
			t.Errorf("maskConnectionString(%q) = %q, want %q", in, got, want)
		}
	}
}
