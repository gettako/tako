package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// backupNode stands in for the agent of node-b and keeps the names of the backup files it has.
type backupNode struct {
	mu    sync.Mutex
	files map[string]bool
	fail  string
}

func (r *snapshotRig) backupNode() *backupNode {
	n := &backupNode{files: map[string]bool{}}
	r.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		n.mu.Lock()
		defer n.mu.Unlock()
		action, raw, _ := strings.Cut(task.GetContainerAction().GetAction(), ":")
		var payload struct {
			Filename string `json:"filename"`
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.Filename == "" {
			return actionResult(false, "invalid payload")
		}
		switch action {
		case "volume-backup":
			n.files[payload.Filename] = true
			return actionResult(true, `{"storageSource":"local"}`)
		case "volume-backup-delete":
			if n.fail != "" {
				return actionResult(false, n.fail)
			}
			delete(n.files, payload.Filename)
			return actionResult(true, "deleted")
		}
		return actionResult(false, "unsupported action: "+action)
	})
	return n
}

func (n *backupNode) names() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Sorted(maps.Keys(n.files))
}

func (n *backupNode) failDeletes(msg string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.fail = msg
}

func (r *snapshotRig) volumeBackup(configID string) VolumeBackupResponse {
	r.t.Helper()
	code, body := r.request(http.MethodPost, "/api/v1/services/srv-b/volume-backups/trigger", `{"configId":"`+configID+`"}`)
	var b VolumeBackupResponse
	if err := json.Unmarshal([]byte(body), &b); err != nil || code != http.StatusCreated {
		r.t.Fatalf("backup: %d %s", code, body)
	}
	return b
}

func (r *snapshotRig) volumeBackupNames() []string {
	r.t.Helper()
	code, body := r.request(http.MethodGet, "/api/v1/services/srv-b/volume-backups", "")
	var list []VolumeBackupResponse
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != http.StatusOK {
		r.t.Fatalf("list: %d %s", code, body)
	}
	names := []string{}
	for _, b := range list {
		names = append(names, b.Filename)
	}
	slices.Sort(names)
	return names
}

func sorted(names ...string) []string { return slices.Sorted(slices.Values(names)) }

// #685: only the entry went, and the file filled the disk of the node.
func TestRetentionDeletesTheFilesOnTheNode(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	node := rig.backupNode()
	node.files["vol-of-someone-else.tar.gz"] = true
	kept := rig.volumePlan(srv, `{"volumeSource":"data","retentionCount":2}`)
	other := rig.volumePlan(srv, `{"volumeSource":"other","retentionCount":1}`)

	untouched := rig.volumeBackup(other.ID)
	rig.volumeBackup(kept.ID)
	second, third := rig.volumeBackup(kept.ID), rig.volumeBackup(kept.ID)

	want := sorted(untouched.Filename, second.Filename, third.Filename)
	if got := rig.volumeBackupNames(); !slices.Equal(got, want) {
		t.Errorf("list = %v, want %v", got, want)
	}
	if got := node.names(); !slices.Equal(got, sorted(append(want, "vol-of-someone-else.tar.gz")...)) {
		t.Errorf("files on the node = %v, want %v and the file that is not in the list", got, want)
	}
}

func TestAFailedBackupNeverCostsTheLastGoodOne(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	node := rig.backupNode()
	plan := rig.volumePlan(srv, `{"volumeSource":"data","retentionCount":1}`)
	good := rig.volumeBackup(plan.ID)
	for range 3 {
		rig.exec(`INSERT INTO service_volume_backups (id, service_id, config_id, volume_source, volume_target, filename, status, storage_source, created_at)
			VALUES (lower(hex(randomblob(4))), 'srv-b', ?, 'data', '/data', 'f', 'failed', 'local', datetime('now', '+1 hour'))`, plan.ID)
	}
	pruneVolumeBackups(t.Context(), rig.orch, srv.ID, plan.ID, 1)
	if got := node.names(); !slices.Equal(got, []string{good.Filename}) {
		t.Errorf("files on the node = %v, want %s", got, good.Filename)
	}
}

func TestAFileThatCannotBeDeletedStaysInTheListAndIsTriedAgain(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	node := rig.backupNode()
	plan := rig.volumePlan(srv, `{"volumeSource":"data","retentionCount":1}`)
	first := rig.volumeBackup(plan.ID)

	node.failDeletes("read-only file system")
	second := rig.volumeBackup(plan.ID)
	if got, want := rig.volumeBackupNames(), sorted(first.Filename, second.Filename); !slices.Equal(got, want) {
		t.Fatalf("list = %v, want %v", got, want)
	}
	node.failDeletes("")
	third := rig.volumeBackup(plan.ID)
	if got := rig.volumeBackupNames(); !slices.Equal(got, []string{third.Filename}) || !slices.Equal(got, node.names()) {
		t.Errorf("list = %v, files = %v, want only %s", got, node.names(), third.Filename)
	}
}

func TestDeletingABackupDeletesItsFileOnTheNode(t *testing.T) {
	rig := newSnapshotRig(t)
	srv := rig.service("")
	node := rig.backupNode()
	plan := rig.volumePlan(srv, `{"volumeSource":"data"}`)
	b := rig.volumeBackup(plan.ID)
	path := "/api/v1/services/srv-b/volume-backups/" + b.ID

	rig.orch.UnregisterAgentSession("node-b")
	if code, body := rig.request(http.MethodDelete, path, ""); code != http.StatusBadGateway || !strings.Contains(body, "stays in the list: the node is offline") {
		t.Fatalf("offline: %d %s", code, body)
	}
	if got := rig.volumeBackupNames(); len(got) != 1 {
		t.Fatalf("offline: the entry is gone, the file is not")
	}

	node = rig.backupNode()
	node.files[b.Filename] = true
	node.failDeletes("unsupported action: volume-backup-delete:{}")
	if code, body := rig.request(http.MethodDelete, path, ""); code != http.StatusBadGateway || !strings.Contains(body, "Update the agent") {
		t.Fatalf("older agent: %d %s", code, body)
	}
	node.failDeletes("")
	if code, body := rig.request(http.MethodDelete, path, ""); code != http.StatusOK {
		t.Fatalf("online: %d %s", code, body)
	}
	if len(rig.volumeBackupNames()) != 0 || len(node.names()) != 0 {
		t.Errorf("list = %v, files = %v, want none", rig.volumeBackupNames(), node.names())
	}
}

// Without its entry, the file of a backup that is still being written would never be deleted.
func TestARunningBackupCannotBeDeleted(t *testing.T) {
	rig := newSnapshotRig(t)
	rig.service("")
	rig.backupNode()
	rig.exec(`INSERT INTO service_volume_backups (id, service_id, volume_source, volume_target, filename, status, created_at)
		VALUES ('vb', 'srv-b', 'data', '/data', 'f', 'running', ?)`, time.Now())
	if code, body := rig.request(http.MethodDelete, "/api/v1/services/srv-b/volume-backups/vb", ""); code != http.StatusConflict || len(rig.volumeBackupNames()) != 1 {
		t.Errorf("%d %s", code, body)
	}
}
