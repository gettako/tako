package api

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func (r *snapshotRig) exec(query string, args ...any) {
	r.t.Helper()
	if _, err := r.orch.DB().Exec(query, args...); err != nil {
		r.t.Fatal(err)
	}
}

func (r *snapshotRig) text(query string) string {
	r.t.Helper()
	var s string
	_ = r.orch.DB().QueryRow(query).Scan(&s)
	return s
}

// #436
func TestRestoreRevivesNoTokenAndDropsNoCredential(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	token, err := rig.orch.IssueEnrollToken(ctx, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	rig.set("ui_settings", map[string]any{"theme": "then", "api_token": "t1", "hooks": []any{map[string]any{"id": "a", "secret": "s1"}}})
	snap, err := ExecuteSnapshot(ctx, rig.orch)
	if err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(t.TempDir(), "in.db")
	if _, err := extractSnapshotDB(filepath.Join(rig.dir, snap.Filename), dump); err != nil {
		t.Fatal(err)
	}
	hash := rig.text(`SELECT token_hash FROM enrollment_tokens`)
	if raw, _ := os.ReadFile(dump); token == "" || hash == "" || bytes.Contains(raw, []byte(hash)) {
		t.Error("the snapshot holds the enrollment token")
	}

	rig.exec(`UPDATE enrollment_tokens SET used_at = CURRENT_TIMESTAMP`)
	admin := rig.text(`SELECT id FROM users LIMIT 1`)
	rig.exec(`INSERT INTO user_passkeys (id, user_id, credential_id, credential, name) VALUES ('pk', ?, 'c', '{}', 'Key')`, admin)
	kept := []string{"user_2fa_" + admin, "s3_buckets", "dns_provider", "github_app_config", "git_providers", "notifications"}
	for _, key := range kept {
		rig.exec(`INSERT INTO cluster_settings (key, value) VALUES (?, '{"now":true}')`, key)
	}
	rig.set("ui_settings", map[string]any{"theme": "now", "api_token": "t2", "hooks": []any{map[string]any{"id": "b"}, map[string]any{"id": "a", "secret": "s2"}}})
	if _, err := ExecuteRestore(ctx, rig.orch, snap.ID); err != nil {
		t.Fatal(err)
	}

	if left := rig.text(`SELECT COUNT(*) FROM enrollment_tokens`); left != "0" {
		t.Errorf("%s enrollment tokens after the restore", left)
	}
	for _, key := range kept {
		if value := rig.text(`SELECT value FROM cluster_settings WHERE key = '` + key + `'`); value != `{"now":true}` {
			t.Errorf("%s = %q after the restore", key, value)
		}
	}
	if name := rig.text(`SELECT name FROM user_passkeys`); name != "Key" {
		t.Error("the passkey is gone")
	}
	ui := rig.text(`SELECT value FROM cluster_settings WHERE key = 'ui_settings'`)
	for _, want := range []string{`"theme":"then"`, `"api_token":"t2"`, `"secret":"s2"`} {
		if !strings.Contains(ui, want) {
			t.Errorf("ui_settings = %s, want %s", ui, want)
		}
	}
}

// #436: a snapshot from before this fix still has its tokens.
func TestRestoreOfAnOlderSnapshotBringsNoToken(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	if _, err := rig.orch.IssueEnrollToken(ctx, time.Hour, ""); err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(t.TempDir(), "old.db")
	rig.exec(`VACUUM INTO '` + raw + `'`)
	content, err := os.ReadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	old := rig.add(1, nil)
	if err := writeTarGz(filepath.Join(rig.dir, old.Filename), time.Now(), archiveEntry{"tako.db", int64(len(content)), bytes.NewReader(content)}); err != nil {
		t.Fatal(err)
	}
	code, body := rig.request(http.MethodPost, "/api/v1/backups/restore", `{"snapshotId":"`+old.ID+`"}`)
	if code != http.StatusOK || !strings.Contains(body, "was not verified") {
		t.Errorf("restore without a recorded checksum = %d %s", code, body)
	}
	if left := rig.text(`SELECT COUNT(*) FROM enrollment_tokens`); left != "0" {
		t.Errorf("%s enrollment tokens after the restore", left)
	}
}

// #437
func TestRestoreRefusesAChangedOrOversizedArchive(t *testing.T) {
	rig := newSnapshotRig(t)
	snap, err := ExecuteSnapshot(context.Background(), rig.orch)
	if err != nil {
		t.Fatal(err)
	}
	rig.set("marker", "live")
	restore := func() (int, string) {
		return rig.request(http.MethodPost, "/api/v1/backups/restore", `{"snapshotId":"`+snap.ID+`"}`)
	}
	path := filepath.Join(rig.dir, snap.Filename)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	previous := maxSnapshotBytes
	maxSnapshotBytes = 1000
	t.Cleanup(func() { maxSnapshotBytes = previous })
	if code, body := restore(); code == http.StatusOK || !strings.Contains(body, "limit") {
		t.Errorf("oversized = %d %s", code, body)
	}
	maxSnapshotBytes = previous

	dump := filepath.Join(t.TempDir(), "in.db")
	if _, err := extractSnapshotDB(path, dump); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(dump)
	content = append(content, 0)
	if err := writeTarGz(path, time.Now(), archiveEntry{"tako.db", int64(len(content)), bytes.NewReader(content)}); err != nil {
		t.Fatal(err)
	}
	if code, body := restore(); code == http.StatusOK || !strings.Contains(body, "checksum") {
		t.Errorf("changed = %d %s", code, body)
	}
	if rig.text(`SELECT value FROM cluster_settings WHERE key = 'marker'`) != `"live"` {
		t.Error("the refused restore changed the database")
	}
	if left, _ := filepath.Glob(filepath.Join(rig.dir, "temp-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}

	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body := restore(); code != http.StatusOK || !strings.Contains(body, "Checksum verified") {
		t.Errorf("untouched = %d %s", code, body)
	}
	if rig.text(`SELECT value FROM cluster_settings WHERE key = 'marker'`) != "" {
		t.Error("nothing was restored")
	}
}

// #437: the same for a copy that comes from the bucket, which is not kept.
func TestRestoreRefusesAChangedCopyFromTheBucket(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	snap, err := ExecuteSnapshot(context.Background(), rig.orch)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(rig.dir, snap.Filename)
	if err := writeTarGz(path, time.Now(), archiveEntry{"tako.db", 4, strings.NewReader("evil")}); err != nil {
		t.Fatal(err)
	}
	evil, _ := os.ReadFile(path)
	rig.s3.objects[snap.Filename] = string(evil)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := ExecuteRestore(context.Background(), rig.orch, snap.ID); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("restore = %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the changed copy was kept as the local one")
	}
	previous := maxSnapshotBytes
	maxSnapshotBytes = 10
	t.Cleanup(func() { maxSnapshotBytes = previous })
	if _, err := ExecuteRestore(context.Background(), rig.orch, snap.ID); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("oversized download = %v", err)
	}
}

// #446: another bucket took the place of one that was removed.
func TestAMissingBucketIsNeverReplacedByAnother(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.withS3()
	srv := rig.service("")
	var actions []string
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		actions = append(actions, task.GetContainerAction().GetAction())
		return actionResult(true, "{}")
	})

	code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/trigger", `{"volumeSource":"data","volumeTarget":"/data","volumeType":"volume","destinationBucketId":"gone"}`)
	if code != http.StatusBadGateway || !strings.Contains(body, "not configured any more") || len(actions) != 0 {
		t.Errorf("volume backup = %d %s, agent got %v", code, body, actions)
	}
	if status := rig.text(`SELECT status FROM service_volume_backups`); status != "failed" {
		t.Errorf("the run is recorded as %q", status)
	}

	rig.exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, volume_type, filename, s3_key, destination_bucket_id, status, storage_source)
		VALUES ('vb', ?, 'data', '/data', 'volume', 'v.tar.gz', 'volumes/v.tar.gz', 'gone', 'completed', 's3')`, srv.ID)
	rig.s3.objects["volumes/v.tar.gz"] = "of another backup"
	path := "/api/v1/services/" + srv.ID + "/volume-backups/vb"
	if code, body := rig.request(http.MethodPost, path+"/restore", ""); code != http.StatusBadRequest || len(actions) != 0 {
		t.Errorf("volume restore = %d %s, agent got %v", code, body, actions)
	}
	if code, body := rig.request(http.MethodDelete, path, ""); code != http.StatusBadGateway || rig.text(`SELECT id FROM service_volume_backups WHERE id = 'vb'`) != "vb" {
		t.Errorf("volume backup delete = %d %s", code, body)
	}

	snap := rig.add(1, nil)
	updateSnapshotCatalog(context.Background(), rig.orch, func(l []ClusterBackupSnapshot) []ClusterBackupSnapshot {
		l[0].S3BucketID = "gone"
		return l
	})
	if err := os.Remove(filepath.Join(rig.dir, snap.Filename)); err != nil {
		t.Fatal(err)
	}
	if rec := rig.call(http.MethodGet, "/snapshots/"+snap.ID+"/download", ""); rec.Code == http.StatusOK {
		t.Errorf("snapshot download = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.call(http.MethodDelete, "/snapshots/"+snap.ID, ""); rec.Code < 400 {
		t.Errorf("snapshot delete = %d %s", rec.Code, rec.Body)
	}
	if len(rig.s3.objects) != 2 {
		t.Errorf("objects of the other bucket: %v", rig.s3.objects)
	}
}

// volumeRestoreRig has a service with one completed backup. The agent answers with what fail holds
// for the action, and records the actions in order.
func volumeRestoreRig(t *testing.T, status string, fail map[string]string, onRestore func()) (*snapshotRig, db.Service, func() []string) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	rig.exec(`UPDATE services SET status = ? WHERE id = ?`, status, srv.ID)
	rig.exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, volume_type, filename, status, storage_source)
		VALUES ('vb', ?, 'data', '/data', 'volume', 'v.tar.gz', 'completed', 'local')`, srv.ID)
	var mu sync.Mutex
	var actions []string
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		action := task.GetContainerAction().GetAction()
		if strings.HasPrefix(action, volumeRestoreActionPrefix) {
			action = "restore"
			if onRestore != nil {
				onRestore()
			}
		}
		mu.Lock()
		defer mu.Unlock()
		actions = append(actions, action)
		return actionResult(fail[action] == "", fail[action])
	})
	return rig, srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(actions)
	}
}

// #442
func TestVolumeRestoreKeepsTheRunStateAndReportsFailures(t *testing.T) {
	for name, c := range map[string]struct {
		status  string
		fail    map[string]string
		code    int
		says    string
		actions []string
	}{
		"running":           {"healthy", nil, 200, `"restored":true`, []string{"stop", "restore", "start"}},
		"stopped":           {"stopped", nil, 200, `"restored":true`, []string{"stop", "restore"}},
		"never deployed":    {"not_deployed", map[string]string{"stop": "No such container: tako-app-store"}, 200, `"restored":true`, []string{"stop", "restore"}},
		"stop fails":        {"healthy", map[string]string{"stop": "permission denied"}, 502, "not touched", []string{"stop", "start"}},
		"start fails":       {"healthy", map[string]string{"start": "port is taken"}, 502, "was restored, but", []string{"stop", "restore", "start"}},
		"restore fails":     {"healthy", map[string]string{"restore": "bad checksum"}, 502, "bad checksum", []string{"stop", "restore", "start"}},
		"stopped and fails": {"stopped", map[string]string{"restore": "bad checksum"}, 502, "bad checksum", []string{"stop", "restore"}},
	} {
		t.Run(name, func(t *testing.T) {
			rig, srv, actions := volumeRestoreRig(t, c.status, c.fail, nil)
			code, body := rig.request(http.MethodPost, "/api/v1/services/"+srv.ID+"/volume-backups/vb/restore", "")
			if code != c.code || !strings.Contains(body, c.says) {
				t.Errorf("answer = %d %s, want %d with %q", code, body, c.code, c.says)
			}
			if got := actions(); !slices.Equal(got, c.actions) {
				t.Errorf("agent got %v, want %v", got, c.actions)
			}
			if n := rig.text(`SELECT COUNT(*) FROM audit_logs WHERE action = 'restore_volume_backup'`); n != "1" {
				t.Errorf("%s audit entries", n)
			}
		})
	}
}

// #442
func TestADeployWaitsForAVolumeRestoreAndTheOtherWayRound(t *testing.T) {
	restoring, finish := make(chan struct{}), make(chan struct{})
	rig, srv, actions := volumeRestoreRig(t, "healthy", nil, func() { close(restoring); <-finish })
	path := "/api/v1/services/" + srv.ID + "/volume-backups/vb/restore"
	done := make(chan int, 1)
	go func() {
		code, _ := rig.request(http.MethodPost, path, "")
		done <- code
	}()
	<-restoring
	if code, body := rig.request(http.MethodPost, path, ""); code != http.StatusConflict {
		t.Errorf("a second restore = %d %s", code, body)
	}
	if _, err := rig.orch.TriggerDeploy(context.Background(), srv.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	deployed := func() bool { return slices.Contains(actions(), "") } // the only task that is no container action
	if deployed() {
		t.Error("the deployment reached the node during the restore")
	}
	close(finish)
	if code := <-done; code != http.StatusOK {
		t.Errorf("restore = %d", code)
	}
	for deadline := time.Now().Add(5 * time.Second); !deployed(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the deployment never left the queue")
		}
	}

	release, ok := rig.orch.HoldService("busy")
	if !ok {
		t.Fatal("an idle service is not free")
	}
	defer release()
	if code, _ := rig.request(http.MethodPost, "/api/v1/services/busy/volume-backups/vb/restore", ""); code != http.StatusConflict {
		t.Errorf("a restore during a deployment = %d", code)
	}
}

// #462: the nodes went back to the certificates of the snapshot, so one that renewed since was locked
// out, one that joined since too, and one that was removed since could connect again.
func TestRestoreKeepsTheNodesOfThisCluster(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	node := func(id, serial string) {
		rig.exec(`INSERT INTO nodes (id, name, ip_address, role, status, cert_serial) VALUES (?, ?, '10.0.0.1', 'worker', 'online', ?)`, id, id, serial)
	}
	node("renewed", "old")
	node("removed", "gone-1")
	node("emptied", "gone-2")
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type) VALUES ('s1', 'p', 'renewed', 'a', 'a', 'app'), ('s2', 'p', 'removed', 'b', 'b', 'app')`)
	snap, err := ExecuteSnapshot(ctx, rig.orch)
	if err != nil {
		t.Fatal(err)
	}

	rig.exec(`UPDATE nodes SET cert_serial = 'new', cert_previous = 'old' WHERE id = 'renewed'`)
	rig.exec(`DELETE FROM services WHERE id = 's2'`)
	rig.exec(`DELETE FROM nodes WHERE id IN ('removed', 'emptied')`)
	node("joined", "j")
	restore := func() {
		t.Helper()
		if _, err := ExecuteRestore(ctx, rig.orch, snap.ID); err != nil {
			t.Fatal(err)
		}
	}
	restore()

	for id, serial := range map[string]string{"renewed": "new", "joined": "j"} {
		if !rig.orch.VerifyNodeCert(ctx, id, serial) {
			t.Errorf("%s is locked out", id)
		}
	}
	if n := rig.text(`SELECT COUNT(*) FROM services`); n != "2" {
		t.Errorf("%s services after the restore, want both", n)
	}
	// Its service needs the row, but the certificate stays revoked.
	if status := rig.text(`SELECT status FROM nodes WHERE id = 'removed'`); status != "offline" || rig.orch.VerifyNodeCert(ctx, "removed", "gone-1") || rig.orch.VerifyNodeCert(ctx, "removed", "") {
		t.Errorf("the removed node is %q and can connect again", status)
	}
	if n := rig.text(`SELECT COUNT(*) FROM nodes WHERE id = 'emptied'`); n != "0" {
		t.Error("a removed node without services is back")
	}

	// A fresh master takes over the nodes of the snapshot, whose certificates come from its authority.
	rig.exec(`UPDATE pki_authority SET ca_cert_pem = 'another'`)
	restore()
	if !rig.orch.VerifyNodeCert(ctx, "renewed", "old") || !rig.orch.VerifyNodeCert(ctx, "removed", "gone-1") || rig.text(`SELECT COUNT(*) FROM nodes WHERE id = 'joined'`) != "0" {
		t.Error("a fresh master did not get the nodes of the snapshot")
	}
}

// #463: six tables went with the users and services they belong to, and never came back.
func TestRestoreBringsBackEveryTable(t *testing.T) {
	rig := newSnapshotRig(t)
	ctx := context.Background()
	user := rig.text(`SELECT id FROM users LIMIT 1`)
	rig.exec(`INSERT INTO nodes (id, name, ip_address, role, status) VALUES ('n', 'n', '10.0.0.1', 'worker', 'online')`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type) VALUES ('s', 'p', 'n', 'a', 'a', 'app')`)
	rig.exec(`INSERT INTO user_avatars (user_id, content_type, data) VALUES (?, 'image/png', x'01')`, user)
	rig.exec(`INSERT INTO service_icons (service_id, source, content_type, data, updated_at) VALUES ('s', 'upload', 'image/png', x'02', 1)`)
	rig.exec(`INSERT INTO service_health (service_id, state, at) VALUES ('s', 'running', 1), ('s', 'down', 2)`)
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n')`)
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('s', '{}')`)
	rig.exec(`INSERT INTO service_oom_events (id, service_id, node_id, container_name, occurred_at) VALUES ('o', 's', 'n', 'c', CURRENT_TIMESTAMP)`)
	rig.exec(`INSERT INTO domain_certificates (domain, service_id, checked_at, notified) VALUES ('a.example.com', 's', 'x', '7')`)
	rig.exec(`INSERT INTO service_image_checks (service_id, image, checked_at) VALUES ('s', 'nginx', 'x')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain) VALUES ('preview', 's', 'preview.example.com')`)
	rig.exec(`INSERT INTO maintenance_bypass_links (id, service_id, domain_id, expires_at) VALUES ('before', 's', 'preview', unixepoch() + 3600)`)
	tables := []string{"user_avatars", "service_icons", "service_health", "service_oom_events", "domain_certificates", "service_image_checks", "node_fugu", "service_fugu"}
	before := map[string]string{}
	for _, table := range tables {
		before[table] = rig.text(`SELECT COUNT(*) FROM ` + table)
	}
	snap, err := ExecuteSnapshot(ctx, rig.orch)
	if err != nil {
		t.Fatal(err)
	}
	rig.exec(`INSERT INTO maintenance_bypass_links (id, service_id, domain_id, expires_at) VALUES ('after', 's', 'preview', unixepoch() + 3600)`)
	if _, err := ExecuteRestore(ctx, rig.orch, snap.ID); err != nil {
		t.Fatal(err)
	}
	if count := rig.text(`SELECT COUNT(*) FROM maintenance_bypass_links`); count != "0" {
		t.Errorf("restore left %s maintenance links", count)
	}
	for _, table := range tables {
		if after := rig.text(`SELECT COUNT(*) FROM ` + table); after != before[table] || after == "0" {
			t.Errorf("%s: %s rows before, %s after", table, before[table], after)
		}
	}
	if data := rig.text(`SELECT hex(data) FROM service_icons`); data != "02" {
		t.Errorf("icon = %q", data)
	}

	// A new table has to be in the list, or here with the reason it is not.
	left := map[string]string{
		"goose_db_version": "belongs to the running version", "sqlite_sequence": "belongs to SQLite",
		"user_sessions": "everyone signs in again", "enrollment_tokens": "a spent one would work again",
		"maintenance_bypass_links": "a revoked link or its cookie could work again",
		"user_passkeys":            "the current ones stay", "alert_states": "the current alerts stay", "notification_failures": "the current ones stay",
		"fugu_events": "they only last for days", "fugu_strict_finds": "they only last for days",
	}
	rows, err := rig.orch.DB().Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if left[name] == "" && !slices.Contains(restoredTables, name) {
			t.Errorf("a restore drops %s without a word", name)
		}
	}
}

// #466: a manual start wrote into a volume that was only half restored, and a manual stop was undone.
func TestAServiceDoesNotStartOrStopDuringAVolumeRestore(t *testing.T) {
	restoring, finish := make(chan struct{}), make(chan struct{})
	rig, srv, actions := volumeRestoreRig(t, "healthy", nil, func() { close(restoring); <-finish })
	service := "/api/v1/services/" + srv.ID
	done := make(chan int, 1)
	go func() {
		code, _ := rig.request(http.MethodPost, service+"/volume-backups/vb/restore", "")
		done <- code
	}()
	<-restoring
	before := len(actions())
	for _, body := range []string{`{"action":"start"}`, `{"action":"stop"}`, `{"action":"restart"}`, `{"status":"healthy"}`, `{"status":"stopped"}`} {
		if code, answer := rig.request(http.MethodPatch, service, body); code != http.StatusConflict || !strings.Contains(answer, "being restored") {
			t.Errorf("%s = %d %s", body, code, answer)
		}
	}
	if got := actions(); len(got) != before {
		t.Errorf("the agent got %v during the restore", got)
	}
	if status := rig.text(`SELECT status FROM services WHERE id = '` + srv.ID + `'`); status != "healthy" {
		t.Errorf("status = %s", status)
	}
	close(finish)
	if code := <-done; code != http.StatusOK {
		t.Errorf("restore = %d", code)
	}
	if code, answer := rig.request(http.MethodPatch, service, `{"action":"restart"}`); code != http.StatusOK {
		t.Errorf("restart after the restore = %d %s", code, answer)
	}

	// The other way round: a start on its way keeps the restore out.
	end, ok := rig.orch.BeginManualAction(srv.ID)
	if !ok {
		t.Fatal("an idle service is not free")
	}
	if release, ok := rig.orch.HoldService(srv.ID); ok {
		release()
		t.Error("a restore began while the service was starting")
	}
	end()
}
