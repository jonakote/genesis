package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDemoModeServesDemoAccountAndAllowsOrganizationCreation(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	user, err := store.CreateLocalAccount(ctx, "preview@genesis.invalid", "test-only demo password")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	if _, err := store.CreateOrganization(ctx, user.ID, "Genesis Studio"); err != nil {
		t.Fatalf("CreateOrganization() error = %v", err)
	}

	options := HandlerOptions{AllowInsecureLoopbackHTTP: true, DemoMode: true, DemoUser: user}
	handler := NewHandler(store, options)

	account := httptest.NewRecorder()
	handler.ServeHTTP(account, httptest.NewRequest(http.MethodGet, "/api/v1/account", nil))
	if account.Code != http.StatusOK {
		t.Fatalf("unauthenticated demo account status = %d, body=%s; want %d", account.Code, account.Body.String(), http.StatusOK)
	}
	var payload struct {
		User struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
		Organizations []Organization `json:"organizations"`
		DemoMode      bool           `json:"demo_mode"`
	}
	if err := json.Unmarshal(account.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode demo account: %v", err)
	}
	if payload.User.ID != user.ID || payload.User.Email != user.Email || len(payload.Organizations) != 1 || !payload.DemoMode {
		t.Fatalf("demo account payload = %#v; want demo identity, one organization, and demo_mode=true", payload)
	}

	crossSiteBody, _ := json.Marshal(map[string]string{"name": "Cross-site attempt"})
	crossSite := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", bytes.NewReader(crossSiteBody))
	crossSite.Host = "127.0.0.1:8080"
	crossSite.Header.Set("Origin", "http://attacker.example")
	crossSiteResponse := httptest.NewRecorder()
	handler.ServeHTTP(crossSiteResponse, crossSite)
	if crossSiteResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-site demo mutation status = %d; want %d", crossSiteResponse.Code, http.StatusForbidden)
	}

	body, _ := json.Marshal(map[string]string{"name": "Field Lab"})
	create := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", bytes.NewReader(body))
	create.Host = "127.0.0.1:8080"
	create.Header.Set("Origin", "http://127.0.0.1:8080")
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("unauthenticated demo organization creation status = %d, body=%s; want %d", created.Code, created.Body.String(), http.StatusCreated)
	}

	var organization Organization
	if err := json.Unmarshal(created.Body.Bytes(), &organization); err != nil {
		t.Fatalf("decode created organization: %v", err)
	}
	invitationBody, _ := json.Marshal(map[string]string{"email": "teammate@example.test", "role": "member"})
	invite := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+organization.ID+"/invitations", bytes.NewReader(invitationBody))
	invite.Host = "127.0.0.1:8080"
	invite.Header.Set("Origin", "http://127.0.0.1:8080")
	invited := httptest.NewRecorder()
	handler.ServeHTTP(invited, invite)
	if invited.Code != http.StatusCreated {
		t.Fatalf("unauthenticated demo invitation status = %d, body=%s; want %d", invited.Code, invited.Body.String(), http.StatusCreated)
	}
	var invitation struct {
		Token    string `json:"token"`
		Delivery string `json:"delivery"`
	}
	if err := json.Unmarshal(invited.Body.Bytes(), &invitation); err != nil {
		t.Fatalf("decode demo invitation: %v", err)
	}
	if len(invitation.Token) != 43 || invitation.Delivery == "" {
		t.Fatalf("demo invitation response = %#v; want one share token and local-only delivery notice", invitation)
	}
}

func TestProductionHandlerStillRequiresAuthentication(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	handler := NewHandler(store, HandlerOptions{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/account", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("production account status = %d; want %d", response.Code, http.StatusUnauthorized)
	}
}
