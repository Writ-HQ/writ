-- +goose Up

-- Emails in Ask Writ's plans (decision 0104): one a person, sent from the
-- approver's own mailbox once approved. A person who may not be emailed is
-- kept as left_out, with why, so the reader sees who is missing. The
-- subject and the address are personal data: never log them.
ALTER TABLE ask_plan_items
	ADD COLUMN subject text CHECK (length(subject) BETWEEN 1 AND 200 AND subject !~ '[[:cntrl:]]'),
	ADD COLUMN to_address text CHECK (length(to_address) BETWEEN 3 AND 254),
	DROP CONSTRAINT ask_plan_items_kind_check,
	DROP CONSTRAINT ask_plan_items_text_check,
	DROP CONSTRAINT ask_plan_items_status_check,
	DROP CONSTRAINT ask_plan_items_problem_check,
	DROP CONSTRAINT ask_plan_items_failed,
	DROP CONSTRAINT ask_plan_items_kind;
ALTER TABLE ask_plan_items
	ADD CONSTRAINT ask_plan_items_kind_check CHECK (kind IN ('task', 'case_note', 'list', 'email')),
	ADD CONSTRAINT ask_plan_items_status_check CHECK (status IN ('proposed', 'done', 'failed', 'left_out')),
	ADD CONSTRAINT ask_plan_items_text_check CHECK (length(text) <= 10000 AND (text = '') = (status = 'left_out')),
	ADD CONSTRAINT ask_plan_items_problem_check CHECK (problem IN ('gone', 'assignee', 'name_taken', 'bad_text',
		'refuses_email', 'bounced', 'no_address', 'mailbox')),
	ADD CONSTRAINT ask_plan_items_failed CHECK ((status IN ('failed', 'left_out')) = (problem IS NOT NULL)),
	ADD CONSTRAINT ask_plan_items_left_out CHECK (status <> 'left_out' OR kind = 'email'),
	ADD CONSTRAINT ask_plan_items_kind CHECK (
		(kind <> 'case_note' OR case_id IS NOT NULL) AND (kind IN ('case_note', 'email') OR case_id IS NULL)
		AND (case_id IS NULL) = (case_number IS NULL)
		AND (kind = 'list') = (filter IS NOT NULL) AND (filter IS NULL) = (matches IS NULL)
		AND (kind IN ('task', 'email') OR person_id IS NULL) AND (kind <> 'email' OR person_id IS NOT NULL)
		AND (kind = 'task') = (assignee_id IS NOT NULL) AND (kind = 'task' OR due_on IS NULL)
		AND (kind = 'email' AND status <> 'left_out') = (subject IS NOT NULL AND to_address IS NOT NULL)
		AND (subject IS NULL) = (to_address IS NULL));

-- +goose Down
DELETE FROM ask_plan_items WHERE kind = 'email';
ALTER TABLE ask_plan_items
	DROP CONSTRAINT ask_plan_items_kind,
	DROP CONSTRAINT ask_plan_items_left_out,
	DROP CONSTRAINT ask_plan_items_failed,
	DROP CONSTRAINT ask_plan_items_problem_check,
	DROP CONSTRAINT ask_plan_items_status_check,
	DROP CONSTRAINT ask_plan_items_text_check,
	DROP CONSTRAINT ask_plan_items_kind_check,
	DROP COLUMN to_address,
	DROP COLUMN subject;
ALTER TABLE ask_plan_items
	ADD CONSTRAINT ask_plan_items_kind_check CHECK (kind IN ('task', 'case_note', 'list')),
	ADD CONSTRAINT ask_plan_items_status_check CHECK (status IN ('proposed', 'done', 'failed')),
	ADD CONSTRAINT ask_plan_items_text_check CHECK (length(text) BETWEEN 1 AND 10000),
	ADD CONSTRAINT ask_plan_items_problem_check CHECK (problem IN ('gone', 'assignee', 'name_taken', 'bad_text')),
	ADD CONSTRAINT ask_plan_items_failed CHECK ((status = 'failed') = (problem IS NOT NULL)),
	ADD CONSTRAINT ask_plan_items_kind CHECK (
		(kind = 'case_note') = (case_id IS NOT NULL) AND (case_id IS NULL) = (case_number IS NULL)
		AND (kind = 'list') = (filter IS NOT NULL) AND (filter IS NULL) = (matches IS NULL)
		AND (kind = 'task' OR (person_id IS NULL AND assignee_id IS NULL AND due_on IS NULL))
		AND (kind <> 'task' OR assignee_id IS NOT NULL));
