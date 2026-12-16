package grpc

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestExtractToken(t *testing.T) {
	cases := []struct {
		name string
		md   metadata.MD
		want string
	}{
		{"bearer", metadata.Pairs("authorization", "Bearer abc"), "abc"},
		{"bearer mixed case", metadata.Pairs("authorization", "bEaReR  abc "), "abc"},
		{"raw authorization", metadata.Pairs("authorization", "abc"), "abc"},
		{"x-agent-token", metadata.Pairs("x-agent-token", " abc "), "abc"},
		{"authorization wins", metadata.Pairs("authorization", "Bearer a", "x-agent-token", "b"), "a"},
		{"none", metadata.MD{}, ""},
	}
	for _, c := range cases {
		if got := extractToken(c.md); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestValidateToken(t *testing.T) {
	in := func(kv ...string) context.Context {
		return metadata.NewIncomingContext(context.Background(), metadata.Pairs(kv...))
	}
	fallback := map[string]string{"tok-w1": "worker-1"}

	// auth fully disabled (test harness): everything passes
	if _, err := validateToken(context.Background(), "", nil, nil); err != nil {
		t.Fatalf("disabled auth must pass: %v", err)
	}
	// no metadata
	if _, err := validateToken(context.Background(), "s", nil, nil); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing metadata: %v", err)
	}
	// empty token
	if _, err := validateToken(in("x", "y"), "s", nil, nil); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("empty token: %v", err)
	}
	// wrong token
	if _, err := validateToken(in("authorization", "Bearer nope"), "s", nil, fallback); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("wrong token: %v", err)
	}
	// master secret
	ctx, err := validateToken(in("authorization", "Bearer s"), "s", nil, nil)
	if err != nil || ctx.Value(nodeAuthKey{}) != "master" {
		t.Fatalf("master: %v %v", err, ctx.Value(nodeAuthKey{}))
	}
	// fallback node token
	ctx, err = validateToken(in("authorization", "Bearer tok-w1"), "s", nil, fallback)
	if err != nil || ctx.Value(nodeAuthKey{}) != "worker-1" {
		t.Fatalf("fallback: %v %v", err, ctx.Value(nodeAuthKey{}))
	}
}

type fakeStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (f *fakeStream) Context() context.Context { return f.ctx }

func TestStreamAuthInterceptor(t *testing.T) {
	ic := StreamAuthInterceptor("s", nil, nil)
	called := false
	handler := func(_ any, ss grpc.ServerStream) error {
		called = true
		if ss.Context().Value(nodeAuthKey{}) != "master" {
			t.Errorf("node identity not injected into stream context")
		}
		return nil
	}

	bad := &fakeStream{ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer x"))}
	if err := ic(nil, bad, &grpc.StreamServerInfo{}, handler); status.Code(err) != codes.Unauthenticated || called {
		t.Fatalf("bad token must be rejected before handler: %v called=%v", err, called)
	}
	good := &fakeStream{ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer s"))}
	if err := ic(nil, good, &grpc.StreamServerInfo{}, handler); err != nil || !called {
		t.Fatalf("good token must reach handler: %v called=%v", err, called)
	}
}

func TestAuthInterceptorSkipsRegisterNodeOnly(t *testing.T) {
	ic := AuthInterceptor("s", nil, nil)
	h := func(ctx context.Context, req any) (any, error) { return "ok", nil }
	if _, err := ic(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/tako.v1.AgentService/RegisterNode"}, h); err != nil {
		t.Fatalf("RegisterNode must be open: %v", err)
	}
	if _, err := ic(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/tako.v1.AgentService/Heartbeat"}, h); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("Heartbeat must require auth: %v", err)
	}
}
