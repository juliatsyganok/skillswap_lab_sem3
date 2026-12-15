BEGIN;

-- Legacy responses have no recorded recommendation version.
ALTER TABLE responses ADD COLUMN offer_version bigint CHECK (offer_version > 0);
CREATE UNIQUE INDEX responses_offer_user_key ON responses (offer_id, user_id);

COMMIT;
