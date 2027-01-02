package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"gopkg.in/yaml.v3"
)

// specResponses and specRequests say which Go type each schema of the API description stands for.
var specResponses = map[string]any{
	"AdminUser":                 AuthUserResponse{},
	"AlertRuleStatus":           AlertRuleStatus{},
	"AuditLogEntry":             AuditLogResponse{},
	"BackupHealth":              BackupHealth{},
	"CARotation":                orchestrator.CARotation{},
	"Channel":                   ChannelInfo{},
	"ChannelOption":             ChannelOption{},
	"ChannelTarget":             ChannelTarget{},
	"ClusterSnapshot":           ClusterBackupSnapshot{},
	"SnapshotEncryption":        SnapshotEncryption{},
	"SnapshotKey":               SnapshotKey{},
	"Commit":                    CommitSummary{},
	"CronJob":                   CronJobResponse{},
	"CronJobRun":                CronJobRunResponse{},
	"Deployment":                DeploymentResponse{},
	"Domain":                    ServiceDomainResponse{},
	"DomainDNS":                 DomainDNS{},
	"DrainPreview":              DrainPreview{},
	"DrainService":              DrainService{},
	"EnvVar":                    ServiceEnvVarResponse{},
	"GitHubApp":                 github.AppPublicResponse{},
	"GitHubManifest":            github.Manifest{},
	"FuguEvent":                 orchestrator.FuguEvent{},
	"FuguAddress":               FuguAddress{},
	"FuguAddressService":        orchestrator.FuguAddressService{},
	"FuguReputation":            FuguReputation{},
	"FuguCountry":               orchestrator.FuguCountry{},
	"FiringAlert":               FiringAlert{},
	"FuguHour":                  orchestrator.FuguHour{},
	"FuguImpact":                orchestrator.FuguImpact{},
	"FuguImpactPath":            orchestrator.FuguImpactPath{},
	"FuguBanned":                orchestrator.FuguBanned{},
	"FuguBanSource":             orchestrator.FuguBanSource{},
	"FuguSharedBan":             orchestrator.FuguSharedBan{},
	"FuguSharing":               FuguSharing{},
	"FuguChecks":                orchestrator.FuguChecks{},
	"FuguRule":                  orchestrator.FuguRule{},
	"FuguServiceMode":           orchestrator.FuguServiceMode{},
	"FuguSource":                orchestrator.FuguSource{},
	"FuguSources":               orchestrator.FuguSources{},
	"FuguCondition":             orchestrator.FuguCondition{},
	"AddonUpdate":               orchestrator.AddonUpdate{},
	"FuguNode":                  orchestrator.FuguNode{},
	"NodeDiagnostics":           NodeDiagnostics{},
	"DiskUsage":                 orchestrator.DiskUsage{},
	"PortOwner":                 orchestrator.PortOwner{},
	"DeployLimits":              orchestrator.DeployLimits{},
	"FuguForgotten":             orchestrator.FuguForgotten{},
	"FuguOverview":              FuguOverview{},
	"FuguTest":                  orchestrator.FuguTest{},
	"FuguSampleResult":          orchestrator.FuguSampleResult{},
	"TakoPro":                   orchestrator.TakoPro{},
	"FuguUsage":                 orchestrator.FuguUsage{},
	"FuguUsagePoint":            orchestrator.FuguUsagePoint{},
	"HealthChange":              orchestrator.HealthChange{},
	"ImageCheck":                orchestrator.ImageCheck{},
	"LoginResponse":             LoginResponse{},
	"MaintenanceBypass":         orchestrator.MaintenanceBypass{},
	"MountedVolume":             orchestrator.MountedVolume{},
	"MetricPoint":               MetricPointResponse{},
	"MoveNodeDomain":            MoveNodeDomain{},
	"MoveNodePreview":           MoveNodePreview{},
	"MoveServicePreview":        MoveServicePreview{},
	"NodeLocation":              NodeLocationJSON{},
	"NodeRetentionPolicy":       NodeRetentionPolicyResponse{},
	"NodeTraefikConfig":         NodeTraefikConfig{},
	"TraefikAccessLog":          TraefikAccessLogResponse{},
	"BehindCloudflare":          BehindCloudflareResponse{},
	"NodeUpdateResult":          NodeUpdateResult{},
	"NotificationChannelResult": NotificationChannelResult{},
	"MailServer":                shownMailServer{},
	"Passkey":                   PasskeyItem{},
	"Project":                   ProjectResponse{},
	"ProjectEnvVar":             ProjectEnvVarResponse{},
	"PruneNodeResult":           PruneNodeDiskResponse{},
	"RateLimit":                 orchestrator.RateLimit{},
	"ServiceDeployKey":          ServiceDeployKey{},
	"Registry":                  RegistryResponse{},
	"S3TestResult":              TestS3Response{},
	"Server":                    NodeResponse{},
	"Service":                   ServiceResponse{},
	"ServiceBackupConfig":       ServiceBackupConfig{},
	"ServiceBackupHealth":       ServiceBackupHealth{},
	"ServiceBackupHistory":      ServiceBackupHistory{},
	"ServiceBackupRun":          ServiceBackupRun{},
	"ServiceFugu":               ServiceFugu{},
	"ServiceRestore":            ServiceRestore{},
	"ServiceRestoreTarget":      ServiceRestoreTarget{},
	"ServiceHealthHistory":      ServiceHealthHistory{},
	"ServiceIcon":               orchestrator.ServiceIcon{},
	"Session":                   SessionItem{},
	"StoredDeployment":          db.Deployment{},
	"StoredSetting":             db.ClusterSetting{},
	"SystemUpdateResponse":      SystemUpdateResponse{},
	"SystemVersion":             SystemVersionResponse{},
	"TraefikAccessLogEntry":     TraefikAccessLogEntry{},
	"AccessLogAttack":           AccessLogAttack{},
	"TraefikConfigFile":         TraefikConfigFile{},
	"TraefikConfigFileContent":  TraefikConfigFileContent{},
	"UpdateRun":                 OTARun{},
	"UpdateRunNode":             OTANode{},
	"VisitorCountryStatus":      VisitorCountryStatus{},
	"VolumeBackup":              VolumeBackupResponse{},
	"VolumeBackupConfig":        VolumeBackupConfigResponse{},
}

var specRequests = map[string]any{
	"FuguExclusion":          orchestrator.FuguExclusion{},
	"FuguSettings":           orchestrator.FuguSettings{},
	"AlertRule":              AlertRule{},
	"ChangePasswordRequest":  ChangePasswordRequest{},
	"CreateProjectRequest":   CreateProjectRequest{},
	"CreateServiceRequest":   CreateServiceRequest{},
	"LoginRequest":           LoginRequest{},
	"ServicePortMapping":     orchestrator.ServicePortMapping{},
	"ServiceVolume":          orchestrator.ServiceVolume{},
	"SetNodeLocationRequest": SetNodeLocationRequest{},
	"UpdateProfileRequest":   UpdateProfileRequest{},
	"UpdateProjectRequest":   UpdateProjectRequest{},
	"UpdateServerRequest":    UpdateNodeRequest{},
}

// specUntyped have no Go type to compare with: scalars, and bodies a handler declares inside itself.
// CheckAnswers holds the answers among them against what the server sends.
var specUntyped = []string{
	"AddDomainRequest", "EnvVarInput", "ErrorResponse", "GitHubRepository", "ServiceMetricPoint", "SettingValue",
	"FuguRuleChange", "ServiceChange", "SuccessResponse", "UpdateServiceRequest", "UserRole", "UserSummary",
}

type schema = map[string]any

type apiSpec struct {
	t       *testing.T
	Servers []struct {
		URL string `yaml:"url"`
	} `yaml:"servers"`
	Security   []map[string][]string     `yaml:"security"`
	Paths      map[string]map[string]any `yaml:"paths"`
	Components struct {
		SecuritySchemes map[string]schema `yaml:"securitySchemes"`
		Responses       map[string]schema `yaml:"responses"`
		Schemas         map[string]schema `yaml:"schemas"`
	} `yaml:"components"`
}

var readSpec = sync.OnceValues(func() (apiSpec, error) {
	var spec apiSpec
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "openapi.yaml"))
	if err == nil {
		err = yaml.Unmarshal(data, &spec)
	}
	return spec, err
})

func loadSpec(t *testing.T) *apiSpec {
	t.Helper()
	spec, err := readSpec()
	if err != nil {
		t.Fatal(err)
	}
	spec.t = t
	return &spec
}

// path is the documented path a request belongs to. A literal one wins over one with parameters.
func (s *apiSpec) path(method, target string) string {
	parts, found := strings.Split(strings.TrimSuffix(target, "/"), "/"), ""
	for path, item := range s.Paths {
		names := strings.Split(path, "/")
		if item[strings.ToLower(method)] == nil || len(names) != len(parts) {
			continue
		}
		if slices.EqualFunc(names, parts, func(name, part string) bool { return name == part || strings.HasPrefix(name, "{") }) &&
			(found == "" || strings.Count(path, "{") < strings.Count(found, "{")) {
			found = path
		}
	}
	return found
}

// CheckAnswers compares every success the handler tests get from the server with the description:
// the status has to be documented, and a JSON body has to match its schema.
func CheckAnswers(t *testing.T, next http.Handler) http.Handler {
	spec := loadSpec(t)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, target := r.Method, r.URL.Path
		next.ServeHTTP(w, r)
		rec, ok := w.(*httptest.ResponseRecorder)
		path := spec.path(method, target)
		if !ok || path == "" || rec.Code < 200 || rec.Code > 299 {
			return
		}
		media, _, _ := strings.Cut(rec.Header().Get("Content-Type"), ";")
		if rec.Code == http.StatusNoContent || media == "text/event-stream" {
			if op, _ := spec.Paths[path][strings.ToLower(method)].(schema); op["responses"].(schema)[fmt.Sprint(rec.Code)] == nil {
				t.Errorf("%s %s answered %d, which is not documented", method, path, rec.Code)
			}
			return
		}
		sch := spec.response(method, path, rec.Code, media)
		if sch == nil || media != "application/json" {
			return
		}
		var value any
		if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
			t.Errorf("%s %s = %s", method, path, rec.Body)
		}
		for _, p := range spec.validate(method+" "+path, sch, value) {
			t.Error(p)
		}
	})
}

func (s *apiSpec) resolve(sch schema) schema {
	ref, _ := sch["$ref"].(string)
	if ref == "" {
		return sch
	}
	target, ok := s.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
	if !ok {
		s.t.Fatalf("no schema %s", ref)
	}
	return s.resolve(target)
}

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, e := range list {
		out = append(out, fmt.Sprint(e))
	}
	return out
}

func types(sch schema) []string {
	if one, ok := sch["type"].(string); ok {
		return []string{one}
	}
	return strs(sch["type"])
}

// jsonFields lists what encoding/json writes for a struct, and which of it is always there.
func jsonFields(rt reflect.Type) (map[string]reflect.Type, []string) {
	fields, always := map[string]reflect.Type{}, []string{}
	for _, f := range reflect.VisibleFields(rt) {
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous || !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
		if !strings.Contains(opts, "omit") {
			always = append(always, name)
		}
	}
	slices.Sort(always)
	return fields, always
}

func (s *apiSpec) compare(at string, sch schema, rt reflect.Type, response bool) {
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	if rt == reflect.TypeFor[envVarInput]() {
		return // decodes itself, see TestEnvVarSpecMatchesServer
	}
	// A schema that requests use too cannot require what only answers always have.
	if ref, _ := sch["$ref"].(string); specRequests[strings.TrimPrefix(ref, "#/components/schemas/")] != nil {
		response = false
	}
	sch = s.resolve(sch)
	want := map[reflect.Kind]string{
		reflect.String: "string", reflect.Bool: "boolean", reflect.Slice: "array", reflect.Struct: "object", reflect.Map: "object",
		reflect.Int: "integer", reflect.Int32: "integer", reflect.Int64: "integer", reflect.Uint64: "integer", reflect.Float32: "number", reflect.Float64: "number",
	}[rt.Kind()]
	if rt == reflect.TypeFor[time.Time]() {
		want = "string"
	}
	if !slices.Contains(types(sch), want) {
		s.t.Errorf("%s is documented as %v, the server has %s", at, types(sch), want)
		return
	}
	switch {
	case want == "array" && rt != reflect.TypeFor[json.RawMessage]():
		items, _ := sch["items"].(schema)
		s.compare(at+"[]", items, rt.Elem(), response)
	case want == "object" && rt.Kind() == reflect.Struct:
		fields, always := jsonFields(rt)
		props, _ := sch["properties"].(schema)
		if got, real := slices.Sorted(maps.Keys(props)), slices.Sorted(maps.Keys(fields)); !slices.Equal(got, real) {
			s.t.Errorf("%s documents %v,\nthe server has %v", at, got, real)
			return
		}
		required := strs(sch["required"])
		slices.Sort(required)
		if response && !slices.Equal(required, always) {
			s.t.Errorf("%s requires %v,\nthe server always sends %v", at, required, always)
		}
		for name, ft := range fields {
			s.compare(at+"."+name, props[name].(schema), ft, response)
		}
	}
}

// #345: every schema has the fields of the type the server encodes or decodes.
func TestSchemasMatchTheServersTypes(t *testing.T) {
	spec := loadSpec(t)
	data, err := yaml.Marshal([]any{spec.Paths, spec.Components.Responses, spec.Components.Schemas})
	if err != nil {
		t.Fatal(err)
	}
	for name, sch := range spec.Components.Schemas {
		if v, ok := specResponses[name]; ok {
			spec.compare(name, sch, reflect.TypeOf(v), true)
		} else if v, ok := specRequests[name]; ok {
			spec.compare(name, sch, reflect.TypeOf(v), false)
		} else if !slices.Contains(specUntyped, name) {
			t.Errorf("%s is in none of the lists above", name)
		}
		if !strings.Contains(string(data), "#/components/schemas/"+name+"'") && !strings.Contains(string(data), "#/components/schemas/"+name+"\n") {
			t.Errorf("%s is used by no operation", name)
		}
	}
	for name := range specResponses {
		if spec.Components.Schemas[name] == nil {
			t.Errorf("%s is not documented", name)
		}
	}
}

// validate reports where a decoded JSON value differs from its schema. Undocumented fields count too.
func (s *apiSpec) validate(at string, sch schema, value any) []string {
	sch = s.resolve(sch)
	if options, ok := sch["oneOf"].([]any); ok {
		var problems []string
		for _, o := range options {
			p := s.validate(at, o.(schema), value)
			if len(p) == 0 {
				return nil
			}
			problems = append(problems, p...)
		}
		return problems
	}
	kind := "null"
	switch v := value.(type) {
	case string:
		kind = "string"
	case bool:
		kind = "boolean"
	case float64:
		kind = "number"
		if v == float64(int64(v)) && slices.Contains(types(sch), "integer") {
			kind = "integer"
		}
	case []any:
		kind = "array"
	case map[string]any:
		kind = "object"
	}
	if !slices.Contains(types(sch), kind) {
		return []string{fmt.Sprintf("%s is %s, documented as %v", at, kind, types(sch))}
	}
	if allowed := strs(sch["enum"]); allowed != nil && !slices.Contains(allowed, fmt.Sprint(value)) {
		return []string{fmt.Sprintf("%s is %v, documented as one of %v", at, value, allowed)}
	}
	var problems []string
	switch v := value.(type) {
	case []any:
		items, ok := sch["items"].(schema)
		if !ok {
			return []string{at + " has no documented items"}
		}
		for i, e := range v {
			problems = append(problems, s.validate(fmt.Sprintf("%s[%d]", at, i), items, e)...)
		}
	case map[string]any:
		props, _ := sch["properties"].(schema)
		for _, name := range strs(sch["required"]) {
			if _, ok := v[name]; !ok {
				problems = append(problems, at+"."+name+" is missing")
			}
		}
		for name, e := range v {
			if p, ok := props[name].(schema); ok {
				problems = append(problems, s.validate(at+"."+name, p, e)...)
			} else if sch["additionalProperties"] == nil {
				problems = append(problems, at+"."+name+" is not documented")
			}
		}
	}
	return problems
}

// response is the documented schema of one status of an operation, for a media type.
func (s *apiSpec) response(method, path string, code int, media string) schema {
	s.t.Helper()
	op, _ := s.Paths[path][strings.ToLower(method)].(schema)
	responses, _ := op["responses"].(schema)
	res, ok := responses[fmt.Sprint(code)].(schema)
	if !ok {
		s.t.Errorf("%s %s answered %d, which is not documented", method, path, code)
		return nil
	}
	if ref, _ := res["$ref"].(string); ref != "" {
		res = s.Components.Responses[strings.TrimPrefix(ref, "#/components/responses/")]
	}
	content, _ := res["content"].(schema)
	body, _ := content[media].(schema)
	if body == nil && strings.HasPrefix(media, "image/") {
		body, _ = content["image/*"].(schema)
	}
	sch, _ := body["schema"].(schema)
	if sch == nil {
		s.t.Errorf("%s %s %d has no schema for %s", method, path, code, media)
	}
	return sch
}

// undescribed lists the places where a schema leaves open what the value is.
func (s *apiSpec) undescribed(at string, sch schema) []string {
	if sch["$ref"] != nil {
		return nil
	}
	var problems []string
	options, _ := sch["oneOf"].([]any)
	for _, o := range options {
		problems = append(problems, s.undescribed(at, o.(schema))...)
	}
	props, _ := sch["properties"].(schema)
	for name, p := range props {
		problems = append(problems, s.undescribed(at+"."+name, p.(schema))...)
	}
	if items, ok := sch["items"].(schema); ok {
		problems = append(problems, s.undescribed(at+"[]", items)...)
	} else if slices.Contains(types(sch), "array") {
		problems = append(problems, at+" does not say what the array holds")
	}
	if options == nil && len(types(sch)) == 0 {
		problems = append(problems, at+" has no type")
	}
	if slices.Contains(types(sch), "object") && len(props) == 0 && sch["additionalProperties"] == nil {
		problems = append(problems, at+" does not say what the object holds")
	}
	return problems
}

// #345: every operation says what it answers: a schema, a file, an event stream, or a 204.
func TestEveryOperationDescribesItsAnswer(t *testing.T) {
	spec := loadSpec(t)
	for path, item := range spec.Paths {
		for method, o := range item {
			if method == "parameters" {
				continue
			}
			at, answers := strings.ToUpper(method)+" "+path, 0
			for code, r := range o.(schema)["responses"].(schema) {
				if !strings.HasPrefix(code, "2") && code != "101" {
					continue
				}
				answers++
				res := r.(schema)
				if ref, _ := res["$ref"].(string); ref != "" {
					res = spec.Components.Responses[strings.TrimPrefix(ref, "#/components/responses/")]
				}
				content, _ := res["content"].(schema)
				if code == "204" || code == "101" {
					if content != nil {
						t.Errorf("%s %s has no body, but one is documented", at, code)
					}
					continue
				}
				if len(content) == 0 {
					t.Errorf("%s %s does not say what the body is", at, code)
				}
				for media, body := range content {
					sch, _ := body.(schema)["schema"].(schema)
					for _, p := range spec.undescribed(at+" "+code+" "+media, sch) {
						t.Error(p)
					}
				}
			}
			if answers == 0 {
				t.Errorf("%s documents no success", at)
			}
		}
	}
	for name, sch := range spec.Components.Schemas {
		for _, p := range spec.undescribed(name, sch) {
			t.Error(p)
		}
	}
}

// #345: what the server really answers is what the description says, status and body.
func TestResponsesMatchTheirDescription(t *testing.T) {
	rig := newAlertRig(t)
	spec := loadSpec(t)
	call := func(method, path, target, body string, want int) map[string]any {
		t.Helper()
		rec := rig.request(method, strings.TrimPrefix(target, "/api/v1"), body)
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s", method, target, rec.Code, rec.Body)
		}
		var value any
		if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
			t.Fatalf("%s %s = %s", method, target, rec.Body)
		}
		if sch := spec.response(method, path, rec.Code, "application/json"); sch != nil {
			for _, p := range spec.validate(method+" "+path, sch, value) {
				t.Error(p)
			}
		}
		object, _ := value.(map[string]any)
		return object
	}
	get := func(path string) { t.Helper(); call(http.MethodGet, path, path, "", http.StatusOK) }

	const projects, project = "/api/v1/projects", "/api/v1/projects/{id}"
	id := call(http.MethodPost, projects, projects, `{"name":"Shop","tags":["a"]}`, http.StatusCreated)["id"].(string)
	call(http.MethodPost, projects, projects, `{"name":"Shop"}`, http.StatusConflict)
	call(http.MethodPost, projects, projects, `{}`, http.StatusBadRequest)
	get(projects)
	call(http.MethodGet, project, projects+"/"+id, "", http.StatusOK)
	call(http.MethodGet, project, projects+"/none", "", http.StatusNotFound)
	call(http.MethodPatch, project, projects+"/"+id, `{"description":"d"}`, http.StatusOK)
	call(http.MethodPut, project, projects+"/"+id, `{"description":"e"}`, http.StatusOK)
	call(http.MethodPost, project+"/env", projects+"/"+id+"/env", `[{"key":"A","value":"1","isSecret":true}]`, http.StatusOK)

	const services, service = "/api/v1/services", "/api/v1/services/{id}"
	srv := call(http.MethodPost, services, services, `{"projectId":"`+id+`","nodeId":"n1","name":"web","type":"docker_image","image":"nginx:alpine","ports":[80]}`, http.StatusCreated)["id"].(string)
	at := services + "/" + srv
	call(http.MethodPut, service+"/env", at+"/env", `[{"key":"B","value":"1","isSecret":false}]`, http.StatusOK)
	call(http.MethodGet, service+"/env", at+"/env?include_shared=true", "", http.StatusOK)
	rig.exec(`UPDATE nodes SET ingress_status = 'active'`)
	call(http.MethodPost, service+"/domains", at+"/domains", `{"domain":"a.invalid","port":80}`, http.StatusCreated)
	call(http.MethodGet, service+"/domains", at+"/domains", "", http.StatusOK)
	rig.exec(`INSERT INTO deployments (id, service_id, status, steps) VALUES ('d1', ?, 'live', '[{"name":"build"}]')`, srv)
	call(http.MethodGet, service, at, "", http.StatusOK)
	call(http.MethodPatch, service, at, `{"replicas":2}`, http.StatusOK)
	call(http.MethodGet, service+"/health-history", at+"/health-history", "", http.StatusOK)
	get(services)
	get("/api/v1/ping")
	get("/api/v1/nodes")
	call(http.MethodGet, "/api/v1/nodes/{id}", "/api/v1/nodes/n1", "", http.StatusOK)

	call(http.MethodGet, service+"/backup", at+"/backup", "", http.StatusOK)
	call(http.MethodPut, service+"/backup", at+"/backup", `[{"name":"Nightly","enabled":true}]`, http.StatusOK)
	call(http.MethodGet, service+"/backup", at+"/backup", "", http.StatusOK)

	const profile, update = "/api/v1/auth/profile", "/api/v1/system/update"
	get("/api/v1/auth/me")
	call(http.MethodPut, profile, profile, `{"name":"A","email":"admin@gettako.dev","handle":"a"}`, http.StatusOK)
	call(http.MethodPost, update, update, `{"target":"traefik"}`, http.StatusBadGateway)
	call(http.MethodPost, update, update, `{"target":"tako"}`, http.StatusBadRequest)

	other := services + "/" + rig.snapshotRig.service("").ID + "/volume-backups/configs"
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult { return actionResult(true, "") })
	call(http.MethodPost, "/api/v1/nodes/{id}/reboot", "/api/v1/nodes/node-b/reboot", "", http.StatusOK)
	call(http.MethodPost, service+"/volume-backups/configs", other, `{"volumeSource":"data"}`, http.StatusCreated)
	call(http.MethodGet, service+"/volume-backups/configs", other, "", http.StatusOK)

	const test = "/api/v1/settings/notifications/test"
	call(http.MethodPost, test, test, `{"webhookUrl":"`+rig.hookURL+`"}`, http.StatusOK)
	call(http.MethodPost, test, test, `{"webhookUrl":"http://127.0.0.1:1"}`, http.StatusBadGateway)
	call(http.MethodPost, test, test, `{"notificationsEnabled":true}`, http.StatusBadRequest)
	call(http.MethodPost, "/api/v1/settings", "/api/v1/settings", `{"preview_retention":{"days":3}}`, http.StatusOK)
	get("/api/v1/settings")
	get("/api/v1/alerts")

	// Refused while the project has services, unless cascade is asked for.
	call(http.MethodDelete, project, projects+"/"+id, "", http.StatusBadRequest)
	call(http.MethodDelete, project, projects+"/"+id+"?cascade=true", "", http.StatusOK)
	get("/api/v1/audit-logs")

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/app-manifests/abc/conversions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7,"slug":"tako","name":"Tako","client_id":"c","owner":{"login":"acme","type":"Organization"},"html_url":"https://github.com/apps/tako"}`))
	}))
	defer gh.Close()
	previous := github.APIBaseURL
	github.APIBaseURL = gh.URL
	defer func() { github.APIBaseURL = previous }()
	const convert, app = "/api/v1/github/manifest/convert", "/api/v1/github/app"
	get(app)
	call(http.MethodPost, convert, convert, `{"code":"abc"}`, http.StatusCreated)
	get(app)
}

// #345: the events of a stream are what its description lists by name.
func TestStreamEventsMatchTheirDescription(t *testing.T) {
	previous := sseHeartbeat
	sseHeartbeat = 50 * time.Millisecond
	defer func() { sseHeartbeat = previous }()
	rig := newAlertRig(t)
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", filepath.Join(t.TempDir(), "missing.log"))
	spec := loadSpec(t)
	for path, publish := range map[string][]events.Event{
		"/api/v1/events/access-logs": {},
		"/api/v1/events/nodes": {
			{Type: events.EventNodeStatusChanged, Payload: map[string]any{"node_id": "n1", "name": "alpha", "status": "offline"}},
			{Type: events.EventNodeIngressChanged, Payload: map[string]string{"node_id": "n1"}},
			{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": "s1", "status": "healthy"}},
			{Type: events.EventAlertsChanged, Payload: struct{}{}},
			{Type: events.EventFuguCaught, Payload: struct{}{}},
		},
		"/api/v1/events/services": {{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": "s1", "status": "healthy"}}},
	} {
		op, _ := spec.Paths[path]["get"].(schema)
		documented, _ := op["x-events"].(schema)
		ctx, stop := context.WithTimeout(context.Background(), 400*time.Millisecond)
		rec := httptest.NewRecorder()
		go func() {
			time.Sleep(100 * time.Millisecond)
			for _, ev := range publish {
				rig.orch.Bus().Publish(ev)
			}
		}()
		rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx))
		stop()
		seen := map[string]bool{}
		for _, block := range strings.Split(rec.Body.String(), "\n\n") {
			_, event, _ := strings.Cut(block, "event: ") // an id may come before it
			name, data, ok := strings.Cut(event, "\ndata: ")
			if !ok {
				continue
			}
			seen[name] = true
			sch, ok := documented[name].(schema)
			if !ok {
				t.Errorf("%s sends %s, which is not documented", path, name)
				continue
			}
			var value any
			if err := json.Unmarshal([]byte(data), &value); err != nil {
				t.Fatal(err)
			}
			for _, p := range spec.validate(path+" "+name, sch, value) {
				t.Error(p)
			}
		}
		if len(seen) != len(publish)+2 {
			t.Errorf("%s sent %v, want the first event, each change and a heartbeat", path, seen)
		}
	}
}

// #345: the ways to sign in and the server address are those of a self-hosted server.
func TestSpecNamesTheSignInsTheServerAccepts(t *testing.T) {
	rig := newAlertRig(t)
	spec := loadSpec(t)
	if len(spec.Servers) != 1 || spec.Servers[0].URL != "https://{domain}" {
		t.Errorf("servers = %v", spec.Servers)
	}
	account, err := rig.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "u1", Name: "A", Email: "spec@example.com", PasswordHash: "x", Role: "member"})
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(rig.orch.DB(), rig.orch)
	rig.orch.RegisterUserSession("spec-token", account)
	if len(spec.Security) != 2 {
		t.Errorf("security = %v", spec.Security)
	}
	for _, alternative := range spec.Security {
		for name := range alternative {
			scheme := spec.Components.SecuritySchemes[name]
			req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
			switch {
			case scheme["type"] == "http" && scheme["scheme"] == "bearer":
				req.Header.Set("Authorization", "Bearer spec-token")
			case scheme["in"] == "cookie":
				req.AddCookie(&http.Cookie{Name: scheme["name"].(string), Value: "spec-token"})
			default:
				t.Fatalf("%s = %v", name, scheme)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("%s is documented, the server answered %d", name, rec.Code)
			}
		}
	}
}
