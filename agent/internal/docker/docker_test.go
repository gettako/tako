package docker

import (
	"context"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestResolveContainerNilClient(t *testing.T) {
	c := &Client{cli: nil}
	ctx := context.Background()

	name := "tako-app-tako-demo-hello"
	resolved := c.ResolveContainer(ctx, name)
	if resolved != name {
		t.Fatalf("expected %s, got %s", name, resolved)
	}

	all := c.ResolveAllContainers(ctx, name)
	if len(all) != 1 || all[0] != name {
		t.Fatalf("expected [%s], got %v", name, all)
	}

	if empty := c.ResolveAllContainers(ctx, ""); empty != nil {
		t.Fatalf("expected nil for empty name, got %v", empty)
	}
}

func TestExtractServiceSlug(t *testing.T) {
	cases := []struct {
		name     string
		fallback string
		want     string
	}{
		{"/tako-app-web-api-9c7028d1", "", "web-api"},
		{"tako-app-web-api-preview", "", "web-api"},
		{"tako-app-web-api-latest", "", "web-api"},
		{"/tako-app-simple", "", "simple"},
		{"/tako-app-ignored-12345678", "explicit-slug", "explicit-slug"},
	}
	for _, tc := range cases {
		if got := extractServiceSlug(tc.name, tc.fallback); got != tc.want {
			t.Errorf("extractServiceSlug(%q, %q) = %q, want %q", tc.name, tc.fallback, got, tc.want)
		}
	}
}

func TestStreamChunkWriterAndNilClientPaths(t *testing.T) {
	var collected strings.Builder
	w := &streamChunkWriter{onChunk: func(chunk string) { collected.WriteString(chunk) }}
	n, err := w.Write([]byte("hello "))
	if err != nil || n != 6 {
		t.Fatalf("write failed: n=%d err=%v", n, err)
	}
	_, _ = w.Write([]byte("world"))
	if collected.String() != "hello world" {
		t.Fatalf("got %q want %q", collected.String(), "hello world")
	}

	// Nil receiver / nil cli safety checks
	var nilClient *Client
	if got := nilClient.GetCachedTelemetry(); got != nil {
		t.Fatalf("expected nil telemetry for nil client")
	}
	if got, err := nilClient.UpdateCachedTelemetry(context.Background()); got != nil || err != nil {
		t.Fatalf("expected nil,nil for nil client UpdateCachedTelemetry")
	}

	c := &Client{cli: nil}
	if err := c.Close(); err != nil {
		t.Fatalf("Close with nil cli should succeed: %v", err)
	}
	if code, err := c.ExecStream(context.Background(), "c1", "echo hi", nil); code != 1 || err == nil {
		t.Fatalf("expected ExecStream error with nil cli, got code=%d err=%v", code, err)
	}
	if got, err := c.CollectContainersTelemetry(context.Background()); got != nil || err != nil {
		t.Fatalf("expected nil,nil telemetry for nil cli")
	}

	// GetCachedTelemetry returns a copy
	c.cachedTelemetry = []*takov1.ContainerTelemetry{{ContainerId: "c1", ServiceSlug: "svc"}}
	snap := c.GetCachedTelemetry()
	if len(snap) != 1 || snap[0].GetContainerId() != "c1" {
		t.Fatalf("unexpected cached telemetry: %+v", snap)
	}
	snap[0] = &takov1.ContainerTelemetry{ContainerId: "mutated"}
	if c.GetCachedTelemetry()[0].GetContainerId() != "c1" {
		t.Fatalf("cached telemetry slice should be copied")
	}
}
