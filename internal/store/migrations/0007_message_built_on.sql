-- CO-179: the one piece of evidence a drafted step 1 is built on, a quote's
-- id or a finding's code, so Approvals can mark it. Never edit this file once
-- merged; a schema change is a new migration.
--
-- Every other message, and every draft made before this migration, keeps ''.

ALTER TABLE messages ADD COLUMN built_on TEXT NOT NULL DEFAULT '';
