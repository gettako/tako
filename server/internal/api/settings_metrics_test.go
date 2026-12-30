package api

import (
	"bytes"
	"context"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestSettingsAndMetricsAPI(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// 1. Test PUT /api/v1/settings/s3_buckets
	putPayload, _ := json.Marshal(map[string]any{
		"value": []map[string]string{
			{"id": "s3-1", "name": "production-backups", "bucket": "tako-prod-backup"},
		},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/s3_buckets", bytes.NewReader(putPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT settings, got %d: %s", w.Code, w.Body.String())
	}

	// 2. Test GET /api/v1/settings/s3_buckets
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/settings/s3_buckets", nil)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET settings, got %d: %s", w2.Code, w2.Body.String())
	}

	// 3. Register node and send heartbeat to populate metrics
	regResp, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{
		NodeId:        "node-test",
		Name:          "node-test",
		IpAddress:     "192.168.1.50",
		CpuTotalCores: 8,
		MemoryTotalMb: 16384,
		DiskTotalGb:   500,
		DockerVersion: "26.1.5",
		Os:            "linux",
		KernelVersion: "6.8.0",
	})
	if err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}

	_, err = orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{
		NodeId:        regResp.NodeId,
		CpuPercent:    35.5,
		MemoryUsedMb:  4096,
		DiskUsedGb:    120,
		NetworkRxKbps: 250.0,
		NetworkTxKbps: 500.0,
		UptimeSeconds: 3600,
		Timestamp:     1000,
	})
	if err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	// 4. Test GET /api/v1/metrics
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/metrics?nodeId="+regResp.NodeId+"&range=1h", nil)
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET metrics, got %d: %s", w3.Code, w3.Body.String())
	}

	var metricPoints []MetricPointResponse
	if err := json.Unmarshal(w3.Body.Bytes(), &metricPoints); err != nil {
		t.Fatalf("failed to decode metrics JSON: %v", err)
	}
	if len(metricPoints) != 1 {
		t.Fatalf("expected 1 metric point from heartbeat, got %d", len(metricPoints))
	}
	if metricPoints[0].CPU != 35.5 {
		t.Errorf("expected CPU 35.5, got %f", metricPoints[0].CPU)
	}
	if metricPoints[0].Memory != 4096 {
		t.Errorf("expected Memory 4096, got %d", metricPoints[0].Memory)
	}
}

func TestSettingsRedaction(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// PUT setting with sensitive keys
	payload, _ := json.Marshal(map[string]any{
		"value": map[string]any{
			"appId":         12345,
			"clientId":      "client-xyz",
			"clientSecret":  "super-secret-key",
			"webhookSecret": "webhook-secret-val",
			"privateKey":    "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA...",
		},
	})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/settings/github_app_config", bytes.NewReader(payload))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT, got %d", wPut.Code)
	}

	// GET setting and verify redaction
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/settings/github_app_config", nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET, got %d", wGet.Code)
	}

	var data map[string]any
	if err := json.Unmarshal(wGet.Body.Bytes(), &data); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}

	if data["clientSecret"] != "••••••••" {
		t.Errorf("expected clientSecret to be masked, got %v", data["clientSecret"])
	}
	if data["webhookSecret"] != "••••••••" {
		t.Errorf("expected webhookSecret to be masked, got %v", data["webhookSecret"])
	}
	if data["privateKey"] != "••••••••" {
		t.Errorf("expected privateKey to be masked, got %v", data["privateKey"])
	}
	if data["clientId"] != "client-xyz" {
		t.Errorf("expected clientId to remain visible, got %v", data["clientId"])
	}

	// Update with masked values preserved
	data["clientId"] = "client-updated"
	updatePayload, _ := json.Marshal(map[string]any{"value": data})
	reqUpdate := httptest.NewRequest(http.MethodPut, "/api/v1/settings/github_app_config", bytes.NewReader(updatePayload))
	reqUpdate.Header.Set("Content-Type", "application/json")
	wUpdate := httptest.NewRecorder()
	router.ServeHTTP(wUpdate, reqUpdate)
	if wUpdate.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for update, got %d", wUpdate.Code)
	}

	// Verify DB holds encrypted secrets at rest and decrypts back to original values
	dbSetting, err := orch.Queries().GetSetting(context.Background(), "github_app_config")
	if err != nil {
		t.Fatalf("GetSetting failed: %v", err)
	}
	var stored map[string]any
	_ = json.Unmarshal([]byte(dbSetting.Value), &stored)
	storedSecret, _ := stored["clientSecret"].(string)
	if !strings.HasPrefix(storedSecret, "enc:v1:") {
		t.Errorf("expected clientSecret to be encrypted at rest in DB, got %v", stored["clientSecret"])
	}
	if dec, err := security.Decrypt(storedSecret); err != nil || dec != "super-secret-key" {
		t.Errorf("expected decrypted clientSecret to be preserved in DB, got %q (err=%v)", dec, err)
	}
	if stored["clientId"] != "client-updated" {
		t.Errorf("expected clientId to be updated, got %v", stored["clientId"])
	}
}

func TestSettingsS3AndNotificationTestEndpoints(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	t.Run("S3_Test_Validation", func(t *testing.T) {
		// Missing endpoint
		payload, _ := json.Marshal(TestS3Request{Bucket: "my-bucket"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/s3/test", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		var resp TestS3Response
		_ = json.NewDecoder(w.Body).Decode(&resp)
		if resp.OK {
			t.Errorf("expected ok=false for missing endpoint")
		}

		// Missing bucket
		payload2, _ := json.Marshal(TestS3Request{Endpoint: "https://s3.example.com"})
		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/s3/test", bytes.NewReader(payload2))
		req2.Header.Set("Content-Type", "application/json")
		w2 := httptest.NewRecorder()
		router.ServeHTTP(w2, req2)

		var resp2 TestS3Response
		_ = json.NewDecoder(w2.Body).Decode(&resp2)
		if resp2.OK {
			t.Errorf("expected ok=false for missing bucket")
		}
	})

	t.Run("S3_Test_Success_With_Mock_Server", func(t *testing.T) {
		mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer mockS3.Close()

		payload, _ := json.Marshal(TestS3Request{
			Endpoint:       mockS3.URL,
			Bucket:         "test-backups",
			ForcePathStyle: new(true),
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/s3/test", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		var resp TestS3Response
		_ = json.NewDecoder(w.Body).Decode(&resp)
		if !resp.OK {
			t.Errorf("expected ok=true for reachable mock S3, got error: %s", resp.Error)
		}
	})

	t.Run("S3_Test_Failure_On_403_Forbidden", func(t *testing.T) {
		mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer mockS3.Close()

		payload, _ := json.Marshal(TestS3Request{
			Endpoint:       mockS3.URL,
			Bucket:         "test-forbidden-backups",
			AccessKey:      "AKIA_INVALID",
			SecretKey:      "INVALID_SECRET",
			ForcePathStyle: new(true),
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/s3/test", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		var resp TestS3Response
		_ = json.NewDecoder(w.Body).Decode(&resp)
		if resp.OK {
			t.Errorf("expected ok=false for 403 Forbidden mock S3, got ok=true")
		}
		if !strings.Contains(resp.Error, "403") {
			t.Errorf("expected 403 in error message, got: %s", resp.Error)
		}
	})

	t.Run("Notifications_Test_Without_Channel_Fails", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader([]byte("{}")))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when no channel is configured, got %d: %s", w.Code, w.Body.String())
		}
		var resp struct {
			OK      bool   `json:"ok"`
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(w.Body).Decode(&resp)
		if resp.OK || resp.Message != "" || !strings.Contains(resp.Error, "No notification channel") {
			t.Fatalf("a test with nothing configured must fail and say why, got %+v", resp)
		}
	})

	t.Run("Notifications_Test_Telegram", func(t *testing.T) {
		var gotPath, gotChat string
		telegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotChat, _ = body["chat_id"].(string)
			w.WriteHeader(http.StatusOK)
		}))
		defer telegram.Close()
		prev := telegramAPIBase
		telegramAPIBase = telegram.URL
		defer func() { telegramAPIBase = prev }()

		post := func(body TestNotificationRequest) (int, struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}) {
			payload, _ := json.Marshal(body)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(payload))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var out struct {
				OK      bool                        `json:"ok"`
				Results []NotificationChannelResult `json:"results"`
			}
			_ = json.NewDecoder(w.Body).Decode(&out)
			return w.Code, out
		}

		code, out := post(TestNotificationRequest{TelegramBotToken: "123:abc", TelegramChatID: "-100200"})
		if code != http.StatusOK || !out.OK || len(out.Results) != 1 || out.Results[0].Channel != "Telegram Bot" || !out.Results[0].OK {
			t.Fatalf("telegram test: %d %+v", code, out)
		}
		if gotPath != "/bot123:abc/sendMessage" || gotChat != "-100200" {
			t.Fatalf("telegram request went to %q for chat %q", gotPath, gotChat)
		}

		telegram.Close()
		code, out = post(TestNotificationRequest{TelegramBotToken: "123:abc", TelegramChatID: "-100200"})
		if code != http.StatusBadGateway || out.OK || len(out.Results) != 1 || out.Results[0].Error == "" {
			t.Fatalf("unreachable telegram must fail: %d %+v", code, out)
		}
		if strings.Contains(out.Results[0].Error, "123:abc") {
			t.Fatalf("the bot token leaked into the error: %q", out.Results[0].Error)
		}
	})

	t.Run("Notifications_Test_With_Mock_Webhook", func(t *testing.T) {
		received := false
		mockWebhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			received = true
			w.WriteHeader(http.StatusNoContent)
		}))
		defer mockWebhook.Close()

		payload, _ := json.Marshal(TestNotificationRequest{
			WebhookURL: mockWebhook.URL,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		if !received {
			t.Errorf("expected mock webhook server to receive test notification payload")
		}
	})

	t.Run("Notifications_Test_Checks_HTTP_Status_And_Network_Errors", func(t *testing.T) {
		srv200 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer srv200.Close()

		srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv404.Close()

		srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv500.Close()

		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		unreachableURL := closedSrv.URL
		closedSrv.Close()

		// 1. 200 OK -> 200 with ok=true and statusCode=200
		p200, _ := json.Marshal(TestNotificationRequest{WebhookURL: srv200.URL})
		req200 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(p200))
		w200 := httptest.NewRecorder()
		router.ServeHTTP(w200, req200)
		if w200.Code != http.StatusOK {
			t.Fatalf("expected 200 for 200 webhook, got %d: %s", w200.Code, w200.Body.String())
		}
		var r200 struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}
		_ = json.NewDecoder(w200.Body).Decode(&r200)
		if !r200.OK || len(r200.Results) != 1 || !r200.Results[0].OK || r200.Results[0].StatusCode != 200 {
			t.Fatalf("unexpected 200 response: %+v", r200)
		}

		// 2. 404 Not Found -> 502 with ok=false and statusCode=404
		p404, _ := json.Marshal(TestNotificationRequest{WebhookURL: srv404.URL})
		req404 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(p404))
		w404 := httptest.NewRecorder()
		router.ServeHTTP(w404, req404)
		if w404.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 for 404 webhook, got %d: %s", w404.Code, w404.Body.String())
		}
		var r404 struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}
		_ = json.NewDecoder(w404.Body).Decode(&r404)
		if r404.OK || len(r404.Results) != 1 || r404.Results[0].OK || r404.Results[0].StatusCode != 404 {
			t.Fatalf("unexpected 404 response: %+v", r404)
		}

		// 3. 500 Internal Server Error -> 502 with ok=false and statusCode=500
		p500, _ := json.Marshal(TestNotificationRequest{SlackWebhookURL: srv500.URL})
		req500 := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(p500))
		w500 := httptest.NewRecorder()
		router.ServeHTTP(w500, req500)
		if w500.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 for 500 webhook, got %d: %s", w500.Code, w500.Body.String())
		}
		var r500 struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}
		_ = json.NewDecoder(w500.Body).Decode(&r500)
		if r500.OK || len(r500.Results) != 1 || r500.Results[0].OK || r500.Results[0].StatusCode != 500 {
			t.Fatalf("unexpected 500 response: %+v", r500)
		}

		// 4. Unreachable URL -> 502 with ok=false and non-empty error
		pUnreach, _ := json.Marshal(TestNotificationRequest{WebhookURL: unreachableURL})
		reqUnreach := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(pUnreach))
		wUnreach := httptest.NewRecorder()
		router.ServeHTTP(wUnreach, reqUnreach)
		if wUnreach.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 for unreachable webhook, got %d: %s", wUnreach.Code, wUnreach.Body.String())
		}
		var rUnreach struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}
		_ = json.NewDecoder(wUnreach.Body).Decode(&rUnreach)
		if rUnreach.OK || len(rUnreach.Results) != 1 || rUnreach.Results[0].OK || rUnreach.Results[0].Error == "" {
			t.Fatalf("unexpected unreachable response: %+v", rUnreach)
		}

		// 5. Partial success (one 200, one 500) -> 200 with ok=true and both per-channel results
		pPartial, _ := json.Marshal(TestNotificationRequest{WebhookURL: srv200.URL, SlackWebhookURL: srv500.URL})
		reqPartial := httptest.NewRequest(http.MethodPost, "/api/v1/settings/notifications/test", bytes.NewReader(pPartial))
		wPartial := httptest.NewRecorder()
		router.ServeHTTP(wPartial, reqPartial)
		if wPartial.Code != http.StatusOK {
			t.Fatalf("expected 200 for partial success, got %d: %s", wPartial.Code, wPartial.Body.String())
		}
		var rPartial struct {
			OK      bool                        `json:"ok"`
			Results []NotificationChannelResult `json:"results"`
		}
		_ = json.NewDecoder(wPartial.Body).Decode(&rPartial)
		if !rPartial.OK || len(rPartial.Results) != 2 || !rPartial.Results[0].OK || rPartial.Results[1].OK {
			t.Fatalf("unexpected partial response: %+v", rPartial)
		}
	})
}
