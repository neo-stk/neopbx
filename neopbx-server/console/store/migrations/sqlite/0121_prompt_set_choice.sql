-- The prompt set a department, an extension and a queue speak with (#231,
-- docs/prompts.md). None takes the next one up: the extension's or the
-- queue's department, then the default set.
ALTER TABLE departments ADD COLUMN prompt_set_id INTEGER REFERENCES prompt_sets (id) ON DELETE SET NULL;
ALTER TABLE extensions ADD COLUMN prompt_set_id INTEGER REFERENCES prompt_sets (id) ON DELETE SET NULL;
ALTER TABLE queues ADD COLUMN prompt_set_id INTEGER REFERENCES prompt_sets (id) ON DELETE SET NULL;
