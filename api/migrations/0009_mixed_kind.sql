-- +goose Up
-- +goose StatementBegin
ALTER TABLE workouts DROP CONSTRAINT workouts_kind_check;
ALTER TABLE workouts ADD CONSTRAINT workouts_kind_check
  CHECK (kind IN ('cardio','gym','bodyweight','mixed'));

ALTER TABLE templates DROP CONSTRAINT templates_kind_check;
ALTER TABLE templates ADD CONSTRAINT templates_kind_check
  CHECK (kind IN ('gym','bodyweight','mixed'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE workouts DROP CONSTRAINT workouts_kind_check;
ALTER TABLE workouts ADD CONSTRAINT workouts_kind_check
  CHECK (kind IN ('cardio','gym','bodyweight'));

ALTER TABLE templates DROP CONSTRAINT templates_kind_check;
ALTER TABLE templates ADD CONSTRAINT templates_kind_check
  CHECK (kind IN ('gym','bodyweight'));
-- +goose StatementEnd
