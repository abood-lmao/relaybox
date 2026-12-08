-- Per-endpoint signature verification, and the result recorded for each
-- captured request. Rows that already exist are left as not configured.

ALTER TABLE endpoints ADD COLUMN signature_enabled INTEGER NOT NULL DEFAULT 0 CHECK (signature_enabled IN (0, 1));
ALTER TABLE endpoints ADD COLUMN signature_preset TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_header TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_algorithm TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_encoding TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_prefix TEXT NOT NULL DEFAULT '';
ALTER TABLE endpoints ADD COLUMN signature_tolerance_seconds INTEGER NOT NULL DEFAULT 300;

ALTER TABLE captured_requests ADD COLUMN verification_status TEXT NOT NULL DEFAULT 'not_configured'
    CHECK (verification_status IN ('verified', 'failed', 'not_configured'));
ALTER TABLE captured_requests ADD COLUMN verification_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_requests_verification ON captured_requests (verification_status);
