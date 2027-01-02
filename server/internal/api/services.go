package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// CreateServiceRequest represents the payload accepted by POST /api/v1/services.
type CreateServiceRequest struct {
	ProjectID        string                            `json:"projectId"`
	NodeID           string                            `json:"nodeId"`
	Name             string                            `json:"name"`
	Slug             string                            `json:"slug"`
	Type             string                            `json:"type"`
	Upstream         string                            `json:"upstream,omitempty"`
	Repository       string                            `json:"repository"`
	Branch           string                            `json:"branch"`
	Dockerfile       string                            `json:"dockerfile"`
	ComposeFile      string                            `json:"composeFile,omitempty"`
	Image            string                            `json:"image"`
	Ports            []int32                           `json:"ports"`
	PortMappings     []orchestrator.ServicePortMapping `json:"portMappings,omitempty"`
	Volumes          []orchestrator.ServiceVolume      `json:"volumes,omitempty"`
	WatchPaths       []string                          `json:"watchPaths,omitempty"`
	TriggerType      string                            `json:"triggerType,omitempty"`
	TagPattern       string                            `json:"tagPattern,omitempty"`
	Replicas         *int64                            `json:"replicas,omitempty"`
	Domains          []string                          `json:"domains"`
	EnvironmentVars  map[string]string                 `json:"environmentVars"`
	EnvVars          []envVarInput                     `json:"envVars"`
	PublishToHost    *bool                             `json:"publishToHost,omitempty"`
	DatabaseType     string                            `json:"databaseType,omitempty"`
	DatabaseVersion  string                            `json:"databaseVersion,omitempty"`
	ConnectionString string                            `json:"connectionString,omitempty"`
	RegistryID       string                            `json:"registryId,omitempty"`
	CPUCores         *float64                          `json:"cpuCores,omitempty"`
	CPULimit         *float64                          `json:"cpuLimit,omitempty"`
	MemoryMB         *int64                            `json:"memoryMb,omitempty"`
	MemoryLimitMB    *int64                            `json:"memoryLimitMb,omitempty"`
	Limits           *struct {
		CPUCores *float64 `json:"cpuCores"`
		MemoryMB *int64   `json:"memoryMb"`
		SwapMB   *int64   `json:"swapMb"`
	} `json:"limits,omitempty"`
}

const (
	maxCPUCoresCeiling = 128.0
	maxMemoryMBCeiling = int64(524288)
)

func validateResourceLimits(cpu *float64, mem *int64, swap *int64, node *db.Node) error {
	if cpu != nil {
		v := *cpu
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return fmt.Errorf("invalid cpu limit: must be a non-negative finite number")
		}
		if v > 0 {
			if node != nil && node.CpuTotalCores > 0 {
				if v > float64(node.CpuTotalCores) {
					return fmt.Errorf("cpu limit (%.2f) exceeds assigned node capacity (%d cores)", v, node.CpuTotalCores)
				}
			} else if v > maxCPUCoresCeiling {
				return fmt.Errorf("cpu limit exceeds maximum allowed (%.0f cores)", maxCPUCoresCeiling)
			}
		}
	}
	if mem != nil {
		v := *mem
		if v < 0 {
			return fmt.Errorf("invalid memory limit: must be non-negative")
		}
		if v > 0 {
			if node != nil && node.MemoryTotalMb > 0 {
				if v > node.MemoryTotalMb {
					return fmt.Errorf("memory limit (%d MB) exceeds assigned node capacity (%d MB)", v, node.MemoryTotalMb)
				}
			} else if v > maxMemoryMBCeiling {
				return fmt.Errorf("memory limit exceeds maximum allowed (%d MB)", maxMemoryMBCeiling)
			}
		}
	}
	if swap != nil {
		v := *swap
		if v < 0 {
			return fmt.Errorf("invalid swap limit: must be non-negative")
		}
		if v > maxMemoryMBCeiling {
			return fmt.Errorf("swap limit exceeds maximum allowed (%d MB)", maxMemoryMBCeiling)
		}
	}
	return nil
}

// ServiceLimitsResponse represents container resource constraints (CPU, RAM, Swap).
type ServiceLimitsResponse struct {
	CPUCores float64 `json:"cpuCores"`
	MemoryMB int64   `json:"memoryMb"`
	SwapMB   int64   `json:"swapMb"`
}

// ServiceUsageResponse represents point-in-time CPU, RAM, and network bandwidth usage for a service.
type ServiceUsageResponse struct {
	CPUPercent    float64 `json:"cpuPercent"`
	MemoryUsedMB  int64   `json:"memoryUsedMb"`
	MemoryLimitMB int64   `json:"memoryLimitMb"`
	NetworkRxKBps float64 `json:"networkRxKbps"`
	NetworkTxKBps float64 `json:"networkTxKbps"`
	// ContainerState and ContainerHealth are the Docker state ("restarting") and health status
	// ("unhealthy") of the running container, empty when the agent does not report them.
	ContainerState  string `json:"containerState,omitempty"`
	ContainerHealth string `json:"containerHealth,omitempty"`
}

// ServiceAutoScalingResponse models autoscaling parameters and triggers for horizontal replica management.
type ServiceAutoScalingResponse struct {
	Enabled             bool    `json:"enabled"`
	MinReplicas         int64   `json:"minReplicas"`
	MaxReplicas         int64   `json:"maxReplicas"`
	TargetCPUPercent    float64 `json:"targetCpuPercent"`
	Metric              string  `json:"metric"`
	TargetMemoryPercent float64 `json:"targetMemoryPercent"`
	ScaleDownCPUPercent float64 `json:"scaleDownCpuPercent"`
	CooldownSeconds     int64   `json:"cooldownSeconds"`
}

// ServiceDomainResponse models an edge domain mapping and SSL certificate status for a service.
type ServiceDomainResponse struct {
	ID            string `json:"id"`
	Domain        string `json:"domain"`
	SSL           bool   `json:"ssl"`
	Primary       bool   `json:"primary"`
	Port          int64  `json:"port"`
	Path          string `json:"path"`
	InternalPath  string `json:"internalPath,omitempty"`
	TargetService string `json:"targetService,omitempty"`
	CreatedAt     string `json:"createdAt"`
	// AuthUsers are the usernames HTTP basic auth lets in. Empty means the domain is open.
	AuthUsers []string `json:"authUsers,omitempty"`
	// Certificate is what Traefik served at the last check, unset before the first one.
	Certificate *orchestrator.DomainCertificate `json:"certificate,omitempty"`
	// Ingress is the ingress status of the node serving the domain: active, disabled (no Traefik),
	// degraded (Traefik down) or unknown. Anything but active means the domain is not routed.
	Ingress string `json:"ingress,omitempty"`
	// Warning is set when the domain is saved but cannot serve traffic yet.
	Warning string `json:"warning,omitempty"`
	// DNS is the lookup made when the domain was added. Set on create only.
	DNS *DomainDNS `json:"dns,omitempty"`
}

// ComposeServiceResponse is one service of a Compose stack that a domain can target.
type ComposeServiceResponse struct {
	Name  string `json:"name"`
	Ports []int  `json:"ports"`
}

func composeServiceResponses(composeFile string) []ComposeServiceResponse {
	if strings.TrimSpace(composeFile) == "" {
		return nil
	}
	svcs, err := orchestrator.ComposeServicePorts(composeFile)
	if err != nil {
		return nil
	}
	out := make([]ComposeServiceResponse, 0, len(svcs))
	for name, ports := range svcs {
		out = append(out, ComposeServiceResponse{Name: name, Ports: ports})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// runningComposeServices lists the services of a stack whose compose file is only in its repository,
// as the node reports them.
func runningComposeServices(containers []orchestrator.ContainerRuntime) []ComposeServiceResponse {
	ports := map[string][]int{}
	for _, c := range containers {
		if c.ComposeService == "" {
			continue
		}
		known := ports[c.ComposeService]
		if known == nil {
			known = []int{}
		}
		for _, p := range c.ExposedPorts {
			if !slices.Contains(known, int(p)) {
				known = append(known, int(p))
			}
		}
		ports[c.ComposeService] = known
	}
	out := make([]ComposeServiceResponse, 0, len(ports))
	for name, known := range ports {
		sort.Ints(known)
		out = append(out, ComposeServiceResponse{Name: name, Ports: known})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func applyRepositoryCompose(r *ServiceResponse, orch *orchestrator.Orchestrator, s db.Service) {
	if !orchestrator.ComposeInRepository(s) {
		return
	}
	r.ComposeServices = runningComposeServices(r.Containers)
	var targets, automaticDomains []string
	for _, d := range r.DomainDetails {
		if d.TargetService != "" {
			targets = append(targets, d.TargetService)
		} else {
			automaticDomains = append(automaticDomains, d.Domain)
		}
	}
	r.OpenPorts = orch.RepositoryComposeOpenPorts(s, targets, automaticDomains)
}

// ServiceEnvVarResponse represents a service environment variable or secret.
type ServiceEnvVarResponse struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	IsSecret  bool   `json:"isSecret"`
	Inherited bool   `json:"inherited,omitempty"`
	Source    string `json:"source,omitempty"`
}

// ServiceResponse is the comprehensive API model for an application or database service workload.
type ServiceResponse struct {
	ID string `json:"id"`
	// Warning says what an update stored but could not apply to the node yet.
	Warning string `json:"warning,omitempty"`
	// OOMKills is how many times the kernel killed the service for exceeding its memory limit in the
	// last 24 hours; LastOOMAt is the latest of them. Docker restarts the container, so the status
	// alone does not show it.
	OOMKills  int    `json:"oomKills,omitempty"`
	LastOOMAt string `json:"lastOomAt,omitempty"`
	// Containers is the restart count and last exit of each running container, one for most services
	// and one per container for Compose. Empty while the node is offline or the agent does not report it.
	Containers []orchestrator.ContainerRuntime `json:"containers,omitempty"`
	// Health is the state the service was last seen going into, and since when.
	Health *orchestrator.HealthChange `json:"health,omitempty"`
	// ImageCheck is the last "check for update" of an image service, gone after its next deploy.
	ImageCheck *orchestrator.ImageCheck `json:"imageCheck,omitempty"`
	// Icon is absent when the console should draw the type icon.
	Icon *orchestrator.ServiceIcon `json:"icon,omitempty"`
	// Pinned services sort first in lists; Notes is the operator's own free-text note.
	Pinned           bool                     `json:"pinned"`
	Notes            string                   `json:"notes,omitempty"`
	ProjectID        string                   `json:"projectId"`
	NodeID           string                   `json:"nodeId"`
	NodeName         string                   `json:"nodeName,omitempty"`
	Name             string                   `json:"name"`
	Slug             string                   `json:"slug"`
	Type             string                   `json:"type"`
	Upstream         string                   `json:"upstream,omitempty"`
	Status           string                   `json:"status"`
	Repository       string                   `json:"repository,omitempty"`
	Branch           string                   `json:"branch,omitempty"`
	CommitHash       string                   `json:"commitHash,omitempty"`
	Dockerfile       string                   `json:"dockerfile,omitempty"`
	BuildCommand     string                   `json:"buildCommand,omitempty"`
	ComposeFile      string                   `json:"composeFile,omitempty"`
	ComposeServices  []ComposeServiceResponse `json:"composeServices,omitempty"`
	Image            string                   `json:"image,omitempty"`
	DatabaseType     string                   `json:"databaseType,omitempty"`
	DatabaseVersion  string                   `json:"databaseVersion,omitempty"`
	ConnectionString string                   `json:"connectionString,omitempty"`
	// InternalConnectionString is for other containers on the node of the database.
	InternalConnectionString string                            `json:"internalConnectionString,omitempty"`
	Ports                    []int32                           `json:"ports"`
	PortMappings             []orchestrator.ServicePortMapping `json:"portMappings"`
	Volumes                  []orchestrator.ServiceVolume      `json:"volumes"`
	WatchPaths               []string                          `json:"watchPaths"`
	TriggerType              string                            `json:"triggerType"`
	TagPattern               string                            `json:"tagPattern"`
	Domains                  []string                          `json:"domains"`
	DomainDetails            []ServiceDomainResponse           `json:"domainDetails,omitempty"`
	// OpenPorts are the ports of the node that reach the service without Traefik.
	OpenPorts               []string                    `json:"openPorts,omitempty"`
	PublishToHost           bool                        `json:"publishToHost"`
	AutoRollbackEnabled     bool                        `json:"autoRollbackEnabled"`
	Replicas                int64                       `json:"replicas"`
	Limits                  ServiceLimitsResponse       `json:"limits"`
	Usage                   *ServiceUsageResponse       `json:"usage,omitempty"`
	AutoScaling             *ServiceAutoScalingResponse `json:"autoScaling,omitempty"`
	EnvVars                 []ServiceEnvVarResponse     `json:"envVars,omitempty"`
	LastDeployment          *DeploymentResponse         `json:"lastDeployment,omitempty"`
	MaintenanceMode         bool                        `json:"maintenanceMode"`
	HealthCheckPath         string                      `json:"healthCheckPath,omitempty"`
	HealthCheckPort         int32                       `json:"healthCheckPort,omitempty"`
	HealthCheckInterval     int32                       `json:"healthCheckInterval,omitempty"`
	HealthCheckTimeout      int32                       `json:"healthCheckTimeout,omitempty"`
	HealthCheckRetries      int32                       `json:"healthCheckRetries,omitempty"`
	HealthCheckInitialDelay int32                       `json:"healthCheckInitialDelay,omitempty"`
	RegistryID              string                      `json:"registryId,omitempty"`
	CreatedAt               string                      `json:"createdAt"`
	UpdatedAt               string                      `json:"updatedAt"`
}

type ServiceEnrichment struct {
	DomainDetails       []ServiceDomainResponse
	SwapMB              int64
	Usage               *ServiceUsageResponse
	AutoScaling         *ServiceAutoScalingResponse
	AutoRollbackEnabled *bool
}

func extractAutoScaling(s db.Service) ServiceAutoScalingResponse {
	asMetric := s.AutoScalingMetric
	if asMetric == "" {
		asMetric = "cpu"
	}
	minR := s.MinReplicas
	if minR <= 0 {
		minR = 1
	}
	maxR := s.MaxReplicas
	if maxR <= 0 {
		maxR = 5
	}
	targetCPU := s.TargetCpuPercent
	if targetCPU <= 0 {
		targetCPU = 80.0
	}
	targetMem := s.TargetMemoryPercent
	if targetMem <= 0 {
		targetMem = 80.0
	}
	scaleDownCPU := s.ScaleDownCpuPercent
	if scaleDownCPU <= 0 {
		scaleDownCPU = 25.0
	}
	cooldownSec := s.CooldownSeconds
	if cooldownSec <= 0 {
		cooldownSec = 60
	}

	return ServiceAutoScalingResponse{
		Enabled:             s.AutoScalingEnabled == 1,
		MinReplicas:         minR,
		MaxReplicas:         maxR,
		TargetCPUPercent:    targetCPU,
		Metric:              asMetric,
		TargetMemoryPercent: targetMem,
		ScaleDownCPUPercent: scaleDownCPU,
		CooldownSeconds:     cooldownSec,
	}
}

// maskConnectionString redacts the password component of a database connection URI
// (e.g. postgresql://user:secret@host/db -> postgresql://user:********@host/db).
func maskConnectionString(raw string) string {
	if raw == "" {
		return ""
	}
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd == -1 {
		return raw
	}
	rest := raw[schemeEnd+3:]
	atIdx := strings.Index(rest, "@")
	if atIdx == -1 {
		return raw
	}
	// Ensure '@' appears before path/query delimiters
	if slashIdx := strings.IndexAny(rest, "/?"); slashIdx != -1 && slashIdx < atIdx {
		return raw
	}
	userInfo := rest[:atIdx]
	colonIdx := strings.Index(userInfo, ":")
	if colonIdx == -1 {
		return raw
	}
	return raw[:schemeEnd+3] + userInfo[:colonIdx+1] + "********" + rest[atIdx:]
}

// applyConnections sets the connection strings of a database, without its password.
func applyConnections(r *ServiceResponse, orch *orchestrator.Orchestrator, s db.Service, node db.Node) {
	host, internal := orch.DatabaseConnections(s, node)
	r.ConnectionString, r.InternalConnectionString = maskConnectionString(host), maskConnectionString(internal)
}

func applyOOM(r *ServiceResponse, s orchestrator.OOMSummary) {
	if s.Kills == 0 {
		return
	}
	r.OOMKills = s.Kills
	r.LastOOMAt = s.Last.Format(time.RFC3339)
}

const (
	composeLimitsMessage   = "CPU and memory limits do not apply to a Docker Compose service. Set cpus and mem_limit per service in the compose file."
	composeReplicasMessage = "Replicas and autoscaling do not apply to a Docker Compose service. Set deploy.replicas per service in the compose file."
)

func serviceUsage(pt orchestrator.ServiceTelemetryPoint, node db.Node) *ServiceUsageResponse {
	limit := pt.MemoryLimitMB
	// Docker gives a container without a limit the memory of the host, once per container.
	if node.MemoryTotalMb > 0 {
		limit = min(limit, node.MemoryTotalMb)
	}
	return &ServiceUsageResponse{
		CPUPercent:      pt.CPUPercent,
		MemoryUsedMB:    pt.MemoryUsedMB,
		MemoryLimitMB:   limit,
		NetworkRxKBps:   pt.NetworkRxKBps,
		NetworkTxKBps:   pt.NetworkTxKBps,
		ContainerState:  pt.State,
		ContainerHealth: pt.Health,
	}
}

func mapServiceToResponse(s db.Service, domains []string, envVars []ServiceEnvVarResponse, enrichments ...ServiceEnrichment) ServiceResponse {
	var ports []int32
	_ = json.Unmarshal([]byte(s.Ports), &ports)
	if ports == nil {
		ports = []int32{80}
	}

	var volumes []orchestrator.ServiceVolume
	if strings.TrimSpace(s.Volumes) != "" {
		_ = json.Unmarshal([]byte(s.Volumes), &volumes)
	}
	if volumes == nil {
		volumes = []orchestrator.ServiceVolume{}
	}

	var portMappings []orchestrator.ServicePortMapping
	if strings.TrimSpace(s.PortMappings) != "" {
		_ = json.Unmarshal([]byte(s.PortMappings), &portMappings)
	}
	if portMappings == nil {
		portMappings = []orchestrator.ServicePortMapping{}
	}

	var watchPaths []string
	if s.WatchPaths != "" {
		_ = json.Unmarshal([]byte(s.WatchPaths), &watchPaths)
	}
	if watchPaths == nil {
		watchPaths = []string{}
	}
	triggerType := strings.TrimSpace(s.TriggerType)
	if triggerType == "" {
		triggerType = "push"
	}

	var details []ServiceDomainResponse
	swapMb := s.SwapLimitMb
	var usage *ServiceUsageResponse
	as := extractAutoScaling(s)
	autoScaling := &as
	autoRollbackEnabled := s.AutoRollbackEnabled != 0

	if len(enrichments) > 0 {
		e := enrichments[0]
		if len(e.DomainDetails) > 0 {
			details = e.DomainDetails
		}
		if e.SwapMB != 0 {
			swapMb = e.SwapMB
		}
		if e.Usage != nil {
			usage = e.Usage
		}
		if e.AutoScaling != nil {
			autoScaling = e.AutoScaling
		}
		if e.AutoRollbackEnabled != nil {
			autoRollbackEnabled = *e.AutoRollbackEnabled
		}
	}

	var targets []string
	for _, d := range details {
		targets = append(targets, d.TargetService)
	}

	if orchestrator.IsCompose(s) {
		// Older rows hold values that no container of the stack ever had.
		s.CpuLimit, s.MemoryLimitMb, swapMb, s.Replicas = 0, 0, 0, 1
	}

	return ServiceResponse{
		ID:                  s.ID,
		ProjectID:           s.ProjectID,
		NodeID:              s.NodeID,
		Name:                s.Name,
		Slug:                s.Slug,
		Type:                orchestrator.NormalizeServiceType(s.Type, s.Image, s.Repository, s.ComposeFile),
		Status:              shownStatus(s),
		Repository:          s.Repository,
		Branch:              s.Branch,
		CommitHash:          s.CommitHash,
		Dockerfile:          orchestrator.EffectiveDockerfile(s),
		BuildCommand:        s.BuildCommand,
		ComposeFile:         s.ComposeFile,
		ComposeServices:     composeServiceResponses(s.ComposeFile),
		Image:               s.Image,
		DatabaseType:        s.DatabaseType,
		DatabaseVersion:     s.DatabaseVersion,
		Ports:               ports,
		PortMappings:        portMappings,
		Volumes:             volumes,
		WatchPaths:          watchPaths,
		TriggerType:         triggerType,
		TagPattern:          s.TagPattern,
		Domains:             domains,
		DomainDetails:       details,
		OpenPorts:           orchestrator.OpenPorts(s, targets),
		PublishToHost:       s.PublishToHost != 0,
		AutoRollbackEnabled: autoRollbackEnabled,
		Replicas:            s.Replicas,
		Limits: ServiceLimitsResponse{
			CPUCores: s.CpuLimit,
			MemoryMB: s.MemoryLimitMb,
			SwapMB:   swapMb,
		},
		Usage:                   usage,
		AutoScaling:             autoScaling,
		EnvVars:                 envVars,
		MaintenanceMode:         s.MaintenanceMode != 0,
		HealthCheckPath:         s.HealthCheckPath,
		HealthCheckPort:         int32(s.HealthCheckPort),
		HealthCheckInterval:     int32(s.HealthCheckInterval),
		HealthCheckTimeout:      int32(s.HealthCheckTimeout),
		HealthCheckRetries:      int32(s.HealthCheckRetries),
		HealthCheckInitialDelay: int32(s.HealthCheckInitialDelay),
		RegistryID:              s.RegistryID,
		CreatedAt:               s.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:               s.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

func registerServiceRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/services", func(r chi.Router) {
		// POST /api/v1/services
		r.Post("/", func(w http.ResponseWriter, r *http.Request) {
			var req CreateServiceRequest
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			req.Name = strings.TrimSpace(req.Name)
			if req.Name == "" {
				RespondError(w, http.StatusBadRequest, "service name is required")
				return
			}

			req.Slug = strings.TrimSpace(req.Slug)
			if req.Slug != "" {
				if !isValidSlug(req.Slug) {
					RespondError(w, http.StatusBadRequest, "invalid slug: must contain only lowercase letters, numbers, and hyphens")
					return
				}
			} else {
				derived := strings.ReplaceAll(strings.ToLower(req.Name), " ", "-")
				if !isValidSlug(derived) {
					RespondError(w, http.StatusBadRequest, "invalid slug derived from name: provide an explicit lowercase alphanumeric slug")
					return
				}
				req.Slug = derived
			}

			for _, p := range req.Ports {
				if p < 1 || p > 65535 {
					RespondError(w, http.StatusBadRequest, "invalid port: must be between 1 and 65535")
					return
				}
			}

			normalizedVolumes, volErr := orchestrator.ValidateAndNormalizeVolumes(req.Volumes)
			if volErr != nil {
				RespondError(w, http.StatusBadRequest, volErr.Error())
				return
			}

			volumesJSON, _ := json.Marshal(normalizedVolumes)
			if refuseRestricted(w, r, orch, db.Service{NodeID: req.NodeID, Slug: req.Slug, Type: req.Type, Image: req.Image, Repository: req.Repository, ComposeFile: req.ComposeFile, Volumes: string(volumesJSON)}) {
				return
			}

			normalizedPortMappings, pmErr := orchestrator.ValidateAndNormalizePortMappings(req.PortMappings)
			if pmErr != nil {
				RespondError(w, http.StatusBadRequest, pmErr.Error())
				return
			}

			normalizedTriggerType, ttErr := orchestrator.ValidateTriggerType(req.TriggerType)
			if ttErr != nil {
				RespondError(w, http.StatusBadRequest, ttErr.Error())
				return
			}
			normalizedWatchPaths := orchestrator.NormalizeWatchPaths(req.WatchPaths)
			normalizedTagPattern := strings.TrimSpace(req.TagPattern)

			createReplicas := int64(1)
			if req.Replicas != nil {
				if *req.Replicas < 1 || *req.Replicas > 20 {
					RespondError(w, http.StatusBadRequest, "invalid replicas: must be between 1 and 20")
					return
				}
				createReplicas = *req.Replicas
			}

			compose := orchestrator.NormalizeServiceType(req.Type, req.Image, req.Repository, req.ComposeFile) == "compose"
			if compose && createReplicas > 1 {
				RespondError(w, http.StatusBadRequest, composeReplicasMessage)
				return
			}

			for i, d := range req.Domains {
				cleanDom := strings.TrimSpace(strings.ToLower(d))
				if !isValidServiceDomain(cleanDom) {
					RespondError(w, http.StatusBadRequest, "invalid domain format")
					return
				}
				req.Domains[i] = cleanDom
			}
			if len(req.Domains) > 0 && strings.ToLower(strings.TrimSpace(req.Type)) != "database" &&
				refuseDomainWithoutIngress(w, r.Context(), orch, req.NodeID) {
				return
			}

			svcType := strings.ToLower(strings.TrimSpace(req.Type))
			if svcType == orchestrator.TypeExternal {
				if req = externalRequest(req); refuseDomainWithoutIngress(w, r.Context(), orch, req.NodeID) || !permitUpstream(w, r, orch, req.NodeID, &req.Upstream) {
					return
				}
			} else if svcType != "database" {
				if strings.TrimSpace(req.Image) == "" && strings.TrimSpace(req.Repository) == "" && strings.TrimSpace(req.ComposeFile) == "" {
					RespondError(w, http.StatusBadRequest, "app service requires an image, repository, or composeFile")
					return
				}
			}
			if err := errors.Join(orchestrator.ValidateComposeFile(req.ComposeFile), orchestrator.ValidateRepository(req.Repository)); err != nil {
				RespondError(w, http.StatusBadRequest, err.Error())
				return
			}

			if req.ProjectID != "" {
				if _, err := orch.Queries().GetProjectByID(r.Context(), req.ProjectID); err != nil {
					RespondError(w, http.StatusBadRequest, "project not found")
					return
				}
			}

			var assignedNode *db.Node
			if req.NodeID != "" {
				n, err := orch.Queries().GetNodeByID(r.Context(), req.NodeID)
				if err != nil {
					RespondError(w, http.StatusBadRequest, "node not found")
					return
				}
				assignedNode = &n
			}

			var createCPU *float64
			var createMem *int64
			var createSwap *int64
			if req.Limits != nil {
				createCPU = req.Limits.CPUCores
				createMem = req.Limits.MemoryMB
				createSwap = req.Limits.SwapMB
			}
			if createCPU == nil {
				if req.CPUCores != nil {
					createCPU = req.CPUCores
				} else if req.CPULimit != nil {
					createCPU = req.CPULimit
				}
			}
			if createMem == nil {
				if req.MemoryMB != nil {
					createMem = req.MemoryMB
				} else if req.MemoryLimitMB != nil {
					createMem = req.MemoryLimitMB
				}
			}
			if err := validateResourceLimits(createCPU, createMem, createSwap, assignedNode); err != nil {
				RespondError(w, http.StatusBadRequest, err.Error())
				return
			}

			if len(req.Domains) > 0 && req.Type != "database" {
				if _, err := orchestrator.ResolveDomainTarget(db.Service{ComposeFile: req.ComposeFile}, ""); err != nil {
					RespondError(w, http.StatusBadRequest, "domains: "+err.Error()+"; add the domain after creating the service to choose its target")
					return
				}
			}

			// The console sends envVars, with a secret flag per variable; environmentVars is the
			// plain map.
			plainEnv, secretEnv := map[string]string{}, map[string]bool{}
			for k, v := range req.EnvironmentVars {
				plainEnv[k] = v
			}
			for _, v := range req.EnvVars {
				if v.Key == "" {
					continue
				}
				if _, taken := plainEnv[v.Key]; taken {
					RespondError(w, http.StatusBadRequest, fmt.Sprintf("%v: %s is set twice", errInvalidEnv, v.Key))
					return
				}
				plainEnv[v.Key], secretEnv[v.Key] = v.Value, v.IsSecret
			}
			for k, v := range plainEnv {
				if err := refuseCiphertext(k, v); err != nil {
					respondEnvError(w, err)
					return
				}
			}

			srv, err := orch.CreateService(r.Context(), orchestrator.CreateServiceParams{
				Upstream:         req.Upstream,
				ProjectID:        req.ProjectID,
				NodeID:           req.NodeID,
				Name:             req.Name,
				Slug:             req.Slug,
				Type:             req.Type,
				Repository:       req.Repository,
				Branch:           req.Branch,
				Dockerfile:       req.Dockerfile,
				ComposeFile:      req.ComposeFile,
				Image:            req.Image,
				Ports:            req.Ports,
				PortMappings:     normalizedPortMappings,
				Volumes:          normalizedVolumes,
				WatchPaths:       normalizedWatchPaths,
				TriggerType:      normalizedTriggerType,
				TagPattern:       normalizedTagPattern,
				Replicas:         createReplicas,
				Domains:          req.Domains,
				EnvironmentVars:  plainEnv,
				SecretEnv:        secretEnv,
				PublishToHost:    req.PublishToHost,
				DatabaseType:     req.DatabaseType,
				DatabaseVersion:  req.DatabaseVersion,
				ConnectionString: req.ConnectionString,
				RegistryID:       req.RegistryID,
				CPULimit:         createCPU,
				MemoryLimitMB:    createMem,
			})
			if err != nil {
				if errors.Is(err, orchestrator.ErrSlugTaken) || errors.Is(err, orchestrator.ErrDomainTaken) {
					RespondError(w, http.StatusConflict, err.Error())
					return
				}
				if isSQLiteUniqueErr(err) {
					RespondError(w, http.StatusConflict, "service with this slug already exists")
					return
				}
				RespondError(w, deployErrorStatus(err), err.Error())
				return
			}

			envVars := make([]ServiceEnvVarResponse, 0)
			stored, err := orch.Queries().ListServiceEnvVars(r.Context(), srv.ID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			for _, ev := range stored {
				envVars = append(envVars, ServiceEnvVarResponse{
					ID:       ev.ID,
					Key:      ev.Key,
					Value:    maskIfSecret(ev.Value, ev.IsSecret == 1),
					IsSecret: ev.IsSecret == 1,
				})
			}

			orch.RequestPlaceholderSync(srv.NodeID)
			domains := req.Domains
			if srv.Type == "database" {
				domains = nil // a database has no domains
			}
			res := mapServiceToResponse(*srv, domains, envVars)
			if srv.Type == orchestrator.TypeExternal {
				res.Upstream = req.Upstream
				if err := orch.SyncServiceRoutes(r.Context(), srv.ID); err != nil {
					res.Warning = "The node did not take the route yet: " + err.Error()
				}
			}
			// The only answer with the password in it.
			node, _ := orch.Queries().GetNodeByID(r.Context(), srv.NodeID)
			res.ConnectionString, res.InternalConnectionString = orch.DatabaseConnections(*srv, node)
			if compose && ((createCPU != nil && *createCPU > 0) || (createMem != nil && *createMem > 0)) {
				res.Warning = composeLimitsMessage
			}
			RespondJSON(w, http.StatusCreated, res)
		})

		// GET /api/v1/services
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			services, err := orch.Queries().ListAllServices(r.Context())
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			oomByService := orch.OOMSummaries(r.Context())
			upstreams, _ := orch.Upstreams(r.Context())
			nodes, _ := orch.Queries().ListNodes(r.Context())
			nodeMap := make(map[string]db.Node, len(nodes))
			for _, n := range nodes {
				nodeMap[n.ID] = n
			}

			domainsByService := make(map[string][]string)
			domainDetailsByService := make(map[string][]ServiceDomainResponse)
			certs := orch.DomainCertificates(r.Context())
			if rows, err := orch.DB().QueryContext(r.Context(), "SELECT service_id, id, domain, ssl, is_primary, port, path, internal_path, target_service, certificate_type, created_at, basic_auth FROM service_domains"); err == nil {
				for rows.Next() {
					var sID string
					var d db.ServiceDomain
					if err := rows.Scan(&sID, &d.ID, &d.Domain, &d.Ssl, &d.IsPrimary, &d.Port, &d.Path, &d.InternalPath, &d.TargetService, &d.CertificateType, &d.CreatedAt, &d.BasicAuth); err == nil {
						domainsByService[sID] = append(domainsByService[sID], d.Domain)
						domainDetailsByService[sID] = append(domainDetailsByService[sID], newDomainResponse(d, certs))
					}
				}
				_ = rows.Close()
			}

			envVarsByService := make(map[string][]ServiceEnvVarResponse)
			if rows, err := orch.DB().QueryContext(r.Context(), "SELECT id, service_id, key, value, is_secret FROM service_env_vars"); err == nil {
				for rows.Next() {
					var id, sID, key, val string
					var isSecret int64
					if err := rows.Scan(&id, &sID, &key, &val, &isSecret); err == nil {
						maskedVal := val
						if isSecret == 1 || strings.Contains(strings.ToUpper(key), "PASSWORD") {
							maskedVal = secretMask
						}
						envVarsByService[sID] = append(envVarsByService[sID], ServiceEnvVarResponse{
							ID:       id,
							Key:      key,
							Value:    maskedVal,
							IsSecret: isSecret == 1,
						})
					}
				}
				_ = rows.Close()
			}

			opsByService := loadServiceOps(r, orch)
			imageChecks := orch.ImageChecks(r.Context())
			icons := orch.ServiceIcons(r.Context())
			latestDeps := make(map[string]DeploymentResponse)
			if rows, err := orch.DB().QueryContext(r.Context(), `
				SELECT id, service_id, commit_hash, commit_message, branch, author, status, url, steps, duration_ms, started_at, finished_at, created_at
				FROM (
					SELECT id, service_id, commit_hash, commit_message, branch, author, status, url, steps, duration_ms, started_at, finished_at, created_at,
					       ROW_NUMBER() OVER (PARTITION BY service_id ORDER BY created_at DESC, rowid DESC, id DESC) as rn
					FROM deployments
				) WHERE rn = 1
			`); err == nil {
				for rows.Next() {
					var d db.Deployment
					if err := rows.Scan(
						&d.ID, &d.ServiceID, &d.CommitHash, &d.CommitMessage, &d.Branch,
						&d.Author, &d.Status, &d.Url, &d.Steps, &d.DurationMs,
						&d.StartedAt, &d.FinishedAt, &d.CreatedAt,
					); err == nil {
						d.Steps = lastStepLogs(d.Steps)
						latestDeps[d.ServiceID] = mapDeploymentToResponse(d)
					}
				}
				_ = rows.Close()
			}

			res := make([]ServiceResponse, 0, len(services))
			for _, s := range services {
				node, hasNode := nodeMap[s.NodeID]
				nodeName := ""
				if hasNode {
					nodeName = node.Name
					if node.Status == "offline" && s.Status != "stopped" && s.Status != orchestrator.StatusNotDeployed {
						s.Status = "unhealthy"
					}
				}

				domains := domainsByService[s.ID]
				if domains == nil {
					domains = []string{}
				}
				envVars := envVarsByService[s.ID]
				if envVars == nil {
					envVars = []ServiceEnvVarResponse{}
				}
				var usage *ServiceUsageResponse
				if !hasNode || node.Status != "offline" {
					if pt, ok := orch.GetLatestServiceTelemetry(s.ID, s.Slug); ok {
						usage = serviceUsage(pt, node)
					}
				}
				sResp := mapServiceToResponse(s, domains, envVars, ServiceEnrichment{
					Usage:         usage,
					DomainDetails: domainDetailsByService[s.ID],
				})
				sResp.Upstream = upstreams[s.ID]
				applyOOM(&sResp, oomByService[s.ID])
				if usage != nil {
					sResp.Containers = orch.GetServiceContainerRuntimes(s.ID, s.Slug)
					applyRepositoryCompose(&sResp, orch, s)
				}
				applyConnections(&sResp, orch, s, node)
				if nodeName != "" {
					sResp.NodeName = nodeName
				}
				if latest, ok := latestDeps[s.ID]; ok {
					sResp.LastDeployment = &latest
				}
				if health, ok := orch.CurrentHealth(s.ID); ok {
					sResp.Health = &health
				}
				applyServiceOps(&sResp, opsByService)
				sResp.Icon = icons[s.ID]
				if check, ok := imageChecks[s.ID]; ok {
					sResp.ImageCheck = &check
				}
				res = append(res, sResp)
			}
			pinnedFirst(res)

			RespondJSON(w, http.StatusOK, res)
		})

		// GET /api/v1/services/{id}
		r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "service not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			node, _ := orch.Queries().GetNodeByID(r.Context(), srv.NodeID)
			if node.Status == "offline" && srv.Status != "stopped" && srv.Status != orchestrator.StatusNotDeployed {
				srv.Status = "unhealthy"
			}

			domainsDB, _ := orch.Queries().ListServiceDomains(r.Context(), srv.ID)
			domains := make([]string, 0, len(domainsDB))
			domainDetails := make([]ServiceDomainResponse, 0, len(domainsDB))
			certs := orch.DomainCertificates(r.Context())
			for _, d := range domainsDB {
				domains = append(domains, d.Domain)
				domainDetails = append(domainDetails, newDomainResponse(d, certs))
			}

			envDB, _ := orch.Queries().ListServiceEnvVars(r.Context(), srv.ID)
			envVars := make([]ServiceEnvVarResponse, 0, len(envDB))
			for _, ev := range envDB {
				envVars = append(envVars, ServiceEnvVarResponse{
					ID:       ev.ID,
					Key:      ev.Key,
					Value:    maskIfSecret(ev.Value, ev.IsSecret == 1),
					IsSecret: ev.IsSecret == 1,
				})
			}

			var usage *ServiceUsageResponse
			if pt, ok := orch.GetLatestServiceTelemetry(srv.ID, srv.Slug); ok && node.Status != "offline" {
				usage = serviceUsage(pt, node)
			}

			sResp := mapServiceToResponse(srv, domains, envVars, ServiceEnrichment{
				DomainDetails: domainDetails,
				Usage:         usage,
			})
			sResp.Upstream, _ = orch.Upstream(r.Context(), srv.ID)
			applyOOM(&sResp, orch.OOMSummaries(r.Context())[srv.ID])
			applyServiceOps(&sResp, loadServiceOps(r, orch))
			if health, ok := orch.CurrentHealth(srv.ID); ok {
				sResp.Health = &health
			}
			sResp.Icon = orch.ServiceIcons(r.Context())[srv.ID]
			if check, ok := orch.ImageChecks(r.Context())[srv.ID]; ok {
				sResp.ImageCheck = &check
			}
			if usage != nil {
				sResp.Containers = orch.GetServiceContainerRuntimes(srv.ID, srv.Slug)
				applyRepositoryCompose(&sResp, orch, srv)
			}
			applyConnections(&sResp, orch, srv, node)
			if node.Name != "" {
				sResp.NodeName = node.Name
			}
			if deps, depErr := queryEnrichedDeployments(r.Context(), orch, srv.ID, nil, 1, 0, false); depErr == nil && len(deps) > 0 {
				if dep, depErr := orch.GetDeployment(r.Context(), deps[0].ID); depErr == nil {
					latest := mapDeploymentToResponse(dep)
					sResp.LastDeployment = &latest
				}
			}

			RespondJSON(w, http.StatusOK, sResp)
		})

		// DELETE /api/v1/services/{id}
		r.Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, _ := orch.Queries().GetServiceByID(r.Context(), id)
			targetName := id
			if srv.Name != "" {
				targetName = srv.Name
			}
			if refuseUnprotecting(w, r, orch, id, allDomains) {
				return
			}

			// Clean up running container and Traefik routing on the agent node
			if srv.ID != "" && srv.NodeID != "" && srv.Slug != "" {
				containerName := "tako-app-" + srv.Slug
				_ = orch.DispatchContainerAction(r.Context(), srv.NodeID, containerName, "remove")
			}

			if err := orch.Queries().DeleteService(r.Context(), id); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			orch.RequestPlaceholderSync(srv.NodeID)

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "delete_service",
				TargetType: "service",
				TargetID:   id,
				TargetName: targetName,
			})

			RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
		})

		// PATCH /api/v1/services/{id}
		r.Patch("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}

			var req struct {
				Status              string                             `json:"status"`
				Action              string                             `json:"action"`
				Name                *string                            `json:"name"`
				NodeID              *string                            `json:"nodeId"`
				Ports               *[]int32                           `json:"ports"`
				Repository          *string                            `json:"repository"`
				Branch              *string                            `json:"branch"`
				CommitHash          *string                            `json:"commitHash"`
				Dockerfile          *string                            `json:"dockerfile"`
				BuildCommand        *string                            `json:"buildCommand"`
				ComposeFile         *string                            `json:"composeFile"`
				Image               *string                            `json:"image"`
				Replicas            *int64                             `json:"replicas"`
				PublishToHost       *bool                              `json:"publishToHost"`
				Volumes             *[]orchestrator.ServiceVolume      `json:"volumes"`
				PortMappings        *[]orchestrator.ServicePortMapping `json:"portMappings"`
				WatchPaths          *[]string                          `json:"watchPaths"`
				TriggerType         *string                            `json:"triggerType"`
				TagPattern          *string                            `json:"tagPattern"`
				AutoRollbackEnabled *bool                              `json:"autoRollbackEnabled"`
				Limits              *struct {
					CPUCores *float64 `json:"cpuCores"`
					MemoryMB *int64   `json:"memoryMb"`
					SwapMB   *int64   `json:"swapMb"`
				} `json:"limits"`
				CPUCores      *float64 `json:"cpuCores,omitempty"`
				CPULimit      *float64 `json:"cpuLimit,omitempty"`
				MemoryMB      *int64   `json:"memoryMb,omitempty"`
				MemoryLimitMB *int64   `json:"memoryLimitMb,omitempty"`
				AutoScaling   *struct {
					Enabled             *bool    `json:"enabled"`
					MinReplicas         *int64   `json:"minReplicas"`
					MaxReplicas         *int64   `json:"maxReplicas"`
					TargetCPUPercent    *float64 `json:"targetCpuPercent"`
					Metric              *string  `json:"metric"`
					TargetMemoryPercent *float64 `json:"targetMemoryPercent"`
					ScaleDownCPUPercent *float64 `json:"scaleDownCpuPercent"`
					CooldownSeconds     *int64   `json:"cooldownSeconds"`
				} `json:"autoScaling"`
				MaintenanceMode         *bool          `json:"maintenanceMode"`
				HealthCheckPath         *string        `json:"healthCheckPath"`
				HealthCheckPort         *int32         `json:"healthCheckPort"`
				HealthCheckInterval     *int32         `json:"healthCheckInterval"`
				HealthCheckTimeout      *int32         `json:"healthCheckTimeout"`
				HealthCheckRetries      *int32         `json:"healthCheckRetries"`
				HealthCheckInitialDelay *int32         `json:"healthCheckInitialDelay"`
				RegistryID              *string        `json:"registryId"`
				EnvVars                 *[]envVarInput `json:"envVars"`
				Domains                 *[]struct {
					Domain        string `json:"domain"`
					Port          int64  `json:"port"`
					Path          string `json:"path"`
					InternalPath  string `json:"internalPath"`
					SSL           *bool  `json:"ssl"`
					IsPrimary     bool   `json:"isPrimary"`
					TargetService string `json:"targetService"`
				} `json:"domains"`
			}
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			if srv.Type == orchestrator.TypeExternal {
				rest := req
				rest.Name, rest.MaintenanceMode, rest.Domains = nil, nil, nil
				if !reflect.ValueOf(rest).IsZero() {
					RespondError(w, http.StatusConflict, orchestrator.ErrExternal.Error())
					return
				}
			}
			if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
				RespondError(w, http.StatusBadRequest, "service name cannot be empty")
				return
			}
			if req.Replicas != nil && (*req.Replicas < 1 || *req.Replicas > 20) {
				RespondError(w, http.StatusBadRequest, "invalid replicas: must be between 1 and 20")
				return
			}
			if srv.Status == orchestrator.StatusNotDeployed && (req.Status != "" || req.Action != "") {
				RespondError(w, http.StatusConflict, orchestrator.ErrNotDeployed.Error())
				return
			}
			if req.Status != "" || req.Action != "" {
				end, ok := orch.BeginManualAction(id)
				if !ok {
					RespondError(w, http.StatusConflict, "a volume of this service is being restored, wait for it to end before you start, stop or restart it")
					return
				}
				defer end()
			}
			compose := orchestrator.IsCompose(srv)
			if req.Ports != nil {
				if srv.Type == "database" {
					RespondError(w, http.StatusBadRequest, "the port of a database follows its engine")
					return
				}
				for _, p := range *req.Ports {
					if p < 1 || p > 65535 {
						RespondError(w, http.StatusBadRequest, "invalid port: must be between 1 and 65535")
						return
					}
				}
			}
			if compose && ((req.Replicas != nil && *req.Replicas > 1) || (req.AutoScaling != nil && req.AutoScaling.Enabled != nil && *req.AutoScaling.Enabled)) {
				RespondError(w, http.StatusBadRequest, composeReplicasMessage)
				return
			}
			if req.HealthCheckPort != nil && (*req.HealthCheckPort < 0 || *req.HealthCheckPort > 65535) {
				RespondError(w, http.StatusBadRequest, "invalid health check port: must be between 0 and 65535")
				return
			}
			if req.Repository != nil {
				if err := orchestrator.ValidateRepository(*req.Repository); err != nil {
					RespondError(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			if req.ComposeFile != nil {
				if err := orchestrator.ValidateComposeFile(*req.ComposeFile); err != nil {
					RespondError(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			var validatedVolumes *[]orchestrator.ServiceVolume
			if req.Volumes != nil {
				nv, volErr := orchestrator.ValidateAndNormalizeVolumes(*req.Volumes)
				if volErr != nil {
					RespondError(w, http.StatusBadRequest, volErr.Error())
					return
				}
				validatedVolumes = &nv
			}
			volumesChanged := validatedVolumes != nil && !slices.Equal(*validatedVolumes, storedVolumes(srv))
			next := srv
			if volumesChanged {
				b, _ := json.Marshal(*validatedVolumes)
				next.Volumes = string(b)
			}
			if req.NodeID != nil {
				next.NodeID = *req.NodeID
			}
			changesWhatRuns := volumesChanged || req.EnvVars != nil || changed(req.NodeID, srv.NodeID) ||
				changed(req.Image, srv.Image) || changed(req.Repository, srv.Repository) || changed(req.Branch, srv.Branch) ||
				changed(req.CommitHash, srv.CommitHash) || changed(req.Dockerfile, srv.Dockerfile) || changed(req.BuildCommand, srv.BuildCommand)
			if changed(req.ComposeFile, srv.ComposeFile) && refuseHostAccess(w, r) {
				return
			}
			if changesWhatRuns && (refuseRestricted(w, r, orch, srv) || refuseRestricted(w, r, orch, next)) {
				return
			}
			var validatedPortMappings *[]orchestrator.ServicePortMapping
			if req.PortMappings != nil {
				npm, pmErr := orchestrator.ValidateAndNormalizePortMappings(*req.PortMappings)
				if pmErr != nil {
					RespondError(w, http.StatusBadRequest, pmErr.Error())
					return
				}
				validatedPortMappings = &npm
			}
			var validatedWatchPaths *[]string
			if req.WatchPaths != nil {
				nwp := orchestrator.NormalizeWatchPaths(*req.WatchPaths)
				validatedWatchPaths = &nwp
			}
			var validatedTriggerType *string
			if req.TriggerType != nil {
				ntt, ttErr := orchestrator.ValidateTriggerType(*req.TriggerType)
				if ttErr != nil {
					RespondError(w, http.StatusBadRequest, ttErr.Error())
					return
				}
				validatedTriggerType = &ntt
			}
			var validatedTagPattern *string
			if req.TagPattern != nil {
				ntp := strings.TrimSpace(*req.TagPattern)
				validatedTagPattern = &ntp
			}
			if req.Domains != nil {
				current := map[string]bool{} // domains the service already has
				if existing, err := orch.Queries().ListServiceDomains(r.Context(), id); err == nil {
					for _, e := range existing {
						current[e.Domain] = true
					}
				}
				kept := map[string]bool{}
				for _, d := range *req.Domains {
					kept[strings.TrimSpace(strings.ToLower(d.Domain))] = true
				}
				if refuseUnprotecting(w, r, orch, id, func(d db.ServiceDomain) bool { return !kept[d.Domain] }) {
					return
				}
				for _, d := range *req.Domains {
					dom := strings.TrimSpace(strings.ToLower(d.Domain))
					// Keeping or removing domains on a node without Traefik is fine; adding one is not.
					if dom != "" && !current[dom] && refuseDomainWithoutIngress(w, r.Context(), orch, srv.NodeID) {
						return
					}
					if !isValidServiceDomain(dom) {
						RespondError(w, http.StatusBadRequest, "invalid domain format")
						return
					}
					if reason := orchestrator.WhyNoCertificate(dom); reason != "" && !current[dom] && d.SSL != nil && *d.SSL {
						RespondError(w, http.StatusBadRequest, reason)
						return
					}
					if d.Port < 0 || d.Port > 65535 {
						RespondError(w, http.StatusBadRequest, "invalid port: must be between 1 and 65535")
						return
					}
					if _, err := orchestrator.ResolveDomainTarget(srv, d.TargetService); err != nil {
						RespondError(w, http.StatusBadRequest, err.Error())
						return
					}
					if _, _, err := normalizeDomainPaths(d.Path, d.InternalPath); err != nil {
						RespondError(w, http.StatusBadRequest, err.Error())
						return
					}
				}
			}

			var cpuPtr *float64
			var memPtr *int64
			var swapPtr *int64
			if req.Limits != nil {
				cpuPtr = req.Limits.CPUCores
				memPtr = req.Limits.MemoryMB
				swapPtr = req.Limits.SwapMB
			}
			if cpuPtr == nil {
				if req.CPUCores != nil {
					cpuPtr = req.CPUCores
				} else if req.CPULimit != nil {
					cpuPtr = req.CPULimit
				}
			}
			if memPtr == nil {
				if req.MemoryMB != nil {
					memPtr = req.MemoryMB
				} else if req.MemoryLimitMB != nil {
					memPtr = req.MemoryLimitMB
				}
			}
			if compose && ((cpuPtr != nil && *cpuPtr > 0) || (memPtr != nil && *memPtr > 0) || (swapPtr != nil && *swapPtr > 0)) {
				RespondError(w, http.StatusBadRequest, composeLimitsMessage)
				return
			}
			if cpuPtr != nil || memPtr != nil || swapPtr != nil {
				var assignedNode *db.Node
				if srv.NodeID != "" {
					if n, nErr := orch.Queries().GetNodeByID(r.Context(), srv.NodeID); nErr == nil {
						assignedNode = &n
					}
				}
				if err := validateResourceLimits(cpuPtr, memPtr, swapPtr, assignedNode); err != nil {
					RespondError(w, http.StatusBadRequest, err.Error())
					return
				}
			}

			var asEnabledPtr *bool
			var minRPtr, maxRPtr *int64
			var targetCPUPtr *float64
			var asMetricPtr *string
			var targetMemPtr *float64
			var scaleDownCPUPtr *float64
			var cooldownPtr *int64
			if req.AutoScaling != nil {
				asEnabledPtr = req.AutoScaling.Enabled
				minRPtr = req.AutoScaling.MinReplicas
				maxRPtr = req.AutoScaling.MaxReplicas
				targetCPUPtr = req.AutoScaling.TargetCPUPercent
				asMetricPtr = req.AutoScaling.Metric
				targetMemPtr = req.AutoScaling.TargetMemoryPercent
				scaleDownCPUPtr = req.AutoScaling.ScaleDownCPUPercent
				cooldownPtr = req.AutoScaling.CooldownSeconds
			}

			hasConfigUpdate := req.Name != nil || req.Repository != nil || req.Branch != nil ||
				req.CommitHash != nil || req.Dockerfile != nil || req.BuildCommand != nil || req.ComposeFile != nil ||
				req.Image != nil || req.Replicas != nil || req.Ports != nil || req.PublishToHost != nil || validatedVolumes != nil || validatedPortMappings != nil ||
				validatedWatchPaths != nil || validatedTriggerType != nil || validatedTagPattern != nil ||
				cpuPtr != nil || memPtr != nil || swapPtr != nil ||
				req.AutoScaling != nil || req.AutoRollbackEnabled != nil || req.MaintenanceMode != nil ||
				req.HealthCheckPath != nil || req.HealthCheckPort != nil || req.HealthCheckInterval != nil ||
				req.HealthCheckTimeout != nil || req.HealthCheckRetries != nil || req.HealthCheckInitialDelay != nil || req.RegistryID != nil

			movedNode := req.NodeID != nil && *req.NodeID != srv.NodeID
			if movedNode {
				_, target, ok := resolveMoveNode(w, r, orch, *req.NodeID)
				if !ok {
					return
				}
				if own, err := orch.Queries().ListServiceDomains(r.Context(), id); err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				} else if len(own) > 0 && refuseDomainWithoutIngress(w, r.Context(), orch, target.ID) {
					return
				}
				if err := orch.ChangeTargetNode(r.Context(), srv, target); err != nil {
					RespondError(w, deployErrorStatus(err), err.Error())
					return
				}
				srv.NodeID = target.ID
			}

			replicasBefore := srv.Replicas
			if hasConfigUpdate {
				updated, updateErr := orch.UpdateService(r.Context(), id, orchestrator.UpdateServiceParams{
					Name:                    req.Name,
					Repository:              req.Repository,
					Branch:                  req.Branch,
					CommitHash:              req.CommitHash,
					Dockerfile:              req.Dockerfile,
					BuildCommand:            req.BuildCommand,
					ComposeFile:             req.ComposeFile,
					Image:                   req.Image,
					Replicas:                req.Replicas,
					Ports:                   req.Ports,
					PublishToHost:           req.PublishToHost,
					Volumes:                 validatedVolumes,
					PortMappings:            validatedPortMappings,
					WatchPaths:              validatedWatchPaths,
					TriggerType:             validatedTriggerType,
					TagPattern:              validatedTagPattern,
					CPULimit:                cpuPtr,
					MemoryLimitMB:           memPtr,
					SwapLimitMB:             swapPtr,
					AutoRollbackEnabled:     req.AutoRollbackEnabled,
					AutoScalingEnabled:      asEnabledPtr,
					AutoScalingMetric:       asMetricPtr,
					TargetMemoryPercent:     targetMemPtr,
					ScaleDownCPUPercent:     scaleDownCPUPtr,
					CooldownSeconds:         cooldownPtr,
					MinReplicas:             minRPtr,
					MaxReplicas:             maxRPtr,
					TargetCPUPercent:        targetCPUPtr,
					HealthCheckPath:         req.HealthCheckPath,
					HealthCheckPort:         req.HealthCheckPort,
					HealthCheckInterval:     req.HealthCheckInterval,
					HealthCheckTimeout:      req.HealthCheckTimeout,
					HealthCheckRetries:      req.HealthCheckRetries,
					HealthCheckInitialDelay: req.HealthCheckInitialDelay,
					RegistryID:              req.RegistryID,
				})
				if updateErr != nil {
					RespondError(w, http.StatusInternalServerError, updateErr.Error())
					return
				}
				srv = *updated
				if req.MaintenanceMode != nil && *req.MaintenanceMode != (srv.MaintenanceMode != 0) {
					switched, err := setMaintenance(r.Context(), orch, srv, *req.MaintenanceMode)
					if err != nil {
						RespondError(w, maintenanceErrorStatus(err), err.Error())
						return
					}
					srv = *switched
				}

				// Dispatch live limit update to active container
				if !compose && srv.Status != orchestrator.StatusNotDeployed && (cpuPtr != nil || memPtr != nil || swapPtr != nil) {
					cpuVal := srv.CpuLimit
					if cpuPtr != nil {
						cpuVal = *cpuPtr
					}
					memVal := srv.MemoryLimitMb
					if memPtr != nil {
						memVal = *memPtr
					}
					swapVal := int64(0)
					if swapPtr != nil {
						swapVal = *swapPtr
					} else {
						_ = orch.DB().QueryRowContext(r.Context(), "SELECT swap_limit_mb FROM services WHERE id = ?", id).Scan(&swapVal)
					}
					containerName := "tako-app-" + srv.Slug
					action := fmt.Sprintf("update-limits:%f:%d:%d", cpuVal, memVal, swapVal)
					_ = orch.DispatchContainerAction(r.Context(), srv.NodeID, containerName, action)
				}
			}

			var warnings []string
			targetStatus := req.Status
			action := strings.ToLower(strings.TrimSpace(req.Action))

			if action == "start" {
				targetStatus = "healthy"
			} else if action == "stop" {
				targetStatus = "stopped"
			} else if action == "restart" {
				targetStatus = "healthy"
			}

			performed := ""
			if targetStatus != "" {
				_ = orch.Queries().UpdateServiceStatus(r.Context(), db.UpdateServiceStatusParams{
					ID:     id,
					Status: targetStatus,
				})
				// The status changes first so that nothing takes the stop for a crash.
				undoStatus := func(message string) {
					_ = orch.Queries().UpdateServiceStatus(context.WithoutCancel(r.Context()), db.UpdateServiceStatusParams{ID: id, Status: srv.Status})
					orch.RequestPlaceholderSync(srv.NodeID)
					RespondError(w, http.StatusBadGateway, message)
				}
				containerName := "tako-app-" + srv.Slug
				if targetStatus == "stopped" || action == "stop" {
					// A container that is already gone is as stopped as it gets.
					if err := orch.DispatchContainerAction(r.Context(), srv.NodeID, containerName, "stop"); err != nil && !strings.Contains(err.Error(), "No such container") {
						undoStatus("The agent did not stop the service: " + err.Error())
						return
					}
					// A stopped service keeps no route, so its domains fall back to the placeholder
					// instead of Traefik's bare 502.
					if err := orch.RemoveServiceRoutes(r.Context(), id); err != nil {
						orch.RequestPlaceholderSync(srv.NodeID)
						RespondError(w, http.StatusBadGateway, "The service is stopped, but its routes are still there: "+err.Error())
						return
					}
					performed = "stop_service"
				} else if targetStatus == "healthy" || targetStatus == "running" {
					dispatchAction := "restart"
					if srv.Status == "stopped" || action == "start" {
						dispatchAction = "start"
					}
					if err := orch.DispatchContainerAction(r.Context(), srv.NodeID, containerName, dispatchAction); err != nil {
						undoStatus("The agent did not " + dispatchAction + " the service: " + err.Error())
						return
					}
					if srv.Status == "stopped" && orch.HasLiveDeployment(r.Context(), id) {
						if err := orch.SyncServiceRoutes(r.Context(), id); err != nil {
							orch.RequestPlaceholderSync(srv.NodeID)
							RespondError(w, http.StatusBadGateway, "The service is started, but its routes are not back: "+err.Error())
							return
						}
					}
					performed = dispatchAction + "_service"
				}
				srv.Status = targetStatus
				// The placeholder says "stopped" or "not deployed" by the service's state.
				orch.RequestPlaceholderSync(srv.NodeID)
			}

			if req.EnvVars != nil {
				if _, err := saveServiceEnvVars(r.Context(), orch, id, *req.EnvVars); err != nil {
					respondEnvError(w, err)
					return
				}
				if warning := redeployForEnv(w, r.Context(), orch, srv); warning != "" {
					warnings = append(warnings, warning)
				}
			}
			// Containers and their routes are made from the replica count at deploy time. A redeploy for
			// changed variables already does that.
			if srv.Replicas != replicasBefore && w.Header().Get("X-Tako-Redeploy-Triggered") != "true" &&
				srv.MaintenanceMode == 0 && srv.Status != "stopped" && orch.HasLiveDeployment(r.Context(), id) {
				if err := orch.ApplyReplicas(r.Context(), id); err != nil {
					warnings = append(warnings, fmt.Sprintf("Saved, but the service still runs %d replicas because the redeploy did not start: %v", replicasBefore, err))
				}
			}

			if req.Domains != nil {
				basicAuth := map[string]string{}
				if existing, listErr := orch.Queries().ListServiceDomains(r.Context(), id); listErr == nil {
					for _, d := range existing {
						basicAuth[d.Domain] = d.BasicAuth
					}
				}
				tx, err := orch.DB().BeginTx(r.Context(), nil)
				if err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				}
				defer func() { _ = tx.Rollback() }()
				if _, err := tx.ExecContext(r.Context(), "DELETE FROM service_domains WHERE service_id = ?", id); err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				}
				for _, d := range *req.Domains {
					domName := strings.TrimSpace(strings.ToLower(d.Domain))
					if domName == "" {
						continue
					}
					port := d.Port
					if port <= 0 {
						port = 80
					}
					target, _ := orchestrator.ResolveDomainTarget(srv, d.TargetService)
					path, internalPath, _ := normalizeDomainPaths(d.Path, d.InternalPath) // checked above
					sslVal := int64(1)
					if (d.SSL != nil && !*d.SSL) || orchestrator.WhyNoCertificate(domName) != "" {
						sslVal = 0
					}
					isPri := int64(0)
					if d.IsPrimary {
						isPri = 1
					}
					_, err := orch.Queries().WithTx(tx).CreateServiceDomain(r.Context(), db.CreateServiceDomainParams{
						ID:              "dom-" + randomHexID(8),
						ServiceID:       id,
						Domain:          domName,
						Ssl:             sslVal,
						IsPrimary:       isPri,
						Port:            port,
						Path:            path,
						InternalPath:    internalPath,
						CertificateType: "letsencrypt",
						TargetService:   target,
					})
					if auth := basicAuth[domName]; err == nil && auth != "" {
						_, err = tx.ExecContext(r.Context(), "UPDATE service_domains SET basic_auth = ? WHERE service_id = ? AND domain = ?", auth, id, domName)
					}
					if isSQLiteUniqueErr(err) {
						RespondError(w, http.StatusConflict, "domain already exists: "+domName)
						return
					}
					if err != nil {
						RespondError(w, http.StatusInternalServerError, err.Error())
						return
					}
				}
				if err := tx.Commit(); err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				}
				if warning := applyDomainRoutes(r.Context(), orch, srv); warning != "" {
					warnings = append(warnings, warning)
				}
			}

			audit := func(name string, metadata map[string]any) {
				_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
					Action: name, TargetType: "service", TargetID: srv.ID, TargetName: srv.Name, Metadata: metadata,
				})
			}
			if performed != "" {
				audit(performed, nil)
			}
			changed := []string{}
			for part, sent := range map[string]bool{"settings": hasConfigUpdate, "node": movedNode, "environment": req.EnvVars != nil, "domains": req.Domains != nil} {
				if sent {
					changed = append(changed, part)
				}
			}
			if slices.Sort(changed); len(changed) > 0 {
				audit("update_service", map[string]any{"changed": strings.Join(changed, ", ")})
			}

			domains, _ := orch.Queries().ListServiceDomains(r.Context(), id)
			domainStrings := make([]string, len(domains))
			domainDetails := make([]ServiceDomainResponse, len(domains))
			certs := orch.DomainCertificates(r.Context())
			for i, d := range domains {
				domainStrings[i] = d.Domain
				domainDetails[i] = newDomainResponse(d, certs)
			}
			envVars, _ := orch.Queries().ListServiceEnvVars(r.Context(), id)
			envResponses := make([]ServiceEnvVarResponse, len(envVars))
			for i, ev := range envVars {
				envResponses[i] = ServiceEnvVarResponse{
					ID:       ev.ID,
					Key:      ev.Key,
					Value:    maskIfSecret(ev.Value, ev.IsSecret != 0),
					IsSecret: ev.IsSecret != 0,
				}
			}

			res := mapServiceToResponse(srv, domainStrings, envResponses, ServiceEnrichment{
				DomainDetails: domainDetails,
			})
			res.Warning = strings.Join(warnings, " ")
			res.Upstream, _ = orch.Upstream(r.Context(), srv.ID)
			node, _ := orch.Queries().GetNodeByID(r.Context(), srv.NodeID)
			applyConnections(&res, orch, srv, node)
			RespondJSON(w, http.StatusOK, res)
		})

		// POST /api/v1/services/{id}/maintenance
		r.With(RequireAdmin).Get("/{id}/move-preview", handleMoveServicePreview(orch))
		r.With(RequireAdmin).Post("/{id}/move", handleMoveService(orch))
		r.With(RequireAdmin).Get("/{id}/move-node/preview", handleMoveNodePreview(orch))
		r.With(RequireAdmin).Post("/{id}/move-node", handleMoveNode(orch))
		r.With(RequireAdmin).Patch("/{id}/ops", handleUpdateServiceOps(orch))
		r.With(RequireAdmin).Get("/{id}/maintenance-bypasses", handleMaintenanceBypasses(orch))
		r.With(RequireAdmin).Post("/{id}/maintenance-bypasses", handleCreateMaintenanceBypass(orch))
		r.With(RequireAdmin).Delete("/{id}/maintenance-bypasses/{linkId}", handleRevokeMaintenanceBypass(orch))
		r.With(needsContainers(orch)).Post("/{id}/image-check", handleCheckServiceImage(orch))
		r.Get("/{id}/volumes", handleListComposeVolumes(orch))
		r.Get("/{id}/health-history", handleServiceHealthHistory(orch))
		r.Get("/{id}/fugu", handleGetServiceFugu(orch))
		r.With(RequireAdmin).Put("/{id}/fugu", handleSetServiceFugu(orch))
		r.Get("/{id}/fugu/events", handleListServiceFuguEvents(orch))
		r.With(RequireAdmin).Post("/{id}/fugu/test", handleTestServiceFugu(orch))
		r.Get("/{id}/fugu/impact", handleGetFuguImpact(orch))
		r.With(RequireAdmin).Post("/{id}/fugu/strict-trial", handleFuguStrictTrial(orch, true))
		r.With(RequireAdmin).Delete("/{id}/fugu/strict-trial", handleFuguStrictTrial(orch, false))
		r.With(RequireAdmin).Post("/{id}/fugu/bans", handleBanFuguAddress(orch))
		r.With(RequireAdmin).Delete("/{id}/fugu/bans/{ban}", handleLiftFuguBan(orch))
		r.With(RequireAdmin).Put("/{id}/upstream", handleSetUpstream(orch))
		r.Get("/{id}/deploy-key", handleGetServiceDeployKey(orch))
		r.Post("/{id}/deploy-key", handleNewServiceDeployKey(orch))
		r.Get("/{id}/rate-limit", handleGetServiceRateLimit(orch))
		r.With(RequireAdmin).Put("/{id}/rate-limit", handleSetServiceRateLimit(orch))
		r.Get("/{id}/icon", handleGetServiceIcon(orch))
		r.Put("/{id}/icon", handleUploadServiceIcon(orch))
		r.Delete("/{id}/icon", handleResetServiceIcon(orch))
		r.Post("/{id}/icon/refresh", handleRefreshServiceIcon(orch))

		r.Post("/{id}/maintenance", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}
			var req struct {
				Enabled bool `json:"enabled"`
			}
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}
			updated, err := setMaintenance(r.Context(), orch, srv, req.Enabled)
			if err != nil {
				RespondError(w, maintenanceErrorStatus(err), err.Error())
				return
			}

			domainsDB, _ := orch.Queries().ListServiceDomains(r.Context(), updated.ID)
			domains := make([]string, 0, len(domainsDB))
			for _, d := range domainsDB {
				domains = append(domains, d.Domain)
			}
			res := mapServiceToResponse(*updated, domains, nil)
			node, _ := orch.Queries().GetNodeByID(r.Context(), updated.NodeID)
			applyConnections(&res, orch, *updated, node)
			RespondJSON(w, http.StatusOK, res)
		})

		// Domains
		r.Get("/{id}/domains", handleListServiceDomains(orch))
		r.Post("/{id}/domains", handleCreateServiceDomain(orch))
		r.Post("/{id}/domains/dns-check", handleCheckServiceDomainDNS(orch))
		r.Delete("/{id}/domains/{domainId}", handleDeleteServiceDomain(orch))
		r.With(RequireAdmin).Put("/{id}/domains/{domainId}/auth", handleSetServiceDomainAuth(orch))
		r.With(RequireAdmin).Post("/{id}/domains/{domainId}/certificate", handleRetryDomainCertificate(orch))
		r.Patch("/{id}/domains/{domainId}/primary", handleSetServiceDomainPrimary(orch))

		// POST /api/v1/services/{id}/deploy
		r.Post("/{id}/deploy", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			var req struct {
				Branch     string `json:"branch"`
				CommitHash string `json:"commitHash"`
			}
			_ = DecodeJSON(r, &req)

			if req.Branch != "" || req.CommitHash != "" {
				srv, err := orch.Queries().GetServiceByID(r.Context(), id)
				if err != nil {
					RespondError(w, http.StatusNotFound, "service not found")
					return
				}
				if refuseRestricted(w, r, orch, srv) {
					return
				}
			}

			dep, err := orch.TriggerDeployWithParams(r.Context(), id, req.Branch, req.CommitHash)
			if err != nil {
				RespondError(w, deployErrorStatus(err), err.Error())
				return
			}

			RespondJSON(w, http.StatusAccepted, map[string]any{
				"deploymentId": dep.ID,
				"status":       dep.Status,
				"deployment":   dep,
			})
		})

		r.With(RequireAdmin).Post("/{id}/terminal/ticket", handleTerminalTicket(orch))

		// POST /api/v1/services/{id}/exec (Terminal)
		r.With(RequireAdmin, needsContainers(orch)).Post("/{id}/exec", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}

			var req struct {
				Command       string `json:"command"`
				ContainerName string `json:"containerName"`
			}
			if err := DecodeJSON(r, &req); err != nil || req.Command == "" {
				RespondError(w, http.StatusBadRequest, "command required")
				return
			}

			containerName, err := resolveServiceContainer(srv, req.ContainerName)
			if err != nil {
				RespondError(w, http.StatusForbidden, err.Error())
				return
			}

			// Not the command: it may hold a secret.
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action: "run_command", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
				Metadata: map[string]any{"container": containerName, "nodeId": srv.NodeID},
			})

			execCmd := req.Command
			if execCmd == "top" {
				execCmd = "top -b -n 1"
			}

			out, code, err := orch.DispatchExec(r.Context(), srv.NodeID, containerName, execCmd)
			res := map[string]any{
				"output":   out,
				"stdout":   out,
				"stderr":   "",
				"exitCode": code,
			}
			if err != nil {
				res["error"] = err.Error()
				res["stderr"] = err.Error()
				if out == "" {
					res["output"] = err.Error()
					res["stdout"] = err.Error()
				}
			}

			RespondJSON(w, http.StatusOK, res)
		})

		// GET /api/v1/services/{id}/container-logs (Runtime Logs)
		r.Get("/{id}/container-logs", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}

			containerName, err := resolveServiceContainer(srv, r.URL.Query().Get("containerName"))
			if err != nil {
				RespondError(w, http.StatusForbidden, err.Error())
				return
			}
			tail := 100
			if raw := r.URL.Query().Get("tail"); raw != "" {
				if tail, err = strconv.Atoi(raw); err != nil || tail < 1 || tail > 1000 {
					RespondError(w, http.StatusBadRequest, "tail must be a number from 1 to 1000")
					return
				}
			}
			logs, err := orch.DispatchContainerLogs(r.Context(), srv.NodeID, containerName, tail)
			if err != nil {
				RespondError(w, http.StatusBadGateway, err.Error())
				return
			}

			RespondJSON(w, http.StatusOK, map[string]string{
				"logs": logs,
			})
		})

		// Env vars
		r.Get("/{id}/env", handleListServiceEnvVars(orch))
		r.With(needsContainers(orch)).Put("/{id}/env", handleUpdateServiceEnvVars(orch))

		// Ingress access logs
		r.Get("/{id}/access-logs", handleGetServiceTraefikAccessLogs(orch))

		// GET /api/v1/services/{id}/deployments
		r.Get("/{id}/deployments", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			limit, offset := deploymentPage(r)
			deps, err := storedDeployments(r.Context(), orch.DB(), id, limit, offset)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			RespondJSON(w, http.StatusOK, deps)
		})

		// GET /api/v1/services/{id}/metrics
		r.Get("/{id}/metrics", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}

			if timeRange := r.URL.Query().Get("range"); timeRange != "" && timeRange != TimeRange15m {
				RespondError(w, http.StatusBadRequest, "the metrics of a service cover the last 15 minutes: use range=15m")
				return
			}
			now := time.Now().UTC()
			// The limit is per replica and the samples are per service. It does not apply to the
			// containers of a Compose stack.
			memLimit := srv.MemoryLimitMb * max(srv.Replicas, 1)
			if orchestrator.NormalizeServiceType(srv.Type, srv.Image, srv.Repository, srv.ComposeFile) == "compose" {
				memLimit = 0
			}

			type ServiceMetricItem struct {
				Timestamp     string  `json:"timestamp"`
				CPU           float64 `json:"cpu"`
				Memory        int64   `json:"memory"`
				MemoryPercent int64   `json:"memoryPercent"`
				NetworkRx     float64 `json:"networkRx"`
				NetworkTx     float64 `json:"networkTx"`
				DiskRead      int64   `json:"diskRead"`
				DiskWrite     int64   `json:"diskWrite"`
			}

			hist := orch.GetServiceTelemetryHistory(srv.ID, srv.Slug)
			points := []ServiceMetricItem{}
			// Real samples at their real times. A grid padded with the last sample made old times show
			// current numbers and a dead container look alive.
			for _, pt := range bucketTelemetry(hist, now, orchestrator.TelemetryWindow, serviceMetricsStep) {
				memPct := int64(0)
				if memLimit > 0 {
					memPct = (pt.MemoryUsedMB * 100) / memLimit
				}
				points = append(points, ServiceMetricItem{
					Timestamp:     pt.Timestamp.UTC().Format(time.RFC3339),
					CPU:           math.Round(pt.CPUPercent*100) / 100,
					Memory:        pt.MemoryUsedMB,
					MemoryPercent: memPct,
					NetworkRx:     math.Round(pt.NetworkRxKBps*100) / 100,
					NetworkTx:     math.Round(pt.NetworkTxKBps*100) / 100,
					DiskRead:      pt.DiskReadBytes,
					DiskWrite:     pt.DiskWriteBytes,
				})
			}

			RespondJSON(w, http.StatusOK, points)
		})

		// POST /api/v1/services/{id}/health-check/test
		r.With(needsContainers(orch)).Post("/{id}/health-check/test", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			srv, err := orch.Queries().GetServiceByID(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "service not found")
				return
			}
			var req struct {
				Path string `json:"path"`
				Port int    `json:"port"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)

			probePath := strings.TrimSpace(req.Path)
			if probePath == "" {
				probePath = strings.TrimSpace(srv.HealthCheckPath)
			}
			if probePath == "" {
				probePath = "/"
			}
			if !strings.HasPrefix(probePath, "/") || strings.ContainsAny(probePath, " \t\r\n'\"`$;|&\\") {
				RespondError(w, http.StatusBadRequest, "invalid health check path")
				return
			}

			probePort := req.Port
			if probePort == 0 && srv.HealthCheckPort > 0 {
				probePort = int(srv.HealthCheckPort)
			}
			if probePort == 0 {
				var ports []int32
				_ = json.Unmarshal([]byte(srv.Ports), &ports)
				if len(ports) > 0 && ports[0] > 0 {
					probePort = int(ports[0])
				} else {
					probePort = 80
				}
			}
			if probePort < 1 || probePort > 65535 {
				RespondError(w, http.StatusBadRequest, "invalid health check port: must be between 1 and 65535")
				return
			}

			probeCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()

			start := time.Now()
			statusCode := 0
			var probeErr error

			// 1. Prefer probing inside the running container via the connected node agent.
			if orch.GetAgentSession(srv.NodeID) != nil {
				targetURL := fmt.Sprintf("http://127.0.0.1:%d%s", probePort, probePath)
				probeCmd := fmt.Sprintf(
					`if command -v curl >/dev/null 2>&1; then curl -sS -o /dev/null -w "%%{http_code}" --max-time 4 '%s'; elif command -v wget >/dev/null 2>&1; then wget -q -S -O /dev/null --timeout=4 '%s' 2>&1 | awk '/HTTP\//{code=$2} END{print code}'; else exit 127; fi`,
					targetURL, targetURL,
				)
				out, _, execErr := orch.DispatchExec(probeCtx, srv.NodeID, "tako-app-"+srv.Slug, probeCmd)
				if execErr == nil {
					if code, parseErr := strconv.Atoi(strings.TrimSpace(out)); parseErr == nil && code > 0 {
						statusCode = code
					} else {
						probeErr = fmt.Errorf("container probe failed (output: %s)", strings.TrimSpace(out))
					}
				} else {
					probeErr = execErr
				}
			} else {
				// 2. Direct HTTP probe against the node's reachable IP and target port.
				node, nodeErr := orch.Queries().GetNodeByID(probeCtx, srv.NodeID)
				if nodeErr != nil {
					probeErr = fmt.Errorf("assigned node not found")
				} else {
					host := strings.TrimSpace(node.IpAddress)
					if host == "" {
						host = strings.TrimSpace(node.PublicIp)
					}
					if host == "" {
						probeErr = fmt.Errorf("no reachable endpoint for service %s (node offline or no IP)", srv.Name)
					} else {
						host = strings.Split(host, ":")[0]
						targetURL := fmt.Sprintf("http://%s:%d%s", host, probePort, probePath)
						httpClient := &http.Client{Timeout: 5 * time.Second}
						httpReq, reqErr := http.NewRequestWithContext(probeCtx, http.MethodGet, targetURL, nil)
						if reqErr != nil {
							probeErr = reqErr
						} else {
							resp, doErr := httpClient.Do(httpReq)
							if doErr != nil {
								probeErr = doErr
							} else {
								_ = resp.Body.Close()
								statusCode = resp.StatusCode
							}
						}
					}
				}
			}

			latencyMs := time.Since(start).Milliseconds()
			if probeErr == nil && statusCode >= 200 && statusCode < 400 {
				RespondJSON(w, http.StatusOK, map[string]any{
					"ok":        true,
					"status":    statusCode,
					"latencyMs": latencyMs,
					"message":   fmt.Sprintf("HTTP GET %s on port %d returned %d in %dms.", probePath, probePort, statusCode, latencyMs),
				})
				return
			}

			errMsg := ""
			if probeErr != nil {
				errMsg = probeErr.Error()
			} else {
				errMsg = fmt.Sprintf("HTTP GET %s on port %d returned unhealthy status %d.", probePath, probePort, statusCode)
			}
			RespondJSON(w, http.StatusOK, map[string]any{
				"ok":        false,
				"status":    statusCode,
				"latencyMs": latencyMs,
				"error":     errMsg,
				"message":   errMsg,
			})
		})

		// Service-scoped deployment cancellation alias
		r.Post("/{id}/deployments/{deploymentId}/cancel", handleCancelServiceDeployment(orch))

		// Service Backup & S3 Storage
		r.Get("/{id}/backup", handleGetServiceBackup(orch))
		r.With(RequireAdmin, needsContainers(orch)).Put("/{id}/backup", handleUpdateServiceBackup(orch))
		r.With(RequireAdmin, needsContainers(orch)).Post("/{id}/backup", handleTriggerServiceBackup(orch))
		registerServiceRestoreRoutes(r, orch)

		// Per-service Volume Backups
		registerServiceVolumeBackupRoutes(r, orch)
	})
}

// resolveServiceContainer validates the container a terminal, exec or logs request names and
// returns what to send to the agent. A service of a Compose stack is sent as compose:<slug>/<service>
// and resolved on the node through the Compose labels, so it also works for stacks with a custom
// container_name. Anything else must be inside the service's own container namespace.
func resolveServiceContainer(srv db.Service, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "tako-app-" + srv.Slug, nil
	}
	if strings.TrimSpace(srv.ComposeFile) != "" {
		if svcs, err := orchestrator.ComposeServicePorts(srv.ComposeFile); err == nil {
			if _, ok := svcs[requested]; ok {
				return "compose:" + srv.Slug + "/" + requested, nil
			}
		}
	}
	// Only the node knows the services of a file in the repository; it looks inside this stack only.
	if orchestrator.ComposeInRepository(srv) && !strings.HasPrefix(requested, "tako-app-") && !strings.HasPrefix(requested, "tako_") {
		if _, err := orchestrator.ResolveDomainTarget(srv, requested); err == nil {
			return "compose:" + srv.Slug + "/" + requested, nil
		}
	}
	if isAllowedServiceContainer(srv.Slug, requested) {
		return requested, nil
	}
	return "", fmt.Errorf("container outside service scope")
}

func isAllowedServiceContainer(srvSlug, containerName string) bool {
	cName := strings.TrimSpace(containerName)
	if cName == "" {
		return false
	}
	base := "tako-app-" + srvSlug
	if cName == base || cName == srvSlug || cName == "tako_"+srvSlug {
		return true
	}
	if strings.HasPrefix(cName, base+"-") || strings.HasPrefix(cName, base+"_") {
		return true
	}
	if strings.HasPrefix(cName, srvSlug+"-") || strings.HasPrefix(cName, srvSlug+"_") {
		return true
	}
	if strings.HasPrefix(cName, "tako_"+srvSlug+"-") || strings.HasPrefix(cName, "tako_"+srvSlug+"_") {
		return true
	}
	return false
}
