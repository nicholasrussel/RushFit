package store

import (
	"context"
	"time"
)

type PersonalRecord struct {
	ID         string    `json:"id"`
	WorkoutID  string    `json:"workout_id"`
	AchievedAt time.Time `json:"achieved_at"`
	WeightKg   *float64  `json:"weight_kg,omitempty"` // gym
	ExtraKg    *float64  `json:"extra_kg,omitempty"`  // bodyweight+beban
	Reps       int       `json:"reps"`
	Measure    string    `json:"measure"`
}

type ExercisePRHistory struct {
	ExerciseID  string           `json:"exercise_id"`
	Name        string           `json:"name"`
	MuscleGroup string           `json:"muscle_group"`
	Kind        string           `json:"kind"`
	Records     []PersonalRecord `json:"records"`
}

// HasPersonalRecords returns true if the user has any PR records stored.
func (db *DB) HasPersonalRecords(ctx context.Context, userID string) (bool, error) {
	var n int
	err := db.QueryRow(ctx,
		`SELECT COUNT(*) FROM personal_records WHERE user_id = $1::uuid LIMIT 1`, userID,
	).Scan(&n)
	return n > 0, err
}

// RecordPRsForWorkout detects new PRs from the given workout and stores them.
// Compares each exercise's max in this workout against the most recent PR record.
func (db *DB) RecordPRsForWorkout(ctx context.Context, userID, workoutID string, achievedAt time.Time) error {
	_, err := db.Exec(ctx, `
		WITH workout_data AS (
			SELECT
				we.exercise_id,
				e.kind,
				e.measure,
				MAX(s.weight_kg)::float8                     AS max_weight,
				MAX(s.reps)                                  AS max_reps,
				MAX(COALESCE(s.extra_weight_kg, 0))::float8  AS max_extra
			FROM workout_exercises we
			JOIN exercises e ON e.id = we.exercise_id
			JOIN sets s      ON s.workout_exercise_id = we.id
			WHERE we.workout_id = $1::uuid
			GROUP BY we.exercise_id, e.kind, e.measure
		),
		existing_pr AS (
			SELECT DISTINCT ON (exercise_id)
				exercise_id,
				COALESCE(weight_kg, 0) AS w,
				COALESCE(extra_kg, 0)  AS x,
				reps                   AS r
			FROM personal_records
			WHERE user_id = $2::uuid
			ORDER BY exercise_id, achieved_at DESC
		),
		new_prs AS (
			SELECT wd.*
			FROM workout_data wd
			LEFT JOIN existing_pr ep ON ep.exercise_id = wd.exercise_id
			WHERE CASE
				WHEN wd.kind = 'gym' AND wd.measure = 'reps'
					THEN wd.max_weight > COALESCE(ep.w, 0)
				WHEN wd.measure = 'seconds'
					THEN wd.max_reps > COALESCE(ep.r, 0)
				WHEN wd.max_extra > 0
					THEN wd.max_extra > COALESCE(ep.x, 0)
				ELSE wd.max_reps > COALESCE(ep.r, 0)
			END
		)
		INSERT INTO personal_records (user_id, exercise_id, workout_id, achieved_at, weight_kg, extra_kg, reps, measure)
		SELECT
			$2::uuid,
			np.exercise_id,
			$1::uuid,
			$3,
			CASE WHEN np.kind = 'gym' AND np.measure = 'reps' THEN np.max_weight ELSE NULL END,
			CASE WHEN np.max_extra > 0 THEN np.max_extra ELSE NULL END,
			np.max_reps,
			np.measure
		FROM new_prs np
		ON CONFLICT (user_id, exercise_id, achieved_at) DO NOTHING
	`, workoutID, userID, achievedAt)
	return err
}

// BackfillPersonalRecords populates personal_records from the full workout history.
// Uses window functions to find each point where the user set a new PR.
func (db *DB) BackfillPersonalRecords(ctx context.Context, userID string) error {
	_, err := db.Exec(ctx, `
		WITH exercise_sessions AS (
			SELECT
				we.exercise_id,
				w.id                                             AS workout_id,
				w.started_at,
				e.kind,
				e.measure,
				MAX(s.weight_kg)::float8                         AS max_weight,
				MAX(s.reps)                                      AS max_reps,
				MAX(COALESCE(s.extra_weight_kg, 0))::float8      AS max_extra
			FROM workouts w
			JOIN workout_exercises we ON we.workout_id = w.id
			JOIN exercises e          ON e.id = we.exercise_id
			JOIN sets s               ON s.workout_exercise_id = we.id
			WHERE w.user_id = $1::uuid
			  AND w.kind IN ('gym', 'bodyweight', 'mixed')
			GROUP BY we.exercise_id, w.id, w.started_at, e.kind, e.measure
		),
		running AS (
			SELECT *,
				LAG(max_weight, 1, 0::float8) OVER (PARTITION BY exercise_id ORDER BY started_at) AS prev_w,
				LAG(max_reps,   1, 0)          OVER (PARTITION BY exercise_id ORDER BY started_at) AS prev_r,
				LAG(max_extra,  1, 0::float8)  OVER (PARTITION BY exercise_id ORDER BY started_at) AS prev_x
			FROM exercise_sessions
		),
		pr_sessions AS (
			SELECT * FROM running
			WHERE CASE
				WHEN kind = 'gym' AND measure = 'reps' THEN max_weight > prev_w
				WHEN measure = 'seconds'               THEN max_reps > prev_r
				WHEN max_extra > 0                     THEN max_extra > prev_x
				ELSE max_reps > prev_r
			END
		)
		INSERT INTO personal_records (user_id, exercise_id, workout_id, achieved_at, weight_kg, extra_kg, reps, measure)
		SELECT
			$1::uuid,
			exercise_id,
			workout_id,
			started_at,
			CASE WHEN kind = 'gym' AND measure = 'reps' THEN max_weight ELSE NULL END,
			CASE WHEN max_extra > 0 THEN max_extra ELSE NULL END,
			max_reps,
			measure
		FROM pr_sessions
		ON CONFLICT (user_id, exercise_id, achieved_at) DO NOTHING
	`, userID)
	return err
}

// ListPersonalRecords returns all exercises with their PR timeline, ordered by muscle group and name.
func (db *DB) ListPersonalRecords(ctx context.Context, userID string) ([]ExercisePRHistory, error) {
	rows, err := db.Query(ctx, `
		SELECT
			pr.id::text,
			pr.exercise_id::text,
			e.name,
			e.muscle_group,
			e.kind,
			pr.workout_id::text,
			pr.achieved_at,
			pr.weight_kg,
			pr.extra_kg,
			pr.reps,
			pr.measure
		FROM personal_records pr
		JOIN exercises e ON e.id = pr.exercise_id
		WHERE pr.user_id = $1::uuid
		ORDER BY e.muscle_group, e.name, pr.achieved_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []ExercisePRHistory
	curExID := ""
	for rows.Next() {
		var (
			prID, exID, exName, mg, kind, wID string
			achievedAt                         time.Time
			weightKg, extraKg                  *float64
			reps                               int
			measure                            string
		)
		if err := rows.Scan(&prID, &exID, &exName, &mg, &kind, &wID,
			&achievedAt, &weightKg, &extraKg, &reps, &measure); err != nil {
			return nil, err
		}
		if exID != curExID {
			result = append(result, ExercisePRHistory{
				ExerciseID:  exID,
				Name:        exName,
				MuscleGroup: mg,
				Kind:        kind,
				Records:     []PersonalRecord{},
			})
			curExID = exID
		}
		result[len(result)-1].Records = append(result[len(result)-1].Records, PersonalRecord{
			ID:         prID,
			WorkoutID:  wID,
			AchievedAt: achievedAt,
			WeightKg:   weightKg,
			ExtraKg:    extraKg,
			Reps:       reps,
			Measure:    measure,
		})
	}
	return result, rows.Err()
}
