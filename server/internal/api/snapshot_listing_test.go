package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #324: snapshots that are only in the bucket are not silently missing when it cannot be read.
func TestAnUnreadableBucketIsReported(t *testing.T) {
	t.Setenv("TAKO_CORS_ORIGINS", "http://localhost:3000")
	rig := newSnapshotRig(t)
	rig.withS3()
	local := rig.add(1, nil)
	remote := snapshotFilePrefix + "2026-01-02-030405.tar.gz"
	rig.s3.objects[remote] = "remote"
	remoteID := "s3-" + strings.TrimSuffix(remote, ".tar.gz")
	list := func() (ids []string, warning string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/backups/snapshots", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		var snapshots []ClusterBackupSnapshot
		if err := json.Unmarshal(w.Body.Bytes(), &snapshots); w.Code != http.StatusOK || err != nil {
			t.Fatalf("list = %d %s", w.Code, w.Body)
		}
		for _, s := range snapshots {
			ids = append(ids, s.ID)
		}
		if exposed := w.Header().Get("Access-Control-Expose-Headers"); exposed != warningHeader {
			t.Errorf("a console on another origin can read %q, want %s", exposed, warningHeader)
		}
		return ids, w.Header().Get(warningHeader)
	}

	if ids, warning := list(); len(ids) != 2 || warning != "" {
		t.Fatalf("list = %v, warning %q", ids, warning)
	}
	rig.s3.refuseList = true
	if ids, warning := list(); len(ids) != 1 || ids[0] != local.ID || !strings.HasSuffix(warning, "are missing: s3 list response 403") {
		t.Errorf("with an unreadable bucket: list = %v, warning %q", ids, warning)
	}

	// Nor is one of them called deleted.
	if code, body := rig.request(http.MethodDelete, "/api/v1/backups/snapshots/"+remoteID, ""); code != http.StatusBadGateway || !strings.Contains(body, "403") {
		t.Errorf("delete = %d %s", code, body)
	}
	if code, body := rig.request(http.MethodPost, "/api/v1/backups/restore", `{"snapshotId":"`+remoteID+`"}`); code < 400 || !strings.Contains(body, "403") {
		t.Errorf("restore = %d %s", code, body)
	}
	rig.s3.refuseList = false
	if code, _ := rig.request(http.MethodDelete, "/api/v1/backups/snapshots/none", ""); code != http.StatusNotFound {
		t.Errorf("an unknown snapshot = %d", code)
	}
}
