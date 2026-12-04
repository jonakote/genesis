package identity

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestOIDCServiceDoesNotExportHTTPClientOverride(t *testing.T) {
	if _, ok := reflect.TypeOf(OIDCService{}).FieldByName("Client"); ok {
		t.Fatal("OIDCService exposes an HTTP client override that bypasses outbound policy")
	}
}

func TestOpenPurgesExpiredOIDCTransactions(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.ExecContext(ctx, `INSERT INTO oidc_transactions(state_hash,nonce_hash,issuer,browser_binding_hash,expires_at,code_verifier) VALUES (?,?,?,?,?,?)`, make([]byte, 32), make([]byte, 32), "https://issuer.example.test", make([]byte, 32), formatTime(time.Now().Add(-time.Minute)), testOpaqueToken(t))
	if err != nil {
		t.Fatal(err)
	}
	home := store.Home()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM oidc_transactions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expired transactions after reopen = %d, want 0", count)
	}
}

func TestBeginOIDCLoginRejectsUnconfiguredProvider(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := OIDCService{Store: store, Issuers: []OIDCIssuer{{ID: "trusted", Issuer: "https://id.example.test", ClientID: "genesis", RedirectURL: "https://app.example.test/auth/oidc/callback"}}}
	if _, err := service.BeginOIDCLogin(context.Background(), "attacker", testOpaqueToken(t)); err != ErrOIDCProviderNotConfigured {
		t.Fatalf("BeginOIDCLogin() error = %v, want ErrOIDCProviderNotConfigured", err)
	}
}

func TestOIDCFlowVerifiesClaimsAndConsumesStateOnce(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	binding := testOpaqueToken(t)
	login, err := f.service.BeginOIDCLogin(context.Background(), "test", binding)
	if err != nil {
		t.Fatalf("BeginOIDCLogin() error = %v", err)
	}
	authURL, err := url.Parse(login.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	q := authURL.Query()
	if q.Get("state") != login.State || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" {
		t.Fatalf("authorization URL missing OIDC protections: %s", login.AuthorizationURL)
	}
	f.provider.nonce, f.provider.challenge = q.Get("nonce"), q.Get("code_challenge")
	claims, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, binding, "auth-code")
	if err != nil {
		t.Fatalf("CompleteOIDCLogin() error = %v", err)
	}
	if claims.Issuer != f.issuer || claims.Subject != "subject-123" || claims.Email != "person@example.test" || !claims.EmailVerified {
		t.Fatalf("verified claims = %+v", claims)
	}
	stateHash := sha256.Sum256([]byte(login.State))
	var verifier string
	var nonceHash, bindingHash []byte
	var consumed sql.NullString
	if err := f.service.Store.db.QueryRow(`SELECT code_verifier, nonce_hash, browser_binding_hash, consumed_at FROM oidc_transactions WHERE state_hash = ?`, stateHash[:]).Scan(&verifier, &nonceHash, &bindingHash, &consumed); err != sql.ErrNoRows {
		t.Fatalf("consumed OIDC transaction still persisted: verifier=%q nonce=%x binding=%x consumed=%v err=%v", verifier, nonceHash, bindingHash, consumed, err)
	}
	if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, binding, "auth-code"); err != ErrInvalidOIDCTransaction {
		t.Fatalf("replay error = %v, want ErrInvalidOIDCTransaction", err)
	}
}

func TestOIDCFlowRejectsBadClaims(t *testing.T) {
	cases := []struct {
		name    string
		changes map[string]any
	}{
		{name: "issuer", changes: map[string]any{"iss": "https://attacker.example.test"}},
		{name: "audience", changes: map[string]any{"aud": "another-client"}},
		{name: "nonce", changes: map[string]any{"nonce": "attacker-nonce"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newOIDCTestFixture(t, tc.changes, nil)
			binding := testOpaqueToken(t)
			login, err := f.service.BeginOIDCLogin(context.Background(), "test", binding)
			if err != nil {
				t.Fatal(err)
			}
			q, _ := url.ParseQuery(strings.SplitN(login.AuthorizationURL, "?", 2)[1])
			f.provider.nonce, f.provider.challenge = q.Get("nonce"), q.Get("code_challenge")
			if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, binding, "auth-code"); err == nil {
				t.Fatal("accepted invalid ID token claims")
			}
		})
	}
}

func TestOIDCFlowRejectsWrongStateAndBrowserBindingWithoutConsumingValidFlow(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	binding := testOpaqueToken(t)
	login, err := f.service.BeginOIDCLogin(context.Background(), "test", binding)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(strings.SplitN(login.AuthorizationURL, "?", 2)[1])
	f.provider.nonce, f.provider.challenge = q.Get("nonce"), q.Get("code_challenge")
	if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", testOpaqueToken(t), binding, "auth-code"); err != ErrInvalidOIDCTransaction {
		t.Fatalf("wrong-state error = %v", err)
	}
	if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, testOpaqueToken(t), "auth-code"); err != ErrInvalidOIDCTransaction {
		t.Fatalf("wrong-binding error = %v", err)
	}
	if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, binding, "auth-code"); err != nil {
		t.Fatalf("valid flow after rejects: %v", err)
	}
}

func TestOIDCFlowRejectsExpiredTransaction(t *testing.T) {
	f := newOIDCTestFixture(t, nil, nil)
	now := time.Now().UTC()
	f.service.Now = func() time.Time { return now }
	binding := testOpaqueToken(t)
	login, err := f.service.BeginOIDCLogin(context.Background(), "test", binding)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(OIDCTransactionLifetime + time.Second)
	if _, err := f.service.CompleteOIDCLogin(context.Background(), "test", login.State, binding, "auth-code"); err != ErrInvalidOIDCTransaction {
		t.Fatalf("expired-flow error = %v", err)
	}
}

func TestOIDCUsesOnlyTheValidatedDiscoveryDocument(t *testing.T) {
	discoveryRequests := 0
	f := newOIDCTestFixture(t, nil, func(metadata *oidcMetadata) {
		discoveryRequests++
		if discoveryRequests > 1 {
			metadata.TokenURL = "http://127.0.0.1/token"
		}
	})
	if _, err := f.service.BeginOIDCLogin(context.Background(), "test", testOpaqueToken(t)); err != nil {
		t.Fatalf("BeginOIDCLogin() error = %v", err)
	}
	if discoveryRequests != 1 {
		t.Fatalf("discovery requested %d times, want exactly once", discoveryRequests)
	}
}

func TestOIDCDiscoveryRejectsUnsafeMetadataEndpoints(t *testing.T) {
	for _, endpoint := range []string{"http://issuer.example.test/token", "https://169.254.169.254/latest/meta-data"} {
		t.Run(endpoint, func(t *testing.T) {
			f := newOIDCTestFixture(t, nil, func(m *oidcMetadata) { m.TokenURL = endpoint })
			if _, err := f.service.BeginOIDCLogin(context.Background(), "test", testOpaqueToken(t)); err == nil {
				t.Fatal("accepted unsafe metadata endpoint")
			}
		})
	}
}

func TestOIDCSafeDialerRejectsNonPublicAddresses(t *testing.T) {
	for _, value := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fc00::1", "100.64.0.1", "192.0.2.1", "198.18.0.1", "::ffff:127.0.0.1"} {
		if isPublicIP(net.ParseIP(value)) {
			t.Errorf("isPublicIP(%q) = true", value)
		}
	}
	if !isPublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("isPublicIP rejected public address")
	}
}

func testOpaqueToken(t *testing.T) string {
	t.Helper()
	token, err := newOpaqueToken(32)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

type oidcTestFixture struct {
	service  OIDCService
	provider *fakeOIDCProvider
	issuer   string
}
type fakeOIDCProvider struct {
	issuer           string
	key              *rsa.PrivateKey
	nonce, challenge string
	claimsOverride   map[string]any
	metadataOverride func(*oidcMetadata)
}

func newOIDCTestFixture(t *testing.T, claims map[string]any, metadataOverride func(*oidcMetadata)) oidcTestFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	issuer := "https://issuer.example.test"
	provider := &fakeOIDCProvider{issuer: issuer, key: key, claimsOverride: claims, metadataOverride: metadataOverride}
	server := httptest.NewTLSServer(http.HandlerFunc(provider.serveHTTP))
	t.Cleanup(server.Close)
	localURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: rewriteTransport{target: localURL, base: server.Client().Transport}, Timeout: 5 * time.Second}
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	service := OIDCService{Store: store, client: client, Issuers: []OIDCIssuer{{ID: "test", Issuer: issuer, ClientID: "genesis-client", RedirectURL: "https://app.example.test/auth/oidc/test/callback", AllowedHosts: []string{"issuer.example.test"}}}}
	return oidcTestFixture{service: service, provider: provider, issuer: issuer}
}

type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	u := *req.URL
	u.Scheme, u.Host = r.target.Scheme, r.target.Host
	copy.URL, copy.Host = &u, ""
	return r.base.RoundTrip(copy)
}

func (p *fakeOIDCProvider) serveHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		m := oidcMetadata{Issuer: p.issuer, AuthURL: p.issuer + "/authorize", TokenURL: p.issuer + "/token", JWKSURL: p.issuer + "/keys"}
		if p.metadataOverride != nil {
			p.metadataOverride(&m)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
	case "/keys":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes())}}})
	case "/token":
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", 400)
			return
		}
		digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(digest[:]) != p.challenge {
			http.Error(w, "bad PKCE verifier", 400)
			return
		}
		claims := map[string]any{"iss": p.issuer, "sub": "subject-123", "aud": "genesis-client", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "nonce": p.nonce, "email": "person@example.test", "email_verified": true}
		for k, v := range p.claimsOverride {
			claims[k] = v
		}
		idToken, err := p.sign(claims)
		if err != nil {
			http.Error(w, "sign failed", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-token", "token_type": "Bearer", "expires_in": 3600, "id_token": idToken})
	default:
		http.NotFound(w, r)
	}
}

func (p *fakeOIDCProvider) sign(claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
