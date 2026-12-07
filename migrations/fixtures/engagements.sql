BEGIN;

INSERT INTO offers
    (id, author_id, skill_name, wants_in_return, format, status)
VALUES
    ('offer-1', 'author', 'go', '[{"Name":"python","Level":""}]', 'online', 'active'),
    ('offer-2', 'mentor', 'go', '[{"Name":"python","Level":""}]', 'online', 'active'),
    ('offer-3', 'mentor', 'go', '[{"Name":"python","Level":""}]', 'online', 'active'),
    ('offer-4', 'mentor', 'go', '[{"Name":"python","Level":""}]', 'online', 'active'),
    ('offer-5', 'mentor', 'go', '[{"Name":"python","Level":""}]', 'online', 'active');

INSERT INTO slots (id, owner_id)
VALUES
    ('slot-7', 'author'),
    ('slot-8', 'learner'),
    ('slot-9', 'author'),
    ('slot-10', 'learner');

INSERT INTO responses
    (id, offer_id, user_id, status, author_slot_id, learner_slot_id)
VALUES
    ('response-1', 'offer-1', 'learner', 'pending', 'slot-7', 'slot-8');

COMMIT;