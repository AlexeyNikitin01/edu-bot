package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"bot/internal/application/catalog"
	"bot/internal/domain/learner"
	"bot/internal/ports"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

type tokenAuthenticator interface {
	Authenticate(context.Context, string) (learner.ID, error)
}

type httpLearnerKey struct{}

func NewHTTPServer() *Server {
	return &Server{
		sdk: protocol.NewServer(&protocol.Implementation{Name: "edu-mcp", Version: "0.1.0"}, nil),
		scope: func(ctx context.Context) (ports.CRUDScope, error) {
			id, ok := ctx.Value(httpLearnerKey{}).(learner.ID)
			if !ok || id <= 0 {
				return ports.CRUDScope{}, catalog.ErrMCPUnauthorized
			}

			return ports.CRUDScope{LearnerID: id}, nil
		},
	}
}

func (s *Server) WithOAuth(oauth *OAuth) *Server {
	s.oauth = oauth
	return s
}

func (s *Server) HTTPHandler(tokens tokenAuthenticator, endpoint *url.URL) http.Handler {
	mcp := protocol.NewStreamableHTTPHandler(func(_ *http.Request) *protocol.Server { return s.sdk }, &protocol.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: maxFrameSize,
	})
	limiters := learnerLimiters{entries: map[learner.ID]learnerLimiter{}}
	origin := endpoint.Scheme + "://" + endpoint.Host

	challenge := `Bearer realm="edu-mcp"`
	if s.oauth != nil {
		challenge = s.oauth.challenge()
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		if r.URL.Path != endpoint.Path {
			http.NotFound(w, r)
			return
		}

		origins := r.Header.Values("Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != origin {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		headers := r.Header.Values("Authorization")
		if len(headers) != 1 {
			bearerRequired(w, challenge)
			return
		}

		scheme, token, ok := strings.Cut(headers[0], " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			bearerRequired(w, challenge)
			return
		}

		auth := tokens

		switch {
		case s.oauth != nil && strings.HasPrefix(token, oauthTokenPrefix) && len(token) <= 128:
			auth = s.oauth
		case len(token) == 64:
		default:
			bearerRequired(w, challenge+`, error="invalid_token"`)
			return
		}

		authCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		id, err := auth.Authenticate(authCtx, token)

		cancel()

		if errors.Is(err, catalog.ErrMCPUnauthorized) || err == nil && id <= 0 {
			bearerRequired(w, challenge+`, error="invalid_token"`)
			return
		}

		if err != nil {
			http.Error(w, "Service unavailable", http.StatusServiceUnavailable)
			return
		}

		if !limiters.allow(id, time.Now()) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "Too many requests", http.StatusTooManyRequests)

			return
		}

		mcp.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), httpLearnerKey{}, id)))
	})
	if s.oauth != nil {
		return s.oauth.Handler(handler)
	}

	return handler
}

func bearerRequired(w http.ResponseWriter, challenge string) {
	w.Header().Set("WWW-Authenticate", challenge)
	http.Error(w, "Unauthorized", http.StatusUnauthorized)
}

type learnerLimiters struct {
	mu      sync.Mutex
	entries map[learner.ID]learnerLimiter
	cleaned time.Time
}

type learnerLimiter struct {
	rate *rate.Limiter
	seen time.Time
}

func (l *learnerLimiters) allow(id learner.ID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.cleaned) > time.Minute {
		for owner, entry := range l.entries {
			if now.Sub(entry.seen) > time.Minute {
				delete(l.entries, owner)
			}
		}

		l.cleaned = now
	}

	entry := l.entries[id]
	if entry.rate == nil {
		entry.rate = rate.NewLimiter(20, 20)
	}

	entry.seen = now
	l.entries[id] = entry

	return entry.rate.AllowN(now, 1)
}
