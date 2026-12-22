package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// ClientIPContextKey is the context key for retrieving client IP from HTTP middleware.
const ClientIPContextKey = "tako_client_ip"

// AuditActor is who an audit entry is attributed to.
type AuditActor struct {
	ID, Name, Email string
}

type auditActorKey struct{}

// WithAuditActor returns a context whose audit entries are attributed to actor.
func WithAuditActor(ctx context.Context, actor AuditActor) context.Context {
	return context.WithValue(ctx, auditActorKey{}, actor)
}

// AuditLogInput holds structured parameters for recording security and administrative actions.
type AuditLogInput struct {
	ActorID    string
	ActorName  string
	ActorEmail string
	Action     string
	TargetType string
	TargetID   string
	TargetName string
	Metadata   map[string]interface{}
	IPAddress  string
}

// RecordAudit logs an administrative event to the audit_logs table and emits it onto the event bus.
// Without an actor in input it is the one in ctx, and Tako itself for work no request started.
func (o *Orchestrator) RecordAudit(ctx context.Context, input AuditLogInput) (*db.AuditLog, error) {
	if input.IPAddress == "" {
		if ip, ok := ctx.Value(ClientIPContextKey).(string); ok && ip != "" {
			input.IPAddress = ip
		} else if ip, ok := ctx.Value("client_ip").(string); ok && ip != "" {
			input.IPAddress = ip
		}
	}
	if input.ActorID == "" {
		actor, ok := ctx.Value(auditActorKey{}).(AuditActor)
		if !ok && input.IPAddress != "" {
			actor = AuditActor{ID: "anonymous", Name: "Not signed in"}
		} else if !ok {
			actor = AuditActor{ID: "system", Name: "Tako"}
		}
		input.ActorID, input.ActorName, input.ActorEmail = actor.ID, actor.Name, actor.Email
	}

	metadataStr := "{}"
	if input.Metadata != nil {
		if b, err := json.Marshal(input.Metadata); err == nil {
			metadataStr = string(b)
		}
	}

	id := fmt.Sprintf("aud_%d", time.Now().UnixNano())

	entry, err := o.queries.CreateAuditLog(ctx, db.CreateAuditLogParams{
		ID:         id,
		ActorID:    input.ActorID,
		ActorName:  input.ActorName,
		ActorEmail: input.ActorEmail,
		Action:     input.Action,
		TargetType: input.TargetType,
		TargetID:   input.TargetID,
		TargetName: input.TargetName,
		Metadata:   metadataStr,
		IpAddress:  input.IPAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create audit log: %w", err)
	}

	if o.bus != nil {
		o.bus.Publish(events.Event{
			Type:    events.EventAuditCreated,
			Payload: entry,
		})
	}

	return &entry, nil
}
