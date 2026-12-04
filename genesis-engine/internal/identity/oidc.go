package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const OIDCTransactionLifetime = 10 * time.Minute
const maxOIDCMetadataBytes = 1 << 20

var (
	ErrOIDCProviderNotConfigured = errors.New("OIDC provider is not configured")
	ErrInvalidOIDCTransaction    = errors.New("invalid or expired OIDC transaction")
	ErrInvalidOIDCResponse       = errors.New("invalid OIDC response")
	ErrOIDCEmailInUse            = errors.New("OIDC email already belongs to another account")
	ErrOIDCIdentityInUse         = errors.New("OIDC identity is already linked")
)

// OIDCIssuer is trusted operator configuration. Browser requests select only ID,
// never an issuer URL or discovery endpoint.
type OIDCIssuer struct {
	ID           string
	Name         string
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AllowedHosts []string
}

type OIDCLogin struct {
	AuthorizationURL string
	State            string
}
type OIDCClaims struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	LinkUserID    string
}

type OIDCService struct {
	Store   *Store
	Issuers []OIDCIssuer
	client  *http.Client // package-private test hook; never operator-configurable
	Now     func() time.Time
}

type oidcMetadata struct {
	Issuer     string   `json:"issuer"`
	AuthURL    string   `json:"authorization_endpoint"`
	TokenURL   string   `json:"token_endpoint"`
	JWKSURL    string   `json:"jwks_uri"`
	Algorithms []string `json:"id_token_signing_alg_values_supported"`
}

type oidcStoredTransaction struct {
	nonceHash          []byte
	browserBindingHash []byte
	issuer             string
	codeVerifier       string
	linkUserID         sql.NullString
	expiresAt          string
	consumedAt         sql.NullString
}

func (s OIDCService) BeginOIDCLogin(ctx context.Context, providerID, browserBinding string) (OIDCLogin, error) {
	return s.begin(ctx, providerID, browserBinding, "")
}

// BeginOIDCLink starts an explicit account-link operation for an authenticated user.
func (s OIDCService) BeginOIDCLink(ctx context.Context, providerID, browserBinding, userID string) (OIDCLogin, error) {
	if s.Store == nil || userID == "" {
		return OIDCLogin{}, ErrInvalidOIDCTransaction
	}
	var verified, disabled sql.NullString
	if err := s.Store.db.QueryRowContext(ctx, `SELECT email_verified_at, disabled_at FROM users WHERE id = ?`, userID).Scan(&verified, &disabled); err != nil || !verified.Valid || disabled.Valid {
		return OIDCLogin{}, ErrInvalidOIDCTransaction
	}
	return s.begin(ctx, providerID, browserBinding, userID)
}

func (s OIDCService) begin(ctx context.Context, providerID, browserBinding, linkUserID string) (OIDCLogin, error) {
	if s.Store == nil || ctx.Err() != nil || !validOpaqueToken(browserBinding) {
		return OIDCLogin{}, ErrInvalidOIDCTransaction
	}
	issuer, err := s.configuredIssuer(providerID)
	if err != nil {
		return OIDCLogin{}, err
	}
	client, err := s.httpClient(issuer)
	if err != nil {
		return OIDCLogin{}, err
	}
	requestCtx, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), 12*time.Second)
	defer cancel()
	provider, err := loadOIDCProvider(requestCtx, issuer, client)
	if err != nil {
		return OIDCLogin{}, fmt.Errorf("load OIDC provider: %w", err)
	}
	state, err := newOpaqueToken(32)
	if err != nil {
		return OIDCLogin{}, err
	}
	nonce, err := newOpaqueToken(32)
	if err != nil {
		return OIDCLogin{}, err
	}
	verifier, err := newOpaqueToken(32)
	if err != nil {
		return OIDCLogin{}, err
	}
	now := s.now().UTC()
	stateHash := sha256.Sum256([]byte(state))
	nonceHash := sha256.Sum256([]byte(nonce))
	bindingHash := sha256.Sum256([]byte(browserBinding))
	if _, err := s.Store.db.ExecContext(ctx, `DELETE FROM oidc_transactions WHERE expires_at <= ? OR consumed_at IS NOT NULL`, formatTime(now)); err != nil {
		return OIDCLogin{}, fmt.Errorf("clean expired OIDC transactions: %w", err)
	}
	if _, err := s.Store.db.ExecContext(ctx, `INSERT INTO oidc_transactions(state_hash, nonce_hash, issuer, browser_binding_hash, expires_at, code_verifier, link_user_id) VALUES (?, ?, ?, ?, ?, ?, ?)`, stateHash[:], nonceHash[:], issuer.Issuer, bindingHash[:], formatTime(now.Add(OIDCTransactionLifetime)), verifier, nullableString(linkUserID)); err != nil {
		return OIDCLogin{}, fmt.Errorf("save OIDC transaction: %w", err)
	}
	oauthConfig := oauth2.Config{ClientID: issuer.ClientID, ClientSecret: issuer.ClientSecret, RedirectURL: issuer.RedirectURL, Endpoint: provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
	return OIDCLogin{AuthorizationURL: oauthConfig.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("nonce", nonce)), State: state}, nil
}

// CompleteOIDCLogin consumes state before exchanging the code, preventing retries
// and concurrent callbacks from reusing a transaction.
func (s OIDCService) CompleteOIDCLogin(ctx context.Context, providerID, state, browserBinding, code string) (OIDCClaims, error) {
	if s.Store == nil || ctx.Err() != nil || !validOpaqueToken(state) || !validOpaqueToken(browserBinding) || len(code) == 0 || len(code) > 4096 {
		return OIDCClaims{}, ErrInvalidOIDCTransaction
	}
	issuer, err := s.configuredIssuer(providerID)
	if err != nil {
		return OIDCClaims{}, ErrInvalidOIDCTransaction
	}
	stateHash := sha256.Sum256([]byte(state))
	bindingHash := sha256.Sum256([]byte(browserBinding))
	now := s.now().UTC()
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("begin OIDC transaction: %w", err)
	}
	var stored oidcStoredTransaction
	err = tx.QueryRowContext(ctx, `SELECT nonce_hash, browser_binding_hash, issuer, code_verifier, link_user_id, expires_at, consumed_at FROM oidc_transactions WHERE state_hash = ?`, stateHash[:]).Scan(&stored.nonceHash, &stored.browserBindingHash, &stored.issuer, &stored.codeVerifier, &stored.linkUserID, &stored.expiresAt, &stored.consumedAt)
	if err != nil {
		_ = tx.Rollback()
		return OIDCClaims{}, ErrInvalidOIDCTransaction
	}
	expires, parseErr := time.Parse(time.RFC3339Nano, stored.expiresAt)
	if parseErr != nil || !now.Before(expires) || stored.consumedAt.Valid || stored.issuer != issuer.Issuer || len(stored.nonceHash) != sha256.Size || len(stored.browserBindingHash) != sha256.Size || subtle.ConstantTimeCompare(stored.browserBindingHash, bindingHash[:]) != 1 || !validOpaqueToken(stored.codeVerifier) {
		_ = tx.Rollback()
		return OIDCClaims{}, ErrInvalidOIDCTransaction
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM oidc_transactions WHERE state_hash = ? AND consumed_at IS NULL AND expires_at > ?`, stateHash[:], formatTime(now))
	if err != nil {
		_ = tx.Rollback()
		return OIDCClaims{}, fmt.Errorf("consume OIDC transaction: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		_ = tx.Rollback()
		return OIDCClaims{}, ErrInvalidOIDCTransaction
	}
	if err := tx.Commit(); err != nil {
		return OIDCClaims{}, fmt.Errorf("commit OIDC transaction: %w", err)
	}

	client, err := s.httpClient(issuer)
	if err != nil {
		return OIDCClaims{}, err
	}
	requestCtx, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), 12*time.Second)
	defer cancel()
	provider, err := loadOIDCProvider(requestCtx, issuer, client)
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("load OIDC provider: %w", err)
	}
	oauthConfig := oauth2.Config{ClientID: issuer.ClientID, ClientSecret: issuer.ClientSecret, RedirectURL: issuer.RedirectURL, Endpoint: provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
	exchangeCtx := context.WithValue(requestCtx, oauth2.HTTPClient, client)
	token, err := oauthConfig.Exchange(exchangeCtx, code, oauth2.VerifierOption(stored.codeVerifier))
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("exchange OIDC authorization code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" || len(rawIDToken) > 32<<10 {
		return OIDCClaims{}, ErrInvalidOIDCResponse
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: issuer.ClientID}).Verify(requestCtx, rawIDToken)
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("verify OIDC ID token: %w", err)
	}
	var claims struct {
		Subject       string `json:"sub"`
		Issuer        string `json:"iss"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Nonce         string `json:"nonce"`
	}
	if err := idToken.Claims(&claims); err != nil || claims.Subject == "" || claims.Issuer != issuer.Issuer || len(claims.Nonce) > 256 || validateExternalOIDCIdentity(issuer.Issuer, claims.Subject) != nil || len(claims.Email) > 320 {
		return OIDCClaims{}, ErrInvalidOIDCResponse
	}
	if claims.Email != "" {
		if _, err := emailKey(claims.Email); err != nil {
			return OIDCClaims{}, ErrInvalidOIDCResponse
		}
	}
	nonceHash := sha256.Sum256([]byte(claims.Nonce))
	if subtle.ConstantTimeCompare(stored.nonceHash, nonceHash[:]) != 1 {
		return OIDCClaims{}, ErrInvalidOIDCResponse
	}
	linkID := ""
	if stored.linkUserID.Valid {
		linkID = stored.linkUserID.String
	}
	return OIDCClaims{Issuer: issuer.Issuer, Subject: claims.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified, LinkUserID: linkID}, nil
}

func (s OIDCService) configuredIssuer(providerID string) (OIDCIssuer, error) {
	if providerID == "" || len(s.Issuers) == 0 {
		return OIDCIssuer{}, ErrOIDCProviderNotConfigured
	}
	var selected *OIDCIssuer
	for i := range s.Issuers {
		if s.Issuers[i].ID == providerID {
			if selected != nil {
				return OIDCIssuer{}, ErrOIDCProviderNotConfigured
			}
			selected = &s.Issuers[i]
		}
	}
	if selected == nil || validateOIDCIssuer(*selected) != nil {
		return OIDCIssuer{}, ErrOIDCProviderNotConfigured
	}
	return *selected, nil
}

func validateOIDCIssuer(c OIDCIssuer) error {
	if len(c.ID) < 1 || len(c.ID) > 64 || c.ID[0] < 'a' || c.ID[0] > 'z' {
		return errors.New("invalid OIDC provider ID")
	}
	for _, r := range c.ID {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return errors.New("invalid OIDC provider ID")
		}
	}
	if len(c.Name) > 100 || strings.ContainsAny(c.Name, "\r\n\x00") {
		return errors.New("invalid OIDC provider name")
	}
	for _, rawHost := range c.AllowedHosts {
		if !validOIDCHost(normalizeHost(rawHost)) {
			return errors.New("invalid OIDC allowed host")
		}
	}
	_, err := parseHTTPSURL(c.Issuer)
	if err != nil {
		return errors.New("invalid OIDC issuer URL")
	}
	redirectURL, err := url.Parse(c.RedirectURL)
	if err != nil || redirectURL.Scheme != "https" || redirectURL.Host == "" || redirectURL.User != nil || redirectURL.RawQuery != "" || redirectURL.Fragment != "" || redirectURL.Path != "/auth/oidc/"+c.ID+"/callback" || (redirectURL.Port() != "" && redirectURL.Port() != "443") {
		return errors.New("invalid OIDC redirect URL")
	}
	if c.ClientID == "" || len(c.ClientID) > 512 || len(c.ClientSecret) > 4096 {
		return errors.New("invalid OIDC client configuration")
	}
	return nil
}

func validOIDCHost(host string) bool {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/:@?#*\\\\") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (c OIDCIssuer) allowedHosts() map[string]struct{} {
	m := make(map[string]struct{}, len(c.AllowedHosts)+1)
	for _, h := range c.AllowedHosts {
		h = normalizeHost(h)
		if h != "" {
			m[h] = struct{}{}
		}
	}
	if u, err := url.Parse(c.Issuer); err == nil {
		m[normalizeHost(u.Hostname())] = struct{}{}
	}
	return m
}

func (s OIDCService) httpClient(c OIDCIssuer) (*http.Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	allowed := c.allowedHosts()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" {
			return nil, errors.New("OIDC outbound connection must use HTTPS port 443")
		}
		host = normalizeHost(host)
		if _, ok := allowed[host]; !ok {
			return nil, errors.New("OIDC outbound host is not allowlisted")
		}
		var ips []net.IPAddr
		if ip := net.ParseIP(host); ip != nil {
			ips = []net.IPAddr{{IP: ip}}
		} else {
			ips, err = net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("resolve OIDC host: %w", err)
			}
		}
		if len(ips) == 0 {
			return nil, errors.New("OIDC host did not resolve")
		}
		for _, ip := range ips {
			if !isPublicIP(ip.IP) {
				return nil, errors.New("OIDC host resolved to a non-public IP address")
			}
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func isPublicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		for _, block := range oidcNonPublicIPv4 {
			if block.Contains(v4) {
				return false
			}
		}
		return true
	}
	v6 := ip.To16()
	if v6 == nil || !oidcGlobalIPv6.Contains(v6) {
		return false
	}
	for _, block := range oidcNonPublicIPv6 {
		if block.Contains(v6) {
			return false
		}
	}
	return true
}

var (
	oidcGlobalIPv6    = mustParseIPNet("2000::/3")
	oidcNonPublicIPv4 = mustParseIPNets(
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24",
		"192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	)
	oidcNonPublicIPv6 = mustParseIPNets(
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
		"64:ff9b::/96", "64:ff9b:1::/48",
	)
)

func mustParseIPNets(values ...string) []*net.IPNet {
	blocks := make([]*net.IPNet, 0, len(values))
	for _, value := range values {
		blocks = append(blocks, mustParseIPNet(value))
	}
	return blocks
}

func mustParseIPNet(value string) *net.IPNet {
	_, block, err := net.ParseCIDR(value)
	if err != nil {
		panic(err)
	}
	return block
}
func (s OIDCService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func loadOIDCProvider(ctx context.Context, issuer OIDCIssuer, client *http.Client) (*oidc.Provider, error) {
	metadata, err := loadOIDCMetadata(ctx, issuer, client)
	if err != nil {
		return nil, err
	}
	return (&oidc.ProviderConfig{
		IssuerURL:  metadata.Issuer,
		AuthURL:    metadata.AuthURL,
		TokenURL:   metadata.TokenURL,
		JWKSURL:    metadata.JWKSURL,
		Algorithms: metadata.Algorithms,
	}).NewProvider(ctx), nil
}

func loadOIDCMetadata(ctx context.Context, c OIDCIssuer, client *http.Client) (oidcMetadata, error) {
	u, err := parseHTTPSURL(c.Issuer)
	if err != nil {
		return oidcMetadata{}, err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/.well-known/openid-configuration"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return oidcMetadata{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return oidcMetadata{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return oidcMetadata{}, fmt.Errorf("discovery endpoint returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxOIDCMetadataBytes {
		return oidcMetadata{}, errors.New("OIDC metadata is too large")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCMetadataBytes+1))
	if err != nil {
		return oidcMetadata{}, err
	}
	if len(body) > maxOIDCMetadataBytes {
		return oidcMetadata{}, errors.New("OIDC metadata is too large")
	}
	var m oidcMetadata
	if err := json.Unmarshal(body, &m); err != nil {
		return m, fmt.Errorf("decode OIDC metadata: %w", err)
	}
	if m.Issuer != c.Issuer {
		return m, errors.New("OIDC discovery issuer mismatch")
	}
	for _, endpoint := range []string{m.AuthURL, m.TokenURL, m.JWKSURL} {
		v, err := parseHTTPSURL(endpoint)
		if err != nil {
			return m, errors.New("OIDC metadata contains an unsafe endpoint URL")
		}
		if _, ok := c.allowedHosts()[normalizeHost(v.Hostname())]; !ok {
			return m, errors.New("OIDC metadata endpoint host is not allowlisted")
		}
	}
	return m, nil
}

func parseHTTPSURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !validOIDCHost(normalizeHost(u.Hostname())) {
		return nil, errors.New("URL must be absolute HTTPS without user info, query, or fragment")
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, errors.New("URL must use HTTPS port 443")
	}
	return u, nil
}
func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}
func validOpaqueToken(value string) bool {
	if len(value) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == 32
}
func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
