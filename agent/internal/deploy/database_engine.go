package deploy

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"

	"gettako.dev/tako/agent/internal/docker"
)

const (
	enginePostgres = "postgres"
	engineMySQL    = "mysql"
	engineRedis    = "redis"
	engineMongo    = "mongo"
)

func engineNamed(name string) string {
	name = strings.ToLower(name)
	switch {
	case strings.Contains(name, "postgres"):
		return enginePostgres
	case strings.Contains(name, "mysql"), strings.Contains(name, "mariadb"):
		return engineMySQL
	case strings.Contains(name, "redis"), strings.Contains(name, "valkey"):
		return engineRedis
	case strings.Contains(name, "mongo"):
		return engineMongo
	}
	return ""
}

// databaseEngine is the engine an image runs, or "". The image name comes first, so services that
// already have a volume keep its path; the type of the service covers names such as pgvector.
func databaseEngine(image string, envVars map[string]string) string {
	if engine := engineNamed(image); engine != "" {
		return engine
	}
	return engineNamed(envVars["_TAKO_DATABASE_TYPE"])
}

// databaseDataTarget is where the data volume of an engine is mounted. pgData is the data directory
// of the image or the service: since PostgreSQL 18 it is /var/lib/postgresql/<version>/docker, and
// the image refuses to start with a volume at the old path.
func databaseDataTarget(engine, pgData string) string {
	const legacy = "/var/lib/postgresql/data"
	switch engine {
	case enginePostgres:
		pgData = path.Clean(pgData)
		if strings.HasPrefix(pgData, "/var/lib/postgresql/") && pgData != legacy && !strings.HasPrefix(pgData, legacy+"/") {
			return "/var/lib/postgresql"
		}
		return legacy
	case engineMySQL:
		return "/var/lib/mysql"
	case engineRedis:
		return "/data"
	case engineMongo:
		return "/data/db"
	}
	return ""
}

// postgresDataDir is the PGDATA the container will run with.
func (e *Executor) postgresDataDir(ctx context.Context, image string, envVars map[string]string) (string, error) {
	if dir := strings.TrimSpace(envVars["PGDATA"]); dir != "" {
		return dir, nil
	}
	info, _, err := e.dockerCli.ImageInspectWithRaw(ctx, image)
	if err != nil {
		return "", fmt.Errorf("reading the image %s failed: %w", image, err)
	}
	if info.Config != nil {
		for _, kv := range info.Config.Env {
			if dir, ok := strings.CutPrefix(kv, "PGDATA="); ok {
				return dir, nil
			}
		}
	}
	return "", nil
}

func belongsToService(c types.Container, serviceID, serviceName string) bool {
	if id := c.Labels["tako.service.id"]; id != "" {
		return id == serviceID
	}
	if len(c.Names) == 0 || docker.OwnedByOther(c, serviceName) {
		return false
	}
	name := strings.TrimPrefix(c.Names[0], "/")
	return name == docker.StableHost(serviceName) || strings.HasPrefix(name, docker.StableHost(serviceName)+"-")
}

var anonymousVolumeRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// anonymousDataVolumes returns the volumes Docker made for the current container of a database, by
// mount path. The next container has to use them: a new volume would lose what the image keeps
// there, which is the whole database when it never got a data volume from Tako. When it has one,
// that volume alone belongs at dataTarget.
func (e *Executor) anonymousDataVolumes(ctx context.Context, serviceID, serviceName, dataTarget string) (map[string]string, error) {
	all, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of the database failed: %w", err)
	}
	var current *types.Container
	for i, c := range all {
		if !belongsToService(c, serviceID, serviceName) {
			continue
		}
		running := c.State == "running"
		if current == nil || running && current.State != "running" || running == (current.State == "running") && c.Created > current.Created {
			current = &all[i]
		}
	}
	if current == nil {
		return nil, nil
	}
	volumes := map[string]string{}
	hasDataVolume := false
	for _, m := range current.Mounts {
		if m.Name == dataVolumeName(serviceName) {
			hasDataVolume = true
		} else if m.Type == mount.TypeVolume && anonymousVolumeRe.MatchString(m.Name) {
			volumes[path.Clean(m.Destination)] = m.Name
		}
	}
	if hasDataVolume {
		delete(volumes, dataTarget)
	}
	return volumes, nil
}

func dataVolumeName(serviceName string) string { return "tako-data-" + serviceName }
