ALTER TABLE widget_access_tokens
    ADD COLUMN token_ciphertext text,
    ADD COLUMN legacy_token_hash bytea;
