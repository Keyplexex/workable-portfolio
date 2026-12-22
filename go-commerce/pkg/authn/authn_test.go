package authn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func signingKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)

	require.NoError(t, err)

	return key
}

func jwk(key *rsa.PrivateKey, kid string) map[string]string {
	return map[string]string{
		"kty": "RSA",
		"kid": kid,
		"alg": "RS256",
		"use": "sig",
		"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
}

func validClaims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":          "http://issuer.test/realm",
		"sub":          "opaque-keycloak-subject",
		"aud":          []string{"ecommerce-api"},
		"exp":          now.Add(time.Hour).Unix(),
		"nbf":          now.Add(-time.Minute).Unix(),
		"typ":          "Bearer",
		"azp":          "course-tests",
		"app_user_id":  "01900000-0000-7000-8000-000000000101",
		"realm_access": map[string]any{"roles": []string{Customer}},
	}
}

func signed(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	raw, err := token.SignedString(key)

	require.NoError(t, err)

	return raw
}

func TestJWTValidationMatrix(t *testing.T) {
	key := signingKey(t)
	other := signingKey(t)
	now := time.Now()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{jwk(key, "primary")}})
	}))

	t.Cleanup(server.Close)
	v, err := New(Config{
		Issuer:   "http://issuer.test/realm",
		Audience: "ecommerce-api",
		JWKSURL:  server.URL,
	})

	require.NoError(t, err)
	v.now = func() time.Time {
		return now
	}

	for _, tc := range []struct {
		name   string
		change func(jwt.MapClaims)
		want   bool
	}{
		{
			"valid",
			func(jwt.MapClaims) {},
			true,
		},
		{
			"wrong issuer",
			func(c jwt.MapClaims) {
				c["iss"] = "http://attacker.test"
			},
			false,
		},
		{
			"missing issuer",
			func(c jwt.MapClaims) {
				delete(c, "iss")
			},
			false,
		},
		{
			"wrong audience",
			func(c jwt.MapClaims) {
				c["aud"] = "another-api"
			},
			false,
		},
		{
			"missing audience",
			func(c jwt.MapClaims) {
				delete(c, "aud")
			},
			false,
		},
		{
			"expired",
			func(c jwt.MapClaims) {
				c["exp"] = now.Add(-time.Minute).Unix()
			},
			false,
		},
		{
			"missing expiration",
			func(c jwt.MapClaims) {
				delete(c, "exp")
			},
			false,
		},
		{
			"future nbf",
			func(c jwt.MapClaims) {
				c["nbf"] = now.Add(time.Minute).Unix()
			},
			false,
		},
		{
			"missing sub",
			func(c jwt.MapClaims) {
				delete(c, "sub")
			},
			false,
		},
		{
			"empty sub",
			func(c jwt.MapClaims) {
				c["sub"] = ""
			},
			false,
		},
		{
			"ID token",
			func(c jwt.MapClaims) {
				c["typ"] = "ID"
			},
			false,
		},
		{
			"missing app identity",
			func(c jwt.MapClaims) {
				delete(c, "app_user_id")
			},
			false,
		},
		{
			"wrong UUID version",
			func(c jwt.MapClaims) {
				c["app_user_id"] = "01900000-0000-4000-8000-000000000101"
			},
			false,
		},
		{
			"malformed roles",
			func(c jwt.MapClaims) {
				c["realm_access"] = "admin"
			},
			false,
		},
		{
			"no role is not admin",
			func(c jwt.MapClaims) {
				delete(c, "realm_access")
			},
			true,
		},
		{
			"technical actor",
			func(c jwt.MapClaims) {
				delete(c, "app_user_id")
				c["azp"] = "notification-tests"
				c["realm_access"] = map[string]any{"roles": []string{Ingest}}
			},
			true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := validClaims(now)

			tc.change(claims)
			p, err := v.Verify(t.Context(), signed(t, key, "primary", claims))

			if tc.want {
				require.NoError(t, err)
				require.NotEmpty(t, p.Subject)
			} else {
				require.ErrorIs(t, err, ErrUnauthorized)
			}
		})
	}

	_, err = v.Verify(t.Context(), signed(t, other, "primary", validClaims(now)))

	require.ErrorIs(t, err, ErrUnauthorized)

	for _, raw := range []string{"", "abc", strings.Repeat("x", maxTokenBytes+1)} {
		_, err = v.Verify(t.Context(), raw)

		require.ErrorIs(t, err, ErrUnauthorized)
	}

	none := jwt.NewWithClaims(jwt.SigningMethodNone, validClaims(now))
	none.Header["kid"] = "primary"
	raw, err := none.SignedString(jwt.UnsafeAllowNoneSignatureType)

	require.NoError(t, err)
	_, err = v.Verify(t.Context(), raw)

	require.ErrorIs(t, err, ErrUnauthorized)
	hmac := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims(now))
	hmac.Header["kid"] = "primary"
	raw, err = hmac.SignedString([]byte("not-a-valid-shared-secret"))

	require.NoError(t, err)
	_, err = v.Verify(t.Context(), raw)

	require.ErrorIs(t, err, ErrUnauthorized)
}

func TestJWKSCacheRotationAndUntrustedURLs(t *testing.T) {
	first, second := signingKey(t), signingKey(t)

	var calls atomic.Int32

	var rotate atomic.Bool

	now := time.Now()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		keys := []any{jwk(first, "first")}

		if rotate.Load() {
			keys = append(keys, jwk(second, "second"))
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))

	t.Cleanup(server.Close)
	v, err := New(Config{
		Issuer:   "http://issuer.test/realm",
		Audience: "ecommerce-api",
		JWKSURL:  server.URL,
	})

	require.NoError(t, err)
	v.now = func() time.Time {
		return now
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, validClaims(now))
	token.Header["kid"] = "first"
	token.Header["jku"] = "http://127.0.0.1:1/attacker"
	token.Header["x5u"] = "http://127.0.0.1:1/attacker"
	raw, err := token.SignedString(first)

	require.NoError(t, err)

	var wg sync.WaitGroup

	results := make(chan error, 20)

	for range 20 {
		wg.Go(func() {
			_, err := v.Verify(t.Context(), raw)

			results <- err
		})
	}

	wg.Wait()
	close(results)

	for err := range results {
		require.NoError(t, err)
	}

	require.EqualValues(t, 1, calls.Load())

	for range 20 {
		_, err := v.Verify(t.Context(), signed(t, first, "unknown", validClaims(now)))

		require.ErrorIs(t, err, ErrUnauthorized)
	}

	require.EqualValues(t, 1, calls.Load(), "unknown kids must not flood JWKS")
	rotate.Store(true)
	now = now.Add(refreshCooldown + time.Second)
	_, err = v.Verify(t.Context(), signed(t, second, "second", validClaims(now)))

	require.NoError(t, err)
	require.EqualValues(t, 2, calls.Load())
}

func TestJWKSRefreshDoesNotBlockCachedKeysOrDependOnFirstCaller(t *testing.T) {
	t.Parallel()

	first, second := signingKey(t), signingKey(t)
	var calls atomic.Int32
	var clockOffset atomic.Int64
	started := make(chan struct{})
	waitForRelease := make(chan struct{})
	release := sync.OnceFunc(func() { close(waitForRelease) })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		keys := []any{jwk(first, "first")}
		if calls.Add(1) == 2 {
			close(started)
			<-waitForRelease
			keys = append(keys, jwk(second, "second"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	t.Cleanup(server.Close)
	defer release()

	now := time.Now()
	verifier, err := New(Config{
		Issuer:   "http://issuer.test/realm",
		Audience: "ecommerce-api",
		JWKSURL:  server.URL,
	})
	require.NoError(t, err)
	verifier.now = func() time.Time { return now.Add(time.Duration(clockOffset.Load())) }
	firstToken := signed(t, first, "first", validClaims(now))
	secondToken := signed(t, second, "second", validClaims(now))

	_, err = verifier.Verify(t.Context(), firstToken)
	require.NoError(t, err)
	clockOffset.Store(int64(refreshCooldown + time.Second))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	refreshResult := make(chan error, 1)
	go func() {
		_, err := verifier.Verify(ctx, secondToken)
		refreshResult <- err
	}()

	select {
	case <-started:
	case <-time.After(keyTimeout):
		t.Fatal("the rotated key did not trigger a refresh")
	}

	cachedResult := make(chan error, 1)
	go func() {
		_, err := verifier.Verify(t.Context(), firstToken)
		cachedResult <- err
	}()
	select {
	case err := <-cachedResult:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("a cached key waited for the refresh")
	}

	cancel()
	select {
	case err := <-refreshResult:
		require.ErrorIs(t, err, ErrUnavailable)
	case <-time.After(time.Second):
		t.Fatal("the canceled caller waited for the refresh")
	}

	release()
	_, err = verifier.Verify(t.Context(), secondToken)
	require.NoError(t, err)
	require.EqualValues(t, 2, calls.Load())
}

func TestJWKSFailuresFailClosed(t *testing.T) {
	key := signingKey(t)

	for _, body := range []string{
		`{`,
		`{"keys":[]}`,
		`{"keys":[{"kty":"RSA","kid":"primary","n":"invalid!","e":"AQAB"}]}`,
		strings.Repeat(
			"x",
			maxKeyBytes+1,
		),
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		v, err := New(Config{
			Issuer:   "http://issuer.test/realm",
			Audience: "ecommerce-api",
			JWKSURL:  server.URL,
		})

		require.NoError(t, err)
		_, err = v.Verify(t.Context(), signed(t, key, "primary", validClaims(time.Now())))

		require.ErrorIs(t, err, ErrUnavailable)
		server.Close()
	}

	v, err := New(Config{
		Issuer:   "http://issuer.test/realm",
		Audience: "ecommerce-api",
		JWKSURL:  "http://127.0.0.1:0",
	})

	require.NoError(t, err)
	_, err = v.Verify(t.Context(), signed(t, key, "primary", validClaims(time.Now())))

	require.ErrorIs(t, err, ErrUnavailable)
}

func TestBearerAndPrincipalBoundaries(t *testing.T) {
	for _, values := range [][]string{
		nil,
		{
			"Bearer one",
			"Bearer two",
		},
		{"Basic abc"},
		{"Bearer"},
		{"Bearer one two"},
	} {
		_, err := ParseBearer(values)

		require.ErrorIs(t, err, ErrUnauthorized)
	}

	raw, err := ParseBearer([]string{"bEaReR abc"})

	require.NoError(t, err)
	require.Equal(t, "abc", raw)
	p := Principal{
		UserID: "user",
		Roles:  []string{Customer, Ingest},
	}

	require.True(t, p.Has(Customer))
	require.False(t, p.Has(Manager))
	require.False(t, p.Has(Ingest))
	p.Service = true

	require.True(t, p.Has(Ingest))
	ctx := WithPrincipal(context.Background(), p, "token")
	got, ok := Current(ctx)

	require.True(t, ok)
	require.Equal(t, p, got)
	require.Equal(t, "token", Token(ctx))
	_, ok = Current(context.Background())

	require.False(t, ok)

	for _, cfg := range []Config{
		{},
		{
			Issuer:   "bad",
			Audience: "api",
			JWKSURL:  "https://keys.test",
		},
		{
			Issuer:   "https://issuer.test",
			Audience: "api",
			JWKSURL:  "file:///keys",
		},
	} {
		_, err := New(cfg)

		require.Error(t, err)
	}
}
