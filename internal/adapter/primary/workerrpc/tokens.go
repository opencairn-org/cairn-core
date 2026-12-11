// Package workerrpc is the request/reply primary adapter provider workers
// call over the job bus: it decodes their JSON requests, runs the use case
// and encodes a reply with stable error codes the worker SDK maps to its
// retry policy.
package workerrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/port"
	"github.com/opencairn-org/cairn-core/internal/usecase/providerlink"
)

// Tokens serves the OAuth token store to workers. The subject's provider
// segment is authoritative: the account named in the body must belong to it.
//
//	cairn.tokens.<provider>.get          → current token state + app credentials
//	cairn.tokens.<provider>.store        → optimistic token update
//	cairn.tokens.<provider>.needs_reauth → flag the account, emit the event
type Tokens struct {
	Tokens *providerlink.WorkerTokens
	Log    *slog.Logger
}

// Start subscribes the three responders.
func (t *Tokens) Start(ctx context.Context, bus port.JobBus) ([]port.Subscription, error) {
	handlers := []struct {
		subject string
		fn      port.SubjectRequestHandler
	}{
		{"cairn.tokens.*.get", t.get},
		{"cairn.tokens.*.store", t.store},
		{"cairn.tokens.*.needs_reauth", t.needsReauth},
	}
	subs := make([]port.Subscription, 0, len(handlers))
	for _, h := range handlers {
		sub, err := bus.RespondToSubject(ctx, h.subject, h.fn)
		if err != nil {
			for _, s := range subs {
				_ = s.Close(ctx)
			}
			return nil, fmt.Errorf("subscribe %s: %w", h.subject, err)
		}
		subs = append(subs, sub)
	}
	t.Log.Info("oauth token handlers active on cairn.tokens.*.{get,store,needs_reauth}")
	return subs, nil
}

// tokenGetReply mirrors port.TokenState plus the per-user app credentials.
type tokenGetReply struct {
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	ClientSecret string    `json:"client_secret,omitempty"`
	// AppID names the app (hash of client_id) for per-app rate-limit buckets.
	AppID string `json:"app_id,omitempty"`
	// Error: "account_gone" | "needs_reauth" | "transient" | "bad_request".
	Error      string `json:"error,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"` // seconds, when error=transient
}

type tokenStoreRequest struct {
	AccountID         string    `json:"account_id"`
	AccessToken       string    `json:"access_token"`
	RefreshToken      string    `json:"refresh_token,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
	Scope             string    `json:"scope,omitempty"`
	TokenType         string    `json:"token_type,omitempty"`
	PreviousExpiresAt time.Time `json:"previous_expires_at"`
}

type tokenStoreReply struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"` // "account_gone" | "stale_store" | "transient" | "bad_request"
}

// providerOf returns the provider token of a 4-token worker RPC subject
// (cairn.<family>.<provider>.<op>), "" for any other shape.
func providerOf(subject string) string {
	parts := strings.Split(subject, ".")
	if len(parts) != 4 || !domain.ValidProviderID(parts[2]) {
		return ""
	}
	return parts[2]
}

// accountOf decodes the request and its account id.
func accountOf(body []byte, dst any, id func() string) (domain.ExternalAccountID, bool) {
	if err := json.Unmarshal(body, dst); err != nil {
		return domain.ExternalAccountID{}, false
	}
	u, err := uuid.Parse(id())
	if err != nil {
		return domain.ExternalAccountID{}, false
	}
	return domain.ExternalAccountID(u), true
}

func (t *Tokens) get(ctx context.Context, subject string, body []byte) ([]byte, error) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	provider := providerOf(subject)
	accID, ok := accountOf(body, &req, func() string { return req.AccountID })
	if !ok || provider == "" {
		return encode(tokenGetReply{Error: "bad_request"}), nil
	}
	tok, err := t.Tokens.Get(ctx, provider, accID)
	switch {
	case errors.Is(err, providerlink.ErrWrongProvider):
		t.Log.Warn("token get: provider mismatch", "subject", subject, "account_id", accID)
		return encode(tokenGetReply{Error: "account_gone"}), nil
	case errors.Is(err, port.ErrTokenAccountNotFound):
		t.Log.Debug("token get: account_gone", "account_id", accID)
		return encode(tokenGetReply{Error: "account_gone"}), nil
	case errors.Is(err, port.ErrTokenNeedsReauth):
		t.Log.Debug("token get: needs_reauth", "account_id", accID)
		return encode(tokenGetReply{Error: "needs_reauth"}), nil
	case err != nil:
		t.Log.Warn("token get: transient error", "account_id", accID, "error", err)
		return encode(tokenGetReply{Error: "transient", RetryAfter: 30}), nil
	}
	return encode(tokenGetReply{
		AccessToken: tok.State.AccessToken, RefreshToken: tok.State.RefreshToken, ExpiresAt: tok.State.ExpiresAt,
		Scope: tok.State.Scope, TokenType: tok.State.TokenType,
		ClientID: tok.ClientID, ClientSecret: tok.ClientSecret, AppID: domain.AppID(tok.ClientID),
	}), nil
}

func (t *Tokens) store(ctx context.Context, subject string, body []byte) ([]byte, error) {
	var req tokenStoreRequest
	provider := providerOf(subject)
	accID, ok := accountOf(body, &req, func() string { return req.AccountID })
	if !ok || provider == "" || req.AccessToken == "" || req.ExpiresAt.IsZero() {
		return encode(tokenStoreReply{Error: "bad_request"}), nil
	}
	err := t.Tokens.Store(ctx, provider, accID, port.StoreTokenInput{
		State: port.TokenState{
			AccessToken: req.AccessToken, RefreshToken: req.RefreshToken, ExpiresAt: req.ExpiresAt,
			Scope: req.Scope, TokenType: req.TokenType,
		},
		PreviousExpiresAt: req.PreviousExpiresAt,
	})
	switch {
	case errors.Is(err, providerlink.ErrWrongProvider):
		t.Log.Warn("token store: provider mismatch", "subject", subject, "account_id", accID)
		return encode(tokenStoreReply{Error: "account_gone"}), nil
	case errors.Is(err, port.ErrTokenStaleStore):
		t.Log.Debug("token store: stale (concurrent refresh)", "account_id", accID)
		return encode(tokenStoreReply{Error: "stale_store"}), nil
	case errors.Is(err, port.ErrTokenAccountNotFound):
		return encode(tokenStoreReply{Error: "account_gone"}), nil
	case err != nil:
		t.Log.Warn("token store: transient error", "account_id", accID, "error", err)
		return encode(tokenStoreReply{Error: "transient"}), nil
	}
	t.Log.Info("token stored", "account_id", accID, "expires_at", req.ExpiresAt)
	return encode(tokenStoreReply{OK: true}), nil
}

func (t *Tokens) needsReauth(ctx context.Context, subject string, body []byte) ([]byte, error) {
	var req struct {
		AccountID string `json:"account_id"`
		Reason    string `json:"reason"`
		// Optional: the expiry of the token the failed refresh started
		// from. Workers that send it cannot flag over a newer token.
		PreviousExpiresAt time.Time `json:"previous_expires_at"`
	}
	provider := providerOf(subject)
	accID, ok := accountOf(body, &req, func() string { return req.AccountID })
	if !ok || provider == "" {
		return encode(tokenStoreReply{Error: "bad_request"}), nil
	}
	err := t.Tokens.MarkNeedsReauth(ctx, provider, accID, port.NeedsReauthInput{Reason: req.Reason, PreviousExpiresAt: req.PreviousExpiresAt})
	switch {
	case errors.Is(err, providerlink.ErrWrongProvider):
		t.Log.Warn("needs_reauth: provider mismatch", "subject", subject, "account_id", accID)
		return encode(tokenStoreReply{Error: "account_gone"}), nil
	case errors.Is(err, domain.ErrNotFound):
		return encode(tokenStoreReply{Error: "account_gone"}), nil
	case err != nil:
		t.Log.Warn("mark needs_reauth failed", "account_id", accID, "error", err)
		return encode(tokenStoreReply{Error: "transient"}), nil
	}
	return encode(tokenStoreReply{OK: true}), nil
}

// encode marshals a reply; a failure is a protocol bug, the requester then
// times out on the empty body.
func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
