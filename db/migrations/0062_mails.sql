-- Mails waiting to be sent to players, and those that were (internal/mail). Whatever has something
-- to tell a player by email adds a row in the transaction of what it tells of; the server then has
-- the account center send it, which alone knows the address. A row is finished once sent_at or
-- failure is set, and due at next_attempt_at until then.
CREATE TABLE IF NOT EXISTS net.mails (
    id text NOT NULL PRIMARY KEY,
    user_id text NOT NULL REFERENCES net.users(id) ON DELETE CASCADE,
    -- {language: {"subject", "body"}}, in the account center's languages; English is always there.
    texts jsonb NOT NULL CONSTRAINT mails_texts CHECK (jsonb_typeof(texts) = 'object' AND texts ? 'en'),
    created_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    sent_at timestamptz,
    failure text,
    CONSTRAINT mails_finished_once CHECK (sent_at IS NULL OR failure IS NULL)
);
CREATE INDEX IF NOT EXISTS mails_due ON net.mails (next_attempt_at) WHERE sent_at IS NULL AND failure IS NULL;

COMMENT ON TABLE net.mails IS 'Mails to players: waiting, sent (sent_at) or given up (failure). The account center sends them; no address is here.';
COMMENT ON COLUMN net.mails.failure IS 'Why it was never sent: the account center''s refusal, or the last failure when the attempts ran out.';
