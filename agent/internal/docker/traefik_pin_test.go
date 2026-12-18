package docker

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTraefikUpdateCmdIsPinned(t *testing.T) {
	cmd := traefikUpdateCmd()
	if strings.Contains(cmd, "traefik:latest") {
		t.Fatalf("update command must not use a floating tag: %s", cmd)
	}
	if !strings.Contains(cmd, TraefikImage) || !strings.Contains(cmd, "sed -i") {
		t.Fatalf("update command must pin %s on existing installs: %s", TraefikImage, cmd)
	}
}

// Every place that names the ingress image must use the pinned tag.
func TestTraefikPinMatchesDeployFiles(t *testing.T) {
	re := regexp.MustCompile(`image:\s*(traefik:\S+)`)
	for _, f := range []string{"../../../install.sh", "../../../deploy/compose.server.yml", "../../../deploy/compose.agent.yml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		matches := re.FindAllStringSubmatch(string(b), -1)
		if len(matches) == 0 {
			t.Errorf("%s: no traefik image found", f)
		}
		for _, m := range matches {
			if m[1] != TraefikImage {
				t.Errorf("%s: image %s, want %s", f, m[1], TraefikImage)
			}
		}
	}
}

func TestWithBuildArgsStampsEveryBuild(t *testing.T) {
	cmd := withBuildArgs("cd /opt/tako && docker compose build && docker compose up -d; docker compose build agent")
	if got := strings.Count(cmd, "docker compose build "+composeBuildArgs); got != 2 {
		t.Fatalf("both builds must carry the build args, got %d: %s", got, cmd)
	}
}
