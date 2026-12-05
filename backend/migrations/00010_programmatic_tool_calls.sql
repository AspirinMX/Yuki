-- +goose Up
CREATE TABLE agent_program_steps (
    run_id UUID NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    step_no INT NOT NULL,
    plan JSONB,
    result JSONB,
    PRIMARY KEY (run_id, step_no),
    CHECK ((plan IS NULL) <> (result IS NULL))
);

ALTER TABLE tool_calls
    ADD COLUMN parent_tool_call_id UUID REFERENCES tool_calls(id),
    ADD COLUMN program_call_index INT,
    ADD COLUMN inspect_assets JSONB NOT NULL DEFAULT '[]',
    ADD CONSTRAINT tool_calls_program_child_check CHECK (
        (parent_tool_call_id IS NULL AND program_call_index IS NULL) OR
        (parent_tool_call_id IS NOT NULL AND program_call_index IS NOT NULL AND program_call_index > 0 AND provider_call_id = '')
    );
CREATE UNIQUE INDEX idx_tool_calls_program_child ON tool_calls (parent_tool_call_id, program_call_index)
    WHERE parent_tool_call_id IS NOT NULL;
ALTER TABLE tool_calls DROP CONSTRAINT tool_calls_status_check;
ALTER TABLE tool_calls ADD CONSTRAINT tool_calls_status_check
    CHECK (status IN ('running', 'succeeded', 'failed', 'blocked_by_reviewer', 'outcome_unknown'));

-- +goose Down
UPDATE tool_calls SET status = 'failed' WHERE status = 'outcome_unknown';
ALTER TABLE tool_calls DROP CONSTRAINT tool_calls_status_check;
ALTER TABLE tool_calls ADD CONSTRAINT tool_calls_status_check
    CHECK (status IN ('running', 'succeeded', 'failed', 'blocked_by_reviewer'));
ALTER TABLE tool_calls DROP CONSTRAINT tool_calls_program_child_check,
    DROP COLUMN parent_tool_call_id, DROP COLUMN program_call_index, DROP COLUMN inspect_assets;
DROP TABLE agent_program_steps;
