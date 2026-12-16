package grpc_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/store"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc/metadata"
)

func TestConcurrency_GRPCNodesAndRESTRead(t *testing.T) {
	secret := "grpc-stress-secret"
	orch, conn := startGRPCWithOrchestrator(t, secret)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Seed admin for REST GET /api/v1/nodes
	_ = store.SeedDefaultAdmin(ctx, orch.DB(), "admin@gettako.dev", "secret123")
	adminUser, err := orch.Queries().GetUserByEmail(ctx, "admin@gettako.dev")
	if err != nil {
		t.Fatalf("get admin: %v", err)
	}
	adminTok := "tako_tk_grpc_stress_admin"
	orch.RegisterUserSession(adminTok, adminUser)
	router := api.NewRouter(orch.DB(), orch)

	agentClient := takov1.NewAgentServiceClient(conn)

	const numNodes = 6
	var wg sync.WaitGroup

	// Concurrent node register + heartbeat + stream open/close
	for i := 0; i < numNodes; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			nodeID := fmt.Sprintf("stress-node-%d", i)
			reg, err := agentClient.RegisterNode(ctx, &takov1.RegisterNodeRequest{
				NodeId:      nodeID,
				Name:        nodeID,
				IpAddress:   fmt.Sprintf("10.0.1.%d", i+10),
				PublicIp:    fmt.Sprintf("203.0.113.%d", i+10),
				EnrollToken: secret,
			})
			if err != nil {
				t.Errorf("RegisterNode %s: %v", nodeID, err)
				return
			}
			nodeCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+reg.GetAuthToken())

			streamCtx, streamCancel := context.WithCancel(nodeCtx)
			stream, err := agentClient.StreamTasks(streamCtx)
			if err != nil {
				streamCancel()
				t.Errorf("StreamTasks %s: %v", nodeID, err)
				return
			}
			_ = stream.Send(&takov1.AgentTaskResult{NodeId: nodeID})

			for hb := 0; hb < 5; hb++ {
				if _, err := agentClient.Heartbeat(nodeCtx, &takov1.HeartbeatRequest{
					NodeId:     nodeID,
					CpuPercent: float64(hb * 10),
				}); err != nil {
					t.Errorf("Heartbeat %s: %v", nodeID, err)
				}
			}
			streamCancel()
		}()
	}

	// Concurrent REST /api/v1/nodes readers
	for r := 0; r < 6; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil)
				req.Header.Set("Authorization", "Bearer "+adminTok)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					t.Errorf("GET /api/v1/nodes: %d", w.Code)
				}
			}
		}()
	}

	wg.Wait()
}
