BEGIN;

ALTER TABLE offers
    ADD COLUMN description text NOT NULL DEFAULT '',
    ADD COLUMN version bigint NOT NULL DEFAULT 1,
    ADD CONSTRAINT offer_description_length CHECK (char_length(description) <= 2000),
    ADD CONSTRAINT offer_version_positive CHECK (version > 0);

-- Every writer advances the revision, including the legacy status command.
-- An explicit save is a new revision even when its description is unchanged.
CREATE FUNCTION advance_offer_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.version := OLD.version + 1;
    RETURN NEW;
END $$;

CREATE TRIGGER offer_version_update BEFORE UPDATE ON offers
FOR EACH ROW EXECUTE FUNCTION advance_offer_version();

COMMIT;
