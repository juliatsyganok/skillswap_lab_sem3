BEGIN;

CREATE TABLE profiles (
    id text PRIMARY KEY,
    offers jsonb NOT NULL DEFAULT '[]',
    needs jsonb NOT NULL DEFAULT '[]',
    format text NOT NULL,
    CHECK (format IN ('online', 'offline', 'any')),
    CHECK (jsonb_typeof(offers) = 'array'),
    CHECK (jsonb_typeof(needs) = 'array')
);

COMMIT;