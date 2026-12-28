package traefik

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxACMEError keeps an answer to the master small.
const maxACMEError = 1000

var (
	ansiColor = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	// The names follow the message of a renewal, and are a field of their own otherwise. Both the
	// text and the JSON format of Traefik's log are read.
	acmeNames    = regexp.MustCompile(`"?domains"?[=:]\[([^\]]*)\]`)
	renewedNames = regexp.MustCompile(`Error renewing ACME certificate: \{([^}]*)\}`)
	acmeError    = regexp.MustCompile(`"?\berror"?[=:]("(?:[^"\\]|\\.)*")`)
	nameEnds     = regexp.MustCompile(`[\s",\[\]]+`)
)

// ACMEErrors reads Traefik's log and returns, for each name, why its newest try to get or renew a
// certificate failed.
func ACMEErrors(log string) map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(log) {
		var names []string
		if !strings.Contains(line, "ACME certificate") {
			continue
		}
		line = ansiColor.ReplaceAllString(line, "")
		if m := renewedNames.FindStringSubmatch(line); m != nil {
			names = m[1:]
		} else if strings.Contains(line, "Unable to obtain ACME certificate") {
			names = acmeNames.FindStringSubmatch(line)
			names = names[min(1, len(names)):]
		}
		m := acmeError.FindStringSubmatch(line)
		if len(names) == 0 || m == nil {
			continue
		}
		reason, err := strconv.Unquote(m[1])
		if err != nil {
			reason = m[1]
		}
		if len(reason) > maxACMEError {
			reason = strings.ToValidUTF8(reason[:maxACMEError], "") + "..."
		}
		for _, name := range nameEnds.Split(names[0], -1) {
			if name != "" {
				out[strings.ToLower(name)] = reason
			}
		}
	}
	return out
}

// needsReason says whether Traefik should have a newer certificate for the domain by now.
func (c CertificateInfo) needsReason() bool {
	return c.Error == "" && (c.Problem != "" || time.Until(c.NotAfter) < c.NotAfter.Sub(c.NotBefore)/3)
}

// AddACMEErrors says for each certificate that is missing or late why, as far as Traefik's log tells.
// It reads the log only when there is one.
func AddACMEErrors(infos []CertificateInfo, readLog func() string) {
	var errs map[string]string
	for i := range infos {
		if !infos[i].needsReason() {
			continue
		}
		if errs == nil {
			errs = ACMEErrors(readLog())
		}
		infos[i].Reason = errs[strings.ToLower(infos[i].Domain)]
	}
}
