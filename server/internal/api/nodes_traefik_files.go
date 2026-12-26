package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"
)

// TraefikConfigFile represents metadata of a Traefik dynamic configuration file on disk.
type TraefikConfigFile struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updatedAt"`
	IsCustom  bool   `json:"isCustom"`
	Type      string `json:"type"`
}

// TraefikConfigFileContent includes the complete text content of a Traefik configuration file.
type TraefikConfigFileContent struct {
	TraefikConfigFile
	Content string `json:"content"`
}

// SaveTraefikFileRequest holds updated YAML/TOML/JSON text to write to a Traefik configuration file.
type SaveTraefikFileRequest struct {
	Content string `json:"content"`
}

// isValidTraefikFilename checks for safe file names and valid configuration file extensions (.yml, .yaml, .toml, .json).
func isValidTraefikFilename(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return false
	}
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".yml") && !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".toml") && !strings.HasSuffix(lower, ".json") {
		return false
	}
	for _, ch := range name {
		if !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') && !(ch >= '0' && ch <= '9') && ch != '-' && ch != '_' && ch != '.' {
			return false
		}
	}
	return true
}

// getTraefikFileType determines the file type string based on filename extension.
func getTraefikFileType(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml") {
		return "yaml"
	}
	if strings.HasSuffix(lower, ".toml") {
		return "toml"
	}
	if strings.HasSuffix(lower, ".json") {
		return "json"
	}
	return "yaml"
}

// checkTraefikYAML refuses a YAML file that Traefik could not read, and names the line. Traefik runs
// the files of its dynamic folder through Go templates first, so one with a template is let through.
func checkTraefikYAML(name, content string) error {
	if getTraefikFileType(name) != "yaml" || (name != "traefik.yml" && strings.Contains(content, "{{")) {
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		reason := yamlErrorLine.ReplaceAllString(err.Error(), "")
		return fmt.Errorf("%s was not saved, its YAML is invalid: line %d: %s", name, brokenYAMLLine(content), reason)
	}
	if doc.IsZero() {
		return nil
	}
	// A key that is there twice only shows when the document is decoded.
	var value any
	if err := doc.Decode(&value); err != nil {
		reason := err.Error()
		var typeErr *yaml.TypeError
		if errors.As(err, &typeErr) {
			reason = strings.Join(typeErr.Errors, "; ")
		}
		return fmt.Errorf("%s was not saved, its YAML is invalid: %s", name, strings.TrimPrefix(reason, "yaml: "))
	}
	return nil
}

// yamlErrorLine is the start of an error of the YAML parser. The line in it is often the one where the
// block begins, and the first line has no number.
var yamlErrorLine = regexp.MustCompile(`^yaml: (?:line \d+: )?`)

// lineReader hands out one line at a time and counts them.
type lineReader struct {
	lines []string
	read  int
}

func (r *lineReader) Read(p []byte) (int, error) {
	if r.read == len(r.lines) {
		return 0, io.EOF
	}
	n := copy(p, r.lines[r.read])
	if r.lines[r.read] = r.lines[r.read][n:]; r.lines[r.read] == "" {
		r.read++
	}
	return n, nil
}

// brokenYAMLLine returns the line that breaks content: the one after the longest beginning that still
// parses. It goes back from where the parser gave up, which is seldom more than a line further. For a
// quote or bracket that is never closed it is the line that opens it.
func brokenYAMLLine(content string) int {
	const maxSteps = 50 // so that a large file cannot keep the server busy
	lines := strings.SplitAfter(strings.TrimSuffix(content, "\n"), "\n")
	r := &lineReader{lines: slices.Clone(lines)}
	var doc yaml.Node
	_ = yaml.NewDecoder(r).Decode(&doc) // only how far it read matters
	gaveUp := max(r.read, 1)
	for n := gaveUp; n > max(0, gaveUp-maxSteps); n-- {
		if yaml.Unmarshal([]byte(strings.Join(lines[:n-1], "")), &doc) == nil {
			return n
		}
	}
	return gaveUp
}

// getAssignedConsoleDomain returns the production custom domain configured for the console.
func getAssignedConsoleDomain(ctx context.Context, orch *orchestrator.Orchestrator) string {
	ds, err := orch.Queries().GetSetting(ctx, "domain_settings")
	if err != nil || ds.Value == "" {
		return ""
	}
	var parsed struct {
		Domain string `json:"domain"`
	}
	if err := json.Unmarshal([]byte(ds.Value), &parsed); err != nil {
		return ""
	}
	d := cleanDomain(parsed.Domain)
	if !isValidDomain(d) || d == "localhost" || d == "127.0.0.1" {
		return ""
	}
	return d
}

// generateConsoleTraefikYaml generates dynamic Traefik routing configuration for Tako Console.
// When domain is empty, it returns baseline service definitions with no routers, meaning
// Traefik will return 404 Not Found for any HTTP/HTTPS host, and console is only accessible
// directly via port 3000.
func generateConsoleTraefikYaml(domain string) string {
	d := strings.TrimSpace(domain)
	if d == "" {
		return `# Dynamic configuration for Tako Console reverse proxy
# Physical host location: /etc/tako/traefik/tako.yml
# No custom domain assigned. Console is only accessible via direct port 3000.
# HTTP/HTTPS requests on ports 80/443 for unassigned domains will return 404 Not Found.
http:
  services:
    tako-server:
      loadBalancer:
        servers:
          - url: "http://tako-server:8080"
    tako-console:
      loadBalancer:
        servers:
          - url: "http://tako-console:3000"
`
	}
	return fmt.Sprintf(`# Dynamic configuration for Tako Console reverse proxy
# Host-routed for domain: %s
http:
  routers:
    # Terminal WebSocket PTY stream direct to backend
    tako-terminal-secure:
      rule: "Host(%s) && PathPrefix(`+"`"+`/api/v1/services/`+"`"+`) && PathRegexp(`+"`"+`/api/v1/services/[^/]+/terminal`+"`"+`)"
      entryPoints:
        - websecure
      priority: 110
      tls:
        certResolver: letsencrypt
      service: tako-server

    tako-terminal:
      rule: "Host(%s) && PathPrefix(`+"`"+`/api/v1/services/`+"`"+`) && PathRegexp(`+"`"+`/api/v1/services/[^/]+/terminal`+"`"+`)"
      entryPoints:
        - web
      priority: 110
      service: tako-server

    # HTTPS: Console served on websecure
    tako-console-secure:
      rule: "Host(%s)"
      entryPoints:
        - websecure
      priority: 100
      tls:
        certResolver: letsencrypt
      service: tako-console

    # HTTP to HTTPS redirect
    tako-console-redirect:
      rule: "Host(%s)"
      entryPoints:
        - web
      priority: 100
      middlewares:
        - tako-redirect-ssl
      service: tako-console

  middlewares:
    tako-redirect-ssl:
      redirectScheme:
        scheme: https
        permanent: true

  services:
    tako-server:
      loadBalancer:
        servers:
          - url: "http://tako-server:8080"
    tako-console:
      loadBalancer:
        servers:
          - url: "http://tako-console:3000"
`, d, "`"+d+"`", "`"+d+"`", "`"+d+"`", "`"+d+"`")
}

// consoleTraefikDir is a variable so tests can point it at a temporary folder.
var consoleTraefikDir = "/etc/tako/traefik"

// SyncConsoleTraefikConfig synchronizes /etc/tako/traefik/tako.yml on disk
// according to the current domain_settings in the database.
func SyncConsoleTraefikConfig(ctx context.Context, orch *orchestrator.Orchestrator) error {
	domain := getAssignedConsoleDomain(ctx, orch)
	content := generateConsoleTraefikYaml(domain)

	var failed []error
	for _, dir := range []string{consoleTraefikDir, filepath.Join(consoleTraefikDir, "dynamic")} {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			failed = append(failed, os.WriteFile(filepath.Join(dir, "tako.yml"), []byte(content), 0644))
		}
	}
	return errors.Join(failed...)
}

func defaultTraefikStaticConfig() string {
	return `global:
  checkNewVersion: false
  sendAnonymousUsage: false

accessLog:
  format: json

api:
  dashboard: false

providers:
  docker:
    exposedByDefault: false
    network: tako-network
    watch: true
  file:
    directory: /etc/traefik/dynamic
    watch: true

entryPoints:
  web:
    address: ":80"
  websecure:
    address: ":443"

certificatesResolvers:
  letsencrypt:
    acme:
      email: "admin@gettako.dev"
      storage: "/acme.json"
      httpChallenge:
        entryPoint: web
`
}

// reconcileTraefikAccessLogYAML ensures a Traefik static YAML config emits unbuffered JSON
// access logs to container stdout (no bufferingSize, no default local filePath) while preserving
// all other configuration blocks. Returns (updatedContent, changed, err).
func reconcileTraefikAccessLogYAML(content string) (string, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return content, false, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return content, false, nil
	}

	root := doc.Content[0]
	changed := false

	var accessLogVal *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "accessLog" {
			accessLogVal = root.Content[i+1]
			break
		}
	}

	if accessLogVal == nil || accessLogVal.Kind != yaml.MappingNode {
		newVal := &yaml.Node{
			Kind: yaml.MappingNode,
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "format"},
				{Kind: yaml.ScalarNode, Value: "json"},
			},
		}
		if accessLogVal == nil {
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: "accessLog"},
				newVal,
			)
		} else {
			*accessLogVal = *newVal
		}
		changed = true
	} else {
		newPairs := make([]*yaml.Node, 0, len(accessLogVal.Content)+2)
		hasJSONFormat := false
		for i := 0; i+1 < len(accessLogVal.Content); i += 2 {
			k := accessLogVal.Content[i]
			v := accessLogVal.Content[i+1]
			switch k.Value {
			case "bufferingSize":
				// Always strip bufferingSize so single requests flush immediately.
				changed = true
				continue
			case "filePath":
				// Strip default Tako/Traefik filePath so logs emit to stdout and work across upgraded clusters.
				trimmed := strings.TrimSpace(v.Value)
				if trimmed == "/etc/tako/traefik/access.log" || trimmed == "/var/log/traefik/access.log" {
					changed = true
					continue
				}
				newPairs = append(newPairs, k, v)
			case "format":
				if strings.ToLower(strings.TrimSpace(v.Value)) != "json" {
					v.Value = "json"
					changed = true
				}
				hasJSONFormat = true
				newPairs = append(newPairs, k, v)
			default:
				newPairs = append(newPairs, k, v)
			}
		}
		if !hasJSONFormat {
			newPairs = append(newPairs,
				&yaml.Node{Kind: yaml.ScalarNode, Value: "format"},
				&yaml.Node{Kind: yaml.ScalarNode, Value: "json"},
			)
			changed = true
		}
		accessLogVal.Content = newPairs
	}

	if !changed {
		return content, false, nil
	}

	var buf strings.Builder
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return content, false, err
	}
	_ = enc.Close()
	return buf.String(), true, nil
}

// EnsureTraefikAccessLogConfig reconciles /etc/tako/traefik/traefik.yml on upgraded clusters
// so Traefik outputs unbuffered JSON access logs to stdout, and schedules a tako-traefik restart
// via the leader node agent when changes are written.
func EnsureTraefikAccessLogConfig(ctx context.Context, orch *orchestrator.Orchestrator) error {
	_, err := EnsureTraefikAccessLogConfigAt(ctx, orch, "/etc/tako/traefik/traefik.yml")
	return err
}

// EnsureTraefikAccessLogConfigAt reconciles the Traefik static config file at staticPath and
// triggers or schedules a tako-traefik container restart on the leader node if the file changed.
func EnsureTraefikAccessLogConfigAt(ctx context.Context, orch *orchestrator.Orchestrator, staticPath string) (bool, error) {
	raw, err := os.ReadFile(staticPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}

	updated, changed, err := reconcileTraefikAccessLogYAML(string(raw))
	if err != nil || !changed {
		return false, err
	}

	if err := os.WriteFile(staticPath, []byte(updated), 0o644); err != nil {
		return false, err
	}

	if orch != nil {
		scheduleTraefikRestartOnLeader(ctx, orch)
	}
	return true, nil
}

func findLeaderNodeID(ctx context.Context, orch *orchestrator.Orchestrator) string {
	nodes, err := orch.Queries().ListNodes(ctx)
	if err != nil {
		return ""
	}
	for _, n := range nodes {
		if n.Role == "leader" {
			return n.ID
		}
	}
	if len(nodes) > 0 {
		return nodes[0].ID
	}
	return ""
}

func scheduleTraefikRestartOnLeader(ctx context.Context, orch *orchestrator.Orchestrator) {
	leaderID := findLeaderNodeID(ctx, orch)
	if leaderID != "" && orch.GetAgentSession(leaderID) != nil {
		restartCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_ = orch.DispatchContainerAction(restartCtx, leaderID, "tako-traefik", "restart")
		return
	}

	// Leader agent may connect shortly after control-plane startup; poll briefly until connected.
	go func() {
		deadline := time.NewTimer(2 * time.Minute)
		ticker := time.NewTicker(2 * time.Second)
		defer deadline.Stop()
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-deadline.C:
				return
			case <-ticker.C:
				lid := findLeaderNodeID(ctx, orch)
				if lid != "" && orch.GetAgentSession(lid) != nil {
					restartCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					_ = orch.DispatchContainerAction(restartCtx, lid, "tako-traefik", "restart")
					cancel()
					return
				}
			}
		}
	}()
}

func loadNodeTraefikFiles(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string) (map[string]TraefikConfigFileContent, error) {
	key := fmt.Sprintf("node_traefik_files_%s", nodeID)
	files := make(map[string]TraefikConfigFileContent)

	// 1. Load stored files from DB settings if present
	setting, err := orch.Queries().GetSetting(ctx, key)
	if err == nil && setting.Value != "" {
		var stored map[string]TraefikConfigFileContent
		if err := json.Unmarshal([]byte(setting.Value), &stored); err == nil {
			for k, f := range stored {
				// Purge legacy fake template files if they weren't explicitly customized by user
				if !f.IsCustom {
					if k == "security-headers.yml" || k == "ratelimit.yml" || k == "tako-console.yml" {
						continue
					}
				}
				files[k] = f
			}
		}
	}

	// 2. Ensure static traefik.yml is loaded as root static configuration
	staticPath := filepath.Join(consoleTraefikDir, "traefik.yml")
	var staticContent string
	var staticSize int64
	staticModTime := time.Now().UTC().Format(time.RFC3339)

	if fi, err := os.Stat(staticPath); err == nil && !fi.IsDir() {
		if b, err := os.ReadFile(staticPath); err == nil {
			staticContent = string(b)
			staticSize = fi.Size()
			staticModTime = fi.ModTime().UTC().Format(time.RFC3339)
		}
	}

	if staticContent == "" {
		if existing, exists := files["traefik.yml"]; exists && existing.Content != "" {
			staticContent = existing.Content
			staticSize = int64(len(staticContent))
			staticModTime = existing.UpdatedAt
		} else {
			staticContent = defaultTraefikStaticConfig()
			staticSize = int64(len(staticContent))
		}
	}

	isStaticCustom := false
	if existing, exists := files["traefik.yml"]; exists {
		isStaticCustom = existing.IsCustom
	}
	files["traefik.yml"] = TraefikConfigFileContent{
		TraefikConfigFile: TraefikConfigFile{
			Name:      "traefik.yml",
			Path:      staticPath,
			Size:      staticSize,
			UpdatedAt: staticModTime,
			IsCustom:  isStaticCustom,
			Type:      "yaml",
		},
		Content: staticContent,
	}

	// 3. Scan physical dynamic files on disk if directory exists (/etc/tako/traefik/dynamic)
	// The disk is what Traefik reads, so it wins over the stored copy, also when a file is gone (#426).
	dynamicDir := filepath.Join(consoleTraefikDir, "dynamic")
	if entries, err := os.ReadDir(dynamicDir); err == nil {
		for name := range files {
			if name != "traefik.yml" && !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == name }) {
				delete(files, name)
			}
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			filename := entry.Name()
			if !isValidTraefikFilename(filename) || filename == "traefik.yml" {
				continue
			}
			fullPath := filepath.Join(dynamicDir, filename)
			fi, err := entry.Info()
			if err != nil {
				continue
			}
			contentBytes, err := os.ReadFile(fullPath)
			if err != nil {
				continue
			}
			files[filename] = TraefikConfigFileContent{
				TraefikConfigFile: TraefikConfigFile{
					Name:      filename,
					Path:      fullPath,
					Size:      fi.Size(),
					UpdatedAt: fi.ModTime().UTC().Format(time.RFC3339),
					IsCustom:  true,
					Type:      getTraefikFileType(filename),
				},
				Content: string(contentBytes),
			}
		}
	}

	// 4. tako.yml appears IF AND ONLY IF console is assigned to a domain
	assignedDomain := getAssignedConsoleDomain(ctx, orch)
	if assignedDomain != "" {
		if existing, exists := files["tako.yml"]; !exists || !existing.IsCustom {
			content := generateConsoleTraefikYaml(assignedDomain)
			files["tako.yml"] = TraefikConfigFileContent{
				TraefikConfigFile: TraefikConfigFile{
					Name:      "tako.yml",
					Path:      "/etc/tako/traefik/dynamic/tako.yml",
					Size:      int64(len(content)),
					UpdatedAt: time.Now().UTC().Format(time.RFC3339),
					IsCustom:  false,
					Type:      "yaml",
				},
				Content: content,
			}
		}
	} else {
		if existing, exists := files["tako.yml"]; exists && !existing.IsCustom {
			delete(files, "tako.yml")
		}
	}

	// Persist sanitized/updated state back to DB settings
	valBytes, err := json.Marshal(files)
	if err == nil {
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   key,
			Value: string(valBytes),
		})
	}

	return files, nil
}

func saveNodeTraefikFiles(ctx context.Context, orch *orchestrator.Orchestrator, nodeID string, files map[string]TraefikConfigFileContent) error {
	key := fmt.Sprintf("node_traefik_files_%s", nodeID)
	valBytes, err := json.Marshal(files)
	if err != nil {
		return err
	}
	_, err = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   key,
		Value: string(valBytes),
	})
	return err
}

// isMasterNode reports whether node is the one this server runs on, whose Traefik files are on the
// local disk.
func isMasterNode(orch *orchestrator.Orchestrator, node db.Node) bool {
	return node.Role == "master" || node.Role == "leader" || node.ID == orch.MasterNodeID()
}

// traefikFilesRequest asks a node's agent for its Traefik files; op is list, read, write or delete.
type traefikFilesRequest struct {
	Op      string `json:"op"`
	Name    string `json:"name,omitempty"`
	Content string `json:"content,omitempty"`
}

// workerTraefikFiles runs req on the agent of a node other than the master and answers the request
// itself when that fails. A list has no content in it.
func workerTraefikFiles(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, nodeID string, req traefikFilesRequest) ([]TraefikConfigFileContent, bool) {
	if orch.GetAgentSession(nodeID) == nil {
		RespondError(w, http.StatusBadGateway, "this node is offline, so its Traefik files cannot be reached")
		return nil, false
	}
	payload, err := json.Marshal(req)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	msg, err := orch.DispatchContainerActionWithResult(r.Context(), nodeID, "", "traefik-files:"+string(payload), 15*time.Second)
	if err != nil {
		reason := err.Error()
		// An older agent answers with the whole action, file content included.
		if strings.HasPrefix(reason, "unsupported action") {
			reason = "the agent on this node is too old to manage Traefik files. Update the agent first"
		}
		RespondError(w, http.StatusBadGateway, reason)
		return nil, false
	}
	var res struct {
		Files   []TraefikConfigFileContent `json:"files"`
		Missing bool                       `json:"missing"`
	}
	if err := json.Unmarshal([]byte(msg), &res); err != nil {
		RespondError(w, http.StatusBadGateway, "unexpected answer from the agent on this node")
		return nil, false
	}
	if res.Missing {
		RespondError(w, http.StatusNotFound, "file not found")
		return nil, false
	}
	if (req.Op == "read" || req.Op == "write") && len(res.Files) != 1 {
		RespondError(w, http.StatusBadGateway, "unexpected answer from the agent on this node")
		return nil, false
	}
	for i := range res.Files {
		f := &res.Files[i]
		f.Path = "/etc/tako/traefik/dynamic/" + f.Name
		if f.Name == "traefik.yml" {
			f.Path = "/etc/tako/traefik/traefik.yml"
		}
		f.IsCustom = true
		f.Type = getTraefikFileType(f.Name)
	}
	return res.Files, true
}

func auditTraefikFile(ctx context.Context, orch *orchestrator.Orchestrator, node db.Node, action string, metadata map[string]interface{}) {
	metadata["node_id"] = node.ID
	_, _ = orch.RecordAudit(ctx, orchestrator.AuditLogInput{
		Action:     action,
		TargetType: "node",
		TargetID:   node.ID,
		TargetName: node.Name,
		Metadata:   metadata,
	})
}

func handleListNodeTraefikFiles(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		node, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		list := []TraefikConfigFile{}
		if isMasterNode(orch, node) {
			filesMap, err := loadNodeTraefikFiles(r.Context(), orch, id)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			for _, f := range filesMap {
				list = append(list, f.TraefikConfigFile)
			}
		} else {
			files, ok := workerTraefikFiles(w, r, orch, id, traefikFilesRequest{Op: "list"})
			if !ok {
				return
			}
			for _, f := range files {
				list = append(list, f.TraefikConfigFile)
			}
		}

		sort.Slice(list, func(i, j int) bool {
			if list[i].Name == "traefik.yml" {
				return true
			}
			if list[j].Name == "traefik.yml" {
				return false
			}
			return list[i].Name < list[j].Name
		})

		RespondJSON(w, http.StatusOK, list)
	}
}

func handleGetNodeTraefikFile(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		filename := chi.URLParam(r, "filename")

		if !isValidTraefikFilename(filename) {
			RespondError(w, http.StatusBadRequest, "invalid filename")
			return
		}

		node, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		if !isMasterNode(orch, node) {
			if files, ok := workerTraefikFiles(w, r, orch, id, traefikFilesRequest{Op: "read", Name: filename}); ok {
				RespondJSON(w, http.StatusOK, files[0])
			}
			return
		}

		filesMap, err := loadNodeTraefikFiles(r.Context(), orch, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		file, exists := filesMap[filename]
		if !exists {
			RespondError(w, http.StatusNotFound, "file not found")
			return
		}

		RespondJSON(w, http.StatusOK, file)
	}
}

func handleSaveNodeTraefikFile(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		filename := chi.URLParam(r, "filename")

		if !isValidTraefikFilename(filename) {
			RespondError(w, http.StatusBadRequest, "invalid filename")
			return
		}

		node, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		var req SaveTraefikFileRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		if len(req.Content) > 512*1024 {
			RespondError(w, http.StatusBadRequest, "file size exceeds maximum allowed limit (512KB)")
			return
		}
		if err := checkTraefikYAML(filename, req.Content); err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}

		if !isMasterNode(orch, node) {
			if filename == "traefik.yml" {
				RespondError(w, http.StatusBadRequest, "traefik.yml of this node can only be changed on the node itself, in /etc/tako/traefik/traefik.yml")
				return
			}
			if getTraefikFileType(filename) != "yaml" {
				RespondError(w, http.StatusBadRequest, "only .yml and .yaml files can be saved on this node")
				return
			}
			files, ok := workerTraefikFiles(w, r, orch, id, traefikFilesRequest{Op: "write", Name: filename, Content: req.Content})
			if !ok {
				return
			}
			auditTraefikFile(r.Context(), orch, node, "save_node_traefik_file", map[string]interface{}{"filename": filename, "size": len(req.Content)})
			RespondJSON(w, http.StatusOK, files[0])
			return
		}

		filesMap, err := loadNodeTraefikFiles(r.Context(), orch, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		isCustom := true
		if existing, exists := filesMap[filename]; exists {
			isCustom = existing.IsCustom
		}
		if filename == "traefik.yml" {
			isCustom = true
		}

		filePath := fmt.Sprintf("/etc/tako/traefik/dynamic/%s", filename)
		if filename == "traefik.yml" {
			filePath = "/etc/tako/traefik/traefik.yml"
		}

		now := time.Now().UTC().Format(time.RFC3339)
		fileItem := TraefikConfigFileContent{
			TraefikConfigFile: TraefikConfigFile{
				Name:      filename,
				Path:      filePath,
				Size:      int64(len(req.Content)),
				UpdatedAt: now,
				IsCustom:  isCustom,
				Type:      getTraefikFileType(filename),
			},
			Content: req.Content,
		}

		dynamicDir := filepath.Join(consoleTraefikDir, "dynamic")
		dirs := []string{dynamicDir}
		switch filename {
		case "traefik.yml":
			dirs = []string{consoleTraefikDir}
		case "tako.yml":
			dirs = []string{consoleTraefikDir, dynamicDir}
		}
		for _, dir := range dirs {
			if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, filename), []byte(req.Content), 0644); err != nil {
				RespondError(w, http.StatusInternalServerError, "could not write the file: "+err.Error())
				return
			}
		}

		filesMap[filename] = fileItem
		if err := saveNodeTraefikFiles(r.Context(), orch, id, filesMap); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		auditTraefikFile(r.Context(), orch, node, "save_node_traefik_file", map[string]interface{}{"filename": filename, "size": len(req.Content)})

		RespondJSON(w, http.StatusOK, fileItem)
	}
}

func handleDeleteNodeTraefikFile(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		filename := chi.URLParam(r, "filename")

		if !isValidTraefikFilename(filename) {
			RespondError(w, http.StatusBadRequest, "invalid filename")
			return
		}

		if filename == "traefik.yml" {
			RespondError(w, http.StatusBadRequest, "primary static configuration file (traefik.yml) cannot be deleted")
			return
		}

		node, err := orch.Queries().GetNodeByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "node not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		if !isMasterNode(orch, node) {
			if _, ok := workerTraefikFiles(w, r, orch, id, traefikFilesRequest{Op: "delete", Name: filename}); !ok {
				return
			}
			auditTraefikFile(r.Context(), orch, node, "delete_node_traefik_file", map[string]interface{}{"filename": filename})
			RespondJSON(w, http.StatusOK, map[string]any{"success": true, "name": filename})
			return
		}

		filesMap, err := loadNodeTraefikFiles(r.Context(), orch, id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		if _, exists := filesMap[filename]; !exists {
			RespondError(w, http.StatusNotFound, "file not found")
			return
		}

		delete(filesMap, filename)
		if err := saveNodeTraefikFiles(r.Context(), orch, id, filesMap); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		// Also remove physically from disk if exists
		_ = os.Remove(filepath.Join(consoleTraefikDir, "dynamic", filename))
		if filename == "tako.yml" {
			_ = os.Remove(filepath.Join(consoleTraefikDir, "tako.yml"))
			// Reset to default configuration according to current domain assignment
			_ = SyncConsoleTraefikConfig(r.Context(), orch)
		}

		auditTraefikFile(r.Context(), orch, node, "delete_node_traefik_file", map[string]interface{}{"filename": filename})

		RespondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"name":    filename,
		})
	}
}
