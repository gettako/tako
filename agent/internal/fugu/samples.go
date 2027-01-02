package fugu

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
)

// TestActionPrefix starts the action that sends harmless sample attacks to a service of this node.
// The samples follow as JSON.
const TestActionPrefix = "fugu-test:"

// A variable for tests. Fugu writes its log a moment after it answers.
var logWait = 2 * time.Second

// Samples are requests for one host. They only ever go to Traefik on this node, so no payload can
// lead them to another server.
type Samples struct {
	Host string `json:"host"`
	TLS  bool   `json:"tls"`
	// Mark is part of every path and of no other request.
	Mark  string   `json:"mark"`
	Paths []string `json:"paths"`
}

// SampleReport is what came of them.
type SampleReport struct {
	// From is the address that Traefik saw.
	From    string         `json:"from"`
	Answers []SampleAnswer `json:"answers"`
	// Log has the lines of Fugu about the samples. A service can answer 403 too, so only these prove
	// that Fugu caught one.
	Log []json.RawMessage `json:"log"`
	// Status is how the containers run, as in the heartbeat.
	Status string `json:"status"`
}

type SampleAnswer struct {
	Status int `json:"status"`
	// State is the reason on a page of Fugu, such as banned.
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
}

// Test sends the samples one after another.
func (m *Manager) Test(ctx context.Context, payload string) (string, error) {
	var in Samples
	if err := json.Unmarshal([]byte(payload), &in); err != nil || in.Host == "" || in.Mark == "" {
		return "", errors.New("invalid samples")
	}
	info, err := m.docker.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return "", err
	}
	ip := address(info)
	if ip == "" {
		return "", errors.New("Traefik does not run on this node")
	}
	since := time.Now()
	port := "80"
	if in.TLS {
		port = "443"
	}
	out := sendSamples(ctx, net.JoinHostPort(ip, port), in)
	out.Log = m.linesWith(ctx, since, in.Mark, len(in.Paths))
	all, err := m.docker.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return "", err
	}
	out.Status = Status(all)
	raw, err := json.Marshal(out)
	return string(raw), err
}

func sendSamples(ctx context.Context, traefik string, in Samples) SampleReport {
	var out SampleReport
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(c httptrace.GotConnInfo) {
		if host, _, err := net.SplitHostPort(c.Conn.LocalAddr().String()); err == nil {
			out.From = host
		}
	}})
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			// The connection stays on this node, and a certificate that is not there yet is no reason
			// not to test.
			TLSClientConfig: &tls.Config{ServerName: in.Host, InsecureSkipVerify: true},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	scheme := "http://"
	if in.TLS {
		scheme = "https://"
	}
	for _, path := range in.Paths {
		out.Answers = append(out.Answers, sendSample(ctx, client, scheme+traefik+path, in.Host))
	}
	return out
}

func sendSample(ctx context.Context, client *http.Client, url, host string) SampleAnswer {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return SampleAnswer{Error: err.Error()}
	}
	req.Host = host
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Tako)")
	req.Header.Set("Accept", "application/json") // Fugu names its reason in JSON
	resp, err := client.Do(req)
	if err != nil {
		return SampleAnswer{Error: err.Error()}
	}
	defer resp.Body.Close()
	var page struct {
		State string `json:"state"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&page) // most answers are no page of Fugu
	return SampleAnswer{Status: resp.StatusCode, State: page.State}
}

// linesWith waits for the lines that contain mark, until there are enough or no more come.
func (m *Manager) linesWith(ctx context.Context, since time.Time, mark string, enough int) []json.RawMessage {
	ctx, cancel := context.WithTimeout(ctx, logWait)
	defer cancel()
	found := []json.RawMessage{}
	_ = m.lines(ctx, since, func(_, line string) error {
		if strings.Contains(line, mark) && json.Valid([]byte(line)) {
			found = append(found, json.RawMessage(line))
		}
		if len(found) >= enough {
			return errDone
		}
		return nil
	})
	return found
}
