package api

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// cloudflareMark ends every line of traefik.yml that the switch added, so that only those go again.
const cloudflareMark = "# Behind Cloudflare"

var (
	cloudflareEntryPoints     = []string{"web", "websecure"}
	errTrustedIPsByThemselves = errors.New("trustedIPs in traefik.yml cannot be changed without changing other lines. Change them in the Traefik editor of this node")
)

// setCloudflareTrustedIPs has the entry points of a traefik.yml trust these networks, next to those an
// operator wrote, and takes back what an earlier call added. All other lines stay as written. What
// cannot be changed that way is refused.
func setCloudflareTrustedIPs(content string, networks []string) (string, error) {
	updated := withoutCloudflareLines(content)
	var err error
	if len(networks) > 0 {
		if updated, err = withCloudflareLines(updated, networks); err != nil {
			return content, err
		}
	}
	if updated == content {
		return content, nil
	}

	before, after := map[string]any{}, map[string]any{}
	if err := yaml.Unmarshal([]byte(content), &before); err != nil {
		return content, fmt.Errorf("traefik.yml is not valid YAML: %w", err)
	}
	if err := yaml.Unmarshal([]byte(updated), &after); err != nil {
		return content, errTrustedIPsByThemselves
	}
	for _, name := range cloudflareEntryPoints {
		trusted := takeTrustedIPs(after, name)
		if slices.ContainsFunc(networks, func(n string) bool { return !slices.Contains(trusted, any(n)) }) {
			return content, errTrustedIPsByThemselves
		}
		takeTrustedIPs(before, name)
	}
	if !reflect.DeepEqual(before, after) {
		return content, errTrustedIPsByThemselves
	}
	return updated, nil
}

// takeTrustedIPs removes the trusted networks of an entry point from a parsed traefik.yml.
func takeTrustedIPs(config map[string]any, entryPoint string) []any {
	all, _ := config["entryPoints"].(map[string]any)
	ep, _ := all[entryPoint].(map[string]any)
	headers, _ := ep["forwardedHeaders"].(map[string]any)
	trusted, _ := headers["trustedIPs"].([]any)
	maps.DeleteFunc(headers, func(k string, _ any) bool { return k == "trustedIPs" })
	if len(headers) == 0 {
		delete(ep, "forwardedHeaders")
	}
	return trusted
}

// withoutCloudflareLines goes backwards, so that a key the switch added is left empty by then, unless
// an operator wrote something below it.
func withoutCloudflareLines(content string) string {
	lines := strings.SplitAfter(content, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		text, marked := strings.CutSuffix(strings.TrimSpace(lines[i]), cloudflareMark)
		text = strings.TrimSpace(text)
		switch {
		case !marked:
		case strings.Contains(text, "["): // a list in one line that was split here
			rest := ""
			if i+1 < len(lines) {
				rest = strings.TrimLeft(lines[i+1], " ")
				lines = slices.Delete(lines, i+1, i+2)
			}
			lines[i] = lines[i][:strings.LastIndex(lines[i], "[")+1] + rest
		case !strings.HasSuffix(text, ":") || !hasChild(lines, i):
			lines = slices.Delete(lines, i, i+1)
		}
	}
	return strings.Join(lines, "")
}

func hasChild(lines []string, key int) bool {
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	for _, l := range lines[key+1:] {
		text := strings.TrimSpace(l)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		return indent(l) > indent(lines[key]) || (indent(l) == indent(lines[key]) && strings.HasPrefix(text, "- "))
	}
	return false
}

func withCloudflareLines(content string, networks []string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return "", fmt.Errorf("traefik.yml is not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return "", errors.New("traefik.yml is empty")
	}
	lines := strings.SplitAfter(content, "\n")
	type insert struct {
		after int // lines
		text  []string
	}
	var inserts []insert
	for _, name := range cloudflareEntryPoints {
		_, all := yamlChild(doc.Content[0], "entryPoints")
		epKey, ep := yamlChild(all, name)
		if ep == nil {
			return "", fmt.Errorf("traefik.yml has no entry point %s", name)
		}
		headersKey, headers := yamlChild(ep, "forwardedHeaders")
		trustedKey, trusted := yamlChild(headers, "trustedIPs")

		switch {
		case trusted != nil:
			if trusted.Kind != yaml.SequenceNode {
				return "", errTrustedIPsByThemselves
			}
			var there []string
			for _, n := range trusted.Content {
				there = append(there, n.Value)
			}
			missing := slices.DeleteFunc(slices.Clone(networks), func(n string) bool { return slices.Contains(there, n) })
			if len(missing) == 0 {
				continue
			}
			if trusted.Style&yaml.FlowStyle == 0 {
				inserts = append(inserts, insert{trustedKey.Line, cloudflareItems(trusted.Column-1, "- ", missing, "")})
				continue
			}
			line := lines[trusted.Line-1]
			if trusted.Column > len(line) || line[trusted.Column-1] != '[' {
				return "", errTrustedIPsByThemselves
			}
			pad := len(line) - len(strings.TrimLeft(line, " ")) + 2
			lines[trusted.Line-1] = line[:trusted.Column] + " " + cloudflareMark + "\n"
			inserts = append(inserts, insert{trusted.Line, append(cloudflareItems(pad, "", missing, ","),
				strings.Repeat(" ", pad)+strings.TrimLeft(line[trusted.Column:], " "))})
		case headers != nil:
			if !isYAMLBlock(headers) {
				return "", errTrustedIPsByThemselves
			}
			pad := headers.Content[0].Column - 1
			inserts = append(inserts, insert{headersKey.Line, append(
				[]string{strings.Repeat(" ", pad) + "trustedIPs: " + cloudflareMark + "\n"}, cloudflareItems(pad+2, "- ", networks, "")...)})
		default:
			if !isYAMLBlock(ep) {
				return "", errTrustedIPsByThemselves
			}
			pad := ep.Content[0].Column - 1
			inserts = append(inserts, insert{epKey.Line, append([]string{
				strings.Repeat(" ", pad) + "forwardedHeaders: " + cloudflareMark + "\n",
				strings.Repeat(" ", pad+2) + "trustedIPs: " + cloudflareMark + "\n",
			}, cloudflareItems(pad+4, "- ", networks, "")...)})
		}
	}
	slices.SortFunc(inserts, func(a, b insert) int { return b.after - a.after })
	for _, in := range inserts {
		lines = slices.Insert(lines, in.after, in.text...)
	}
	return strings.Join(lines, ""), nil
}

func cloudflareItems(pad int, before string, networks []string, after string) []string {
	out := make([]string, len(networks))
	for i, n := range networks {
		out[i] = fmt.Sprintf("%s%s%q%s %s\n", strings.Repeat(" ", pad), before, n, after, cloudflareMark)
	}
	return out
}

func isYAMLBlock(n *yaml.Node) bool {
	return n.Kind == yaml.MappingNode && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0
}

// yamlChild returns the key and the value of an entry, or nil.
func yamlChild(n *yaml.Node, name string) (key, value *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}
