-- +goose Up
UPDATE risk_policies
SET note = 'Initial baseline risk policy'
WHERE version = 1
  AND created_by IS NULL
  AND note = 'Initial Phase 2 default baseline risk policy';

-- +goose Down
UPDATE risk_policies
SET note = 'Initial Phase 2 default baseline risk policy'
WHERE version = 1
  AND created_by IS NULL
  AND note = 'Initial baseline risk policy';
