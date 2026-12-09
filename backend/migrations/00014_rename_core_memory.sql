-- +goose Up
-- L1 is Core Memory. Rename the live L1 schema without aliases or compatibility views.
ALTER TABLE working_memory_sections RENAME TO core_memory_sections;
ALTER TABLE working_memory_entries RENAME TO core_memory_entries;
ALTER TABLE working_memory_changelog RENAME TO core_memory_changelog;

ALTER INDEX idx_working_sections_active_slug RENAME TO idx_core_sections_active_slug;
ALTER INDEX idx_working_entries_active_key RENAME TO idx_core_entries_active_key;
ALTER INDEX idx_working_entries_active RENAME TO idx_core_entries_active;

ALTER TABLE assistants RENAME COLUMN working_memory_rev TO core_memory_rev;
ALTER TABLE context_items RENAME COLUMN working_rev_injected TO core_rev_injected;
ALTER TABLE context_checkpoints RENAME COLUMN working_baseline_snapshot TO core_baseline_snapshot;
ALTER TABLE context_checkpoints RENAME COLUMN baseline_working_rev TO baseline_core_rev;
ALTER TABLE system_reminders RENAME COLUMN working_rev_from TO core_rev_from;
ALTER TABLE system_reminders RENAME COLUMN working_rev_to TO core_rev_to;

UPDATE system_reminders
SET trigger_kinds = array_replace(trigger_kinds, 'working_memory_delta', 'core_memory_delta')
WHERE 'working_memory_delta' = ANY (trigger_kinds);

-- +goose Down
UPDATE system_reminders
SET trigger_kinds = array_replace(trigger_kinds, 'core_memory_delta', 'working_memory_delta')
WHERE 'core_memory_delta' = ANY (trigger_kinds);

ALTER TABLE system_reminders RENAME COLUMN core_rev_to TO working_rev_to;
ALTER TABLE system_reminders RENAME COLUMN core_rev_from TO working_rev_from;
ALTER TABLE context_checkpoints RENAME COLUMN baseline_core_rev TO baseline_working_rev;
ALTER TABLE context_checkpoints RENAME COLUMN core_baseline_snapshot TO working_baseline_snapshot;
ALTER TABLE context_items RENAME COLUMN core_rev_injected TO working_rev_injected;
ALTER TABLE assistants RENAME COLUMN core_memory_rev TO working_memory_rev;

ALTER INDEX idx_core_entries_active RENAME TO idx_working_entries_active;
ALTER INDEX idx_core_entries_active_key RENAME TO idx_working_entries_active_key;
ALTER INDEX idx_core_sections_active_slug RENAME TO idx_working_sections_active_slug;

ALTER TABLE core_memory_changelog RENAME TO working_memory_changelog;
ALTER TABLE core_memory_entries RENAME TO working_memory_entries;
ALTER TABLE core_memory_sections RENAME TO working_memory_sections;
