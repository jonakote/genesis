package identity

import (
	"encoding/json"
	"testing"
)

func TestParseOIDCIssuersConfig(t *testing.T) {
	input := `[{"id":"example","name":"Example ID","issuer":"https://id.example.test","client_id":"genesis-client","client_secret":"secret-from-env","redirect_url":"https://app.example.test/auth/oidc/example/callback","allowed_hosts":["id.example.test","keys.example.test"]}]`
	issuers, err := ParseOIDCIssuersConfig(input)
	if err != nil {
		t.Fatalf("ParseOIDCIssuersConfig() error = %v", err)
	}
	if len(issuers) != 1 || issuers[0].ID != "example" || issuers[0].Name != "Example ID" || issuers[0].ClientSecret != "secret-from-env" || len(issuers[0].AllowedHosts) != 2 {
		t.Fatalf("parsed providers = %#v", issuers)
	}
	if _, err := ParseOIDCIssuersConfig(`[{"id":"example","issuer":"http://id.example.test"}]`); err == nil {
		t.Fatal("accepted incomplete/insecure provider config")
	}
	if _, err := ParseOIDCIssuersConfig(`[{"id":"example"},{"id":"example"}]`); err == nil {
		t.Fatal("accepted duplicate provider IDs")
	}
	if _, err := ParseOIDCIssuersConfig(`[{"id":"example","unexpected":"value"}]`); err == nil {
		t.Fatal("accepted unknown config field")
	}
	if got, err := ParseOIDCIssuersConfig(""); err != nil || len(got) != 0 {
		t.Fatalf("empty config = %#v, %v", got, err)
	}
	if !json.Valid([]byte(input)) {
		t.Fatal("test config is not valid JSON")
	}
}
