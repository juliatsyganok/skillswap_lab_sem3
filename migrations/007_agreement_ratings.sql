BEGIN;

-- Old result_rating values have no recorded author. Keep them as part of
-- the historical completion result, but do not use them for reputation.
CREATE TABLE agreement_ratings (
    agreement_id text NOT NULL REFERENCES agreements(id),
    rater_id text NOT NULL,
    rated_id text NOT NULL,
    rating smallint NOT NULL CHECK (rating BETWEEN 1 AND 5),
    PRIMARY KEY (agreement_id, rater_id),
    CHECK (rater_id <> rated_id)
);

CREATE INDEX agreement_ratings_rated_idx ON agreement_ratings(rated_id);

CREATE FUNCTION validate_agreement_rating() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM 1 FROM agreements
    WHERE id = NEW.agreement_id AND status = 'completed'
      AND ((initiator_id = NEW.rater_id AND partner_id = NEW.rated_id)
        OR (partner_id = NEW.rater_id AND initiator_id = NEW.rated_id))
    FOR SHARE;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'rating must be between participants of a completed agreement'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER agreement_rating_participants
BEFORE INSERT OR UPDATE ON agreement_ratings
FOR EACH ROW EXECUTE FUNCTION validate_agreement_rating();

COMMIT;
