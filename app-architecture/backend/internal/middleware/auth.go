package middleware

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const UserClaimsContextKey contextKey = "user_claims"

type JSONWebKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type JWKSResponse struct {
	Keys []JSONWebKey `json:"keys"`
}

type AuthMiddleware struct {
	jwksURL       string
	allowDevToken bool
	mu            sync.RWMutex
	cachedKeys    map[string]*rsa.PublicKey
	lastFetched   time.Time
}

func NewAuthMiddleware(jwksURL string, allowDevToken bool) *AuthMiddleware {
	return &AuthMiddleware{
		jwksURL:       jwksURL,
		allowDevToken: allowDevToken,
		cachedKeys:    make(map[string]*rsa.PublicKey),
	}
}

func (m *AuthMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			if m.allowDevToken {
				claims := &domain.UserClaims{
					UserID:   "tester-uuid-001",
					Username: "tester",
					Roles:    []string{"benchmark-user"},
				}
				ctx := context.WithValue(r.Context(), UserClaimsContextKey, claims)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			http.Error(w, `{"error": "missing authorization header"}`, http.StatusUnauthorized)
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			http.Error(w, `{"error": "invalid authorization header format"}`, http.StatusUnauthorized)
			return
		}

		tokenStr := parts[1]

		// Support Developer / Benchmark fast token mode if enabled
		if m.allowDevToken && (tokenStr == "benchmark-dev-token" || strings.HasPrefix(tokenStr, "dev-")) {
			claims := &domain.UserClaims{
				UserID:   "tester-uuid-001",
				Username: "tester",
				Roles:    []string{"benchmark-user"},
			}
			ctx := context.WithValue(r.Context(), UserClaimsContextKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// Parse & Validate JWT Token with Keycloak JWKS
		claims, err := m.validateJWT(tokenStr)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error": "unauthorized: %s"}`, err.Error()), http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), UserClaimsContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *AuthMiddleware) validateJWT(tokenStr string) (*domain.UserClaims, error) {
	parsedToken, err := jwt.Parse(tokenStr, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}

		kid, ok := token.Header["kid"].(string)
		if !ok {
			return nil, errors.New("missing kid in token header")
		}

		key, err := m.getKey(kid)
		if err != nil {
			return nil, err
		}
		return key, nil
	})

	if err != nil || !parsedToken.Valid {
		return nil, fmt.Errorf("token validation failed: %w", err)
	}

	mapClaims, ok := parsedToken.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("invalid claims type")
	}

	sub, _ := mapClaims["sub"].(string)
	username, _ := mapClaims["preferred_username"].(string)
	if username == "" {
		username = sub
	}

	var roles []string
	if realmAccess, ok := mapClaims["realm_access"].(map[string]interface{}); ok {
		if rList, ok := realmAccess["roles"].([]interface{}); ok {
			for _, r := range rList {
				if rStr, ok := r.(string); ok {
					roles = append(roles, rStr)
				}
			}
		}
	}

	return &domain.UserClaims{
		UserID:   sub,
		Username: username,
		Roles:    roles,
	}, nil
}

func (m *AuthMiddleware) getKey(kid string) (*rsa.PublicKey, error) {
	m.mu.RLock()
	key, exists := m.cachedKeys[kid]
	fresh := time.Since(m.lastFetched) < 10*time.Minute
	m.mu.RUnlock()

	if exists && fresh {
		return key, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Double check
	if key, exists := m.cachedKeys[kid]; exists && time.Since(m.lastFetched) < 10*time.Minute {
		return key, nil
	}

	if err := m.fetchJWKS(); err != nil {
		if exists {
			return key, nil // Use stale key if fetch failed
		}
		return nil, err
	}

	key, exists = m.cachedKeys[kid]
	if !exists {
		return nil, fmt.Errorf("key with kid %s not found in JWKS", kid)
	}
	return key, nil
}

func (m *AuthMiddleware) fetchJWKS() error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(m.jwksURL)
	if err != nil {
		return fmt.Errorf("failed to fetch JWKS from %s: %w", m.jwksURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("JWKS endpoint returned status %d", resp.StatusCode)
	}

	var jwks JWKSResponse
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return fmt.Errorf("failed to decode JWKS response: %w", err)
	}

	newKeys := make(map[string]*rsa.PublicKey)
	for _, k := range jwks.Keys {
		if k.Kty == "RSA" && k.N != "" && k.E != "" {
			pubKey, err := parseRSAPublicKey(k.N, k.E)
			if err == nil {
				newKeys[k.Kid] = pubKey
			}
		}
	}

	m.cachedKeys = newKeys
	m.lastFetched = time.Now()
	return nil
}

func parseRSAPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}

	var eVal int
	for _, b := range eBytes {
		eVal = (eVal << 8) | int(b)
	}

	nVal := new(big.Int).SetBytes(nBytes)

	return &rsa.PublicKey{
		N: nVal,
		E: eVal,
	}, nil
}

// GetUserClaims helper
func GetUserClaims(ctx context.Context) *domain.UserClaims {
	claims, ok := ctx.Value(UserClaimsContextKey).(*domain.UserClaims)
	if !ok || claims == nil {
		return &domain.UserClaims{
			UserID:   "anonymous-benchmark",
			Username: "anonymous",
			Roles:    []string{"guest"},
		}
	}
	return claims
}
