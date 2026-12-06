-- +goose Up
CREATE TABLE user_message_dispatches (
    message_id UUID PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX user_message_dispatches_due_idx ON user_message_dispatches (next_attempt_at, message_id);
CREATE INDEX user_message_dispatches_assistant_idx ON user_message_dispatches (assistant_id);
CREATE INDEX context_items_user_message_ref_idx ON context_items (ref_message_id)
    WHERE item_type = 'user_message' AND ref_message_id IS NOT NULL;

-- +goose Down
DROP INDEX context_items_user_message_ref_idx;
DROP TABLE user_message_dispatches;
