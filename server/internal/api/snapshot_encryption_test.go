package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClusterSnapshotEncryptionAndRestore(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	ctx := context.Background()
	const config = "/api/v1/backups/snapshot-encryption"
	const restore = "/api/v1/backups/restore"
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'Plain', 'p')`)
	plain, err := ExecuteSnapshot(ctx, rig.orch)
	if err != nil || plain.Encrypted {
		t.Fatalf("legacy snapshot = %v, %v", plain, err)
	}
	newKey := func() SnapshotKey {
		t.Helper()
		code, body := rig.request(http.MethodPost, config+"/key", "")
		var key SnapshotKey
		if err := json.Unmarshal([]byte(body), &key); err != nil || code != http.StatusOK ||
			!strings.HasPrefix(key.Identity, "AGE-SECRET-KEY-1") || !strings.HasPrefix(key.Recipient, "age1") {
			t.Fatalf("key response = %d, parse error %v", code, err)
		}
		return key
	}
	call := func(method, path string, values map[string]string) (int, string) {
		t.Helper()
		body, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		return rig.request(method, path, string(body))
	}
	key := newKey()
	if code, _ := call(http.MethodPut, config, map[string]string{"recipient": key.Identity}); code != http.StatusBadRequest {
		t.Fatalf("the master accepted a private key in its settings: %d", code)
	}
	if code, _ := call(http.MethodPut, config, map[string]string{"recipient": key.Recipient}); code != http.StatusOK {
		t.Fatalf("enable encryption = %d", code)
	}
	if code, body := rig.request(http.MethodGet, config, ""); code != http.StatusOK ||
		!strings.Contains(body, key.Recipient) || strings.Contains(body, key.Identity) {
		t.Fatalf("configuration did not expose only the public recipient: %d", code)
	}
	rig.exec("UPDATE projects SET name = 'Encrypted' WHERE id = 'p'")
	encrypted, err := takeSnapshot(ctx, rig.orch, snapshotScheduled, "")
	if err != nil || !encrypted.Encrypted || !strings.HasSuffix(encrypted.Filename, ".tar.gz.age") || encrypted.S3BucketID == "" {
		t.Fatalf("scheduled snapshot = %v, %v", encrypted, err)
	}
	path := filepath.Join(rig.dir, encrypted.Filename)
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(raw, []byte("age-encryption.org/v1\n")) {
		t.Fatalf("the local archive is not an age file: %v", err)
	}
	if code, download := rig.request(http.MethodGet, "/api/v1/backups/snapshots/"+encrypted.ID+"/download", ""); code != 200 || !bytes.Equal([]byte(download), raw) {
		t.Fatalf("download did not return the same ciphertext: %d", code)
	}
	rig.s3.mu.Lock()
	uploaded := rig.s3.objects[encrypted.Filename]
	rig.s3.mu.Unlock()
	if !bytes.Equal([]byte(uploaded), raw) {
		t.Fatal("S3 did not receive the same ciphertext")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rig.exec("UPDATE projects SET name = 'Current' WHERE id = 'p'")
	next := newKey()
	if code, _ := call(http.MethodPut, config, map[string]string{"recipient": next.Recipient}); code != http.StatusOK {
		t.Fatalf("replace recipient = %d", code)
	}
	for _, identity := range []string{"", next.Identity} {
		code, result := call(http.MethodPost, restore, map[string]string{"snapshotId": encrypted.ID, "identity": identity})
		if code != http.StatusBadRequest || strings.Contains(result, next.Identity) ||
			rig.text("SELECT name FROM projects WHERE id = 'p'") != "Current" {
			t.Fatalf("wrong key or missing key must fail without restoring: %d", code)
		}
	}
	rig.s3.mu.Lock()
	rig.s3.objects[encrypted.Filename] = string(raw[:len(raw)-1])
	rig.s3.mu.Unlock()
	if code, _ := call(http.MethodPost, restore, map[string]string{"snapshotId": encrypted.ID, "identity": key.Identity}); code == http.StatusOK ||
		rig.text("SELECT name FROM projects WHERE id = 'p'") != "Current" {
		t.Fatalf("a truncated ciphertext was accepted: %d", code)
	}
	rig.s3.mu.Lock()
	rig.s3.objects[encrypted.Filename] = string(raw)
	rig.s3.mu.Unlock()
	if code, result := call(http.MethodPost, restore, map[string]string{"snapshotId": encrypted.ID, "identity": key.Identity}); code != http.StatusOK ||
		rig.text("SELECT name FROM projects WHERE id = 'p'") != "Encrypted" || strings.Contains(result, key.Identity) {
		t.Fatalf("restore encrypted snapshot failed: %d", code)
	}
	rig.router = newTestRouter(t, rig.orch.DB(), rig.orch)
	if code, _ := call(http.MethodPost, restore, map[string]string{"snapshotId": plain.ID}); code != http.StatusOK ||
		rig.text("SELECT name FROM projects WHERE id = 'p'") != "Plain" {
		t.Fatalf("restore existing unencrypted snapshot failed: %d", code)
	}
	if got, err := snapshotEncryption(ctx, rig.orch); err != nil || got.Recipient != next.Recipient {
		t.Fatalf("restoring an old snapshot changed the encryption policy: %v", err)
	}
	remote, err := listS3Snapshots(ctx, selectTargetS3Bucket(ctx, rig.orch))
	if err != nil || !slices.ContainsFunc(remote, func(s ClusterBackupSnapshot) bool { return s.Filename == encrypted.Filename && s.Encrypted }) {
		t.Fatalf("the encrypted S3 backup cannot be discovered: %v", err)
	}
}
