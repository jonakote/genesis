package identity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const maxOIDCConfigBytes = 32 << 10

type oidcIssuerJSON struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Issuer       string   `json:"issuer"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	RedirectURL  string   `json:"redirect_url"`
	AllowedHosts []string `json:"allowed_hosts"`
}

// ParseOIDCIssuersConfig parses the operator-only GENESIS_OIDC_PROVIDERS JSON value.
func ParseOIDCIssuersConfig(raw string) ([]OIDCIssuer, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if len(raw) > maxOIDCConfigBytes {
		return nil, errors.New("OIDC provider configuration is too large")
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	var input []oidcIssuerJSON
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("decode OIDC provider configuration: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("OIDC provider configuration must contain one JSON value")
	}
	if len(input) == 0 {
		return nil, nil
	}
	issuers := make([]OIDCIssuer, 0, len(input))
	ids, urls := make(map[string]struct{}), make(map[string]struct{})
	for _, item := range input {
		config := OIDCIssuer{ID: item.ID, Name: item.Name, Issuer: item.Issuer, ClientID: item.ClientID, ClientSecret: item.ClientSecret, RedirectURL: item.RedirectURL, AllowedHosts: append([]string(nil), item.AllowedHosts...)}
		if err := validateOIDCIssuer(config); err != nil {
			return nil, fmt.Errorf("invalid OIDC provider %q: %w", item.ID, err)
		}
		if _, exists := ids[config.ID]; exists {
			return nil, errors.New("duplicate OIDC provider ID")
		}
		if _, exists := urls[config.Issuer]; exists {
			return nil, errors.New("duplicate OIDC issuer URL")
		}
		ids[config.ID], urls[config.Issuer] = struct{}{}, struct{}{}
		issuers = append(issuers, config)
	}
	return issuers, nil
}
