package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder for uploads
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

const (
	// maxAvatarUpload bounds the request body. The console sends about 30 KB.
	maxAvatarUpload = 256 << 10
	// maxAvatarSide bounds the decoded size so a tiny file cannot expand into a huge bitmap.
	maxAvatarSide = 1024
)

// avatarVersions maps each user that has an uploaded avatar to its version (unix seconds).
func avatarVersions(ctx context.Context, db *sql.DB) map[string]int64 {
	out := map[string]int64{}
	rows, err := db.QueryContext(ctx, `SELECT user_id, CAST(strftime('%s', updated_at) AS INTEGER) FROM user_avatars`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v int64
		if rows.Scan(&id, &v) == nil {
			out[id] = v
		}
	}
	return out
}

// avatarPath is where a user's uploaded avatar is served from. The version busts caches.
func avatarPath(userID string, version int64) string {
	return fmt.Sprintf("/api/v1/auth/users/%s/avatar?v=%d", userID, version)
}

// resolveAvatarURL returns the uploaded avatar, else the stored external URL (for example a
// linked GitHub photo), else empty so the console draws initials.
func resolveAvatarURL(userID, stored string, versions map[string]int64) string {
	if v, ok := versions[userID]; ok {
		return avatarPath(userID, v)
	}
	return stored
}

// userAvatarURL is resolveAvatarURL for one user.
func userAvatarURL(ctx context.Context, orch *orchestrator.Orchestrator, userID, stored string) string {
	var v int64
	err := orch.DB().QueryRowContext(ctx,
		`SELECT CAST(strftime('%s', updated_at) AS INTEGER) FROM user_avatars WHERE user_id = ?`, userID).Scan(&v)
	if err != nil {
		return stored
	}
	return avatarPath(userID, v)
}

// normalizeAvatar decodes an upload and re-encodes it as JPEG. Re-encoding drops metadata such
// as GPS, and refuses anything that is not a real PNG or JPEG.
func normalizeAvatar(raw []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("the file is not a PNG or JPEG image")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		return nil, fmt.Errorf("the image must be at most %dx%d pixels", maxAvatarSide, maxAvatarSide)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("the file is not a PNG or JPEG image")
	}
	// Flatten transparency onto white; JPEG has no alpha.
	flat := image.NewRGBA(src.Bounds())
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func handleUploadAvatar(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := GetUserFromContext(r.Context())
		if !ok {
			http.Error(w, `{"error":"No authenticated user"}`, http.StatusUnauthorized)
			return
		}
		switch ct := r.Header.Get("Content-Type"); ct {
		case "image/png", "image/jpeg":
		default:
			http.Error(w, `{"error":"Upload a PNG or JPEG image"}`, http.StatusUnsupportedMediaType)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAvatarUpload))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, `{"error":"The image is larger than 256 KB"}`, http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, `{"error":"Could not read the upload"}`, http.StatusBadRequest)
			return
		}
		data, err := normalizeAvatar(raw)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := orch.DB().ExecContext(r.Context(), `
			INSERT INTO user_avatars (user_id, content_type, data, updated_at) VALUES (?, 'image/jpeg', ?, CURRENT_TIMESTAMP)
			ON CONFLICT(user_id) DO UPDATE SET content_type = excluded.content_type, data = excluded.data, updated_at = CURRENT_TIMESTAMP`,
			user.ID, data); err != nil {
			RespondError(w, http.StatusInternalServerError, "Could not save the avatar")
			return
		}
		versions := avatarVersions(r.Context(), orch.DB())
		RespondJSON(w, http.StatusOK, map[string]string{"avatarUrl": resolveAvatarURL(user.ID, "", versions)})
	}
}

// handleDeleteAvatar removes an avatar: your own, or anyone's when you are an admin.
func handleDeleteAvatar(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := GetUserFromContext(r.Context())
		if !ok {
			http.Error(w, `{"error":"No authenticated user"}`, http.StatusUnauthorized)
			return
		}
		target := chi.URLParam(r, "id")
		if target == "" {
			target = user.ID
		}
		if target != user.ID && user.Role != "admin" {
			http.Error(w, `{"error":"Forbidden: administrator privileges required"}`, http.StatusForbidden)
			return
		}
		if _, err := orch.DB().ExecContext(r.Context(), `DELETE FROM user_avatars WHERE user_id = ?`, target); err != nil {
			RespondError(w, http.StatusInternalServerError, "Could not remove the avatar")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleGetAvatar(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var contentType string
		var data []byte
		var updated time.Time
		err := orch.DB().QueryRowContext(r.Context(),
			`SELECT content_type, data, updated_at FROM user_avatars WHERE user_id = ?`, chi.URLParam(r, "id")).
			Scan(&contentType, &data, &updated)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, `{"error":"No avatar"}`, http.StatusNotFound)
			return
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "Could not read the avatar")
			return
		}
		etag := `"` + strconv.FormatInt(updated.Unix(), 10) + "-" + strconv.Itoa(len(data)) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}
