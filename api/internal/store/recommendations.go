package store

import (
	"context"
	"encoding/json"
	"time"
)

// ---------- Types ----------

type RecExercise struct {
	Name     string  `json:"name"`
	Sets     int     `json:"sets"`
	Reps     int     `json:"reps"`
	WeightKg float64 `json:"weight_kg,omitempty"`
	Measure  string  `json:"measure,omitempty"` // "reps" | "seconds"
}

type WorkoutPlan struct {
	Title     string        `json:"title"`
	Note      string        `json:"note,omitempty"`
	Exercises []RecExercise `json:"exercises"`
}

type Recommendation struct {
	ID          string       `json:"id"`
	Content     string       `json:"content"`
	WorkoutPlan *WorkoutPlan `json:"workout_plan,omitempty"`
	GeneratedAt time.Time    `json:"generated_at"`
	DismissedAt *time.Time   `json:"dismissed_at,omitempty"`
	StarredAt   *time.Time   `json:"starred_at,omitempty"`
}

// ---------- Queries ----------

// ListRecommendations mengembalikan saran aktif (belum diabaikan) dan yang di-bintang.
func (db *DB) ListRecommendations(ctx context.Context, userID string) ([]Recommendation, error) {
	rows, err := db.Query(ctx, `
		SELECT id, content, workout_plan, generated_at, dismissed_at, starred_at
		FROM recommendations
		WHERE user_id = $1::uuid
		  AND (dismissed_at IS NULL OR starred_at IS NOT NULL)
		ORDER BY starred_at DESC NULLS LAST, generated_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Recommendation
	for rows.Next() {
		var r Recommendation
		var planJSON []byte
		if err := rows.Scan(&r.ID, &r.Content, &planJSON, &r.GeneratedAt, &r.DismissedAt, &r.StarredAt); err != nil {
			return nil, err
		}
		if len(planJSON) > 0 {
			var plan WorkoutPlan
			if json.Unmarshal(planJSON, &plan) == nil {
				r.WorkoutPlan = &plan
			}
		}
		list = append(list, r)
	}
	if list == nil {
		list = []Recommendation{}
	}
	return list, rows.Err()
}

// HasFreshRecommendations returns true bila ada saran aktif dibuat dalam 24 jam
// dan tidak ada workout baru sejak saran terakhir dibuat.
func (db *DB) HasFreshRecommendations(ctx context.Context, userID string) (bool, error) {
	var fresh bool
	err := db.QueryRow(ctx, `
		WITH last_rec AS (
			SELECT MAX(generated_at) AS gen FROM recommendations
			WHERE user_id = $1::uuid AND dismissed_at IS NULL
		),
		last_workout AS (
			SELECT MAX(started_at) AS ts FROM workouts
			WHERE user_id = $1::uuid AND kind IN ('gym','bodyweight','mixed')
		)
		SELECT
			CASE WHEN
				lr.gen IS NOT NULL
				AND lr.gen >= now() - interval '24 hours'
				AND (lw.ts IS NULL OR lw.ts <= lr.gen)
			THEN true ELSE false END
		FROM last_rec lr, last_workout lw
	`, userID).Scan(&fresh)
	return fresh, err
}

// CreateRecommendations menyimpan saran baru dalam satu batch.
func (db *DB) CreateRecommendations(ctx context.Context, userID string, plans []WorkoutPlan) ([]Recommendation, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Hapus saran lama yang belum di-bintang sebelum menyimpan yang baru.
	if _, err := tx.Exec(ctx, `
		DELETE FROM recommendations
		WHERE user_id = $1::uuid AND starred_at IS NULL
	`, userID); err != nil {
		return nil, err
	}

	var list []Recommendation
	for _, plan := range plans {
		planJSON, err := json.Marshal(plan)
		if err != nil {
			return nil, err
		}
		var r Recommendation
		var scanPlanJSON []byte
		err = tx.QueryRow(ctx,
			`INSERT INTO recommendations (user_id, content, workout_plan)
			 VALUES ($1::uuid, $2, $3::jsonb)
			 RETURNING id, content, workout_plan, generated_at, dismissed_at, starred_at`,
			userID, plan.Title, planJSON,
		).Scan(&r.ID, &r.Content, &scanPlanJSON, &r.GeneratedAt, &r.DismissedAt, &r.StarredAt)
		if err != nil {
			return nil, err
		}
		r.WorkoutPlan = &plan
		list = append(list, r)
	}
	return list, tx.Commit(ctx)
}

// DismissRecommendation menandai saran sebagai diabaikan.
func (db *DB) DismissRecommendation(ctx context.Context, userID, id string) error {
	tag, err := db.Exec(ctx,
		`UPDATE recommendations SET dismissed_at = now()
		 WHERE id = $1::uuid AND user_id = $2::uuid AND dismissed_at IS NULL`,
		id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ToggleStarRecommendation menyimpan atau melepas bintang dari saran.
func (db *DB) ToggleStarRecommendation(ctx context.Context, userID, id string) error {
	tag, err := db.Exec(ctx, `
		UPDATE recommendations
		SET starred_at = CASE WHEN starred_at IS NULL THEN now() ELSE NULL END
		WHERE id = $1::uuid AND user_id = $2::uuid
	`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
