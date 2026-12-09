-- +goose Up
ALTER TABLE recommendations
  ADD COLUMN IF NOT EXISTS workout_plan JSONB;

-- +goose Down
ALTER TABLE recommendations
  DROP COLUMN IF EXISTS workout_plan;
