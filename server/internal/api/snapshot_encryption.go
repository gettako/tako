package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"filippo.io/age"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

const snapshotRecipientSetting = "snapshot_encryption_recipient"
const encryptedSnapshotSuffix = ".tar.gz.age"

var errSnapshotKey = errors.New("enter the private age key for this snapshot")

type SnapshotEncryption struct {
	Recipient string `json:"recipient"`
}

type SnapshotKey struct {
	Recipient string `json:"recipient"`
	Identity  string `json:"identity"`
}

func snapshotEncryption(ctx context.Context, orch *orchestrator.Orchestrator) (SnapshotEncryption, error) {
	setting, err := orch.Queries().GetSetting(ctx, snapshotRecipientSetting)
	if errors.Is(err, sql.ErrNoRows) {
		return SnapshotEncryption{}, nil
	}
	return SnapshotEncryption{Recipient: setting.Value}, err
}

func snapshotRecipient(ctx context.Context, orch *orchestrator.Orchestrator) (*age.X25519Recipient, error) {
	cfg, err := snapshotEncryption(ctx, orch)
	if err != nil || cfg.Recipient == "" {
		return nil, err
	}
	recipient, err := age.ParseX25519Recipient(cfg.Recipient)
	if err != nil {
		return nil, errors.New("the snapshot encryption recipient is invalid")
	}
	return recipient, nil
}

func handleSnapshotEncryption(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg, err := snapshotEncryption(r.Context(), orch)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read snapshot encryption settings")
			return
		}
		RespondJSON(w, http.StatusOK, cfg)
	}
}

func handleGenerateSnapshotKey(w http.ResponseWriter, r *http.Request) {
	key, err := age.GenerateX25519Identity()
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "could not generate a snapshot key")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	RespondJSON(w, http.StatusOK, SnapshotKey{Recipient: key.Recipient().String(), Identity: key.String()})
}

func handleSetSnapshotEncryption(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Recipient *string `json:"recipient"`
		}
		if err := DecodeJSON(r, &body); err != nil || body.Recipient == nil {
			RespondError(w, http.StatusBadRequest, "recipient is required")
			return
		}
		cfg := SnapshotEncryption{Recipient: strings.TrimSpace(*body.Recipient)}
		if cfg.Recipient != "" {
			parsed, err := age.ParseX25519Recipient(cfg.Recipient)
			if err != nil {
				RespondError(w, http.StatusBadRequest, "enter a public age recipient")
				return
			}
			cfg.Recipient = parsed.String()
		}
		ctx := r.Context()
		snapshotArchiveMu.Lock()
		defer snapshotArchiveMu.Unlock()
		if _, err := orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: snapshotRecipientSetting, Value: cfg.Recipient}); err != nil {
			RespondError(w, http.StatusInternalServerError, "could not save snapshot encryption settings")
			return
		}
		_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
			Action: "update_snapshot_encryption", TargetType: "cluster",
			Metadata: map[string]any{"enabled": cfg.Recipient != ""},
		})
		RespondJSON(w, http.StatusOK, cfg)
	}
}

func encryptedSnapshot(filename string) bool {
	return strings.HasSuffix(filename, encryptedSnapshotSuffix)
}

func snapshotArchiveSuffix(filename string) string {
	if encryptedSnapshot(filename) {
		return encryptedSnapshotSuffix
	}
	return ".tar.gz"
}

func snapshotArchiveMediaType(filename string) string {
	if encryptedSnapshot(filename) {
		return "application/octet-stream"
	}
	return "application/gzip"
}

func isSafeClusterSnapshotFilename(name string) bool {
	if encryptedSnapshot(name) {
		return strings.HasPrefix(name, snapshotFilePrefix) && isSafeSnapshotFilename(strings.TrimSuffix(name, ".age"))
	}
	return isSafeSnapshotFilename(name)
}

func snapshotIdentity(filename, key string) (*age.X25519Identity, error) {
	if !encryptedSnapshot(filename) {
		return nil, nil
	}
	id, err := age.ParseX25519Identity(strings.TrimSpace(key))
	if err != nil {
		return nil, errSnapshotKey
	}
	return id, nil
}

func decryptSnapshot(r io.Reader, key *age.X25519Identity) (io.Reader, error) {
	if key == nil {
		return nil, errSnapshotKey
	}
	plain, err := age.Decrypt(r, key)
	if err != nil {
		var mismatch *age.NoIdentityMatchError
		if errors.As(err, &mismatch) {
			return nil, fmt.Errorf("%w: the supplied key does not match", errSnapshotKey)
		}
		return nil, errors.New("could not read the encrypted snapshot")
	}
	return plain, nil
}
