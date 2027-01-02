package api

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCloudflareTrustedIPs(t *testing.T) {
	const installed = "global: {}\n\nentryPoints:\n  web:\n    address: \":80\" # plain\n  websecure:\n    address: \":443\"\n\nacme: {}\n"
	files := map[string]string{
		"as installed":              installed,
		"a list in one line":        strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs: [\"203.0.113.0/24\", '1.1.1.1'] # office\n    address"),
		"an empty list":             strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs: []\n    address"),
		"a list over several lines": strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs: [\n        \"203.0.113.0/24\",\n      ]\n    address"),
		"all in one line":           strings.ReplaceAll(installed, "    address", "    forwardedHeaders: {trustedIPs: [203.0.113.0/24], insecure: false}\n    address"),
		"a block list":              strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs:\n        # office\n        - 203.0.113.0/24\n    address"),
		"a block list not indented": strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs:\n      - 203.0.113.0/24\n    address"),
		"headers without a list":    strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      connection: [foobar]\n    address"),
		"a network of Cloudflare":   strings.ReplaceAll(installed, "    address", "    forwardedHeaders:\n      trustedIPs: [\"10.1.0.0/16\"]\n    address"),
		"only one entry point set":  strings.Replace(installed, "    address", "    forwardedHeaders:\n      trustedIPs: [\"203.0.113.0/24\"]\n    address", 1),
		"no end of line":            "entryPoints:\n  web:\n    address: \":80\"\n  websecure:\n    address: \":443\"",
		"Windows lines":             strings.ReplaceAll(installed, "\n", "\r\n"),
	}
	for name, in := range files {
		t.Run(name, func(t *testing.T) {
			on, err := setCloudflareTrustedIPs(in, []string{"10.1.0.0/16", "2001:db8::/32"})
			if err != nil {
				t.Fatal(err)
			}
			var before, after map[string]any
			if err := yaml.Unmarshal([]byte(on), &after); err != nil {
				t.Fatalf("%v\n%s", err, on)
			}
			_ = yaml.Unmarshal([]byte(in), &before)
			for _, ep := range cloudflareEntryPoints {
				trusted := takeTrustedIPs(after, ep)
				seen := map[any]int{}
				for _, n := range trusted {
					seen[n]++
				}
				for _, n := range append(takeTrustedIPs(before, ep), "10.1.0.0/16", "2001:db8::/32") {
					if seen[n] != 1 {
						t.Errorf("%s has %v %d times\n%s", ep, n, seen[n], on)
					}
				}
			}

			if again, err := setCloudflareTrustedIPs(on, []string{"10.1.0.0/16", "2001:db8::/32"}); err != nil || again != on {
				t.Errorf("a second time: %v\n%s", err, again)
			}
			if other, err := setCloudflareTrustedIPs(on, []string{"10.2.0.0/16"}); err != nil ||
				strings.Contains(other, "2001:db8") || strings.Count(other, "10.2.0.0/16") != 2 {
				t.Errorf("with another list: %v\n%s", err, other)
			}
			if off, err := setCloudflareTrustedIPs(on, nil); err != nil || off != in {
				t.Errorf("off: %v\n%q\nwant\n%q", err, off, in)
			}
		})
	}
}

func TestCloudflareOffKeepsWhatAnOperatorAdded(t *testing.T) {
	in := "entryPoints:\n  web:\n    address: \":80\"\n  websecure:\n    address: \":443\"\n"
	on, err := setCloudflareTrustedIPs(in, []string{"10.1.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}
	item := "        - \"10.1.0.0/16\" " + cloudflareMark + "\n"
	off, err := setCloudflareTrustedIPs(strings.Replace(on, item, item+"        - 203.0.113.0/24\n", 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(off), &got); err != nil {
		t.Fatal(err)
	}
	if web := takeTrustedIPs(got, "web"); len(web) != 1 || web[0] != "203.0.113.0/24" || strings.Contains(off, "10.1.0.0") {
		t.Fatalf("%s", off)
	}
	if strings.Count(off, "forwardedHeaders") != 1 {
		t.Fatalf("an empty key is left:\n%s", off)
	}
}

func TestCloudflareTrustedIPsRefusesWhatItCannotChange(t *testing.T) {
	for name, in := range map[string]string{
		"broken YAML":         "a: b: c\n",
		"an empty file":       "",
		"no entry point":      "entryPoints:\n  web:\n    address: \":80\"\n",
		"a flow entry point":  "entryPoints:\n  web: {address: \":80\"}\n  websecure: {address: \":443\"}\n",
		"a shared entry":      "x: &x\n  address: \":80\"\nentryPoints:\n  web: *x\n  websecure: *x\n",
		"text in the list":    "entryPoints:\n  web:\n    forwardedHeaders:\n      trustedIPs: 10.0.0.1\n  websecure:\n    address: \":443\"\n",
		"headers in one line": "entryPoints:\n  web:\n    forwardedHeaders: {insecure: true}\n  websecure:\n    address: \":443\"\n",
	} {
		if got, err := setCloudflareTrustedIPs(in, []string{"10.1.0.0/16"}); err == nil || got != in {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
}

// At start, the master may write traefik.yml anew for its access log.
func TestCloudflareLinesOutliveTheAccessLogChange(t *testing.T) {
	for _, list := range []string{"", "    forwardedHeaders:\n      trustedIPs: [\"203.0.113.0/24\"]\n"} {
		in := "entryPoints:\n  web:\n" + list + "    address: \":80\"\n  websecure:\n    address: \":443\"\n"
		on, err := setCloudflareTrustedIPs(in, []string{"10.1.0.0/16", "10.2.0.0/16"})
		if err != nil {
			t.Fatal(err)
		}
		written, changed, err := reconcileTraefikAccessLogYAML(on)
		if err != nil || !changed {
			t.Fatal(changed, err)
		}
		off, err := setCloudflareTrustedIPs(written, nil)
		if err != nil || strings.Contains(off, "10.1.0.0") || strings.Contains(off, "10.2.0.0") || strings.Contains(off, "203.0.113.0") != (list != "") {
			t.Errorf("%v\n%s\nwritten as\n%s", err, off, written)
		}
	}
}
