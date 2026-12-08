BEGIN;

INSERT INTO profiles (id, offers, needs, format)
VALUES
(
    'author',
    '[{"Name":"go","Level":""}]',
    '[{"Name":"python","Level":""}]',
    'online'
),
(
    'mentor',
    '[{"Name":"go","Level":""}]',
    '[{"Name":"python","Level":""}]',
    'online'
),
(
    'learner',
    '[{"Name":"python","Level":""}]',
    '[{"Name":"go","Level":""}]',
    'online'
);

COMMIT;