package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/authn"
)

type tokenVerifier interface {
	Verify(context.Context, string) (authn.Principal, error)
}

const (
	defaultRate            = 100
	defaultBurst           = 200
	defaultMaxClients      = 10000
	publicRole             = "public"
	authenticatedRole      = "authenticated"
	meOperation            = "/v1/auth/me"
	operationForbidden     = "operation forbidden"
	authenticationRequired = "authentication required"
	tooManyRequests        = "too many requests"
	localOrigin            = "http://localhost:5173"
	loopbackOrigin         = "http://127.0.0.1:5173"
)

type SecurityConfig struct {
	Origins    []string
	Rate       float64
	Burst      int
	MaxClients int
}

func SecurityFromEnv() (SecurityConfig, error) {
	cfg := SecurityConfig{
		Origins:    []string{localOrigin, loopbackOrigin},
		Rate:       defaultRate,
		Burst:      defaultBurst,
		MaxClients: defaultMaxClients,
	}

	if value := os.Getenv("CORS_ALLOWED_ORIGINS"); value != "" {
		cfg.Origins = strings.Split(value, ",")
	}

	var err error

	if value := os.Getenv("HTTP_RATE"); value != "" {
		cfg.Rate, err = strconv.ParseFloat(value, 64)

		if err != nil {
			return cfg, err
		}
	}

	if value := os.Getenv("HTTP_BURST"); value != "" {
		cfg.Burst, err = strconv.Atoi(value)

		if err != nil {
			return cfg, err
		}
	}

	if math.IsNaN(cfg.Rate) || math.IsInf(cfg.Rate, 0) || cfg.Rate <= 0 || cfg.Burst <= 0 {
		return cfg, errors.New("invalid HTTP rate limit")
	}

	return cfg, nil
}

type bucket struct {
	tokens  float64
	updated time.Time
}
type limiter struct {
	mu      sync.Mutex
	buckets map[string]bucket
	cfg     SecurityConfig
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()

	defer l.mu.Unlock()

	now := time.Now()
	b, exists := l.buckets[key]

	if !exists {
		if len(l.buckets) >= l.cfg.MaxClients {
			for id, old := range l.buckets {
				if now.Sub(old.updated) > time.Minute {
					delete(l.buckets, id)
				}
			}

			if len(l.buckets) >= l.cfg.MaxClients {
				return false
			}
		}

		b = bucket{
			tokens:  float64(l.cfg.Burst),
			updated: now,
		}
	}

	b.tokens = min(float64(l.cfg.Burst), b.tokens+now.Sub(b.updated).Seconds()*l.cfg.Rate)
	b.updated = now
	allowed := b.tokens >= 1

	if allowed {
		b.tokens--
	}

	l.buckets[key] = b

	return allowed
}

type guard struct {
	verifier tokenVerifier
	limiter  *limiter
}

func operationPolicy(operation string) (string, bool) {
	for _, route := range routes {
		if route.operation == operation {
			if route.role == publicRole {
				return "", true
			}

			return route.role, route.role != ""
		}
	}

	return "", false
}

func (g *guard) authorize(w http.ResponseWriter, r *http.Request, operation string) (context.Context, error) {
	role, known := operationPolicy(operation)

	if !known {
		return r.Context(), &Error{
			Code:    PermissionDenied,
			Message: operationForbidden,
		}
	}

	values := r.Header.Values("Authorization")

	if len(values) == 0 && role == "" {
		return r.Context(), nil
	}

	token, err := authn.ParseBearer(values)

	if err != nil {
		w.Header().Set("WWW-Authenticate", "Bearer")

		return r.Context(), &Error{
			Code:    Unauthenticated,
			Message: authenticationRequired,
		}
	}

	p, err := g.verifier.Verify(r.Context(), token)

	if err != nil {
		if errors.Is(err, authn.ErrUnavailable) {
			return r.Context(), &Error{
				Code:    Unavailable,
				Message: "identity provider unavailable",
			}
		}

		w.Header().Set("WWW-Authenticate", "Bearer")

		return r.Context(), &Error{
			Code:    Unauthenticated,
			Message: authenticationRequired,
		}
	}

	if role == authenticatedRole && p.Service || role != "" && role != authenticatedRole && !p.Has(role) {
		return r.Context(), &Error{
			Code:    PermissionDenied,
			Message: operationForbidden,
		}
	}

	if !g.limiter.allow("user:" + p.Issuer + ":" + p.Subject) {
		w.Header().Set("Retry-After", "1")

		return r.Context(), &Error{
			Code:    ResourceExhausted,
			Message: tooManyRequests,
		}
	}

	return authn.WithPrincipal(r.Context(), p, token), nil
}

type securedBackend struct{ Backend }

func (b securedBackend) Call(ctx context.Context, operation string, raw json.RawMessage) (json.RawMessage, error) {
	if operation == meOperation {
		p, ok := authn.Current(ctx)

		if !ok {
			return nil, &Error{
				Code:    Unauthenticated,
				Message: authenticationRequired,
			}
		}

		return json.Marshal(p)
	}

	return b.Backend.Call(ctx, operation, raw)
}

func Handler(backend Backend, verifier tokenVerifier, cfg SecurityConfig) http.Handler {
	g := &guard{
		verifier: verifier,
		limiter: &limiter{
			buckets: make(map[string]bucket),
			cfg:     cfg,
		},
	}
	// Coarser pre-auth budget protects invalid credentials and anonymous traffic.
	ipConfig := cfg
	ipConfig.Rate *= 10
	ipConfig.Burst *= 10
	ipLimiter := &limiter{
		buckets: make(map[string]bucket),
		cfg:     ipConfig,
	}
	next := routingHandler(securedBackend{backend}, g.authorize)

	return corsWithOrigins(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" && r.URL.Path != "/docs" && r.URL.Path != "/openapi.json" {
				host, _, err := net.SplitHostPort(r.RemoteAddr)

				if err != nil {
					host = r.RemoteAddr
				}

				if !ipLimiter.allow("ip:" + host) {
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "1")
					writeError(
						w,
						&Error{
							Code:    ResourceExhausted,
							Message: tooManyRequests,
						},
					)

					return
				}
			}

			next.ServeHTTP(w, r)
		}),
		cfg.Origins,
	)
}
