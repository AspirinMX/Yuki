-- +goose Up
-- +goose StatementBegin

-- Interval-based assistant schedules: run every N minutes (minimum 10).
ALTER TABLE assistant_schedules
    DROP CONSTRAINT IF EXISTS assistant_schedules_schedule_type_check;

ALTER TABLE assistant_schedules
    ADD CONSTRAINT assistant_schedules_schedule_type_check
    CHECK (schedule_type IN ('cron', 'once', 'interval'));

ALTER TABLE assistant_schedules
    ADD COLUMN interval_minutes INTEGER;

ALTER TABLE assistant_schedules
    ADD CONSTRAINT assistant_schedules_interval_minutes_check
    CHECK (interval_minutes IS NULL OR interval_minutes >= 10);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM assistant_schedules WHERE schedule_type = 'interval';

ALTER TABLE assistant_schedules
    DROP CONSTRAINT IF EXISTS assistant_schedules_interval_minutes_check;

ALTER TABLE assistant_schedules
    DROP COLUMN IF EXISTS interval_minutes;

ALTER TABLE assistant_schedules
    DROP CONSTRAINT IF EXISTS assistant_schedules_schedule_type_check;

ALTER TABLE assistant_schedules
    ADD CONSTRAINT assistant_schedules_schedule_type_check
    CHECK (schedule_type IN ('cron', 'once'));
-- +goose StatementEnd
