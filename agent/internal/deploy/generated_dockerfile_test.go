package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// #469: apps without a Dockerfile were built on old or floating base images.
func TestGeneratedDockerfilesPinTheirBaseImages(t *testing.T) {
	exact := regexp.MustCompile(`^(alpine:\d+\.\d+\.\d+|(node|golang):\d+\.\d+\.\d+-alpine\d+\.\d+)$`)
	for file, images := range map[string][]string{
		"package.json": {"node"},
		"go.mod":       {"golang", "alpine"},
		"README.md":    {"alpine"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, file), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		content, _ := generatedDockerfile(dir)
		var got []string
		for _, line := range strings.Split(content, "\n") {
			if from, ok := strings.CutPrefix(line, "FROM "); ok {
				image := strings.Fields(from)[0]
				if !exact.MatchString(image) {
					t.Errorf("%s: %q is no exact version", file, image)
				}
				name, _, _ := strings.Cut(image, ":")
				got = append(got, name)
			}
		}
		if strings.Join(got, " ") != strings.Join(images, " ") {
			t.Errorf("%s is built on %v, want %v", file, got, images)
		}
	}
}
