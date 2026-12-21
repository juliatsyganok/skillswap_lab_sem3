BEGIN;
ALTER TABLE responses ADD COLUMN agreement_canceled boolean NOT NULL DEFAULT false;
UPDATE responses r SET agreement_canceled=true FROM agreements a
WHERE r.agreement_id=a.id AND a.status='canceled';
DROP INDEX responses_offer_user_key;
CREATE UNIQUE INDEX responses_offer_user_key ON responses(offer_id,user_id) WHERE NOT agreement_canceled;
CREATE FUNCTION mark_canceled_response() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE responses SET agreement_canceled=true WHERE agreement_id=NEW.id;
 RETURN NEW;
END $$;
CREATE TRIGGER mark_canceled_response AFTER UPDATE OF status ON agreements
FOR EACH ROW WHEN (NEW.status='canceled' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION mark_canceled_response();
COMMIT;
