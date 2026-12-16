package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

func TestConcurrency_MultiUserSessionsIsolation(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := store.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)

	const numUsers = 6
	type userFixture struct {
		user   db.User
		token  string
		token2 string
	}
	users := make([]userFixture, numUsers)
	for i := 0; i < numUsers; i++ {
		u, err := orch.Queries().CreateUser(ctx, db.CreateUserParams{
			ID:           fmt.Sprintf("usr_stress_%d", i),
			Email:        fmt.Sprintf("stress-%d@gettako.dev", i),
			PasswordHash: "unused",
			Name:         fmt.Sprintf("Stress User %d", i),
			Role:         "member",
		})
		if err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		tok1 := fmt.Sprintf("tako_tk_stress_%d_a", i)
		tok2 := fmt.Sprintf("tako_tk_stress_%d_b", i)
		orch.RegisterUserSession(tok1, u)
		orch.RegisterUserSession(tok2, u)

		seed := []SessionItem{
			{ID: fmt.Sprintf("sess-%d-cur", i), UserID: u.ID, Current: true, LastActive: "Just now"},
			{ID: fmt.Sprintf("sess-%d-old", i), UserID: u.ID, Current: false, LastActive: "5m ago"},
		}
		raw, _ := json.Marshal(seed)
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   userSessionsKey(u.ID),
			Value: string(raw),
		})
		users[i] = userFixture{user: u, token: tok1, token2: tok2}
	}

	var wg sync.WaitGroup
	var crossDeleteBreach int32
	for i := 0; i < numUsers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			me := users[i]
			otherIdx := (i + 1) % numUsers

			// List own sessions
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sessions", nil)
			req.Header.Set("Authorization", "Bearer "+me.token)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Errorf("user %d GET sessions: %d", i, w.Code)
			}

			// Attempt to delete another user's session -> must be 404
			delOther := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/auth/sessions/sess-%d-cur", otherIdx), nil)
			delOther.Header.Set("Authorization", "Bearer "+me.token)
			w2 := httptest.NewRecorder()
			router.ServeHTTP(w2, delOther)
			if w2.Code != http.StatusNotFound {
				atomic.AddInt32(&crossDeleteBreach, 1)
			}

			// Revoke own other sessions
			rev := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sessions/revoke-others", nil)
			rev.Header.Set("Authorization", "Bearer "+me.token)
			w3 := httptest.NewRecorder()
			router.ServeHTTP(w3, rev)
			if w3.Code != http.StatusOK {
				t.Errorf("user %d revoke-others: %d", i, w3.Code)
			}
		}()
	}
	wg.Wait()

	if crossDeleteBreach != 0 {
		t.Fatalf("cross-user session deletion was not blocked with 404 (%d breaches)", crossDeleteBreach)
	}

	// Every user's primary token must still work; secondary token must be revoked.
	for i, u := range users {
		req1 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
		req1.Header.Set("Authorization", "Bearer "+u.token)
		w1 := httptest.NewRecorder()
		router.ServeHTTP(w1, req1)
		if w1.Code != http.StatusOK {
			t.Errorf("user %d primary token unexpectedly invalidated: %d", i, w1.Code)
		}

		req2 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
		req2.Header.Set("Authorization", "Bearer "+u.token2)
		w2 := httptest.NewRecorder()
		router.ServeHTTP(w2, req2)
		if w2.Code != http.StatusUnauthorized {
			t.Errorf("user %d secondary token should be revoked, got %d", i, w2.Code)
		}
	}
}

func TestConcurrency_LoginRateLimitAndTrustedProxy(t *testing.T) {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "ratelimit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := store.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-secret")
	router := newTestRouter(t, database, orch)

	// Untrusted public peer rotating X-Forwarded-For across concurrent waves must hit 429
	var got429 int32
	for wave := 0; wave < 2; wave++ {
		var wg sync.WaitGroup
		const attempts = 12
		wg.Add(attempts)
		for i := 0; i < attempts; i++ {
			i := i
			wIdx := wave
			go func() {
				defer wg.Done()
				payload, _ := json.Marshal(map[string]string{
					"email":    "nobody@gettako.dev",
					"password": "wrong",
				})
				req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-No-Auth", "true")
				req.RemoteAddr = "198.51.100.88:44444" // public, untrusted
				req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", wIdx*20+i+1))
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code == http.StatusTooManyRequests {
					atomic.AddInt32(&got429, 1)
				}
			}()
		}
		wg.Wait()
	}

	// Meanwhile, trusted proxy sending distinct client IPs must NOT get blocked by 198.51.100.88
	var trustedBlocked int32
	var wgTrusted sync.WaitGroup
	wgTrusted.Add(4)
	for i := 0; i < 4; i++ {
		i := i
		go func() {
			defer wgTrusted.Done()
			payload, _ := json.Marshal(map[string]string{
				"email":    "nobody@gettako.dev",
				"password": "wrong",
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-No-Auth", "true")
			req.RemoteAddr = "10.201.52.10:12345" // trusted RFC1918 proxy
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", 150+i))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code == http.StatusTooManyRequests {
				atomic.AddInt32(&trustedBlocked, 1)
			}
		}()
	}
	wgTrusted.Wait()

	if atomic.LoadInt32(&got429) == 0 {
		t.Fatalf("expected untrusted public peer rotating XFF to hit 429 rate limit")
	}
	if atomic.LoadInt32(&trustedBlocked) != 0 {
		t.Fatalf("distinct client IPs behind trusted proxy should not be rate limited, got %d", trustedBlocked)
	}
}
