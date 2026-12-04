# Genesis — Platform Identity & Access Control v0.1

> Status: **M1 account/org/linkage decisions are resolved.** One account exists
> per user within a Genesis deployment, can hold memberships in multiple
> organizations, and can create an organization. User-authored requirement:
> OIDC identity is linked to the account, not an org. The local implementation
> now includes password accounts and sessions, allowlisted OIDC login and
> explicit account linking. M1 exit criteria are not all verified; deployment
> configuration is operator-only via `GENESIS_OIDC_PROVIDERS`. Remote provider
> configuration is out of scope for now. This design extends `01` decisions
> #1/#3/#7, `02` §1a, `03`'s per-org stores, and `08` M1.

## 1. Scope and identity boundary

A **Genesis deployment** is one self-hosted installation or the hosted
Genesis control plane. User identities are unique within that deployment;
separate self-hosted installations do not share accounts. The hosted service
uses one account namespace across all organizations on that service.

- One global account may be invited to, or create, multiple organizations.
- Each organization retains its own `orgs/<org_id>/state.db` and files tree.
  The org ID in a URL or request is untrusted input, never proof of access.
- A deployment-level `identity.db` owns users, login identities, sessions,
  the organization registry, memberships, and invitations. It maps an
  authorized organization to its store directory before an org store is
  opened. Per-org domain records do not need a redundant `org_id` column.
- An account is the principal; an OIDC login is an identity attached to that
  account, not a separate account and not an organization membership.
  OIDC identities are keyed by exact `(issuer, subject)` pairs. Email
  matching alone must never merge or link accounts.

The identity database is a separate trust boundary from tenant databases.
Every API, SSE connection, file operation, and background task must resolve a
principal's active membership before reading or mutating org data. File
permissions are defense in depth, not hosted tenant authorization.

## 2. Account and organization lifecycle

### 2.1 Account creation and sign-in

Genesis v1 supports both:

1. **Password account.** Email is verified before hosted self-service org
   creation or invitation acceptance. Store only an adaptive password hash
   (Argon2id using a versioned PHC-format string and deployment-calibrated
   work factor), never a reversible or plaintext password. OWASP currently
   recommends Argon2id with at least 19 MiB memory, 2 iterations, and 1
   degree of parallelism; benchmark and retain upgrade metadata at
   implementation time. See the [OWASP Password Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html).
2. **OIDC sign-in.** Support platform-operator-configured, allowlisted
   OpenID Connect issuers. Link an identity to an existing account only
   after the user authenticates to that account and confirms the link.
   First-time OIDC registration may create an account only when the provider
   asserts a verified email and no account already owns it. If an account
   already exists, require sign-in with an existing method before linking;
   never auto-link on email alone. Use Authorization Code flow with PKCE,
   state and nonce validation, exact issuer/audience checks, signature and
   time validation, and allowlisted discovery/JWKS endpoints. Follow
   [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html)
   and [OAuth 2.0 Security BCP (RFC 9700)](https://www.rfc-editor.org/rfc/rfc9700.html).

Users may link more than one approved OIDC identity to one account. OIDC
issuer configuration is deployment-level in v1; org-specific required-SSO
policies are deferred. Provider client secrets are supplied through the
installation's secret configuration and are not stored in plaintext in
`identity.db` or logged. The identity layer must not fetch arbitrary
user-supplied discovery URLs (prevent SSRF); issuer registration is an
operator-controlled action.

### 2.2 Bootstrap, invitations, and self-service org creation

- **Self-host bootstrap:** a one-time CLI command creates the first owner
  account and initial organization. In a local self-host installation, the
  operator explicitly attests the bootstrap email; this does not bypass
  hosted email verification. Bootstrap credentials/setup tokens are one-time,
  never written to logs, and invalidated after use. The owner can invite
  additional users and create additional orgs.
- **Hosted registration:** users may create a password account or sign in
  through an enabled OIDC issuer. Password signup does not reserve a `users`
  row until the email is verified; keep only a rate-limited, short-lived
  pending registration/token, then create the account atomically on successful
  verification. Verify email before org creation. Apply rate limits and
  configurable per-account/org quotas to open signup and org creation.
- **Create organization:** an authenticated user creates an org; the creator
  becomes its initial `owner`. The registry entry and directory creation
  must be idempotent/recoverable if the filesystem and `identity.db` write
  cannot commit atomically.
- **Invite:** an owner/admin invites a verified email with `admin` or
  `member` role. Use a cryptographically random, single-use token; store only
  its hash; enforce expiry (default 7 days) and bind acceptance to an
  authenticated account with the same verified email. Invitations cannot
  grant or transfer `owner`.
- **Email delivery:** use a narrow mailer interface for verification,
  invitations, and password recovery. Hosted operation requires a configured
  delivery service. Self-hosted operation may use SMTP or an explicit CLI
  command that creates a short-lived one-use link for the administrator;
  do not expose links in ordinary logs.
- **Recovery:** hosted password reset uses a one-use, short-lived email token
  (default 30 minutes). A self-host operator can reset an account through an
  authenticated local CLI. OIDC-only users must link a second method while
  signed in or use the documented operator recovery process.

### 2.3 Membership and roles

Membership is the only route from a signed-in account to an organization.
Roles are scoped to one org:

- `owner`: all org permissions, including transfer/delete ownership actions.
  Keep at least one owner; ownership transfer requires recent reauthentication.
- `admin`: manage org settings, invitations, workers, policies, and content;
  cannot transfer or delete ownership.
- `member`: use resources explicitly available to members; no membership or
  security-setting management.

Default deny. Every handler resolves `org_id` through the registry, checks an
active membership and required role, then opens the per-org store. Apply the
same check to REST, SSE, search, file access, archive operations, and queued
or scheduled work. Revoking a membership takes effect on the next request and
closes existing org streams; it does not leave a stale long-lived authorization
cache.

## 3. Browser sessions and request security

- Use random opaque session identifiers; persist only a cryptographic hash
  plus user ID, creation/expiry, last activity, and revocation state. Rotate
  on authentication and privilege changes; revoke on logout/password reset.
- Browser cookies are `HttpOnly`, `Secure` under TLS, and `SameSite=Lax` (or
  stricter where compatible). Use CSRF tokens/origin checks for state-changing
  cookie-authenticated requests. Development may disable `Secure` only for
  loopback HTTP; never for a non-loopback deployment.
- Set explicit idle and absolute lifetimes (initial defaults: 12-hour idle,
  30-day absolute); reauthenticate for ownership transfer, credential changes,
  and other sensitive actions. Do not put bearer/session tokens in URLs.
- Authenticate SSE before opening a stream and recheck membership on
  reconnect. Use same-origin deployment by default; if cross-origin access is
  enabled, require an explicit origin allowlist and credential-safe CORS.
- Public unauthenticated routes are limited to health/readiness, account
  registration/login/logout, verification/recovery, and OIDC callbacks.
  Protect login, signup, invite, and recovery endpoints against brute force,
  enumeration, replay, and abuse; responses must not disclose whether an
  email/account exists.

## 4. Storage model sketch

`identity.db` (one per deployment, private `0700` parent and `0600` SQLite
files/sidecars) contains the following logical records:

- `users`: immutable user ID, normalized unique login email, verification and
  disabled state, timestamps.
- `password_credentials`: one versioned PHC password hash per user.
- `external_identities`: unique `(issuer, subject)` → user ID; never use email
  as the external identity key.
- `sessions`: hash of opaque token, user ID, expiry/last activity/revocation.
- `org_registry`: org ID, data-directory key, state and timestamps.
- `org_memberships`: unique `(org_id, user_id)`, role, invitation/creation
  provenance, status.
- `invitations`: org, verified email, role, token hash, expiry, inviter and
  consumed/revoked state.

The schema sketch below fixes the identity boundary and uniqueness rules;
M1 migrations implement these logical tables with foreign keys and explicit
transactions. `email_key` is a validated, case-insensitive address key for
account uniqueness and invitation matching (preserve the submitted address
for display; do not strip `+` tags or merge by OIDC email). `issuer` and
`subject` are exact, case-sensitive OIDC claim values after validation.

```sql
CREATE TABLE schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);

CREATE TABLE pending_registrations (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL,
    email_key TEXT NOT NULL UNIQUE,
    password_phc_hash TEXT,
    verification_token_hash BLOB NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL,
    email_key TEXT NOT NULL UNIQUE,
    email_verified_at TEXT,
    disabled_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE password_credentials (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    phc_hash TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE external_identities (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    linked_at TEXT NOT NULL,
    UNIQUE (issuer, subject)
);

CREATE TABLE org_registry (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    data_dir_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK (status IN ('creating', 'active', 'deleting', 'error')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE org_memberships (
    org_id TEXT NOT NULL REFERENCES org_registry(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    status TEXT NOT NULL CHECK (status IN ('active', 'suspended')),
    created_at TEXT NOT NULL,
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX idx_memberships_user ON org_memberships(user_id, status);

CREATE TABLE invitations (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES org_registry(id) ON DELETE CASCADE,
    email_key TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    token_hash BLOB NOT NULL UNIQUE,
    inviter_user_id TEXT NOT NULL REFERENCES users(id),
    expires_at TEXT NOT NULL,
    accepted_by TEXT REFERENCES users(id),
    accepted_at TEXT,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE web_sessions (
    token_hash BLOB PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_hash BLOB NOT NULL,
    created_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    idle_expires_at TEXT NOT NULL,
    absolute_expires_at TEXT NOT NULL,
    revoked_at TEXT
);
CREATE INDEX idx_web_sessions_user ON web_sessions(user_id, revoked_at);

CREATE TABLE account_tokens (
    token_hash BLOB PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('verify_email', 'password_reset')),
    expires_at TEXT NOT NULL,
    consumed_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE oidc_transactions (
    state_hash BLOB PRIMARY KEY,
    nonce_hash BLOB NOT NULL,
    issuer TEXT NOT NULL,
    browser_binding_hash BLOB NOT NULL,
    expires_at TEXT NOT NULL,
    consumed_at TEXT
);
```

Enforce the last-owner rule transactionally: an org cannot lose its final
active owner. Organization creation uses a recoverable `creating` registry
state and idempotent directory initialization; promote to `active` only after
the org store is initialized and the creator's owner membership exists. On
startup, reconcile `creating`/`deleting` entries before serving that org.
Identity migrations are versioned independently from each org's `state.db`
migrations. The v1 uniqueness rule is one account per verified email key per
deployment; linking multiple `(issuer, subject)` identities to one account
is supported. As with any email-based identity system, it cannot prove that
two different addresses belong to the same human; never auto-merge those
accounts.

The identity store's durable schema and account security contract live here;
per-org DDL, adapter/session records, and file formats live in
`03-data-model.md`. OIDC issuer client secrets and email-provider credentials
stay outside `identity.db`. The authenticated API must validate membership
before opening an org store.

### Local OIDC provider configuration

OIDC is disabled when `GENESIS_OIDC_PROVIDERS` is unset or empty. To enable it,
set this environment variable for `genesisd serve` with a JSON array of
operator-configured providers. Store the client secret in the deployment's
local secret mechanism; do not commit it or put it in browser input. No remote
provider configuration is supported.

```json
[
  {
    "id": "company",
    "name": "Company login",
    "issuer": "https://identity.example.org",
    "client_id": "YOUR_CLIENT_ID",
    "client_secret": "LOAD_FROM_LOCAL_SECRET_STORE",
    "redirect_url": "https://genesis.example.org/auth/oidc/company/callback",
    "allowed_hosts": ["identity.example.org", "keys.example.org"]
  }
]
```

`allowed_hosts` is optional; the issuer host is always allowed. Add every
separate authorization, token, or JWKS host explicitly. All OIDC endpoints
must use HTTPS on port 443 and may not resolve to private, loopback, link-local,
or unspecified IP addresses. Provider
IDs use lowercase letters, digits, `-` or `_`, and must match the callback
path. Browser requests can select only a configured provider ID; they cannot
supply an issuer or discovery URL.

## 5. M1 exit criteria

M1 is complete only when tests demonstrate:

1. Bootstrap, verified registration, password sign-in/reset, OIDC sign-in,
   explicit account linking, logout and session revocation; malformed issuer,
   wrong audience/nonce/state, expired tokens, and replay are rejected.
2. Invitations are verified-email-bound, hashed at rest, one-use and expiring;
   users can accept invites to multiple orgs and create an org as owner.
3. The same user ID is used across memberships; users cannot open another
   org's REST/SSE/file/archive data by guessing or changing org IDs. Cover
   inactive membership and revocation, including already-open SSE streams.
4. Passwords, OIDC client secrets, invite/reset tokens, and session tokens do
   not appear in plaintext storage or logs. Cookie/CSRF/CORS, rate-limit,
   email enumeration, and role-denial tests pass.
5. Org registry creation/recovery does not expose a half-created writable
   org after interruption. `identity.db` permissions and SQLite sidecars are
   checked on the supported deployment OS.

These gates are local implementation criteria for M1; they do not imply that
hosted production is ready. Hosted launch additionally requires the M11
filesystem, backup, operational recovery, abuse-control and load tests.

## 6. Decisions and deferred gates

1. **Account identity — resolved by user:** one account per user per Genesis
   deployment; one account can join any permitted org and create orgs. An
   account namespace is shared across the hosted service; independent
   self-hosted installations are separate namespaces.
2. **Account-linked OIDC — resolved by user; auth methods are v1 baseline:**
   OIDC external identities attach to the user's deployment-wide account, not
   to an org. v1 includes built-in password login plus allowlisted OIDC; linking
   is explicit and never based only on email. The password/OIDC method pair
   and deployment-level issuer allowlist are safe implementation defaults;
   org-specific mandatory-SSO policy is deferred.
3. **Org model — resolved by user:** org invitation and org creation are both
   supported; org membership, not a URL or file mode, grants access.
4. **OIDC implementation gate:** select and test the Go OIDC library,
   discovery/JWKS caching and refresh behavior, issuer allowlist updates,
   and SSRF-safe outbound policy in M1. No arbitrary user-supplied issuer
   URLs are fetched.
5. **Email delivery and hosted abuse controls** are deployment gates: select
   the hosted mailer, verify deliverability, tune rate limits/quotas, and test
   signup/invite/recovery before enabling public hosted registration.
6. **Identity backup/recovery** is an M11 hosted-release gate. Portable org
   archives exclude account credentials; restore of `identity.db` must use a
   separately protected instance-recovery snapshot, not additive `.gnx`
   import.
