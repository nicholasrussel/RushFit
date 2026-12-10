-- +goose Up
CREATE TABLE personal_records (
  id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  exercise_id UUID        NOT NULL REFERENCES exercises(id) ON DELETE CASCADE,
  workout_id  UUID        NOT NULL REFERENCES workouts(id) ON DELETE CASCADE,
  achieved_at TIMESTAMPTZ NOT NULL,
  weight_kg   FLOAT8,     -- gym: beban (kg); NULL untuk bodyweight
  extra_kg    FLOAT8,     -- bodyweight: beban tambahan (kg); NULL jika tidak ada
  reps        INT         NOT NULL, -- gym/bw: rep; timed: detik
  measure     TEXT        NOT NULL  -- 'reps' | 'seconds'
);
CREATE UNIQUE INDEX ON personal_records (user_id, exercise_id, achieved_at);
CREATE INDEX ON personal_records (user_id, exercise_id, achieved_at DESC);

-- +goose Down
DROP TABLE personal_records;
