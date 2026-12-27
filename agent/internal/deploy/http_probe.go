package deploy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/client"
)

const defaultContainerPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// httpProbe is the HTTP health check of an app service.
type httpProbe struct {
	port    int
	path    string
	timeout time.Duration
}

// httpProbeOf returns the HTTP health check of a service, or nil for a database and for a service
// without a health check path.
func httpProbeOf(image string, env map[string]string, targetPort int, timeout time.Duration) *httpProbe {
	if env["TAKO_HEALTHCHECK_PATH"] == "" || isDatabaseWorkload(image, env) {
		return nil
	}
	p := &httpProbe{port: targetPort, path: env["TAKO_HEALTHCHECK_PATH"], timeout: timeout}
	if v, err := strconv.Atoi(env["TAKO_HEALTHCHECK_PORT"]); err == nil && v > 0 {
		p.port = v
	}
	return p
}

// lacksHTTPProbeTools tells whether a created container has no shell, or neither wget nor curl, so
// that the health check Docker runs inside it can only fail. When Docker cannot tell, the tools are
// taken to be there.
func (e *Executor) lacksHTTPProbeTools(ctx context.Context, containerID, image string, env map[string]string) bool {
	search := env["PATH"]
	if search == "" {
		if img, _, err := e.dockerCli.ImageInspectWithRaw(ctx, image); err == nil && img.Config != nil {
			for _, kv := range img.Config.Env {
				if v, ok := strings.CutPrefix(kv, "PATH="); ok {
					search = v
				}
			}
		}
	}
	if search == "" {
		search = defaultContainerPath
	}
	missing := func(file string) bool {
		_, err := e.dockerCli.ContainerStatPath(ctx, containerID, file)
		return client.IsErrNotFound(err)
	}
	if missing("/bin/sh") {
		return true
	}
	for _, dir := range strings.Split(search, ":") {
		if !path.IsAbs(dir) {
			continue
		}
		if !missing(path.Join(dir, "wget")) || !missing(path.Join(dir, "curl")) {
			return false
		}
	}
	return true
}

// check asks the app over the network it shares with the agent and Traefik.
func (p *httpProbe) check(ctx context.Context, c types.ContainerJSON) error {
	var ip string
	if c.NetworkSettings != nil {
		if n := c.NetworkSettings.Networks["tako-network"]; n != nil {
			ip = n.IPAddress
		}
	}
	if ip == "" {
		return errors.New("the container has no address on tako-network")
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	port := strconv.Itoa(p.port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(ip, port)+p.path, nil)
	if err != nil {
		return err
	}
	req.Host = "127.0.0.1:" + port // what the check inside a container sends; some apps refuse other hosts
	probeClient := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("GET %s on port %d answered %d", p.path, p.port, resp.StatusCode)
	}
	return nil
}
