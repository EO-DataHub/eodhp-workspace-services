-- +goose Up
-- +goose StatementBegin
-- No foreign key to workspaces: transitions for unknown workspaces are recorded too.
CREATE TABLE IF NOT EXISTS credit_status_transitions (
	uuid TEXT PRIMARY KEY,
	workspace TEXT NOT NULL,
	status TEXT NOT NULL,
	previous_status TEXT NOT NULL,
	at TIMESTAMPTZ NOT NULL,
	handled_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	email TEXT NULL,
	recipient TEXT NULL,
	sent BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX IF NOT EXISTS credit_status_transitions_workspace_at_idx ON credit_status_transitions (workspace, at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS credit_status_transitions;
-- +goose StatementEnd
