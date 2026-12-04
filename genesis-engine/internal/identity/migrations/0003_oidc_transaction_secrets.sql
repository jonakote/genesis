ALTER TABLE oidc_transactions ADD COLUMN code_verifier TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_transactions ADD COLUMN link_user_id TEXT;
