package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

type avatarEnv struct {
	router http.Handler
	admin  db.User
	member db.User
}

func newAvatarEnv(t *testing.T) avatarEnv {
	t.Helper()
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.SeedDefaultAdmin(ctx, database, "admin@gettako.dev", "secret12345"); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-master-token")
	admin, err := orch.Queries().GetUserByEmail(ctx, "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	member, err := orch.Queries().CreateUser(ctx, db.CreateUserParams{
		ID: "member-1", Name: "Mira", Email: "mira@example.com", PasswordHash: "x", Role: "member",
		AvatarUrl: sql.NullString{},
	})
	if err != nil {
		t.Fatal(err)
	}
	orch.RegisterUserSession("admin-token", admin)
	orch.RegisterUserSession("member-token", member)
	return avatarEnv{router: api.CheckAnswers(t, api.NewRouter(database, orch)), admin: admin, member: member}
}

func (e avatarEnv) do(method, path, token, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.NRGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAvatarUploadServeAndRemove(t *testing.T) {
	e := newAvatarEnv(t)
	own := "/api/v1/auth/avatar"
	serve := "/api/v1/auth/users/" + e.member.ID + "/avatar"

	if w := e.do(http.MethodGet, serve, "member-token", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("no avatar yet, want 404, got %d", w.Code)
	}
	if w := e.do(http.MethodGet, serve, "", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous read must be refused, got %d", w.Code)
	}

	w := e.do(http.MethodPut, own, "member-token", "image/png", encodePNG(t, 300, 300))
	if w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var up struct {
		AvatarURL string `json:"avatarUrl"`
	}
	_ = json.NewDecoder(w.Body).Decode(&up)
	if !strings.HasPrefix(up.AvatarURL, serve+"?v=") {
		t.Fatalf("avatarUrl = %q", up.AvatarURL)
	}

	got := e.do(http.MethodGet, serve, "admin-token", "", nil)
	if got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/jpeg" || got.Header().Get("ETag") == "" {
		t.Fatalf("serve: %d %s etag=%q", got.Code, got.Header().Get("Content-Type"), got.Header().Get("ETag"))
	}
	// Re-encoded as JPEG, not the uploaded PNG bytes.
	if _, err := jpeg.Decode(bytes.NewReader(got.Body.Bytes())); err != nil {
		t.Fatalf("served bytes are not a JPEG: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, serve, nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	req.Header.Set("If-None-Match", got.Header().Get("ETag"))
	cached := httptest.NewRecorder()
	e.router.ServeHTTP(cached, req)
	if cached.Code != http.StatusNotModified {
		t.Fatalf("matching ETag must give 304, got %d", cached.Code)
	}

	// The users list points at the upload.
	list := e.do(http.MethodGet, "/api/v1/auth/users", "admin-token", "", nil)
	if !strings.Contains(list.Body.String(), serve+"?v=") {
		t.Fatalf("users list does not carry the avatar url: %s", list.Body.String())
	}
	if strings.Contains(list.Body.String(), "dicebear") {
		t.Fatalf("the users list must not point at third parties: %s", list.Body.String())
	}

	if w := e.do(http.MethodDelete, own, "member-token", "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", w.Code)
	}
	if w := e.do(http.MethodGet, serve, "member-token", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("removed avatar must 404, got %d", w.Code)
	}
}

func TestAvatarRejectsBadUploads(t *testing.T) {
	e := newAvatarEnv(t)
	own := "/api/v1/auth/avatar"
	cases := map[string]struct {
		ct   string
		body []byte
		want int
	}{
		"not an image":    {"image/png", []byte("<html>nope</html>"), http.StatusBadRequest},
		"svg":             {"image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>1</script></svg>`), http.StatusUnsupportedMediaType},
		"too many pixels": {"image/png", encodePNG(t, 2000, 2000), http.StatusBadRequest},
		"too many bytes":  {"image/png", append(encodePNG(t, 64, 64), make([]byte, 300<<10)...), http.StatusRequestEntityTooLarge},
		"empty":           {"image/png", nil, http.StatusBadRequest},
	}
	for name, c := range cases {
		if w := e.do(http.MethodPut, own, "member-token", c.ct, c.body); w.Code != c.want {
			t.Errorf("%s: want %d, got %d (%s)", name, c.want, w.Code, strings.TrimSpace(w.Body.String()))
		}
	}
}

func TestAvatarRemovalPermissions(t *testing.T) {
	e := newAvatarEnv(t)
	e.do(http.MethodPut, "/api/v1/auth/avatar", "member-token", "image/png", encodePNG(t, 64, 64))
	target := "/api/v1/auth/users/" + e.member.ID + "/avatar"

	// A member cannot remove someone else's avatar; an admin can.
	e.do(http.MethodPut, "/api/v1/auth/avatar", "admin-token", "image/png", encodePNG(t, 64, 64))
	adminTarget := "/api/v1/auth/users/" + e.admin.ID + "/avatar"
	if w := e.do(http.MethodDelete, adminTarget, "member-token", "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("member removing an admin avatar: want 403, got %d", w.Code)
	}
	if w := e.do(http.MethodDelete, target, "admin-token", "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("admin removing a member avatar: want 204, got %d", w.Code)
	}
}

func TestAvatarDeletedWithUser(t *testing.T) {
	e := newAvatarEnv(t)
	e.do(http.MethodPut, "/api/v1/auth/avatar", "member-token", "image/png", encodePNG(t, 64, 64))
	if w := e.do(http.MethodDelete, "/api/v1/auth/users/"+e.member.ID, "admin-token", "", nil); w.Code >= 300 {
		t.Fatalf("delete user: %d %s", w.Code, w.Body.String())
	}
	if w := e.do(http.MethodGet, "/api/v1/auth/users/"+e.member.ID+"/avatar", "admin-token", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("avatar of a deleted user must be gone, got %d", w.Code)
	}
}

func TestProfileSaveDoesNotStoreTheServedAvatarPath(t *testing.T) {
	e := newAvatarEnv(t)
	up := e.do(http.MethodPut, "/api/v1/auth/avatar", "member-token", "image/png", encodePNG(t, 64, 64))
	var body struct {
		AvatarURL string `json:"avatarUrl"`
	}
	_ = json.NewDecoder(up.Body).Decode(&body)

	// The console sends back whatever avatarUrl it holds when it saves the profile.
	payload, _ := json.Marshal(map[string]string{"name": "Mira", "email": "mira@example.com", "avatarUrl": body.AvatarURL})
	if w := e.do(http.MethodPut, "/api/v1/auth/profile", "member-token", "application/json", payload); w.Code != http.StatusOK {
		t.Fatalf("profile save: %d %s", w.Code, w.Body.String())
	}
	e.do(http.MethodDelete, "/api/v1/auth/avatar", "member-token", "", nil)

	list := e.do(http.MethodGet, "/api/v1/auth/users", "admin-token", "", nil)
	if strings.Contains(list.Body.String(), "/avatar") {
		t.Fatalf("a removed avatar must not linger through the profile save: %s", list.Body.String())
	}
}
