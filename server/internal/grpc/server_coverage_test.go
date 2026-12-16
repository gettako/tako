package grpc_test

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	internalgrpc "gettako.dev/tako/internal/grpc"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func startGRPCWithOrchestrator(t *testing.T, secret string) (*orchestrator.Orchestrator, *grpc.ClientConn) {
	t.Helper()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "grpc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := store.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orch := orchestrator.New(database, events.NewBus(), secret)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = lis.Close() })

	srv := internalgrpc.NewServer(internalgrpc.ServerConfig{
		AgentSecret:  secret,
		Orchestrator: orch,
	})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return orch, conn
}

func TestGRPC_OrchestratorBackedStreamExecAndLogs(t *testing.T) {
	secret := "grpc-orch-secret"
	orch, conn := startGRPCWithOrchestrator(t, secret)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentClient := takov1.NewAgentServiceClient(conn)
	containerClient := takov1.NewContainerServiceClient(conn)

	// 1. Register node via orchestrator
	reg, err := agentClient.RegisterNode(ctx, &takov1.RegisterNodeRequest{
		NodeId:      "node-cov-1",
		Name:        "Coverage Worker",
		IpAddress:   "10.0.0.11",
		PublicIp:    "203.0.113.11",
		EnrollToken: secret,
	})
	if err != nil {
		t.Fatalf("RegisterNode: %v", err)
	}
	nodeToken := reg.GetAuthToken()
	if nodeToken == "" {
		t.Fatalf("expected non-empty node auth token")
	}

	nodeCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+nodeToken)
	masterCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+secret)

	// 2. Heartbeat via orchestrator
	hb, err := agentClient.Heartbeat(nodeCtx, &takov1.HeartbeatRequest{
		NodeId:       "node-cov-1",
		CpuPercent:   22.5,
		MemoryUsedMb: 256,
	})
	if err != nil || !hb.GetAcknowledged() {
		t.Fatalf("Heartbeat: hb=%+v err=%v", hb, err)
	}

	// 3. StreamTasks with mismatched node ID must be rejected
	mismatchStream, err := agentClient.StreamTasks(nodeCtx)
	if err != nil {
		t.Fatalf("open mismatch stream: %v", err)
	}
	if err := mismatchStream.Send(&takov1.AgentTaskResult{NodeId: "other-node"}); err != nil {
		t.Fatalf("send mismatch handshake: %v", err)
	}
	_, err = mismatchStream.Recv()
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied on mismatched stream node, got %v", err)
	}

	// 4. Create project + service mapped to node-cov-1 so ContainerHandler resolves it
	if _, err := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID:          "proj-grpc-1",
		Name:        "GRPC Proj",
		Slug:        "grpc-proj",
		Environment: "production",
		Tags:        "[]",
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := orch.Queries().CreateService(ctx, db.CreateServiceParams{
		ID:            "srv-grpc-1",
		ProjectID:     "proj-grpc-1",
		Name:          "Demo API",
		Slug:          "demo-api",
		Type:          "app",
		Image:         "nginx:alpine",
		Status:        "healthy",
		NodeID:        "node-cov-1",
		Ports:         "[80]",
		CpuLimit:      1,
		MemoryLimitMb: 256,
		Replicas:      1,
	}); err != nil {
		t.Fatalf("create service: %v", err)
	}

	// 5. Unknown container returns error response (fail closed)
	missingExec, err := containerClient.ExecCommand(masterCtx, &takov1.ExecCommandRequest{
		ContainerId: "tako-app-unknown-deadbeef",
		Command:     "id",
	})
	if err != nil || missingExec.GetExitCode() == 0 || missingExec.GetError() == "" {
		t.Fatalf("expected fail-closed exec response, got resp=%+v err=%v", missingExec, err)
	}
	missingLogs, err := containerClient.GetContainerLogs(masterCtx, &takov1.GetContainerLogsRequest{
		ContainerId: "tako-app-unknown-deadbeef",
	})
	if err != nil || missingLogs.GetError() == "" {
		t.Fatalf("expected fail-closed logs response, got resp=%+v err=%v", missingLogs, err)
	}

	// 6. Open active StreamTasks for node-cov-1 and answer Exec + ContainerLogs tasks
	streamCtx, streamCancel := context.WithCancel(nodeCtx)
	defer streamCancel()
	stream, err := agentClient.StreamTasks(streamCtx)
	if err != nil {
		t.Fatalf("open StreamTasks: %v", err)
	}
	if err := stream.Send(&takov1.AgentTaskResult{NodeId: "node-cov-1"}); err != nil {
		t.Fatalf("send stream handshake: %v", err)
	}

	// Wait until session is registered in orchestrator
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if orch.GetAgentSession("node-cov-1") != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if orch.GetAgentSession("node-cov-1") == nil {
		t.Fatalf("agent session did not register")
	}

	go func() {
		for {
			task, err := stream.Recv()
			if err != nil {
				return
			}
			switch req := task.Task.(type) {
			case *takov1.MasterTask_Exec:
				_ = stream.Send(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					NodeId: "node-cov-1",
					Result: &takov1.AgentTaskResult_ExecResult{
						ExecResult: &takov1.ExecCommandResponse{
							Output:   "uid=0(root)\n",
							ExitCode: 0,
						},
					},
				})
				_ = req
			case *takov1.MasterTask_ContainerLogs:
				_ = stream.Send(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					NodeId: "node-cov-1",
					Result: &takov1.AgentTaskResult_ContainerLogsResult{
						ContainerLogsResult: &takov1.ContainerLogsResponse{
							Logs: "server listening on :80\n",
						},
					},
				})
			}
		}
	}()

	execResp, err := containerClient.ExecCommand(masterCtx, &takov1.ExecCommandRequest{
		ContainerId: "/tako-app-demo-api-9c7028d1",
		Command:     "id",
	})
	if err != nil {
		t.Fatalf("ExecCommand RPC: %v", err)
	}
	if execResp.GetExitCode() != 0 || execResp.GetError() != "" || execResp.GetOutput() != "uid=0(root)\n" {
		t.Fatalf("unexpected ExecCommand response: %+v", execResp)
	}

	logsResp, err := containerClient.GetContainerLogs(masterCtx, &takov1.GetContainerLogsRequest{
		ContainerId: "tako-app-demo-api-9c7028d1",
		TailLines:   0, // exercises default 100
	})
	if err != nil {
		t.Fatalf("GetContainerLogs RPC: %v", err)
	}
	if logsResp.GetError() != "" || logsResp.GetLogs() != "server listening on :80\n" {
		t.Fatalf("unexpected GetContainerLogs response: %+v", logsResp)
	}

	// Close stream and verify nil-orchestrator GetContainerLogs path
	streamCancel()
	nilSrv := internalgrpc.NewServer(internalgrpc.ServerConfig{AgentSecret: secret})
	lis2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis2.Close()
	go func() { _ = nilSrv.Serve(lis2) }()
	defer nilSrv.Stop()
	conn2, err := grpc.NewClient(lis2.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	nilLogs, err := takov1.NewContainerServiceClient(conn2).GetContainerLogs(masterCtx, &takov1.GetContainerLogsRequest{
		ContainerId: "any",
	})
	if err != nil || nilLogs.GetError() == "" {
		t.Fatalf("expected orchestrator-not-configured error, got resp=%+v err=%v", nilLogs, err)
	}
}
