package orchestrator

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"gopkg.in/yaml.v3"
)

// stepTimestampFormat uses millisecond RFC3339 precision so rapid stage transitions keep distinct timestamps.
const stepTimestampFormat = "2006-01-02T15:04:05.000Z07:00"

func formatStepTime(t time.Time) string {
	return t.UTC().Format(stepTimestampFormat)
}

func parseStepTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

// DeploymentStepJSON models individual step execution telemetry (logs, timings, status)
// stored in the deployments table JSON column.
type DeploymentStepJSON struct {
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	StartedAt  string   `json:"startedAt,omitempty"`
	FinishedAt string   `json:"finishedAt,omitempty"`
	DurationMS int64    `json:"durationMs,omitempty"`
	Logs       []string `json:"logs,omitempty"`
}

// DeploymentConfigSnapshot captures the runtime and health-check configuration active
// when a deployment is created or promoted to live, enabling exact config restoration on rollback.
type DeploymentConfigSnapshot struct {
	Image                   string `json:"image,omitempty"`
	CommitHash              string `json:"commitHash,omitempty"`
	Branch                  string `json:"branch,omitempty"`
	Ports                   string `json:"ports,omitempty"`
	HealthCheckPath         string `json:"healthCheckPath,omitempty"`
	HealthCheckPort         int64  `json:"healthCheckPort,omitempty"`
	HealthCheckInterval     int64  `json:"healthCheckInterval,omitempty"`
	HealthCheckTimeout      int64  `json:"healthCheckTimeout,omitempty"`
	HealthCheckRetries      int64  `json:"healthCheckRetries,omitempty"`
	HealthCheckInitialDelay int64  `json:"healthCheckInitialDelay,omitempty"`
	// What is built and mounted. nil means the snapshot predates it, so a rollback leaves it alone.
	ComposeFile  *string `json:"composeFile,omitempty"`
	Dockerfile   *string `json:"dockerfile,omitempty"`
	BuildCommand *string `json:"buildCommand,omitempty"`
	Volumes      *string `json:"volumes,omitempty"`
	PortMappings *string `json:"portMappings,omitempty"`
	// Env holds the service env vars exactly as stored (secrets stay encrypted). nil means the
	// snapshot predates env capture, so a rollback leaves the current env untouched.
	Env []SnapshotEnvVar `json:"env,omitempty"`
}

// SnapshotEnvVar is one stored env var inside a DeploymentConfigSnapshot.
type SnapshotEnvVar struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret int64  `json:"isSecret,omitempty"`
}

func (o *Orchestrator) marshalDeploymentConfigSnapshot(ctx context.Context, srv db.Service) string {
	snap := DeploymentConfigSnapshot{
		Image:                   srv.Image,
		CommitHash:              srv.CommitHash,
		Branch:                  srv.Branch,
		Ports:                   srv.Ports,
		HealthCheckPath:         srv.HealthCheckPath,
		HealthCheckPort:         srv.HealthCheckPort,
		HealthCheckInterval:     srv.HealthCheckInterval,
		HealthCheckTimeout:      srv.HealthCheckTimeout,
		HealthCheckRetries:      srv.HealthCheckRetries,
		HealthCheckInitialDelay: srv.HealthCheckInitialDelay,
		ComposeFile:             &srv.ComposeFile,
		Dockerfile:              &srv.Dockerfile,
		BuildCommand:            &srv.BuildCommand,
		Volumes:                 &srv.Volumes,
		PortMappings:            &srv.PortMappings,
	}
	if envDB, err := o.queries.ListServiceEnvVars(ctx, srv.ID); err == nil {
		snap.Env = make([]SnapshotEnvVar, 0, len(envDB))
		for _, ev := range envDB {
			snap.Env = append(snap.Env, SnapshotEnvVar{Key: ev.Key, Value: ev.Value, IsSecret: ev.IsSecret})
		}
	}
	b, _ := json.Marshal(snap)
	return string(b)
}

// ServiceVolume represents a persistent Docker volume or host bind mount attached to a service container.
type ServiceVolume struct {
	Type     string `json:"type"`               // "volume" (default) or "bind"
	Source   string `json:"source"`             // named volume identifier or absolute host path
	Target   string `json:"target"`             // absolute container mount path
	ReadOnly bool   `json:"readOnly,omitempty"` // mount read-only when true
}

var volumeNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// ValidateAndNormalizeVolumes validates volume mount entries and normalizes defaults.
func ValidateAndNormalizeVolumes(volumes []ServiceVolume) ([]ServiceVolume, error) {
	if len(volumes) == 0 {
		return []ServiceVolume{}, nil
	}
	normalized := make([]ServiceVolume, 0, len(volumes))
	seenTargets := make(map[string]bool, len(volumes))
	for i, v := range volumes {
		vType := strings.ToLower(strings.TrimSpace(v.Type))
		if vType == "" {
			vType = "volume"
		}
		if vType != "volume" && vType != "bind" {
			return nil, fmt.Errorf("volumes[%d]: invalid type %q (must be 'volume' or 'bind')", i, v.Type)
		}

		source := strings.TrimSpace(v.Source)
		target := strings.TrimSpace(v.Target)
		if source == "" {
			return nil, fmt.Errorf("volumes[%d]: source is required", i)
		}
		if target == "" || !strings.HasPrefix(target, "/") || strings.Contains(target, "..") || strings.ContainsAny(target, ":\x00\n\r") {
			return nil, fmt.Errorf("volumes[%d]: target must be an absolute path without '..'", i)
		}

		if vType == "volume" {
			if !volumeNameRegex.MatchString(source) {
				return nil, fmt.Errorf("volumes[%d]: invalid volume source %q (must match ^[a-zA-Z0-9][a-zA-Z0-9_.-]*$)", i, source)
			}
		} else {
			if !strings.HasPrefix(source, "/") || strings.Contains(source, "..") || strings.ContainsAny(source, ":\x00\n\r") {
				return nil, fmt.Errorf("volumes[%d]: bind source must be an absolute path without '..'", i)
			}
		}

		cleanTarget := filepath.Clean(target)
		if seenTargets[cleanTarget] {
			return nil, fmt.Errorf("volumes[%d]: duplicate mount target %q", i, cleanTarget)
		}
		seenTargets[cleanTarget] = true

		normalized = append(normalized, ServiceVolume{
			Type:     vType,
			Source:   source,
			Target:   target,
			ReadOnly: v.ReadOnly,
		})
	}
	return normalized, nil
}

// ServicePortMapping defines an explicit TCP or UDP host-to-container port binding.
type ServicePortMapping struct {
	HostPort      int32  `json:"hostPort"`
	ContainerPort int32  `json:"containerPort"`
	Protocol      string `json:"protocol"`         // "tcp" (default) or "udp"
	HostIP        string `json:"hostIp,omitempty"` // default "0.0.0.0"
}

// ValidateAndNormalizePortMappings validates TCP/UDP port mappings, fills defaults, and rejects duplicates.
func ValidateAndNormalizePortMappings(mappings []ServicePortMapping) ([]ServicePortMapping, error) {
	if len(mappings) == 0 {
		return []ServicePortMapping{}, nil
	}
	normalized := make([]ServicePortMapping, 0, len(mappings))
	seen := make(map[string]bool, len(mappings))
	for i, m := range mappings {
		if m.HostPort < 1 || m.HostPort > 65535 {
			return nil, fmt.Errorf("portMappings[%d]: hostPort must be between 1 and 65535", i)
		}
		if m.ContainerPort < 1 || m.ContainerPort > 65535 {
			return nil, fmt.Errorf("portMappings[%d]: containerPort must be between 1 and 65535", i)
		}
		proto := strings.ToLower(strings.TrimSpace(m.Protocol))
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" {
			return nil, fmt.Errorf("portMappings[%d]: invalid protocol %q (must be 'tcp' or 'udp')", i, m.Protocol)
		}
		hostIP := strings.TrimSpace(m.HostIP)
		if hostIP == "" {
			hostIP = "0.0.0.0"
		} else if net.ParseIP(hostIP) == nil {
			return nil, fmt.Errorf("portMappings[%d]: invalid hostIp %q", i, m.HostIP)
		}

		key := fmt.Sprintf("%s:%d/%s", hostIP, m.HostPort, proto)
		if seen[key] {
			return nil, fmt.Errorf("portMappings[%d]: duplicate host binding %s", i, key)
		}
		seen[key] = true

		normalized = append(normalized, ServicePortMapping{
			HostPort:      m.HostPort,
			ContainerPort: m.ContainerPort,
			Protocol:      proto,
			HostIP:        hostIP,
		})
	}
	return normalized, nil
}

// ValidateComposeFile verifies that a non-empty composeFile is valid YAML containing a non-empty services block.
func ValidateComposeFile(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if err := CheckYAML(raw); err != nil {
		return fmt.Errorf("invalid composeFile YAML: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return fmt.Errorf("invalid composeFile YAML: %w", err)
	}
	servicesRaw, ok := doc["services"]
	if !ok || servicesRaw == nil {
		return fmt.Errorf("invalid composeFile: must define a top-level 'services' block")
	}
	servicesMap, ok := servicesRaw.(map[string]any)
	if !ok || len(servicesMap) == 0 {
		return fmt.Errorf("invalid composeFile: 'services' must be a non-empty mapping")
	}
	return nil
}

// A URL, git@host:owner/repo, owner/repo or host.tld/owner/repo. The last two become https on the
// agent, which takes anything else as a path on its own disk.
var repositoryRe = regexp.MustCompile(`^(?:(?i:https?|ssh|git)://\w\S*|\w[\w.-]*@[\w.-]+:\S+|[\w-]+/[\w.-]+/?|[\w-]+(?:\.[\w-]+)+(?::\d+)?/[^\s/]+/\S+)$`)

// ValidateRepository refuses a repository that is not reached over the network.
func ValidateRepository(raw string) error {
	if repo := strings.TrimSpace(raw); repo != "" && !repositoryRe.MatchString(repo) {
		return errors.New("invalid repository: use an https, ssh or git URL, git@host:owner/repo, or owner/repo")
	}
	return nil
}

// NormalizeWatchPaths trims whitespace and drops empty path entries.
func NormalizeWatchPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		clean := strings.TrimSpace(p)
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out
}

// ValidateTriggerType validates and normalizes a service auto-deploy trigger type. "none" deploys only by hand.
func ValidateTriggerType(raw string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" {
		return "push", nil
	}
	if t != "push" && t != "tag" && t != "none" {
		return "", fmt.Errorf("invalid triggerType %q: must be 'push', 'tag' or 'none'", raw)
	}
	return t, nil
}

// CreateServiceParams specifies parameters for registering a new application or database service.
type CreateServiceParams struct {
	// Upstream is the address of an external service, already permitted by its node.
	Upstream         string
	ProjectID        string
	NodeID           string
	Name             string
	Slug             string
	Type             string
	Repository       string
	Branch           string
	Dockerfile       string
	ComposeFile      string
	Image            string
	Ports            []int32
	PortMappings     []ServicePortMapping
	Volumes          []ServiceVolume
	WatchPaths       []string
	TriggerType      string
	TagPattern       string
	Replicas         int64
	Domains          []string
	EnvironmentVars  map[string]string
	SecretEnv        map[string]bool // keys of EnvironmentVars to store encrypted
	PublishToHost    *bool
	DatabaseType     string
	DatabaseVersion  string
	ConnectionString string
	RegistryID       string
	CPULimit         *float64
	MemoryLimitMB    *int64
}

// UpdateServiceParams contains optional field pointers for modifying service settings,
// resource limits, autoscaling thresholds, or health probe configs.
type UpdateServiceParams struct {
	Name                    *string
	Repository              *string
	Branch                  *string
	CommitHash              *string
	Dockerfile              *string
	BuildCommand            *string
	ComposeFile             *string
	Image                   *string
	Replicas                *int64
	Ports                   *[]int32
	PublishToHost           *bool
	Volumes                 *[]ServiceVolume
	PortMappings            *[]ServicePortMapping
	WatchPaths              *[]string
	TriggerType             *string
	TagPattern              *string
	CPULimit                *float64
	MemoryLimitMB           *int64
	SwapLimitMB             *int64
	AutoRollbackEnabled     *bool
	AutoScalingEnabled      *bool
	AutoScalingMetric       *string
	TargetMemoryPercent     *float64
	ScaleDownCPUPercent     *float64
	CooldownSeconds         *int64
	MinReplicas             *int64
	MaxReplicas             *int64
	TargetCPUPercent        *float64
	MaintenanceMode         *bool
	HealthCheckPath         *string
	HealthCheckPort         *int32
	HealthCheckInterval     *int32
	HealthCheckTimeout      *int32
	HealthCheckRetries      *int32
	HealthCheckInitialDelay *int32
	RegistryID              *string
}

// fallbackVal returns the dereferenced pointer value if non-nil and non-zero, or fallback.
func fallbackVal[T comparable](ptr *T, fallback T) T {
	var zero T
	if ptr != nil && *ptr != zero {
		return *ptr
	}
	return fallback
}

// UpdateService updates service configuration attributes and metadata in database.
func (o *Orchestrator) UpdateService(ctx context.Context, id string, p UpdateServiceParams) (*db.Service, error) {
	srv, err := o.queries.GetServiceByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("service not found: %w", err)
	}

	publishToHost := srv.PublishToHost
	if p.PublishToHost != nil {
		if *p.PublishToHost {
			publishToHost = 1
		} else {
			publishToHost = 0
		}
	}

	var existingSwap int64
	_ = o.db.QueryRowContext(ctx, "SELECT swap_limit_mb FROM services WHERE id = ?", id).Scan(&existingSwap)

	swapLimit := existingSwap
	if p.SwapLimitMB != nil {
		swapLimit = *p.SwapLimitMB
	}

	cpuLimit := srv.CpuLimit
	if p.CPULimit != nil {
		cpuLimit = *p.CPULimit
	}
	memLimit := srv.MemoryLimitMb
	if p.MemoryLimitMB != nil {
		memLimit = *p.MemoryLimitMB
	}

	dockerfile := fallbackVal(p.Dockerfile, srv.Dockerfile)
	if p.Dockerfile != nil && NormalizeServiceType(srv.Type, srv.Image, srv.Repository, srv.ComposeFile) == "compose" {
		dockerfile = *p.Dockerfile
	}

	_, err = o.db.ExecContext(ctx, `
		UPDATE services SET
			name = ?,
			repository = ?,
			branch = ?,
			commit_hash = ?,
			dockerfile = ?,
			build_command = ?,
			image = ?,
			replicas = ?,
			publish_to_host = ?,
			cpu_limit = ?,
			memory_limit_mb = ?,
			swap_limit_mb = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		fallbackVal(p.Name, srv.Name),
		fallbackVal(p.Repository, srv.Repository),
		fallbackVal(p.Branch, srv.Branch),
		fallbackVal(p.CommitHash, srv.CommitHash),
		dockerfile,
		fallbackVal(p.BuildCommand, srv.BuildCommand),
		fallbackVal(p.Image, srv.Image),
		fallbackVal(p.Replicas, srv.Replicas),
		publishToHost,
		cpuLimit,
		memLimit,
		swapLimit,
		id,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update service: %w", err)
	}
	if err := o.ensureDeployKey(ctx, id, fallbackVal(p.Repository, srv.Repository)); err != nil {
		return nil, fmt.Errorf("create a deploy key: %w", err)
	}

	if p.AutoRollbackEnabled != nil {
		arVal := int64(0)
		if *p.AutoRollbackEnabled {
			arVal = 1
		}
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET auto_rollback_enabled = ? WHERE id = ?", arVal, id)
	}
	if p.AutoScalingEnabled != nil {
		asVal := int64(0)
		if *p.AutoScalingEnabled {
			asVal = 1
		}
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET auto_scaling_enabled = ? WHERE id = ?", asVal, id)
	}
	if p.AutoScalingMetric != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET auto_scaling_metric = ? WHERE id = ?", *p.AutoScalingMetric, id)
	}
	if p.TargetMemoryPercent != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET target_memory_percent = ? WHERE id = ?", *p.TargetMemoryPercent, id)
	}
	if p.ScaleDownCPUPercent != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET scale_down_cpu_percent = ? WHERE id = ?", *p.ScaleDownCPUPercent, id)
	}
	if p.CooldownSeconds != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET cooldown_seconds = ? WHERE id = ?", *p.CooldownSeconds, id)
	}
	if p.MinReplicas != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET min_replicas = ? WHERE id = ?", *p.MinReplicas, id)
	}
	if p.MaxReplicas != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET max_replicas = ? WHERE id = ?", *p.MaxReplicas, id)
	}
	if p.TargetCPUPercent != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET target_cpu_percent = ? WHERE id = ?", *p.TargetCPUPercent, id)
	}
	if p.MaintenanceMode != nil {
		mVal := int64(0)
		if *p.MaintenanceMode {
			mVal = 1
		}
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET maintenance_mode = ? WHERE id = ?", mVal, id)
	}
	if p.HealthCheckPath != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_path = ? WHERE id = ?", *p.HealthCheckPath, id)
	}
	if p.HealthCheckPort != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_port = ? WHERE id = ?", *p.HealthCheckPort, id)
	}
	if p.HealthCheckInterval != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_interval = ? WHERE id = ?", *p.HealthCheckInterval, id)
	}
	if p.HealthCheckTimeout != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_timeout = ? WHERE id = ?", *p.HealthCheckTimeout, id)
	}
	if p.HealthCheckRetries != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_retries = ? WHERE id = ?", *p.HealthCheckRetries, id)
	}
	if p.HealthCheckInitialDelay != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET health_check_initial_delay = ? WHERE id = ?", *p.HealthCheckInitialDelay, id)
	}
	if p.RegistryID != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET registry_id = ? WHERE id = ?", *p.RegistryID, id)
	}
	if p.Volumes != nil {
		vols := *p.Volumes
		if vols == nil {
			vols = []ServiceVolume{}
		}
		if b, err := json.Marshal(vols); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET volumes = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", string(b), id)
		}
	}
	if p.Ports != nil {
		b, err := json.Marshal(*p.Ports)
		if err != nil {
			return nil, err
		}
		if _, err := o.db.ExecContext(ctx, "UPDATE services SET ports = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", string(b), id); err != nil {
			return nil, fmt.Errorf("store the container port: %w", err)
		}
	}
	if p.PortMappings != nil {
		pms := *p.PortMappings
		if pms == nil {
			pms = []ServicePortMapping{}
		}
		if b, err := json.Marshal(pms); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET port_mappings = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", string(b), id)
		}
	}
	if p.ComposeFile != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET compose_file = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", *p.ComposeFile, id)
	}
	if p.WatchPaths != nil {
		wp := NormalizeWatchPaths(*p.WatchPaths)
		if b, err := json.Marshal(wp); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET watch_paths = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", string(b), id)
		}
	}
	if p.TriggerType != nil {
		if tt, err := ValidateTriggerType(*p.TriggerType); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET trigger_type = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", tt, id)
		}
	}
	if p.TagPattern != nil {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET tag_pattern = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", strings.TrimSpace(*p.TagPattern), id)
	}

	updated, err := o.queries.GetServiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

const defaultDockerfile = "Dockerfile"

// EffectiveDockerfile returns the dockerfile field as the agent should read it. For a compose
// service the field is the compose file path and empty means auto-detect, so the "Dockerfile"
// default that compose services were created with is treated as unset.
func EffectiveDockerfile(s db.Service) string {
	if s.Dockerfile == defaultDockerfile && NormalizeServiceType(s.Type, s.Image, s.Repository, s.ComposeFile) == "compose" {
		return ""
	}
	return s.Dockerfile
}

// NormalizeServiceType normalizes generic service types ("", "app", "docker", "dockerfile")
// based on deployment source so image-only workloads report "image" and compose stacks report "compose".
func NormalizeServiceType(rawType, image, repository, composeFile string) string {
	t := strings.ToLower(strings.TrimSpace(rawType))
	if t == "docker-compose" || t == "docker_compose" {
		// The names of the console and of older API docs; the server calls it "compose".
		return "compose"
	}
	if t == "database" {
		return "database"
	}
	hasCompose := strings.TrimSpace(composeFile) != ""
	hasImage := strings.TrimSpace(image) != ""
	hasRepo := strings.TrimSpace(repository) != ""
	if t == "" || t == "app" || t == "docker" || t == "dockerfile" {
		if hasCompose {
			return "compose"
		}
		if hasImage && !hasRepo {
			return "image"
		}
		if t == "" {
			return "app"
		}
		return t
	}
	return t
}

// ErrUnknownDatabaseType means Tako has no image for the type of a new database.
var ErrUnknownDatabaseType = errors.New("unknown databaseType")

// ErrDomainTaken means a domain already belongs to a service.
var ErrDomainTaken = errors.New("domain already exists")

// createServiceDomains attaches the domains a new service is created with, the first as its primary.
func (o *Orchestrator) createServiceDomains(ctx context.Context, srv db.Service, domains []string) error {
	if len(domains) == 0 {
		return nil
	}
	// A Compose stack has no container named after the service: the route needs the compose service
	// that answers.
	target, err := ResolveDomainTarget(srv, "")
	if err != nil {
		return err
	}
	port := defaultDomainPort(srv, target)
	for i, domain := range domains {
		params := db.CreateServiceDomainParams{
			TargetService:   target,
			ID:              "dom-" + randomHex(8),
			ServiceID:       srv.ID,
			Domain:          domain,
			Port:            port,
			Path:            "/",
			CertificateType: "letsencrypt",
		}
		if i == 0 {
			params.IsPrimary = 1
		}
		if WhyNoCertificate(domain) == "" {
			params.Ssl = 1
		}
		if _, err := o.queries.CreateServiceDomain(ctx, params); err != nil {
			if strings.Contains(err.Error(), "UNIQUE constraint failed: service_domains.domain") {
				return fmt.Errorf("%w: %s", ErrDomainTaken, domain)
			}
			return fmt.Errorf("store domain %s: %w", domain, err)
		}
	}
	return nil
}

// CreateService registers a service with its domains and environment variables. It deploys nothing.
func (o *Orchestrator) CreateService(ctx context.Context, p CreateServiceParams) (*db.Service, error) {
	if p.ProjectID == "" {
		p.ProjectID = "default"
	}

	// Ensure the project exists to avoid foreign key errors
	if _, err := o.queries.GetProjectByID(ctx, p.ProjectID); err != nil {
		_, _ = o.queries.CreateProject(ctx, db.CreateProjectParams{
			ID:          p.ProjectID,
			Name:        "Project " + p.ProjectID,
			Slug:        "proj-" + p.ProjectID,
			Description: "Auto-created project",
			Environment: "production",
			Status:      "healthy",
			Tags:        "[]",
		})
	}

	// Ensure NodeID is populated if empty
	if p.NodeID == "" {
		if nodes, err := o.queries.ListNodes(ctx); err == nil && len(nodes) > 0 {
			p.NodeID = nodes[0].ID
			if i := slices.IndexFunc(nodes, func(n db.Node) bool { return n.Draining == 0 }); i >= 0 {
				p.NodeID = nodes[i].ID
			}
		} else {
			p.NodeID = "node-control"
		}
	}

	// A node that is not registered is an error, except the implicit control node of a fresh install.
	if _, err := o.queries.GetNodeByID(ctx, p.NodeID); err != nil {
		if p.NodeID != "node-control" {
			return nil, fmt.Errorf("%w: %s", ErrNodeNotFound, p.NodeID)
		}
		_, _ = o.queries.CreateNode(ctx, db.CreateNodeParams{
			ID:        p.NodeID,
			Name:      p.NodeID,
			Role:      "leader",
			IpAddress: "127.0.0.1",
			Status:    "ready",
		})
	}
	if err := o.refuseDraining(ctx, p.NodeID); err != nil {
		return nil, err
	}

	serviceID := "srv-" + randomHex(8)
	if p.Slug == "" {
		p.Slug = strings.ToLower(p.Name)
		p.Slug = strings.ReplaceAll(p.Slug, " ", "-")
		if p.Slug == "" {
			p.Slug = "srv-" + randomHex(4)
		}
	}
	o.moveMu.Lock() // no move or other create may take the name meanwhile
	defer o.moveMu.Unlock()
	if taken, err := o.slugTaken(ctx, p.NodeID, p.Slug, ""); err != nil {
		return nil, err
	} else if taken != "" {
		return nil, fmt.Errorf("%w: %s", ErrSlugTaken, taken)
	}
	p.Type = NormalizeServiceType(p.Type, p.Image, p.Repository, p.ComposeFile)
	if p.Branch == "" {
		p.Branch = "main"
	}
	if p.Dockerfile == "" && p.Type != "compose" {
		p.Dockerfile = defaultDockerfile
	}

	// 1-Click Database Provisioning Defaults
	if p.Type == "database" {
		if p.DatabaseVersion == "" {
			p.DatabaseVersion = "latest"
		}
		if p.EnvironmentVars == nil {
			p.EnvironmentVars = make(map[string]string)
		}

		cleanDBName := strings.ReplaceAll(p.Slug, "-", "_")
		if cleanDBName == "" {
			cleanDBName = "tako_db"
		}
		defaultPass := randomHex(10)

		switch strings.ToLower(p.DatabaseType) {
		case "postgresql", "postgres":
			p.DatabaseType = "postgresql"
			if p.Image == "" {
				p.Image = "postgres:" + p.DatabaseVersion
			}
			if len(p.Ports) == 0 {
				p.Ports = []int32{5432}
			}
			if _, ok := p.EnvironmentVars["POSTGRES_DB"]; !ok {
				p.EnvironmentVars["POSTGRES_DB"] = cleanDBName
			}
			if _, ok := p.EnvironmentVars["POSTGRES_USER"]; !ok {
				p.EnvironmentVars["POSTGRES_USER"] = "tako"
			}
			if _, ok := p.EnvironmentVars["POSTGRES_PASSWORD"]; !ok {
				p.EnvironmentVars["POSTGRES_PASSWORD"] = defaultPass
			}
			if p.ConnectionString == "" {
				p.ConnectionString = databaseURL("postgresql", p.EnvironmentVars["POSTGRES_USER"], p.EnvironmentVars["POSTGRES_PASSWORD"], p.Ports[0], p.EnvironmentVars["POSTGRES_DB"])
			}

		case "mysql":
			p.DatabaseType = "mysql"
			if p.Image == "" {
				p.Image = "mysql:" + p.DatabaseVersion
			}
			if len(p.Ports) == 0 {
				p.Ports = []int32{3306}
			}
			if _, ok := p.EnvironmentVars["MYSQL_DATABASE"]; !ok {
				p.EnvironmentVars["MYSQL_DATABASE"] = cleanDBName
			}
			if _, ok := p.EnvironmentVars["MYSQL_USER"]; !ok {
				p.EnvironmentVars["MYSQL_USER"] = "tako"
			}
			if _, ok := p.EnvironmentVars["MYSQL_PASSWORD"]; !ok {
				p.EnvironmentVars["MYSQL_PASSWORD"] = defaultPass
			}
			if _, ok := p.EnvironmentVars["MYSQL_ROOT_PASSWORD"]; !ok {
				p.EnvironmentVars["MYSQL_ROOT_PASSWORD"] = defaultPass
			}
			if p.ConnectionString == "" {
				p.ConnectionString = databaseURL("mysql", p.EnvironmentVars["MYSQL_USER"], p.EnvironmentVars["MYSQL_PASSWORD"], p.Ports[0], p.EnvironmentVars["MYSQL_DATABASE"])
			}

		case "redis":
			p.DatabaseType = "redis"
			if p.Image == "" {
				p.Image = "redis:" + p.DatabaseVersion
			}
			if len(p.Ports) == 0 {
				p.Ports = []int32{6379}
			}
			if pass, ok := p.EnvironmentVars["REDIS_PASSWORD"]; !ok || strings.TrimSpace(pass) == "" {
				p.EnvironmentVars["REDIS_PASSWORD"] = randomHex(16)
			}
			if p.ConnectionString == "" {
				p.ConnectionString = databaseURL("redis", "default", p.EnvironmentVars["REDIS_PASSWORD"], p.Ports[0], "")
			}

		case "mongodb", "mongo":
			p.DatabaseType = "mongodb"
			if p.Image == "" {
				p.Image = "mongo:" + p.DatabaseVersion
			}
			if len(p.Ports) == 0 {
				p.Ports = []int32{27017}
			}
			if _, ok := p.EnvironmentVars["MONGO_INITDB_ROOT_USERNAME"]; !ok {
				p.EnvironmentVars["MONGO_INITDB_ROOT_USERNAME"] = "tako"
			}
			if _, ok := p.EnvironmentVars["MONGO_INITDB_ROOT_PASSWORD"]; !ok {
				p.EnvironmentVars["MONGO_INITDB_ROOT_PASSWORD"] = defaultPass
			}
			if _, ok := p.EnvironmentVars["MONGO_INITDB_DATABASE"]; !ok {
				p.EnvironmentVars["MONGO_INITDB_DATABASE"] = cleanDBName
			}
			if p.ConnectionString == "" {
				p.ConnectionString = databaseURL("mongodb", p.EnvironmentVars["MONGO_INITDB_ROOT_USERNAME"], p.EnvironmentVars["MONGO_INITDB_ROOT_PASSWORD"], p.Ports[0], p.EnvironmentVars["MONGO_INITDB_DATABASE"]) + "?authSource=admin"
			}

		default:
			if p.DatabaseType != "" && p.Image == "" && p.Repository == "" && p.ComposeFile == "" {
				return nil, fmt.Errorf("%w: %q. Use postgresql, mysql, redis or mongodb, or set the image and ports of the database yourself", ErrUnknownDatabaseType, p.DatabaseType)
			}
		}
	}

	portsJSON, _ := json.Marshal(p.Ports)

	publishToHostVal := int64(1)
	if p.PublishToHost != nil {
		if !*p.PublishToHost {
			publishToHostVal = 0
		}
	} else if p.Type == "database" || len(p.Domains) > 0 {
		publishToHostVal = 0
	}

	cpuLimit := 1.0
	if p.CPULimit != nil {
		cpuLimit = *p.CPULimit
	}
	memLimit := int64(512)
	if p.MemoryLimitMB != nil {
		memLimit = *p.MemoryLimitMB
	}

	if p.Type == "compose" {
		cpuLimit, memLimit = 0, 0 // a stack limits its containers in its own file
	}

	replicas := p.Replicas
	if replicas <= 0 {
		replicas = 1
	}

	status := StatusNotDeployed
	if p.Type == TypeExternal {
		status, cpuLimit, memLimit, publishToHostVal = "healthy", 0, 0, 0
	}
	srv, err := o.queries.CreateService(ctx, db.CreateServiceParams{
		ID:               serviceID,
		ProjectID:        p.ProjectID,
		NodeID:           p.NodeID,
		Name:             p.Name,
		Slug:             p.Slug,
		Type:             p.Type,
		Status:           status,
		Repository:       p.Repository,
		Branch:           p.Branch,
		Dockerfile:       p.Dockerfile,
		Image:            p.Image,
		Ports:            string(portsJSON),
		Replicas:         replicas,
		CpuLimit:         cpuLimit,
		MemoryLimitMb:    memLimit,
		CommitHash:       "",
		BuildCommand:     "",
		ComposeFile:      p.ComposeFile,
		DatabaseType:     p.DatabaseType,
		DatabaseVersion:  p.DatabaseVersion,
		ConnectionString: p.ConnectionString,
		PublishToHost:    publishToHostVal,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create service: %w", err)
	}

	if p.Type == TypeExternal {
		if _, err := o.db.ExecContext(ctx, "INSERT INTO service_upstreams (service_id, url) VALUES (?, ?)", serviceID, p.Upstream); err != nil {
			return nil, errors.Join(err, o.queries.DeleteService(context.WithoutCancel(ctx), serviceID))
		}
	}

	if err := o.ensureDeployKey(ctx, serviceID, p.Repository); err != nil {
		return nil, errors.Join(fmt.Errorf("create a deploy key: %w", err), o.queries.DeleteService(context.WithoutCancel(ctx), serviceID))
	}

	// Insert domains (skip for databases)
	if p.Type != "database" {
		if err := o.createServiceDomains(ctx, srv, p.Domains); err != nil {
			if delErr := o.queries.DeleteService(context.WithoutCancel(ctx), serviceID); delErr != nil {
				return nil, fmt.Errorf("%w; the service %s could not be removed again: %v", err, p.Name, delErr)
			}
			return nil, err
		}
	}

	// Insert env vars (encrypt password/secret credentials at rest)
	for k, v := range p.EnvironmentVars {
		upper := strings.ToUpper(k)
		isSecret := int64(0)
		valToStore := v
		if p.SecretEnv[k] || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "SECRET") {
			isSecret = 1
			enc, encErr := security.Encrypt(v)
			if encErr != nil {
				_ = o.queries.DeleteService(ctx, serviceID)
				return nil, fmt.Errorf("encrypt %s: %w", k, encErr)
			}
			valToStore = enc
		}
		_, envErr := o.queries.CreateServiceEnvVar(ctx, db.CreateServiceEnvVarParams{
			ID:        "env-" + randomHex(8),
			ServiceID: serviceID,
			Key:       k,
			Value:     valToStore,
			IsSecret:  isSecret,
		})
		if envErr != nil {
			_ = o.queries.DeleteService(ctx, serviceID)
			return nil, fmt.Errorf("store %s: %w", k, envErr)
		}
	}

	if p.RegistryID != "" {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET registry_id = ? WHERE id = ?", p.RegistryID, serviceID)
		srv.RegistryID = p.RegistryID
	}
	if len(p.Volumes) > 0 {
		if b, err := json.Marshal(p.Volumes); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET volumes = ? WHERE id = ?", string(b), serviceID)
			srv.Volumes = string(b)
		}
	}
	if len(p.PortMappings) > 0 {
		if b, err := json.Marshal(p.PortMappings); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET port_mappings = ? WHERE id = ?", string(b), serviceID)
			srv.PortMappings = string(b)
		}
	}
	watchPaths := NormalizeWatchPaths(p.WatchPaths)
	if len(watchPaths) > 0 {
		if b, err := json.Marshal(watchPaths); err == nil {
			_, _ = o.db.ExecContext(ctx, "UPDATE services SET watch_paths = ? WHERE id = ?", string(b), serviceID)
			srv.WatchPaths = string(b)
		}
	}
	triggerType, ttErr := ValidateTriggerType(p.TriggerType)
	if ttErr != nil {
		triggerType = "push"
	}
	tagPattern := strings.TrimSpace(p.TagPattern)
	if triggerType != "push" || tagPattern != "" {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET trigger_type = ?, tag_pattern = ? WHERE id = ?", triggerType, tagPattern, serviceID)
		srv.TriggerType = triggerType
		srv.TagPattern = tagPattern
	}

	_, _ = o.RecordAudit(ctx, AuditLogInput{
		Action:     "create_service",
		TargetType: "service",
		TargetID:   srv.ID,
		TargetName: srv.Name,
		Metadata: map[string]interface{}{
			"projectId": srv.ProjectID,
			"nodeId":    srv.NodeID,
			"type":      srv.Type,
			"image":     srv.Image,
		},
	})

	return &srv, nil
}

// ServiceRouteSyncPayload is sent to a node agent via ContainerAction ("sync-routes:<json>")
// to update Traefik dynamic routing in place without restarting containers or redeploying.
type ServiceRouteSyncPayload struct {
	ServiceName string   `json:"serviceName"`
	Domains     []string `json:"domains"`
	TargetPort  int      `json:"targetPort"`
	// Upstream is where an external service runs. It replaces TargetPort on the agent.
	Upstream        string `json:"upstream,omitempty"`
	EnableTLS       bool   `json:"enableTls"`
	MaintenanceMode bool   `json:"maintenanceMode,omitempty"`
	HealthCheckPath string `json:"healthCheckPath,omitempty"`
	// Routes is set for Compose services and replaces Domains/TargetPort on the agent.
	Routes []ComposeRoute `json:"routes,omitempty"`
	// PathRoutes are domains restricted to a path prefix; they are not in Domains.
	PathRoutes []PathRoute `json:"pathRoutes,omitempty"`
	// Hosts holds what single domains set apart from TargetPort and EnableTLS.
	Hosts map[string]HostRoute `json:"hosts,omitempty"`
	// Auth maps hosts to basic auth credentials; "*" covers the hosts Tako adds itself.
	Auth      map[string][]string `json:"auth,omitempty"`
	RateLimit RateLimit           `json:"rateLimit,omitzero"`
}

// SyncServiceRoutes pushes the service's current domains and maintenance state directly to the
// node's Traefik dynamic config without creating a deployment or restarting running containers.
func (o *Orchestrator) SyncServiceRoutes(ctx context.Context, serviceID string) error {
	srv, err := o.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("service not found: %w", err)
	}
	if srv.Type == "database" {
		return nil
	}
	if o.upstreamRefused(srv.ID) {
		return o.RemoveServiceRoutes(ctx, srv.ID)
	}
	o.refreshIconIfDomainChanged(ctx, srv.ID)

	domainsDB, err := o.queries.ListServiceDomains(ctx, srv.ID)
	if err != nil {
		return fmt.Errorf("reading the domains failed: %w", err)
	}
	domainList, pathRoutes, hosts := routesOf(srv, domainsDB)
	enableTLS := slices.ContainsFunc(domainsDB, func(d db.ServiceDomain) bool {
		host := strings.TrimSpace(d.Domain)
		return d.Ssl != 0 && !strings.HasSuffix(host, ".sslip.io") && !strings.HasSuffix(host, ".nip.io")
	})

	// Include canonical sslip.io domain for non-database services
	canonicalDomain := o.canonicalDomain(ctx, srv)
	hasCanonical := false
	for _, d := range domainList {
		if d == canonicalDomain {
			hasCanonical = true
			break
		}
	}
	if !hasCanonical {
		domainList = append(domainList, canonicalDomain)
	}

	// The same port a deploy uses.
	targetPort := 80
	var ports []int32
	_ = json.Unmarshal([]byte(srv.Ports), &ports)
	if len(ports) > 0 && ports[0] > 0 {
		targetPort = int(ports[0])
	}

	auth, err := o.serviceDomainAuth(ctx, srv, domainsDB)
	if err != nil {
		return err
	}
	limit, err := o.RateLimit(ctx, srv.ID)
	if err != nil {
		return fmt.Errorf("reading the rate limit failed: %w", err)
	}
	upstream, err := o.Upstream(ctx, srv.ID)
	if err != nil {
		return fmt.Errorf("reading the address failed: %w", err)
	}
	payload := ServiceRouteSyncPayload{
		Upstream:        upstream,
		Auth:            auth,
		RateLimit:       limit,
		ServiceName:     srv.Slug,
		Domains:         domainList,
		PathRoutes:      pathRoutes,
		Hosts:           hosts,
		TargetPort:      targetPort,
		EnableTLS:       enableTLS,
		MaintenanceMode: srv.MaintenanceMode != 0,
		HealthCheckPath: srv.HealthCheckPath,
	}
	routes, err := BuildComposeRoutes(srv, domainsDB, []string{canonicalDomain})
	if err != nil {
		return err
	}
	if routes != nil {
		payload.Routes = routes
		payload.HealthCheckPath = ""
	}
	return o.sendRoutes(ctx, srv, payload)
}

// canonicalDomain is the sslip.io name that every web service has, whatever its own domains are.
func (o *Orchestrator) canonicalDomain(ctx context.Context, srv db.Service) string {
	node, err := o.queries.GetNodeByID(ctx, srv.NodeID)
	nodeIP := "127.0.0.1"
	if err == nil {
		if node.PublicIp != "" {
			nodeIP = node.PublicIp
		} else if node.IpAddress != "" {
			nodeIP = node.IpAddress
		}
	}
	cleanIP := strings.Split(nodeIP, ":")[0]
	return fmt.Sprintf("%s-%s.sslip.io", srv.Slug, strings.ReplaceAll(cleanIP, ".", "-"))
}

// RecordSkippedDeployment persists a skipped deployment record when a webhook push does not match watch paths.
func (o *Orchestrator) RecordSkippedDeployment(ctx context.Context, serviceID, branch, commitHash, commitMsg, author, reason string) (*db.Deployment, error) {
	now := time.Now().UTC()
	nowStr := formatStepTime(now)
	depID := "dep-" + randomHex(8)
	if strings.TrimSpace(commitMsg) == "" {
		commitMsg = "Webhook push skipped"
	}
	if strings.TrimSpace(author) == "" {
		author = "github-webhook"
	}
	steps := []DeploymentStepJSON{
		{
			Name:       "Skipped",
			Status:     "skipped",
			StartedAt:  nowStr,
			FinishedAt: nowStr,
			DurationMS: 0,
			Logs:       []string{reason},
		},
	}
	stepsJSON, _ := json.Marshal(steps)
	logLine := fmt.Sprintf("[%s] %s\n", now.Format("15:04:05"), reason)

	dep, err := o.queries.CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            depID,
		ServiceID:     serviceID,
		CommitHash:    commitHash,
		CommitMessage: commitMsg,
		Branch:        branch,
		Author:        author,
		Status:        "skipped",
		Steps:         string(stepsJSON),
		Logs:          logLine,
		Url:           "",
	})
	if err != nil {
		return nil, err
	}
	_ = o.endDeployment(ctx, serviceID, db.UpdateDeploymentStatusParams{
		ID:         depID,
		Status:     "skipped",
		DurationMs: 0,
		FinishedAt: sql.NullTime{Time: now, Valid: true},
		Steps:      string(stepsJSON),
		Logs:       logLine,
		Url:        "",
	})
	dep.FinishedAt = sql.NullTime{Time: now, Valid: true}
	return &dep, nil
}

// TriggerDeploy initiates a new deployment pipeline for a given service.
func (o *Orchestrator) TriggerDeploy(ctx context.Context, serviceID string) (*db.Deployment, error) {
	return o.TriggerDeployWithParams(ctx, serviceID, "", "")
}

// TriggerDeployWithParams initiates a new deployment pipeline with optional branch and commitHash overrides.
func (o *Orchestrator) TriggerDeployWithParams(ctx context.Context, serviceID, branch, commitHash string) (*db.Deployment, error) {
	return o.triggerDeploy(ctx, serviceID, branch, commitHash, nil)
}

func (o *Orchestrator) triggerDeploy(ctx context.Context, serviceID, branch, commitHash string, onStart func()) (*db.Deployment, error) {
	return o.triggerDeployAs(ctx, serviceID, branch, commitHash, "manual", "Manual deployment trigger", onStart)
}

// TriggerPushDeploy deploys what a webhook reported. A later push takes its place while it waits.
func (o *Orchestrator) TriggerPushDeploy(ctx context.Context, serviceID, ref, commitHash string) (*db.Deployment, error) {
	return o.triggerDeployAs(ctx, serviceID, ref, commitHash, pushTrigger, "Push to "+ref, nil)
}

// triggerDeployAs is triggerDeploy with the deployment's trigger and commit message set by the caller.
func (o *Orchestrator) triggerDeployAs(ctx context.Context, serviceID, branch, commitHash, trigger, message string, onStart func()) (*db.Deployment, error) {
	srv, err := o.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		return nil, fmt.Errorf("service not found: %w", err)
	}
	if err := o.refuseDraining(ctx, srv.NodeID); err != nil {
		return nil, err
	}

	targetBranch := srv.Branch
	if branch != "" {
		targetBranch = branch
	}

	targetCommit := commitHash
	if targetCommit != "" {
		_, _ = o.db.ExecContext(ctx, "UPDATE services SET commit_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", targetCommit, srv.ID)
	} else if srv.Repository != "" {
		// When deploying a Git repo without a pinned commit, leave targetCommit empty
		// so agent git clone pulls the latest HEAD of targetBranch instead of reusing old image cache!
		targetCommit = ""
	} else {
		targetCommit = srv.CommitHash
	}
	srv.Branch = targetBranch // this deploy only; the service keeps its configured branch
	return o.createDeployment(ctx, srv, deployOptions{commit: targetCommit, trigger: trigger, message: message, onStart: onStart})
}

type deployOptions struct {
	commit, trigger, message string
	moveTo                   string // the node to deploy to when it is not the service's own
	onStart                  func()
}

// createDeployment records a deployment of srv as it is given and starts its pipeline.
func (o *Orchestrator) createDeployment(ctx context.Context, srv db.Service, opts deployOptions) (*db.Deployment, error) {
	if srv.Type == TypeExternal {
		return nil, ErrExternal
	}
	depID := "dep-" + randomHex(8)
	initialSteps := []DeploymentStepJSON{
		{Name: "Queued", Status: "running", StartedAt: formatStepTime(time.Now().UTC())},
	}
	stepsJSON, _ := json.Marshal(initialSteps)

	if opts.moveTo != "" {
		srv.NodeID = opts.moveTo
	}
	previewDomain, previewURL := o.previewAddress(ctx, srv, opts.commit, depID)

	dep, err := o.queries.CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            depID,
		ServiceID:     srv.ID,
		CommitHash:    opts.commit,
		CommitMessage: opts.message,
		Branch:        srv.Branch,
		Author:        "system",
		Status:        "queued",
		Steps:         string(stepsJSON),
		Logs:          fmt.Sprintf("[%s] Deployment queued for service %s\n", time.Now().Format("15:04:05"), srv.Name),
		Url:           previewURL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create deployment record: %w", err)
	}
	if srv.Status == StatusNotDeployed {
		o.RequestPlaceholderSync(srv.NodeID)
	}

	_, _ = o.RecordAudit(ctx, AuditLogInput{
		Action:     "deploy_service",
		TargetType: "service",
		TargetID:   srv.ID,
		TargetName: srv.Name,
		Metadata: map[string]interface{}{
			"deploymentId": depID,
			"commitHash":   opts.commit,
		},
	})

	// Run deployment pipeline asynchronously with updated service object
	srv.CommitHash = opts.commit
	_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET config_snapshot = ?, trigger = ?, move_to = ? WHERE id = ?", o.marshalDeploymentConfigSnapshot(ctx, srv), opts.trigger, opts.moveTo, depID)
	o.startPipeline(srv, depID, previewDomain, previewURL, opts.onStart)

	return &dep, nil
}

// previewAddress returns the address a deployment of srv is reachable at on the service's node.
func (o *Orchestrator) previewAddress(ctx context.Context, srv db.Service, commit, depID string) (domain, url string) {
	if srv.Type == "database" {
		return "", ""
	}
	nodeIP := "127.0.0.1"
	if node, err := o.queries.GetNodeByID(ctx, srv.NodeID); err == nil {
		if node.PublicIp != "" {
			nodeIP = node.PublicIp
		} else if node.IpAddress != "" {
			nodeIP = node.IpAddress
		}
	}
	return buildPreviewURL(srv.Slug, commit, depID, nodeIP)
}

func (o *Orchestrator) runDeploymentPipeline(srv db.Service, depID, previewDomain, previewURL string) {
	bgCtx := context.Background()
	pipeCtx, pipeCancel := context.WithCancel(bgCtx)
	defer pipeCancel()

	if !o.deployQ.registerActive(depID, pipeCancel) {
		o.deployQ.unregisterActive(depID)
		return
	}
	defer o.deployQ.unregisterActive(depID)

	// markError records that the service itself is broken. A move that fails breaks nothing: the
	// service still runs on its old node.
	moveTo := o.moveTarget(bgCtx, depID)
	markError := func() {
		if moveTo != "" {
			return
		}
		_ = o.queries.UpdateServiceStatus(bgCtx, db.UpdateServiceStatusParams{
			ID:     srv.ID,
			Status: "error",
		})
		o.bus.Publish(events.Event{
			Type:    events.EventServiceUpdated,
			Payload: map[string]any{"service_id": srv.ID, "status": "error"},
		})
	}
	// markErrorUnlessServing is for a failure that did not touch the running version: the service
	// stays as it was, unless it never ran.
	markErrorUnlessServing := func() {
		if !o.hasOtherLive(bgCtx, srv.ID, depID) {
			markError()
		}
	}
	if moveTo != "" {
		defer o.abandonMove(bgCtx, srv, depID, moveTo) // does nothing once the move is complete
	} else if cur, err := o.queries.GetServiceByID(bgCtx, srv.ID); err == nil && cur.NodeID != srv.NodeID {
		// The service moved while this deployment waited in the queue.
		srv.NodeID = cur.NodeID
		previewDomain, previewURL = o.previewAddress(bgCtx, srv, srv.CommitHash, depID)
		_, _ = o.db.ExecContext(bgCtx, "UPDATE deployments SET url = ? WHERE id = ?", previewURL, depID)
	}
	var depTrigger string
	_ = o.db.QueryRowContext(bgCtx, "SELECT trigger FROM deployments WHERE id = ?", depID).Scan(&depTrigger)
	scaling := depTrigger == "autoscale" || depTrigger == "scale"
	if scaling {
		// Another revision may have gone live, and the count may have changed, while this one waited.
		if cur, err := o.queries.GetServiceByID(bgCtx, srv.ID); err == nil {
			srv.Replicas = cur.Replicas
		}
		if commit := o.liveCommit(bgCtx, srv); commit != srv.CommitHash {
			srv.CommitHash = commit
			previewDomain, previewURL = o.previewAddress(bgCtx, srv, commit, depID)
			_, _ = o.db.ExecContext(bgCtx, "UPDATE deployments SET commit_hash = ?, url = ? WHERE id = ?", commit, previewURL, depID)
		}
	}

	// Check if active agent is connected for this node
	sess := o.GetAgentSession(srv.NodeID)
	if sess != nil {
		// Gather domains
		domainsDB, domainsErr := o.queries.ListServiceDomains(bgCtx, srv.ID)
		domainList, pathRoutes, hosts := routesOf(srv, domainsDB)
		ownDomains := len(domainList)

		// Compute node IP & canonical domain (e.g. tako-demo-hello-43-156-243-241.sslip.io)
		if srv.Type != "database" {
			node, errNode := o.queries.GetNodeByID(bgCtx, srv.NodeID)
			nodeIP := "127.0.0.1"
			if errNode == nil {
				if node.PublicIp != "" {
					nodeIP = node.PublicIp
				} else if node.IpAddress != "" {
					nodeIP = node.IpAddress
				}
			}
			cleanIP := "127.0.0.1"
			if nodeIP != "" {
				cleanIP = strings.Split(nodeIP, ":")[0]
			}
			dashedIP := strings.ReplaceAll(cleanIP, ".", "-")
			canonicalDomain := fmt.Sprintf("%s-%s.sslip.io", srv.Slug, dashedIP)
			domainList = append(domainList, canonicalDomain)

			if previewDomain != "" && previewDomain != canonicalDomain {
				domainList = append(domainList, previewDomain)
			}
		}

		// Gather env vars
		envMap := make(map[string]string)
		// 1. Inherit project shared env vars
		if projEnvs, err := o.queries.ListProjectEnvVars(bgCtx, srv.ProjectID); err == nil {
			for _, pev := range projEnvs {
				decrypted, _ := security.Decrypt(pev.Value)
				envMap[pev.Key] = decrypted
			}
		}
		// 2. Service env vars take precedence
		envDB, _ := o.queries.ListServiceEnvVars(bgCtx, srv.ID)
		for _, ev := range envDB {
			decrypted, _ := security.Decrypt(ev.Value)
			envMap[ev.Key] = decrypted
		}
		// The agent takes mounts and Compose files from _TAKO_ variables. Only the server sets them.
		maps.DeleteFunc(envMap, func(key, _ string) bool { return strings.HasPrefix(key, "_TAKO_") })
		if _, hasRetention := envMap["TAKO_PREVIEW_RETENTION"]; !hasRetention {
			if setting, err := o.queries.GetSetting(bgCtx, "preview_retention"); err == nil && setting.Value != "" {
				envMap["TAKO_PREVIEW_RETENTION"] = setting.Value
			} else {
				envMap["TAKO_PREVIEW_RETENTION"] = "2"
			}
		}

		// Ports
		var ports []int32
		_ = json.Unmarshal([]byte(srv.Ports), &ports)

		// Preserve the original Queued StartedAt timestamp from deployment creation.
		pipelineStart := time.Now().UTC()
		queuedStartedStr := formatStepTime(pipelineStart)
		queuedDuration := int64(0)
		if existingDep, err := o.queries.GetDeploymentByID(bgCtx, depID); err == nil {
			var existingSteps []DeploymentStepJSON
			if err := json.Unmarshal([]byte(existingDep.Steps), &existingSteps); err == nil {
				for _, st := range existingSteps {
					if st.Name == "Queued" && st.StartedAt != "" {
						queuedStartedStr = st.StartedAt
						break
					}
				}
			} else if !existingDep.StartedAt.IsZero() {
				queuedStartedStr = formatStepTime(existingDep.StartedAt)
			}
			if qs, err := parseStepTime(queuedStartedStr); err == nil {
				if d := pipelineStart.Sub(qs).Milliseconds(); d >= 0 {
					queuedDuration = d
				}
			}
		}

		var stepsMu sync.Mutex
		shownStatus := "queued"
		stepsState := []DeploymentStepJSON{
			{
				Name:       "Queued",
				Status:     "success",
				StartedAt:  queuedStartedStr,
				FinishedAt: formatStepTime(pipelineStart),
				DurationMS: queuedDuration,
			},
		}

		var touched atomic.Bool // the running version may have changed
		fail := func(reason string) {
			stepsMu.Lock()
			steps := slices.Clone(stepsState)
			stepsMu.Unlock()
			o.failDeployment(bgCtx, depID, reason, steps)
			if touched.Load() {
				markError()
			} else {
				markErrorUnlessServing()
			}
		}
		if domainsErr != nil {
			fail("Reading the domains failed: " + domainsErr.Error())
			return
		}
		if err := o.fuguBeforeDeploy(bgCtx, srv); err != nil {
			fail("Fugu cannot protect this service on its node: " + err.Error())
			return
		}
		// A service from before the API checked this can still have a path on the node.
		if err := ValidateRepository(srv.Repository); err != nil {
			fail(err.Error())
			return
		}

		doneCh := make(chan struct{})
		var doneOnce sync.Once
		var replaced atomic.Bool // the deployment ended early, but its containers run

		sess.RegisterDeployLogCallback(depID, func(chunk *takov1.DeployLogChunk) {
			if chunk.GetContainersReplaced() {
				replaced.Store(true)
			}
			if o.deployQ.isCancelled(depID) || pipeCtx.Err() != nil {
				if chunk.Step == "Live" { // it was past the point where the agent still stops
					replaced.Store(true)
				}
				if chunk.Step == "Live" || chunk.IsError {
					doneOnce.Do(func() { close(doneCh) })
				}
				return
			}
			now := time.Now().UTC()
			nowStr := formatStepTime(now)
			logMsg := fmt.Sprintf("[%s] [%s] %s\n", now.Format("15:04:05"), chunk.Step, chunk.Message)
			status := "building"
			if chunk.Step == "Deploy" || chunk.Step == "Health check" {
				status = "deploying"
			} else if chunk.Step == "Live" {
				status = "live"
			} else if chunk.IsError {
				status = "failed"
			}

			// Automatically update deployment and service commit metadata when reported by agent
			if chunk.Step == "Clone" && strings.HasPrefix(chunk.Message, "HEAD commit ") {
				parts := strings.TrimPrefix(chunk.Message, "HEAD commit ")
				hashAndRest := strings.SplitN(parts, ": ", 2)
				if len(hashAndRest) > 0 {
					extractedHash := strings.TrimSpace(hashAndRest[0])
					if len(extractedHash) >= 7 {
						extractedMsg := "Manual deployment trigger"
						extractedAuthor := "system"
						if len(hashAndRest) == 2 {
							rest := hashAndRest[1]
							if idx := strings.LastIndex(rest, " (by "); idx != -1 {
								extractedMsg = strings.TrimSpace(rest[:idx])
								extractedAuthor = strings.TrimSuffix(strings.TrimSpace(rest[idx+5:]), ")")
							} else {
								extractedMsg = strings.TrimSpace(rest)
							}
						}
						_, _ = o.db.ExecContext(bgCtx, "UPDATE deployments SET commit_hash = ?, commit_message = ?, author = ? WHERE id = ?", extractedHash, extractedMsg, extractedAuthor, depID)
						_, _ = o.db.ExecContext(bgCtx, "UPDATE services SET commit_hash = ? WHERE id = ?", extractedHash, srv.ID)
					}
				}
			}

			stepsMu.Lock()
			stepFound := false
			for i, st := range stepsState {
				if st.Name == chunk.Step {
					stepsState[i].Logs = append(stepsState[i].Logs, chunk.Message)
					if chunk.IsError {
						stepsState[i].Status = "failed"
						if stepsState[i].FinishedAt == "" {
							stepsState[i].FinishedAt = nowStr
							if startTime, err := parseStepTime(st.StartedAt); err == nil {
								if d := now.Sub(startTime).Milliseconds(); d >= 0 {
									stepsState[i].DurationMS = d
								}
							}
						}
					}
					stepFound = true
					break
				}
			}

			if !stepFound {
				// Mark any previously running step as completed / success without touching already-finished steps.
				for i, st := range stepsState {
					if st.Status == "running" {
						stepsState[i].Status = "success"
						if stepsState[i].FinishedAt == "" {
							stepsState[i].FinishedAt = nowStr
							if st.StartedAt != "" {
								if startTime, err := parseStepTime(st.StartedAt); err == nil {
									if d := now.Sub(startTime).Milliseconds(); d >= 0 {
										stepsState[i].DurationMS = d
									}
								}
							}
						}
					}
				}

				stepStatus := "running"
				if chunk.IsError {
					stepStatus = "failed"
				} else if chunk.Step == "Live" {
					stepStatus = "success"
				}

				finishedAtStr := ""
				if stepStatus == "success" || stepStatus == "failed" {
					finishedAtStr = nowStr
				}

				stepsState = append(stepsState, DeploymentStepJSON{
					Name:       chunk.Step,
					Status:     stepStatus,
					StartedAt:  nowStr,
					FinishedAt: finishedAtStr,
					Logs:       []string{chunk.Message},
				})
			}

			if chunk.Step == "Live" {
				for i := range stepsState {
					if stepsState[i].Status != "failed" {
						stepsState[i].Status = "success"
						if stepsState[i].FinishedAt == "" {
							stepsState[i].FinishedAt = nowStr
							if startTime, err := parseStepTime(stepsState[i].StartedAt); err == nil {
								if d := now.Sub(startTime).Milliseconds(); d >= 0 {
									stepsState[i].DurationMS = d
								}
							}
						}
					}
				}
			}

			stepsCopy := make([]DeploymentStepJSON, len(stepsState))
			copy(stepsCopy, stepsState)
			stepsBytes, _ := json.Marshal(stepsCopy)
			statusChanged := status != shownStatus
			shownStatus = status
			stepsMu.Unlock()

			_ = o.queries.AppendDeploymentLog(bgCtx, db.AppendDeploymentLogParams{
				ID:     depID,
				Logs:   logMsg,
				Status: status,
				Steps:  string(stepsBytes),
			})
			if statusChanged {
				o.serviceChanged(srv.ID)
			}

			o.bus.Publish(events.Event{
				Type: events.EventDeploymentLog,
				Payload: map[string]any{
					"deployment_id": depID,
					"service_id":    srv.ID,
					"step":          chunk.Step,
					"message":       logMsg,
					"status":        status,
					"is_error":      chunk.IsError,
					"steps":         stepsCopy,
				},
			})

			if chunk.Step == "Live" {
				_ = o.queries.UpdateServiceStatus(bgCtx, db.UpdateServiceStatusParams{
					ID:     srv.ID,
					Status: "healthy",
				})
				o.bus.Publish(events.Event{
					Type: events.EventServiceUpdated,
					Payload: map[string]any{
						"service_id": srv.ID,
						"status":     "healthy",
					},
				})
				doneOnce.Do(func() { close(doneCh) })
			} else if chunk.IsError {
				if chunk.GetPreviousUntouched() {
					touched.Store(false)
					markErrorUnlessServing()
				} else {
					markError()
				}
				doneOnce.Do(func() { close(doneCh) })
			}
		})
		defer sess.UnregisterDeployLogCallback(depID)

		if srv.Type == "database" {
			envMap["_TAKO_SERVICE_TYPE"] = "database"
			envMap["_TAKO_DATABASE_TYPE"] = srv.DatabaseType
			// Database services use protocol-specific readiness probes on the agent, never HTTP GET.
			delete(envMap, "TAKO_HEALTHCHECK_PATH")
		} else if srv.HealthCheckPath != "" {
			envMap["TAKO_HEALTHCHECK_PATH"] = srv.HealthCheckPath
			if srv.HealthCheckPort > 0 {
				envMap["TAKO_HEALTHCHECK_PORT"] = fmt.Sprintf("%d", srv.HealthCheckPort)
			}
			if srv.HealthCheckInterval > 0 {
				envMap["TAKO_HEALTHCHECK_INTERVAL"] = fmt.Sprintf("%d", srv.HealthCheckInterval)
			}
			if srv.HealthCheckTimeout > 0 {
				envMap["TAKO_HEALTHCHECK_TIMEOUT"] = fmt.Sprintf("%d", srv.HealthCheckTimeout)
			}
			if srv.HealthCheckRetries > 0 {
				envMap["TAKO_HEALTHCHECK_RETRIES"] = fmt.Sprintf("%d", srv.HealthCheckRetries)
			}
			if srv.HealthCheckInitialDelay > 0 {
				envMap["TAKO_HEALTHCHECK_INITIAL_DELAY"] = fmt.Sprintf("%d", srv.HealthCheckInitialDelay)
			}
		}
		if srv.MaintenanceMode == 1 {
			envMap["TAKO_MAINTENANCE_MODE"] = "true"
		}
		if strings.TrimSpace(srv.Volumes) != "" && strings.TrimSpace(srv.Volumes) != "[]" {
			envMap["_TAKO_VOLUMES"] = srv.Volumes
		}
		if strings.TrimSpace(srv.PortMappings) != "" && strings.TrimSpace(srv.PortMappings) != "[]" {
			envMap["_TAKO_PORT_MAPPINGS"] = srv.PortMappings
		}
		if ComposeInRepository(srv) && srv.Repository != "" {
			// Compose stack from git with no stored file: the agent checks out
			// the repository and uses its own compose file.
			envMap["_TAKO_COMPOSE_FROM_GIT"] = "1"
		}
		if strings.TrimSpace(srv.ComposeFile) != "" {
			envMap["_TAKO_COMPOSE_FILE"] = srv.ComposeFile
		}
		if routes, rerr := BuildComposeRoutes(srv, domainsDB, domainList[ownDomains:]); rerr != nil {
			// The agent fails the deploy with this message instead of routing to a guessed container.
			envMap["_TAKO_DOMAIN_ROUTES_ERROR"] = rerr.Error()
		} else if len(routes) > 0 {
			b, _ := json.Marshal(routes)
			envMap["_TAKO_DOMAIN_ROUTES"] = string(b)
		}
		if len(pathRoutes) > 0 {
			b, _ := json.Marshal(pathRoutes)
			envMap["_TAKO_PATH_ROUTES"] = string(b)
		}
		if len(hosts) > 0 {
			b, _ := json.Marshal(hosts)
			envMap["_TAKO_HOST_ROUTES"] = string(b)
		}
		auth, authErr := o.serviceDomainAuth(pipeCtx, srv, domainsDB)
		if authErr != nil {
			fail("Domains need basic auth: " + authErr.Error())
			return
		}
		if auth != nil {
			b, _ := json.Marshal(auth)
			envMap["_TAKO_DOMAIN_AUTH"] = string(b)
		}
		limit, limitErr := o.RateLimit(pipeCtx, srv.ID)
		if limitErr != nil {
			fail("Reading the rate limit failed: " + limitErr.Error())
			return
		}
		if limit != (RateLimit{}) {
			b, _ := json.Marshal(limit)
			envMap["_TAKO_RATE_LIMIT"] = string(b)
		}
		replicas := srv.Replicas
		if replicas < 1 {
			replicas = 1
		}
		envMap["_TAKO_REPLICAS"] = fmt.Sprintf("%d", replicas)
		// A scaling deploy only changes the replica count, so it replaces the live revision
		// instead of adding another one next to it.
		if scaling {
			envMap["_TAKO_REPLACE_LIVE"] = "true"
		}
		if auth := o.registryAuth(bgCtx, srv); auth != "" {
			envMap["_TAKO_REGISTRY_AUTH"] = auth
		}
		deployKey, err := o.deployPrivateKey(bgCtx, srv.ID, srv.Repository)
		if err != nil {
			fail(err.Error())
			return
		}
		if deployKey != "" {
			envMap["_TAKO_DEPLOY_KEY"] = deployKey
		}
		if err := o.limitDeploy(bgCtx, srv.NodeID, depTrigger, envMap); err != nil {
			fail("Reading the deploy limits of the node failed: " + err.Error())
			return
		}

		deployReq := &takov1.DeployRequest{
			DeploymentId:  depID,
			ServiceId:     srv.ID,
			ServiceName:   srv.Slug,
			Repository:    o.AuthenticatedCloneURL(bgCtx, srv.Repository),
			Branch:        srv.Branch,
			CommitHash:    srv.CommitHash,
			Dockerfile:    EffectiveDockerfile(srv),
			BuildCommand:  srv.BuildCommand,
			Image:         srv.Image,
			Ports:         ports,
			Domains:       domainList,
			EnvVars:       envMap,
			CpuLimit:      srv.CpuLimit,
			MemoryLimitMb: srv.MemoryLimitMb,
			PublishToHost: srv.PublishToHost != 0,
		}

		select {
		case sess.TaskChan <- &takov1.MasterTask{
			TaskId: depID,
			NodeId: sess.NodeID,
			Task: &takov1.MasterTask_Deploy{
				Deploy: deployReq,
			},
		}:
		case <-time.After(5 * time.Second):
			fail("Agent task queue full")
			return
		}
		touched.Store(true) // until the agent says otherwise

		finished, timedOut := doneCh, false
		select {
		case <-pipeCtx.Done():
		case <-doneCh:
		case <-time.After(o.deployTimeout):
			// The agent still works on it and would put it live later. Its answer decides.
			timedOut = true
			_ = o.DispatchContainerAction(bgCtx, srv.NodeID, depID, "cancel-deploy")
			select {
			case <-pipeCtx.Done():
			case <-doneCh:
			case <-time.After(o.deployCancelGrace):
			}
		}
		stepsMu.Lock()
		if timedOut && !slices.ContainsFunc(stepsState, func(s DeploymentStepJSON) bool { return s.Name == "Live" }) {
			finished = nil // whatever ended it, it ran out of time
		}
		stepsMu.Unlock()

		select {
		case <-pipeCtx.Done():
			// Cancelled while active; CancelDeployment has already persisted status="cancelled"
			// and preserved the previous live service state. Never overwrite it with failed.
			if IsCompose(srv) && moveTo == "" && o.deployQ.isCancelled(depID) {
				select {
				case <-doneCh:
				case <-time.After(o.deployCancelGrace):
				}
				if replaced.Load() {
					o.undoReplaced(bgCtx, srv, depID, depTrigger)
				}
			}
			return
		case <-finished:
			if o.deployQ.isCancelled(depID) || pipeCtx.Err() != nil {
				return
			}
			now := time.Now().UTC()
			stepsMu.Lock()
			finalStatus, failedStep := "live", ""
			for _, s := range stepsState {
				if s.Status == "failed" {
					finalStatus, failedStep = "failed", s.Name
					break
				}
			}
			finalStepsBytes, _ := json.Marshal(stepsState)
			stepsMu.Unlock()
			curDep, err := o.queries.GetDeploymentByID(bgCtx, depID)
			if err == nil {
				durationMs := now.Sub(curDep.CreatedAt).Milliseconds()
				_ = o.endDeployment(bgCtx, srv.ID, db.UpdateDeploymentStatusParams{
					ID:         depID,
					Status:     finalStatus,
					DurationMs: durationMs,
					FinishedAt: sql.NullTime{Time: now, Valid: true},
					Steps:      string(finalStepsBytes),
					Logs:       curDep.Logs,
					Url:        previewURL,
				})
				if finalStatus == "live" && moveTo != "" && !o.completeMove(bgCtx, srv, depID, moveTo) {
					return
				}
				if finalStatus == "live" {
					o.clearImageCheck(bgCtx, srv.ID)
					o.refreshIconSoon(srv.ID)
					// The agent wrote routes with the credentials from the start of the deploy.
					if doms, err := o.queries.ListServiceDomains(bgCtx, srv.ID); err == nil {
						if now, err := domainAuth(doms, strings.TrimSpace(srv.ComposeFile) != ""); err == nil && !reflect.DeepEqual(now, auth) {
							if err := o.SyncServiceRoutes(bgCtx, srv.ID); err != nil {
								log.Printf("[tako-server] basic auth of %s changed during its deploy and was not applied: %v", srv.Slug, err)
							}
						}
					}
					// Only one deployment serves traffic; older live ones stay as rollback targets.
					_, _ = o.db.ExecContext(bgCtx, "UPDATE deployments SET status = 'superseded' WHERE service_id = ? AND id != ? AND status = 'live'", srv.ID, depID)
					if curDep.CommitHash != "" {
						_, _ = o.db.ExecContext(bgCtx, "UPDATE services SET commit_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", curDep.CommitHash, srv.ID)
						srv.CommitHash = curDep.CommitHash
					}
					// Refresh config snapshot upon reaching live so commit/branch resolved during clone are recorded.
					_, _ = o.db.ExecContext(bgCtx, "UPDATE deployments SET config_snapshot = ? WHERE id = ?", o.marshalDeploymentConfigSnapshot(bgCtx, srv), depID)
					o.serviceChanged(srv.ID)
				}

				o.DispatchDeploymentNotification(bgCtx, DeploymentNotificationData{
					ServiceName: srv.Name,
					CommitHash:  curDep.CommitHash,
					Branch:      curDep.Branch,
					Status:      finalStatus,
					DurationMs:  durationMs,
					URL:         previewURL,
				})
			}

			// Auto-Rollback
			// Nothing changed when the node had no room, and building an old version would only fill it.
			if finalStatus == "failed" && moveTo == "" && failedStep != resourcesStep {
				cause, auditReason := "The deployment failed", "deployment_failed"
				if failedStep == "Health check" {
					cause, auditReason = "Health check failure detected", "health_check_failed"
				}
				// Never trigger auto-rollback if this deployment was itself a rollback attempt (hard stop).
				if depTrigger == "auto_rollback" || depTrigger == "manual_rollback" {
					stopMsg := fmt.Sprintf("[%s] [Auto-Rollback Stopped] Rollback deployment failed; refusing to trigger another auto-rollback to prevent an infinite loop.\n",
						time.Now().Format("15:04:05"))
					_ = o.queries.AppendDeploymentLog(bgCtx, db.AppendDeploymentLogParams{
						ID:     depID,
						Logs:   stopMsg,
						Status: "failed",
						Steps:  string(finalStepsBytes),
					})
					o.bus.Publish(events.Event{
						Type: events.EventDeploymentLog,
						Payload: map[string]any{
							"deployment_id": depID,
							"service_id":    srv.ID,
							"step":          failedStep,
							"message":       stopMsg,
							"status":        "failed",
							"is_error":      true,
						},
					})
					return
				}

				var autoRollbackEnabled int64 = 1
				_ = o.db.QueryRowContext(bgCtx, "SELECT auto_rollback_enabled FROM services WHERE id = ?", srv.ID).Scan(&autoRollbackEnabled)
				if autoRollbackEnabled == 0 {
					disabledMsg := fmt.Sprintf("[%s] [Auto-Rollback Disabled] %s. Auto-rollback is disabled in service settings.\n",
						time.Now().Format("15:04:05"), cause)
					_ = o.queries.AppendDeploymentLog(bgCtx, db.AppendDeploymentLogParams{
						ID:     depID,
						Logs:   disabledMsg,
						Status: "failed",
						Steps:  string(finalStepsBytes),
					})
					o.bus.Publish(events.Event{
						Type: events.EventDeploymentLog,
						Payload: map[string]any{
							"deployment_id": depID,
							"service_id":    srv.ID,
							"step":          failedStep,
							"message":       disabledMsg,
							"status":        "failed",
						},
					})
					return
				}

				lastHealthy, _ := o.lastHealthyDeployment(bgCtx, srv.ID, depID)
				if lastHealthy != nil {
					autoRollbackMsg := fmt.Sprintf("[%s] [Auto-Rollback] %s. Automatically triggering rollback to previous stable deployment: %s (%s)...\n",
						time.Now().Format("15:04:05"), cause, lastHealthy.ID, lastHealthy.CommitHash)
					_ = o.queries.AppendDeploymentLog(bgCtx, db.AppendDeploymentLogParams{
						ID:     depID,
						Logs:   autoRollbackMsg,
						Status: "failed_rolled_back",
						Steps:  string(finalStepsBytes),
					})
					o.bus.Publish(events.Event{
						Type: events.EventDeploymentLog,
						Payload: map[string]any{
							"deployment_id": depID,
							"service_id":    srv.ID,
							"step":          failedStep,
							"message":       autoRollbackMsg,
							"status":        "failed_rolled_back",
						},
					})
					_, _ = o.RecordAudit(bgCtx, AuditLogInput{
						Action:     "auto_rollback_triggered",
						TargetType: "service",
						TargetID:   srv.ID,
						TargetName: srv.Name,
						Metadata: map[string]any{
							"failedDeployment": depID,
							"targetDeployment": lastHealthy.ID,
							"reason":           auditReason,
						},
					})

					go func(targetID string) {
						time.Sleep(500 * time.Millisecond)
						if _, err := o.rollbackDeployment(context.Background(), targetID, "auto_rollback"); err != nil {
							log.Printf("[orchestrator] auto-rollback of %s to %s did not start: %v", srv.Slug, targetID, err)
						}
					}(lastHealthy.ID)
				}
			}
			return
		default:
			fail("Deployment timeout after 15 minutes")
			if replaced.Load() && moveTo == "" {
				o.undoReplaced(bgCtx, srv, depID, depTrigger)
			}
			return
		}
	}

	// No active agent session connected for this node
	now := time.Now().UTC()
	errMsg := fmt.Sprintf("[%s] Error: No active agent connected for node %s. Deployment failed.\n", now.Format("15:04:05"), srv.NodeID)
	curDep, err := o.queries.GetDeploymentByID(bgCtx, depID)
	queuedStartStr := formatStepTime(now)
	queuedDur := int64(0)
	if err == nil {
		var existingSteps []DeploymentStepJSON
		if jsonErr := json.Unmarshal([]byte(curDep.Steps), &existingSteps); jsonErr == nil {
			for _, st := range existingSteps {
				if st.Name == "Queued" && st.StartedAt != "" {
					queuedStartStr = st.StartedAt
					break
				}
			}
		}
		if qs, parseErr := parseStepTime(queuedStartStr); parseErr == nil {
			if d := now.Sub(qs).Milliseconds(); d >= 0 {
				queuedDur = d
			}
		}
	}
	failedSteps := []DeploymentStepJSON{
		{Name: "Queued", Status: "success", StartedAt: queuedStartStr, FinishedAt: formatStepTime(now), DurationMS: queuedDur},
		{Name: "Deploy", Status: "failed", StartedAt: formatStepTime(now), FinishedAt: formatStepTime(now), Logs: []string{errMsg}},
	}
	stepsBytes, _ := json.Marshal(failedSteps)
	_ = o.queries.AppendDeploymentLog(bgCtx, db.AppendDeploymentLogParams{
		ID:     depID,
		Logs:   errMsg,
		Status: "failed",
		Steps:  string(stepsBytes),
	})

	durationMs := int64(0)
	if err == nil {
		durationMs = now.Sub(curDep.CreatedAt).Milliseconds()
	}
	_ = o.endDeployment(bgCtx, srv.ID, db.UpdateDeploymentStatusParams{
		ID:         depID,
		Status:     "failed",
		DurationMs: durationMs,
		FinishedAt: sql.NullTime{Time: now, Valid: true},
		Steps:      string(stepsBytes),
		Logs:       errMsg,
		Url:        previewURL,
	})

	o.DispatchDeploymentNotification(bgCtx, DeploymentNotificationData{
		ServiceName: srv.Name,
		Status:      "failed",
		DurationMs:  durationMs,
		ErrorMsg:    errMsg,
	})

	markErrorUnlessServing()

	o.bus.Publish(events.Event{
		Type: events.EventDeploymentLog,
		Payload: map[string]any{
			"deployment_id": depID,
			"service_id":    srv.ID,
			"step":          "Deploy",
			"message":       errMsg,
			"status":        "failed",
			"is_error":      true,
		},
	})
}

// hasOtherLive reports whether a deployment other than except is the live one of the service.
func (o *Orchestrator) hasOtherLive(ctx context.Context, serviceID, except string) bool {
	var live int
	_ = o.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM deployments WHERE service_id = ? AND id != ? AND status = 'live'", serviceID, except).Scan(&live)
	return live > 0
}

// lastHealthyDeployment returns the newest deployment other than except that served the service, or nil.
func (o *Orchestrator) lastHealthyDeployment(ctx context.Context, serviceID, except string) (*db.Deployment, error) {
	deps, err := o.queries.ListDeploymentsByService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	for i, d := range deps {
		if d.ID != except && (d.Status == "live" || d.Status == "healthy" || d.Status == "superseded") {
			return &deps[i], nil
		}
	}
	return nil, nil
}

// undoReplaced brings back what ran before a cancelled or timed out Compose deployment replaced it, or
// removes its containers when nothing did. Volumes stay.
func (o *Orchestrator) undoReplaced(ctx context.Context, srv db.Service, depID, trigger string) {
	var next int
	err := o.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments WHERE service_id = ? AND status IN ('queued', 'building', 'deploying')
		AND rowid > (SELECT rowid FROM deployments WHERE id = ?)`, srv.ID, depID).Scan(&next)
	if err == nil && next > 0 {
		return // it replaces the containers anyway
	}
	var previous *db.Deployment
	if err == nil {
		previous, err = o.lastHealthyDeployment(ctx, srv.ID, depID)
	}
	var note string
	switch {
	case err != nil:
	case previous == nil:
		note = "Removed the containers it had started. Volumes are kept."
		err = o.removeFromNode(ctx, srv.NodeID, srv.Slug)
		o.RequestPlaceholderSync(srv.NodeID)
	case trigger == "auto_rollback":
		note = "It was a rollback itself, so nothing else is started. Its containers keep running."
	default:
		note = "It had already replaced the containers. Going back to " + previous.ID + "."
		_, err = o.rollbackDeployment(ctx, previous.ID, "auto_rollback")
	}
	if err != nil {
		note = "Its containers are still there, because undoing the deployment failed: " + err.Error()
	}
	line := fmt.Sprintf("[%s] %s\n", time.Now().Format("15:04:05"), note)
	if _, err := o.db.ExecContext(ctx, "UPDATE deployments SET logs = logs || ? WHERE id = ?", line, depID); err != nil {
		log.Printf("[orchestrator] %s: %s (not stored: %v)", depID, note, err)
	}
}

// endRunningSteps closes the steps that were still running and reports whether there was one.
func endRunningSteps(steps []DeploymentStepJSON, status string, now time.Time) bool {
	ended := false
	for i := range steps {
		if steps[i].Status != "running" {
			continue
		}
		ended = true
		steps[i].Status, steps[i].FinishedAt = status, formatStepTime(now)
		if started, err := parseStepTime(steps[i].StartedAt); err == nil {
			steps[i].DurationMS = max(now.Sub(started).Milliseconds(), 0)
		}
	}
	return ended
}

// failDeployment ends a deployment the agent gave no result for, and keeps the steps it got through.
func (o *Orchestrator) failDeployment(ctx context.Context, depID, reason string, steps []DeploymentStepJSON) {
	dep, err := o.queries.GetDeploymentByID(ctx, depID)
	if err != nil {
		log.Printf("[orchestrator] could not record that %s failed (%s): %v", depID, reason, err)
		return
	}
	now := time.Now().UTC()
	if !endRunningSteps(steps, "failed", now) {
		at := formatStepTime(now)
		steps = append(steps, DeploymentStepJSON{Name: "Deploy", Status: "failed", StartedAt: at, FinishedAt: at, Logs: []string{reason}})
	}
	stepsJSON, _ := json.Marshal(steps)
	if err := o.endDeployment(ctx, dep.ServiceID, db.UpdateDeploymentStatusParams{
		ID:         depID,
		Status:     "failed",
		DurationMs: now.Sub(dep.CreatedAt).Milliseconds(),
		FinishedAt: sql.NullTime{Time: now, Valid: true},
		Steps:      string(stepsJSON),
		Logs:       dep.Logs + fmt.Sprintf("[%s] Error: %s\n", now.Format("15:04:05"), reason),
		Url:        dep.Url,
	}); err != nil {
		log.Printf("[orchestrator] could not record that %s failed (%s): %v", depID, reason, err)
	}
}

// GetDeployment retrieves deployment details.
func (o *Orchestrator) GetDeployment(ctx context.Context, depID string) (db.Deployment, error) {
	return o.queries.GetDeploymentByID(ctx, depID)
}

// ErrNodeNotFound means a service was asked to run on a node that is not registered.
var ErrNodeNotFound = errors.New("node not found")

// ErrInvalidRollbackTarget means the deployment to go back to never went live.
var ErrInvalidRollbackTarget = errors.New("cannot roll back to a deployment that never went live")

// ErrDeploymentNotCancellable indicates a deployment is already in a terminal state and cannot be cancelled.
var ErrDeploymentNotCancellable = errors.New("deployment cannot be cancelled in its current state")

// CancelDeployment cancels a queued, building, or deploying deployment.
// Queued deployments are cancelled immediately without affecting the live service;
// active deployments cancel their pipeline context and signal the worker agent via "cancel-deploy".
func (o *Orchestrator) CancelDeployment(ctx context.Context, depID string) (db.Deployment, error) {
	dep, err := o.queries.GetDeploymentByID(ctx, depID)
	if err != nil {
		return db.Deployment{}, err
	}

	switch dep.Status {
	case "queued", "building", "deploying":
	default:
		return db.Deployment{}, fmt.Errorf("%w: %s", ErrDeploymentNotCancellable, dep.Status)
	}

	srv, srvErr := o.queries.GetServiceByID(ctx, dep.ServiceID)
	activeCancel := o.deployQ.markCancelled(depID)
	o.deployQ.clearPendingEnv(dep.ServiceID, depID)

	nodeID := srv.NodeID
	if target := o.moveTarget(ctx, depID); target != "" {
		nodeID = target
	}
	wasRunning := dep.Status == "building" || dep.Status == "deploying" || activeCancel != nil
	if activeCancel != nil {
		activeCancel()
	}

	if wasRunning && srvErr == nil && nodeID != "" && o.GetAgentSession(nodeID) != nil {
		cancelCtx, cancelTimeout := context.WithTimeout(context.Background(), 5*time.Second)
		_ = o.DispatchContainerAction(cancelCtx, nodeID, depID, "cancel-deploy")
		cancelTimeout()
	}

	now := time.Now().UTC()
	nowStr := formatStepTime(now)
	var steps []DeploymentStepJSON
	if dep.Steps != "" {
		_ = json.Unmarshal([]byte(dep.Steps), &steps)
	}
	hasCancelledStep := false
	for i := range steps {
		if steps[i].Status == "running" {
			steps[i].Status = "cancelled"
			if steps[i].FinishedAt == "" {
				steps[i].FinishedAt = nowStr
				if startTime, err := parseStepTime(steps[i].StartedAt); err == nil {
					if d := now.Sub(startTime).Milliseconds(); d >= 0 {
						steps[i].DurationMS = d
					}
				}
			}
		}
		if steps[i].Name == "Cancelled" {
			hasCancelledStep = true
		}
	}
	if !hasCancelledStep {
		steps = append(steps, DeploymentStepJSON{
			Name:       "Cancelled",
			Status:     "cancelled",
			StartedAt:  nowStr,
			FinishedAt: nowStr,
			DurationMS: 0,
			Logs:       []string{"Deployment cancelled by user"},
		})
	}
	stepsBytes, _ := json.Marshal(steps)
	cancelLogLine := fmt.Sprintf("[%s] Deployment cancelled by user\n", now.Format("15:04:05"))
	updatedLogs := dep.Logs + cancelLogLine
	durationMs := now.Sub(dep.CreatedAt).Milliseconds()
	if durationMs < 0 {
		durationMs = 0
	}

	if err := o.endDeployment(ctx, dep.ServiceID, db.UpdateDeploymentStatusParams{
		ID:         depID,
		Status:     "cancelled",
		DurationMs: durationMs,
		FinishedAt: sql.NullTime{Time: now, Valid: true},
		Steps:      string(stepsBytes),
		Logs:       updatedLogs,
		Url:        dep.Url,
	}); err != nil {
		return db.Deployment{}, err
	}

	// Preserve or restore live service health if another live deployment exists
	if srvErr == nil {
		var liveCount int
		_ = o.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM deployments WHERE service_id = ? AND id != ? AND status = 'live'", srv.ID, depID).Scan(&liveCount)
		if liveCount > 0 && srv.Status != "healthy" && srv.Status != "maintenance" && srv.Status != "stopped" {
			_ = o.queries.UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{
				ID:     srv.ID,
				Status: "healthy",
			})
			o.bus.Publish(events.Event{
				Type: events.EventServiceUpdated,
				Payload: map[string]any{
					"service_id": srv.ID,
					"status":     "healthy",
				},
			})
		}
	}

	o.bus.Publish(events.Event{
		Type: events.EventDeploymentLog,
		Payload: map[string]any{
			"deployment_id": depID,
			"service_id":    dep.ServiceID,
			"step":          "Cancelled",
			"message":       cancelLogLine,
			"status":        "cancelled",
			"done":          true,
			"steps":         steps,
		},
	})

	targetName := dep.ServiceID
	if srvErr == nil && srv.Name != "" {
		targetName = srv.Name
	}
	_, _ = o.RecordAudit(ctx, AuditLogInput{
		Action:     "cancel_deployment",
		TargetType: "deployment",
		TargetID:   depID,
		TargetName: targetName,
		Metadata: map[string]any{
			"serviceId":      dep.ServiceID,
			"previousStatus": dep.Status,
		},
	})

	return o.queries.GetDeploymentByID(ctx, depID)
}

// RollbackDeployment reverts a service to the revision and known-good config of a specified deployment.
func (o *Orchestrator) RollbackDeployment(ctx context.Context, depID string) (*db.Deployment, error) {
	return o.rollbackDeployment(ctx, depID, "manual_rollback")
}

func (o *Orchestrator) rollbackDeployment(ctx context.Context, depID, trigger string) (*db.Deployment, error) {
	targetDep, err := o.queries.GetDeploymentByID(ctx, depID)
	if err != nil {
		return nil, fmt.Errorf("deployment %s not found: %w", depID, err)
	}
	switch targetDep.Status {
	case "live", "healthy", "superseded":
	default: // its configuration was never seen working
		return nil, fmt.Errorf("%w: %s", ErrInvalidRollbackTarget, depID)
	}

	srv, err := o.queries.GetServiceByID(ctx, targetDep.ServiceID)
	if err != nil {
		return nil, fmt.Errorf("service not found: %w", err)
	}
	if trigger != "auto_rollback" { // that one undoes a deploy from before the drain
		if err := o.refuseDraining(ctx, srv.NodeID); err != nil {
			return nil, err
		}
	}

	// Restore the last known-good runtime & health-check config snapshot if captured on targetDep.
	var snapRaw string
	_ = o.db.QueryRowContext(ctx, "SELECT config_snapshot FROM deployments WHERE id = ?", targetDep.ID).Scan(&snapRaw)
	if snapRaw != "" {
		var snap DeploymentConfigSnapshot
		if err := json.Unmarshal([]byte(snapRaw), &snap); err == nil {
			if snap.Image != "" {
				srv.Image = snap.Image
			}
			if snap.Ports != "" {
				srv.Ports = snap.Ports
			}
			if snap.HealthCheckPath != "" {
				srv.HealthCheckPath = snap.HealthCheckPath
			}
			// The JSON leaves out a port or delay of 0. The interval (10 by default) comes with them: without
			// it the snapshot does not have the health check at all.
			if snap.HealthCheckInterval > 0 {
				srv.HealthCheckInterval = snap.HealthCheckInterval
				srv.HealthCheckPort = snap.HealthCheckPort
				srv.HealthCheckInitialDelay = snap.HealthCheckInitialDelay
			}
			if snap.HealthCheckTimeout > 0 {
				srv.HealthCheckTimeout = snap.HealthCheckTimeout
			}
			if snap.HealthCheckRetries > 0 {
				srv.HealthCheckRetries = snap.HealthCheckRetries
			}
			for field, was := range map[*string]*string{
				&srv.ComposeFile: snap.ComposeFile, &srv.Dockerfile: snap.Dockerfile, &srv.BuildCommand: snap.BuildCommand,
				&srv.Volumes: snap.Volumes, &srv.PortMappings: snap.PortMappings,
			} {
				if was != nil {
					*field = *was
				}
			}
			if snap.Env != nil {
				if err := o.restoreServiceEnv(ctx, srv.ID, snap.Env); err != nil {
					return nil, fmt.Errorf("restore the environment variables: %w", err)
				}
			}
		}
	}

	// Update service's active revision and restored runtime config in DB
	srv.CommitHash = targetDep.CommitHash
	_, _ = o.db.ExecContext(ctx, `
		UPDATE services SET
			commit_hash = ?,
			image = ?,
			ports = ?,
			health_check_path = ?,
			health_check_port = ?,
			health_check_interval = ?,
			health_check_timeout = ?,
			health_check_retries = ?,
			health_check_initial_delay = ?,
			compose_file = ?,
			dockerfile = ?,
			build_command = ?,
			volumes = ?,
			port_mappings = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		srv.CommitHash,
		srv.Image,
		srv.Ports,
		srv.HealthCheckPath,
		srv.HealthCheckPort,
		srv.HealthCheckInterval,
		srv.HealthCheckTimeout,
		srv.HealthCheckRetries,
		srv.HealthCheckInitialDelay,
		srv.ComposeFile,
		srv.Dockerfile,
		srv.BuildCommand,
		srv.Volumes,
		srv.PortMappings,
		srv.ID,
	)

	newDepID := "dep-" + randomHex(8)
	initialSteps := []DeploymentStepJSON{
		{Name: "Queued", Status: "running", StartedAt: formatStepTime(time.Now().UTC())},
	}
	stepsJSON, _ := json.Marshal(initialSteps)

	previewDomain, previewURL := o.previewAddress(ctx, srv, srv.CommitHash, newDepID)

	shortCommit := srv.CommitHash
	if len(shortCommit) > 7 {
		shortCommit = shortCommit[:7]
	}
	msg := fmt.Sprintf("Rollback to %s", shortCommit)
	if targetDep.CommitMessage != "" {
		msg = fmt.Sprintf("Rollback to %s (%s)", shortCommit, targetDep.CommitMessage)
	}

	dep, err := o.queries.CreateDeployment(ctx, db.CreateDeploymentParams{
		ID:            newDepID,
		ServiceID:     srv.ID,
		CommitHash:    srv.CommitHash,
		CommitMessage: msg,
		Branch:        srv.Branch,
		Author:        "system",
		Status:        "queued",
		Steps:         string(stepsJSON),
		Logs:          fmt.Sprintf("[%s] Rollback deployment queued for service %s to %s\n", time.Now().Format("15:04:05"), srv.Name, shortCommit),
		Url:           previewURL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create rollback deployment record: %w", err)
	}

	_, _ = o.RecordAudit(ctx, AuditLogInput{
		Action:     "rollback_service",
		TargetType: "service",
		TargetID:   srv.ID,
		TargetName: srv.Name,
		Metadata: map[string]interface{}{
			"deploymentId": newDepID,
			"targetCommit": srv.CommitHash,
			"rollbackFrom": targetDep.ID,
		},
	})

	_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET config_snapshot = ?, trigger = ? WHERE id = ?", o.marshalDeploymentConfigSnapshot(ctx, srv), trigger, newDepID)
	o.startPipeline(srv, newDepID, previewDomain, previewURL, nil)

	return &dep, nil
}

// restoreServiceEnv replaces the service's env vars with a rollback target's snapshot so the
// rollback deployment runs with the env that was healthy, not the one that just failed. A variable
// that became a secret after the snapshot stays one, or the rollback would make it readable again.
func (o *Orchestrator) restoreServiceEnv(ctx context.Context, serviceID string, env []SnapshotEnvVar) error {
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := o.queries.WithTx(tx)
	current, err := q.ListServiceEnvVars(ctx, serviceID)
	if err != nil {
		return err
	}
	secret := make(map[string]bool, len(current))
	for _, ev := range current {
		secret[ev.Key] = ev.IsSecret == 1
	}
	if err := q.DeleteServiceEnvVars(ctx, serviceID); err != nil {
		return err
	}
	for _, ev := range env {
		if secret[ev.Key] && ev.IsSecret != 1 {
			plain, err := security.Decrypt(ev.Value)
			if err != nil {
				return fmt.Errorf("read %s: %w", ev.Key, err)
			}
			if ev.Value, err = security.Encrypt(plain); err != nil {
				return fmt.Errorf("encrypt %s: %w", ev.Key, err)
			}
			ev.IsSecret = 1
		}
		if _, err := q.CreateServiceEnvVar(ctx, db.CreateServiceEnvVarParams{
			ID:        "env-" + randomHex(8),
			ServiceID: serviceID,
			Key:       ev.Key,
			Value:     ev.Value,
			IsSecret:  ev.IsSecret,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func cleanAlnum(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// buildPreviewURL names a preview after the revision and the service, because services of one
// repository share revisions. The address is a label of its own: in web-2-10-0-0-1.sslip.io the DNS
// service would read 2.10.0.0.
func buildPreviewURL(slug, commitHash, depID, nodeIP string) (domain string, url string) {
	cleanIP := "127.0.0.1"
	if nodeIP != "" {
		cleanIP = strings.Split(nodeIP, ":")[0]
	}
	dashedIP := strings.ReplaceAll(cleanIP, ".", "-")

	cleanCommit := cleanAlnum(commitHash)
	commit8 := ""
	if len(cleanCommit) >= 8 {
		commit8 = cleanCommit[:8]
	} else if cleanCommit != "" && cleanCommit != "main" {
		commit8 = cleanCommit + strings.Repeat("0", 8-len(cleanCommit))
	} else {
		cleanDep := cleanAlnum(strings.TrimPrefix(depID, "dep-"))
		if len(cleanDep) >= 8 {
			commit8 = cleanDep[:8]
		} else {
			commit8 = "abc123ef"
		}
	}

	const maxSlug = 63 - 8 - 1 // what a DNS label leaves after the revision
	if len(slug) > maxSlug {
		sum := sha256.Sum256([]byte(slug))
		slug = slug[:maxSlug-9] + "-" + hex.EncodeToString(sum[:4])
	}
	// The agent finds the preview by the revision in front.
	domain = fmt.Sprintf("%s-%s.%s.sslip.io", commit8, slug, dashedIP)
	return domain, "http://" + domain
}
