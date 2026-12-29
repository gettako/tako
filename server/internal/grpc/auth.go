// Package grpc provides mTLS identity interceptors for securing gRPC RPC endpoints.
package grpc

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/pki"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// nodeAuthKey is a context key used to store the verified node identifier of the caller.
type nodeAuthKey struct{}

const (
	agentServicePrefix = "/tako.v1.AgentService/"
	enrollMethodSuffix = "/Enroll"
	enrollAttempts     = 10
	enrollWindow       = time.Minute
)

// enrollLimiter caps Enroll attempts per source IP; Enroll is the only RPC served without a client certificate.
type enrollLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (l *enrollLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-enrollWindow)
	for k, ts := range l.hits {
		for len(ts) > 0 && ts[0].Before(cutoff) {
			ts = ts[1:]
		}
		if len(ts) == 0 {
			delete(l.hits, k)
		} else {
			l.hits[k] = ts
		}
	}
	if len(l.hits[ip]) >= enrollAttempts {
		return false
	}
	l.hits[ip] = append(l.hits[ip], now)
	return true
}

func peerIP(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(p.Addr.String())
	if err != nil {
		return p.Addr.String()
	}
	return host
}

// authenticate derives the caller's node identity from its verified client certificate and
// confirms with the database that this exact certificate is still accepted for the node.
func authenticate(ctx context.Context, orch *orchestrator.Orchestrator, fullMethod string) (context.Context, error) {
	// Agents only speak AgentService; other services are master-internal and have no node-facing callers.
	if !strings.HasPrefix(fullMethod, agentServicePrefix) {
		return ctx, status.Error(codes.PermissionDenied, "method not available to agents")
	}
	p, ok := peer.FromContext(ctx)
	if !ok {
		return ctx, status.Error(codes.Unauthenticated, "missing peer")
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 || len(info.State.VerifiedChains[0]) == 0 {
		return ctx, status.Error(codes.Unauthenticated, "client certificate required")
	}
	chain := info.State.VerifiedChains[0]
	nodeID, serial, ok := pki.NodeIdentity(chain[0])
	if !ok {
		return ctx, status.Error(codes.Unauthenticated, "certificate has no node identity")
	}
	if orch != nil && !orch.VerifyAgentCertificate(ctx, nodeID, serial, pki.Fingerprint(chain[len(chain)-1].Raw)) {
		return ctx, status.Error(codes.Unauthenticated, "certificate revoked or superseded")
	}
	return context.WithValue(ctx, nodeAuthKey{}, nodeID), nil
}

// wrappedServerStream overrides the Context method of grpc.ServerStream to inject authentication values.
type wrappedServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedServerStream) Context() context.Context {
	return w.ctx
}

// AuthInterceptor authenticates unary RPCs by client certificate, except rate-limited Enroll.
func AuthInterceptor(orch *orchestrator.Orchestrator) grpc.UnaryServerInterceptor {
	limiter := &enrollLimiter{hits: map[string][]time.Time{}}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if strings.HasSuffix(info.FullMethod, enrollMethodSuffix) {
			if !limiter.allow(peerIP(ctx)) {
				return nil, status.Error(codes.ResourceExhausted, "too many enrollment attempts")
			}
			return handler(ctx, req)
		}
		newCtx, err := authenticate(ctx, orch, info.FullMethod)
		if err != nil {
			return nil, err
		}
		return handler(newCtx, req)
	}
}

// StreamAuthInterceptor authenticates streaming RPCs by client certificate.
func StreamAuthInterceptor(orch *orchestrator.Orchestrator) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		newCtx, err := authenticate(ss.Context(), orch, info.FullMethod)
		if err != nil {
			return err
		}
		return handler(srv, &wrappedServerStream{ServerStream: ss, ctx: newCtx})
	}
}
