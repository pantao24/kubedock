CREATE TABLE IF NOT EXISTS change_requests (
 id BIGSERIAL PRIMARY KEY,
 status TEXT NOT NULL,
 payload JSONB NOT NULL,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_change_request_status ON change_requests(status,id);
CREATE TABLE IF NOT EXISTS change_request_votes (
 request_id BIGINT NOT NULL REFERENCES change_requests(id) ON DELETE CASCADE,
 voter_id BIGINT NOT NULL,
 payload JSONB NOT NULL,
 PRIMARY KEY(request_id,voter_id)
);
