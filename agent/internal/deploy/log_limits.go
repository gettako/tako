package deploy

import (
	"github.com/docker/docker/api/types/container"
	"gopkg.in/yaml.v3"
)

// logLimits keeps the newest 150 MB of the log of each container.
var logLimits = container.LogConfig{
	Type:   "json-file",
	Config: map[string]string{"max-size": "50m", "max-file": "3"},
}

// logLimitsFile is beside the compose file of a stack.
const logLimitsFile = "log-limits.yml"

// composeLogLimits returns a compose file that gives logLimits to the services of another one, or
// nil when each of them says itself where its log goes. What a service extends may say so too.
func composeLogLimits(content []byte) []byte {
	var file struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if yaml.Unmarshal(content, &file) != nil {
		return nil // Compose explains it better
	}
	services := map[string]any{}
	for name, service := range file.Services {
		if service["logging"] == nil && service["extends"] == nil {
			services[name] = map[string]any{"logging": map[string]any{"driver": logLimits.Type, "options": logLimits.Config}}
		}
	}
	if len(services) == 0 {
		return nil
	}
	out, _ := yaml.Marshal(map[string]any{"services": services})
	return out
}
