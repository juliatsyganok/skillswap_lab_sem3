BEGIN;
INSERT INTO slots (id, owner_id) VALUES
    ('mvp-author', 'author'),
    ('mvp-learner', 'learner'),
    ('mvp-mentor', 'mentor');
COMMIT;
