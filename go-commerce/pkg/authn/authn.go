package authn

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
)

var (
	ErrUnauthorized = errors.New("authentication required")
	ErrUnavailable  = errors.New("identity provider unavailable")
)

const (
	Customer        = "customer"
	Manager         = "catalog_manager"
	Ingest          = "notification_ingest"
	maxKeys         = 64
	maxKeyBytes     = 1 << 20
	minRSABits      = 2048
	maxTokenBytes   = 16 << 10
	keyTimeout      = 2 * time.Second
	defaultCacheTTL = 5 * time.Minute
	refreshCooldown = 5 * time.Second
	clockLeeway     = 5 * time.Second
)

type Config struct {
	Issuer   string
	Audience string
	JWKSURL  string
}

type Principal struct {
	Issuer  string   `json:"-"`
	Subject string   `json:"-"`
	UserID  string   `json:"user_id"`
	Roles   []string `json:"roles"`
	Service bool     `json:"-"`
}

func (p Principal) Has(role string) bool {
	if p.Service != (role == Ingest) {
		return false
	}

	for _, assigned := range p.Roles {
		if assigned == role {
			return true
		}
	}

	return false
}

type claims struct {
	jwt.RegisteredClaims
	AppUserID string `json:"app_user_id"`
	TokenType string `json:"typ"`
	ClientID  string `json:"azp"`
	Access    struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

type Verifier struct {
	cfg         Config
	client      *http.Client
	mu          sync.Mutex
	keys        map[string]*rsa.PublicKey
	fetched     time.Time
	lastAttempt time.Time
	lastError   error
	refresh     *keyRefresh
	now         func() time.Time
}

type keyRefresh struct {
	done chan struct{}
	keys map[string]*rsa.PublicKey
	err  error
}

func FromEnv() (*Verifier, error) {
	return New(Config{
		Issuer:   os.Getenv("AUTH_ISSUER"),
		Audience: os.Getenv("AUTH_AUDIENCE"),
		JWKSURL:  os.Getenv("AUTH_JWKS_URL"),
	})
}

func New(cfg Config) (*Verifier, error) {
	if cfg.Issuer == "" || cfg.Audience == "" || cfg.JWKSURL == "" {
		return nil, errors.New("AUTH_ISSUER, AUTH_AUDIENCE and AUTH_JWKS_URL are required")
	}

	for _, address := range []string{cfg.Issuer, cfg.JWKSURL} {
		u, err := url.Parse(address)

		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
			return nil, errors.New("invalid identity provider configuration")
		}
	}

	return &Verifier{
		cfg: cfg,
		client: &http.Client{
			Timeout: keyTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		keys: make(map[string]*rsa.PublicKey),
		now:  time.Now,
	}, nil
}

func ParseBearer(values []string) (string, error) {
	if len(values) != 1 {
		return "", ErrUnauthorized
	}

	parts := strings.Fields(values[0])

	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) > maxTokenBytes {
		return "", ErrUnauthorized
	}

	return parts[1], nil
}

func (v *Verifier) Verify(ctx context.Context, raw string) (Principal, error) {
	if raw == "" || len(raw) > maxTokenBytes {
		return Principal{}, ErrUnauthorized
	}

	var data claims

	_, err := jwt.ParseWithClaims(
		raw,
		&data,
		func(token *jwt.Token) (any, error) {
			kid, ok := token.Header["kid"].(string)

			if !ok || kid == "" || len(kid) > 256 {
				return nil, ErrUnauthorized
			}

			return v.key(ctx, kid)
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(v.cfg.Issuer),
		jwt.WithAudience(v.cfg.Audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(clockLeeway),
		jwt.WithTimeFunc(v.now),
	)

	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			return Principal{}, ErrUnavailable
		}

		return Principal{}, ErrUnauthorized
	}

	if data.Subject == "" || data.TokenType != "Bearer" {
		return Principal{}, ErrUnauthorized
	}

	p := Principal{
		Issuer:  data.Issuer,
		Subject: data.Subject,
		UserID:  strings.ToLower(data.AppUserID),
		Roles:   data.Access.Roles,
	}
	p.Service = data.ClientID == "notification-tests" && p.UserID == ""

	if !p.Service && !validation.UUID(p.UserID) {
		return Principal{}, ErrUnauthorized
	}

	if p.Roles == nil {
		p.Roles = []string{}
	}

	return p, nil
}

func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	if ctx.Err() != nil {
		return nil, ErrUnavailable
	}

	v.mu.Lock()
	now := v.now()
	fresh := now.Sub(v.fetched) < defaultCacheTTL
	if key := v.keys[kid]; key != nil && fresh {
		v.mu.Unlock()
		return key, nil
	}

	pending := v.refresh
	if pending == nil {
		if !v.lastAttempt.IsZero() && now.Sub(v.lastAttempt) < refreshCooldown {
			unavailable := v.lastError != nil || !fresh
			v.mu.Unlock()
			if unavailable {
				return nil, ErrUnavailable
			}
			return nil, ErrUnauthorized
		}

		pending = &keyRefresh{done: make(chan struct{})}
		v.refresh = pending
		v.lastAttempt = now
		go v.refreshKeys(pending)
	}
	v.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ErrUnavailable
	case <-pending.done:
		if pending.err != nil {
			return nil, ErrUnavailable
		}
		if key := pending.keys[kid]; key != nil {
			return key, nil
		}
		return nil, ErrUnauthorized
	}
}

func (v *Verifier) refreshKeys(pending *keyRefresh) {
	ctx, cancel := context.WithTimeout(context.Background(), keyTimeout)
	defer cancel()
	pending.keys, pending.err = v.fetch(ctx)

	v.mu.Lock()
	defer v.mu.Unlock()
	v.lastError = pending.err
	if pending.err == nil {
		v.keys = pending.keys
		v.fetched = v.now()
	}
	v.refresh = nil
	close(pending.done)
}

func (v *Verifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)

	if err != nil {
		return nil, err
	}

	res, err := v.client.Do(req)

	if err != nil {
		return nil, err
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxKeyBytes+1))

	if err != nil || len(body) > maxKeyBytes {
		return nil, ErrUnavailable
	}

	var document struct {
		Keys []struct{ Kty, Kid, Use, Alg, N, E string }
	}

	if json.Unmarshal(body, &document) != nil || len(document.Keys) > maxKeys {
		return nil, ErrUnavailable
	}

	keys := make(map[string]*rsa.PublicKey)

	for _, key := range document.Keys {
		if key.Kty != "RSA" || key.Kid == "" || (key.Use != "" && key.Use != "sig") || (key.Alg != "" && key.Alg != "RS256") {
			continue
		}

		n, nErr := base64.RawURLEncoding.DecodeString(key.N)
		e, eErr := base64.RawURLEncoding.DecodeString(key.E)

		if nErr != nil || eErr != nil || len(e) == 0 || len(e) > 4 {
			continue
		}

		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e).Int64()

		if modulus.BitLen() < minRSABits || exponent < 3 || exponent%2 == 0 || exponent > 2147483647 {
			continue
		}

		if _, duplicate := keys[key.Kid]; duplicate {
			return nil, ErrUnavailable
		}

		keys[key.Kid] = &rsa.PublicKey{
			N: modulus,
			E: int(exponent),
		}
	}

	if len(keys) == 0 {
		return nil, ErrUnavailable
	}

	return keys, nil
}

type (
	contextKey  struct{}
	credentials struct {
		Principal Principal
		Token     string
	}
)

func WithPrincipal(ctx context.Context, p Principal, token string) context.Context {
	return context.WithValue(
		ctx,
		contextKey{},
		credentials{
			Principal: p,
			Token:     token,
		},
	)
}

func Current(ctx context.Context) (Principal, bool) {
	value, ok := ctx.Value(contextKey{}).(credentials)

	return value.Principal, ok
}

func Token(ctx context.Context) string {
	value, _ := ctx.Value(contextKey{}).(credentials)

	return value.Token
}
