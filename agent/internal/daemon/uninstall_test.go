package daemon

import (
	"strings"
	"testing"
)

func TestScheduleUninstallRefusesMasterAndMissingDocker(t *testing.T) {
	leader := &Daemon{cfg: Config{Role: "leader"}}
	if ok, msg := leader.scheduleUninstall(false); ok || !strings.Contains(msg, "master") {
		t.Fatalf("master agent must refuse a console uninstall, got ok=%v msg=%q", ok, msg)
	}
	worker := &Daemon{cfg: Config{Role: "worker"}}
	if ok, msg := worker.scheduleUninstall(true); ok || !strings.Contains(msg, "docker") {
		t.Fatalf("a worker without docker must report it, got ok=%v msg=%q", ok, msg)
	}
}
