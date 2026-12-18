package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOTARoutes(t *testing.T) {
	router, _, database := setupSystemTestRouter(t)
	defer database.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/ota", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusOK || out["run"] != nil {
		t.Fatalf("no run yet must read as null: %d %s", w.Code, w.Body.String())
	}
}
