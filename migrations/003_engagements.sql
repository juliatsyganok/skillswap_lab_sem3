BEGIN;

CREATE TABLE offers (
    id text PRIMARY KEY,
    author_id text NOT NULL,
    skill_name text NOT NULL,
    skill_level text NOT NULL DEFAULT '',
    wants_in_return jsonb NOT NULL DEFAULT '[]',
    format text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    CHECK (status IN ('active', 'paused', 'closed'))
);

CREATE TABLE responses (
    id text PRIMARY KEY,
    offer_id text NOT NULL REFERENCES offers(id),
    user_id text NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    author_slot_id text NOT NULL REFERENCES slots(id),
    learner_slot_id text NOT NULL REFERENCES slots(id),
    agreement_id text UNIQUE REFERENCES agreements(id),
    CHECK (status IN ('pending', 'accepted', 'rejected')),
    CHECK (author_slot_id <> learner_slot_id),
    CHECK (
        (status = 'accepted' AND agreement_id IS NOT NULL)
        OR
        (status <> 'accepted' AND agreement_id IS NULL)
    )
);

CREATE INDEX responses_offer_idx ON responses(offer_id);
CREATE INDEX responses_user_idx ON responses(user_id);

COMMIT;