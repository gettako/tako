// Package orchestrator coordinates worker node liveness, container deployments,
// cron execution, autoscaling telemetry, and cluster database retention.
package orchestrator

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// AgentSession tracks an active gRPC stream connection with a worker node agent,
// maintaining outbound task queues and task-specific callback registrations.
type AgentSession struct {
	NodeID          string
	TaskChan        chan *takov1.MasterTask
	revoked         chan struct{}
	revokeOnce      sync.Once
	gone            chan struct{} // closed when the node disconnects
	goneOnce        sync.Once
	terminals       map[string]*Terminal
	mu              sync.RWMutex
	logCallbacks    map[string]func(chunk *takov1.DeployLogChunk)
	execCallbacks   map[string]func(res *takov1.ExecCommandResponse)
	resultCallbacks map[string]chan *takov1.AgentTaskResult
}

// Revoked is closed when the node's certificate is revoked; the stream must terminate.
func (s *AgentSession) Revoked() <-chan struct{} { return s.revoked }

func (s *AgentSession) RegisterDeployLogCallback(taskID string, cb func(chunk *takov1.DeployLogChunk)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logCallbacks[taskID] = cb
}

func (s *AgentSession) UnregisterDeployLogCallback(taskID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.logCallbacks, taskID)
}

func (s *AgentSession) RegisterExecCallback(taskID string, cb func(res *takov1.ExecCommandResponse)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execCallbacks[taskID] = cb
}

func (s *AgentSession) UnregisterExecCallback(taskID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.execCallbacks, taskID)
}

func (s *AgentSession) RegisterResultChan(taskID string, ch chan *takov1.AgentTaskResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resultCallbacks[taskID] = ch
}

func (s *AgentSession) UnregisterResultChan(taskID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.resultCallbacks, taskID)
}

func (s *AgentSession) HandleResult(res *takov1.AgentTaskResult) {
	taskID := res.GetTaskId()
	s.mu.RLock()
	defer s.mu.RUnlock()

	if chunk := res.GetDeployLog(); chunk != nil {
		if cb, ok := s.logCallbacks[taskID]; ok {
			cb(chunk)
		}
	}

	if execRes := res.GetExecResult(); execRes != nil {
		if cb, ok := s.execCallbacks[taskID]; ok {
			cb(execRes)
		}
	}

	if out := res.GetTerminalOutput(); out != nil {
		if t, ok := s.terminals[taskID]; ok {
			t.receive(out)
		}
	}

	if ch, ok := s.resultCallbacks[taskID]; ok {
		select {
		case ch <- res:
		default:
		}
	}
}

// AgentRegistry manages active agent sessions across all cluster worker nodes.
type AgentRegistry struct {
	mu     sync.RWMutex
	agents map[string]*AgentSession
}

// NewAgentRegistry creates a thread-safe registry for agent task sessions.
func NewAgentRegistry() *AgentRegistry {
	return &AgentRegistry{
		agents: make(map[string]*AgentSession),
	}
}

// Register adds an active agent session for the specified worker node.
func (r *AgentRegistry) Register(nodeID string, taskChan chan *takov1.MasterTask) *AgentSession {
	r.mu.Lock()
	defer r.mu.Unlock()

	sess := &AgentSession{
		NodeID:          nodeID,
		TaskChan:        taskChan,
		revoked:         make(chan struct{}),
		gone:            make(chan struct{}),
		terminals:       make(map[string]*Terminal),
		logCallbacks:    make(map[string]func(chunk *takov1.DeployLogChunk)),
		execCallbacks:   make(map[string]func(res *takov1.ExecCommandResponse)),
		resultCallbacks: make(map[string]chan *takov1.AgentTaskResult),
	}
	if old := r.agents[nodeID]; old != nil {
		old.goneOnce.Do(func() { close(old.gone) })
	}
	r.agents[nodeID] = sess
	log.Printf("[orchestrator] registered agent task session for node: %s", nodeID)
	return sess
}

// End removes sess when its stream closes. A newer session of the same node stays.
func (r *AgentRegistry) End(sess *AgentSession) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sess.goneOnce.Do(func() { close(sess.gone) })
	if r.agents[sess.NodeID] == sess {
		delete(r.agents, sess.NodeID)
		log.Printf("[orchestrator] unregistered agent task session for node: %s", sess.NodeID)
	}
}

// Unregister removes whatever session the node has.
func (r *AgentRegistry) Unregister(nodeID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sess := r.agents[nodeID]; sess != nil {
		sess.goneOnce.Do(func() { close(sess.gone) })
	}
	delete(r.agents, nodeID)
	log.Printf("[orchestrator] unregistered agent task session for node: %s", nodeID)
}

// Revoke terminates the live session for nodeID, if any.
func (r *AgentRegistry) Revoke(nodeID string) {
	r.mu.Lock()
	sess := r.agents[nodeID]
	delete(r.agents, nodeID)
	r.mu.Unlock()
	if sess != nil {
		sess.revokeOnce.Do(func() { close(sess.revoked) })
		sess.goneOnce.Do(func() { close(sess.gone) })
	}
}

// Get retrieves an agent session for the specified node ID if connected.
func (r *AgentRegistry) Get(nodeID string) *AgentSession {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.agents[nodeID]
}

// DispatchExecStream sends a command execution request to a container and invokes onChunk for each output chunk in real time.
func (r *AgentRegistry) DispatchExecStream(ctx context.Context, nodeID, containerID, cmd string, onChunk func(chunk string)) (int, error) {
	return r.dispatchExec(ctx, nodeID, containerID, cmd, nil, 5*time.Minute, onChunk)
}

func (r *AgentRegistry) dispatchExec(ctx context.Context, nodeID, containerID, cmd string, stdin []byte, timeout time.Duration, onChunk func(chunk string)) (int, error) {
	sess := r.Get(nodeID)
	if sess == nil {
		return 1, fmt.Errorf("node agent not connected: %s", nodeID)
	}

	taskID := "exec-" + randomHex(8)
	doneCh := make(chan struct {
		exitCode int
		err      error
	}, 1)

	sess.RegisterExecCallback(taskID, func(res *takov1.ExecCommandResponse) {
		if res.ExitCode == -1 {
			if res.Output != "" && onChunk != nil {
				onChunk(res.Output)
			}
			return
		}

		if res.Output != "" && onChunk != nil {
			onChunk(res.Output)
		}
		var err error
		if res.Error != "" {
			err = fmt.Errorf("%s", res.Error)
		}
		select {
		case doneCh <- struct {
			exitCode int
			err      error
		}{exitCode: int(res.ExitCode), err: err}:
		default:
		}
	})
	defer sess.UnregisterExecCallback(taskID)

	select {
	case sess.TaskChan <- &takov1.MasterTask{
		TaskId: taskID,
		NodeId: sess.NodeID,
		Task: &takov1.MasterTask_Exec{
			Exec: &takov1.ExecCommandRequest{
				ContainerId: containerID,
				Command:     cmd,
				Stdin:       stdin,
			},
		},
	}:
	case <-ctx.Done():
		return 1, ctx.Err()
	}

	select {
	case result := <-doneCh:
		return result.exitCode, result.err
	case <-time.After(timeout):
		return 1, fmt.Errorf("exec timed out waiting for process completion")
	case <-ctx.Done():
		return 1, ctx.Err()
	}
}

// DispatchExec sends a command execution request to a container on a worker node and awaits output.
func (r *AgentRegistry) DispatchExec(ctx context.Context, nodeID, containerID, cmd string) (string, int, error) {
	var buf strings.Builder
	code, err := r.DispatchExecStream(ctx, nodeID, containerID, cmd, func(chunk string) {
		buf.WriteString(chunk)
	})
	return buf.String(), code, err
}

// DispatchExecInput runs a command that reads stdin, at most MaxExecInput of it, and awaits its output.
func (r *AgentRegistry) DispatchExecInput(ctx context.Context, nodeID, containerID, cmd string, stdin []byte, timeout time.Duration) (string, int, error) {
	var buf strings.Builder
	code, err := r.dispatchExec(ctx, nodeID, containerID, cmd, stdin, timeout, func(chunk string) { buf.WriteString(chunk) })
	return buf.String(), code, err
}

// MaxExecInput fits into one message to an agent, which takes at most 4 MiB.
const MaxExecInput = 2 << 20

// DispatchContainerLogs streams recent container logs from a worker node.
func (r *AgentRegistry) DispatchContainerLogs(ctx context.Context, nodeID, containerID string, tailLines int) (string, error) {
	sess := r.Get(nodeID)
	if sess == nil {
		return "", fmt.Errorf("node agent not connected: %s", nodeID)
	}

	taskID := "logs-" + randomHex(8)
	resCh := make(chan *takov1.AgentTaskResult, 1)
	sess.RegisterResultChan(taskID, resCh)
	defer sess.UnregisterResultChan(taskID)

	select {
	case sess.TaskChan <- &takov1.MasterTask{
		TaskId: taskID,
		NodeId: sess.NodeID,
		Task: &takov1.MasterTask_ContainerLogs{
			ContainerLogs: &takov1.GetContainerLogsRequest{
				ContainerId: containerID,
				TailLines:   int32(tailLines),
			},
		},
	}:
	case <-ctx.Done():
		return "", ctx.Err()
	}

	select {
	case res := <-resCh:
		logsRes := res.GetContainerLogsResult()
		if logsRes == nil {
			return "", fmt.Errorf("invalid response from agent")
		}
		if logsRes.Error != "" && logsRes.Logs == "" {
			return "", fmt.Errorf("%s", logsRes.Error)
		}
		return logsRes.Logs, nil
	case <-time.After(15 * time.Second):
		return "", fmt.Errorf("logs timed out waiting for agent response")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// DispatchContainerAction triggers lifecycle actions (start, stop, restart, delete) on a container.
func (r *AgentRegistry) DispatchContainerAction(ctx context.Context, nodeID, containerID, action string) error {
	_, err := r.DispatchContainerActionWithResult(ctx, nodeID, containerID, action, 15*time.Second)
	return err
}

// DispatchContainerActionWithResult triggers a container action and returns the agent's response message.
func (r *AgentRegistry) DispatchContainerActionWithResult(ctx context.Context, nodeID, containerID, action string, timeout time.Duration) (string, error) {
	sess := r.Get(nodeID)
	if sess == nil {
		return "", fmt.Errorf("node agent not connected: %s", nodeID)
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	taskID := "action-" + randomHex(8)
	resCh := make(chan *takov1.AgentTaskResult, 1)
	sess.RegisterResultChan(taskID, resCh)
	defer sess.UnregisterResultChan(taskID)

	select {
	case sess.TaskChan <- &takov1.MasterTask{
		TaskId: taskID,
		NodeId: sess.NodeID,
		Task: &takov1.MasterTask_ContainerAction{
			ContainerAction: &takov1.ContainerActionRequest{
				ContainerId: containerID,
				Action:      action,
			},
		},
	}:
	case <-ctx.Done():
		return "", ctx.Err()
	}

	answer := func(res *takov1.AgentTaskResult) (string, error) {
		actRes := res.GetContainerActionResult()
		if actRes == nil {
			return "", fmt.Errorf("invalid response from agent")
		}
		if !actRes.Success {
			return actRes.Message, fmt.Errorf("%s", actRes.Message)
		}
		return actRes.Message, nil
	}
	select {
	case res := <-resCh:
		return answer(res)
	case <-sess.gone:
		select {
		case res := <-resCh: // it answered and then left
			return answer(res)
		default:
			return "", fmt.Errorf("node agent disconnected before it answered: %s", nodeID)
		}
	case <-time.After(timeout):
		return "", fmt.Errorf("container action timed out waiting for agent response")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
