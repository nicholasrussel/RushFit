package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tripleboys27/rushfit/api/internal/store"
)

// ========== Pattern analysis ==========

type muscleFreq struct {
	MuscleGroup  string
	SessionCount int
}

type exerciseMax struct {
	Name     string
	MaxKg    float64
	AvgReps  int
	Kind     string
	Measure  string
}

type workoutPattern struct {
	TotalSessions      int
	AvgPerWeek         float64
	MuscleFreqs        []muscleFreq
	WeekMusclesTrained []string
	WeekMusclesGap     []string
	DaysRemaining      int
	ExerciseHistory    []exerciseMax
}

func (s *Server) analyzePattern(ctx context.Context, userID string) (*workoutPattern, error) {
	// Total sesi 4 minggu
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM workouts
		WHERE user_id = $1::uuid
		  AND kind IN ('gym','bodyweight','mixed')
		  AND started_at >= now() - interval '28 days'
	`, userID).Scan(&total); err != nil {
		return nil, err
	}

	// Frekuensi per kelompok otot (4 minggu)
	rows, err := s.db.Query(ctx, `
		SELECT e.muscle_group, COUNT(DISTINCT w.id) AS session_count
		FROM workouts w
		JOIN workout_exercises we ON we.workout_id = w.id
		JOIN exercises e ON e.id = we.exercise_id
		WHERE w.user_id = $1::uuid
		  AND w.kind IN ('gym','bodyweight','mixed')
		  AND w.started_at >= now() - interval '28 days'
		GROUP BY e.muscle_group
		ORDER BY session_count DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	trained4w := map[string]bool{}
	var freqs []muscleFreq
	for rows.Next() {
		var mf muscleFreq
		if err := rows.Scan(&mf.MuscleGroup, &mf.SessionCount); err != nil {
			return nil, err
		}
		freqs = append(freqs, mf)
		trained4w[mf.MuscleGroup] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Kelompok otot minggu ini (sejak Senin 00:00 UTC)
	weekStart := weekMonday()
	wRows, err := s.db.Query(ctx, `
		SELECT DISTINCT e.muscle_group
		FROM workouts w
		JOIN workout_exercises we ON we.workout_id = w.id
		JOIN exercises e ON e.id = we.exercise_id
		WHERE w.user_id = $1::uuid
		  AND w.kind IN ('gym','bodyweight','mixed')
		  AND w.started_at >= $2
	`, userID, weekStart)
	if err != nil {
		return nil, err
	}
	defer wRows.Close()

	trainedThisWeek := map[string]bool{}
	var weekTrained []string
	for wRows.Next() {
		var mg string
		if err := wRows.Scan(&mg); err != nil {
			return nil, err
		}
		trainedThisWeek[mg] = true
		weekTrained = append(weekTrained, mg)
	}
	if err := wRows.Err(); err != nil {
		return nil, err
	}

	// Gap: kelompok otot yang biasa dilatih (4w) tapi belum minggu ini
	var gap []string
	for mg := range trained4w {
		if !trainedThisWeek[mg] {
			gap = append(gap, mg)
		}
	}

	// Hari tersisa minggu ini (sampai Minggu inklusif)
	now := time.Now().UTC()
	daysRemaining := int(time.Sunday-now.Weekday()+7)%7 + 1 // termasuk hari ini
	if now.Weekday() == time.Sunday {
		daysRemaining = 1
	}

	// Riwayat beban per exercise (4 minggu terakhir)
	eRows, err := s.db.Query(ctx, `
		SELECT
			e.name,
			MAX(s.weight_kg)::float8 AS max_kg,
			ROUND(AVG(s.reps))::int AS avg_reps,
			e.kind,
			e.measure
		FROM workouts w
		JOIN workout_exercises we ON we.workout_id = w.id
		JOIN exercises e ON e.id = we.exercise_id
		JOIN sets s ON s.workout_exercise_id = we.id
		WHERE w.user_id = $1::uuid
		  AND w.kind IN ('gym','bodyweight','mixed')
		  AND w.started_at >= now() - interval '28 days'
		GROUP BY e.name, e.kind, e.measure
		ORDER BY MAX(s.weight_kg) DESC NULLS LAST
	`, userID)
	if err != nil {
		return nil, err
	}
	defer eRows.Close()

	var exHistory []exerciseMax
	for eRows.Next() {
		var em exerciseMax
		if err := eRows.Scan(&em.Name, &em.MaxKg, &em.AvgReps, &em.Kind, &em.Measure); err != nil {
			return nil, err
		}
		exHistory = append(exHistory, em)
	}
	if err := eRows.Err(); err != nil {
		return nil, err
	}

	avg := 0.0
	if total > 0 {
		avg = float64(total) / 4.0
	}

	return &workoutPattern{
		TotalSessions:      total,
		AvgPerWeek:         avg,
		MuscleFreqs:        freqs,
		WeekMusclesTrained: weekTrained,
		WeekMusclesGap:     gap,
		DaysRemaining:      daysRemaining,
		ExerciseHistory:    exHistory,
	}, nil
}

func weekMonday() time.Time {
	now := time.Now().UTC()
	wd := int(now.Weekday())
	if wd == 0 {
		wd = 7
	}
	return time.Date(now.Year(), now.Month(), now.Day()-wd+1, 0, 0, 0, 0, time.UTC)
}

func patternToPrompt(p *workoutPattern) string {
	var sb strings.Builder
	sb.WriteString("Kamu adalah pelatih kebugaran. Buat rencana latihan berdasarkan data pengguna.\n\n")
	sb.WriteString(fmt.Sprintf("== Statistik 4 minggu terakhir ==\n- Total sesi: %d (rata-rata %.1f/minggu)\n", p.TotalSessions, p.AvgPerWeek))

	if len(p.MuscleFreqs) > 0 {
		sb.WriteString("- Kelompok otot (jumlah sesi):\n")
		for _, mf := range p.MuscleFreqs {
			sb.WriteString(fmt.Sprintf("  %s: %d sesi\n", mf.MuscleGroup, mf.SessionCount))
		}
	}

	sb.WriteString(fmt.Sprintf("\n== Minggu ini ==\n- Sudah dilatih: "))
	if len(p.WeekMusclesTrained) == 0 {
		sb.WriteString("(belum ada latihan minggu ini)")
	} else {
		sb.WriteString(strings.Join(p.WeekMusclesTrained, ", "))
	}
	sb.WriteString(fmt.Sprintf("\n- Belum dilatih minggu ini: "))
	if len(p.WeekMusclesGap) == 0 {
		sb.WriteString("(semua kelompok otot sudah dilatih minggu ini)")
	} else {
		sb.WriteString(strings.Join(p.WeekMusclesGap, ", "))
	}
	sb.WriteString(fmt.Sprintf("\n- Hari tersisa minggu ini: %d hari\n", p.DaysRemaining))

	if len(p.WeekMusclesGap) > p.DaysRemaining {
		sb.WriteString(fmt.Sprintf("PERHATIAN: Ada %d kelompok otot belum dilatih tapi hanya %d hari tersisa. Pertimbangkan sesi compound/full body.\n",
			len(p.WeekMusclesGap), p.DaysRemaining))
	}

	if len(p.ExerciseHistory) > 0 {
		sb.WriteString("\n== Riwayat beban (referensi progres) ==\n")
		for _, e := range p.ExerciseHistory {
			if e.Kind == "gym" && e.Measure == "reps" && e.MaxKg > 0 {
				sb.WriteString(fmt.Sprintf("- %s: max %.1f kg, rata-rata %d rep\n", e.Name, e.MaxKg, e.AvgReps))
			} else if e.Measure == "seconds" {
				sb.WriteString(fmt.Sprintf("- %s: %d detik (timed)\n", e.Name, e.AvgReps))
			} else {
				sb.WriteString(fmt.Sprintf("- %s: rata-rata %d rep\n", e.Name, e.AvgReps))
			}
		}
	}

	sb.WriteString(`
== Instruksi ==
Buat tepat 2 rencana latihan untuk hari-hari tersisa minggu ini.
Setiap rencana berisi 4-7 latihan yang realistis dengan beban sedikit di atas riwayat (progressive overload).
Untuk bodyweight tanpa beban, weight_kg = 0.
Untuk timed exercise, measure = "seconds" dan isi reps dengan durasi detik.
Gunakan nama latihan persis sama dengan yang ada di riwayat beban.

Format jawaban: JSON array dengan 2 objek. Hanya balas dengan JSON, tanpa teks lain:
[
  {
    "title": "nama sesi (contoh: Push Day / Full Body / Kaki & Core)",
    "note": "1-2 kalimat singkat alasan rekomendasi ini",
    "exercises": [
      {"name": "Bench Press", "sets": 4, "reps": 8, "weight_kg": 62.5, "measure": "reps"},
      {"name": "Plank", "sets": 3, "reps": 60, "weight_kg": 0, "measure": "seconds"}
    ]
  }
]`)
	return sb.String()
}

// ========== Handlers ==========

// GET /v1/recommendations
func (s *Server) listRecommendations(c *gin.Context) {
	uid := currentUser(c).ID

	fresh, err := s.db.HasFreshRecommendations(c.Request.Context(), uid)
	if err != nil {
		fail(c, err)
		return
	}

	if !fresh {
		if err := s.generateAndStore(c.Request.Context(), uid); err != nil {
			c.JSON(http.StatusOK, gin.H{"recommendations": []store.Recommendation{}, "generated": false, "error": err.Error()})
			return
		}
	}

	list, err := s.db.ListRecommendations(c.Request.Context(), uid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"recommendations": list, "generated": !fresh})
}

// POST /v1/recommendations/refresh — paksa regenerasi (cooldown 5 menit)
func (s *Server) refreshRecommendations(c *gin.Context) {
	uid := currentUser(c).ID

	var lastGen *time.Time
	_ = s.db.QueryRow(c.Request.Context(),
		`SELECT MAX(generated_at) FROM recommendations WHERE user_id = $1::uuid`,
		uid,
	).Scan(&lastGen)
	if lastGen != nil && time.Since(*lastGen) < 5*time.Minute {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "tunggu beberapa menit sebelum refresh ulang"})
		return
	}

	if err := s.generateAndStore(c.Request.Context(), uid); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	list, err := s.db.ListRecommendations(c.Request.Context(), uid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"recommendations": list, "generated": true})
}

// PATCH /v1/recommendations/:id  body: {"action":"dismiss"|"star"}
func (s *Server) patchRecommendation(c *gin.Context) {
	uid := currentUser(c).ID
	id := c.Param("id")
	var body struct {
		Action string `json:"action" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, inputError{"action harus berisi 'dismiss' atau 'star'"})
		return
	}

	var err error
	switch body.Action {
	case "dismiss":
		err = s.db.DismissRecommendation(c.Request.Context(), uid, id)
	case "star":
		err = s.db.ToggleStarRecommendation(c.Request.Context(), uid, id)
	default:
		fail(c, inputError{"action tidak valid"})
		return
	}

	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "saran tidak ditemukan"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

func (s *Server) generateAndStore(ctx context.Context, userID string) error {
	pattern, err := s.analyzePattern(ctx, userID)
	if err != nil {
		return err
	}
	if pattern.TotalSessions == 0 {
		return fmt.Errorf("belum ada data latihan untuk dianalisis")
	}

	text, err := callGeminiText(ctx, patternToPrompt(pattern), 1024)
	if err != nil {
		return err
	}

	var plans []store.WorkoutPlan
	if err := json.Unmarshal([]byte(stripGeminiFence(text)), &plans); err != nil {
		return fmt.Errorf("gemini: parse rencana latihan: %w (resp: %.200s)", err, text)
	}
	if len(plans) == 0 {
		return fmt.Errorf("gemini: tidak ada rencana yang dihasilkan")
	}

	_, err = s.db.CreateRecommendations(ctx, userID, plans)
	return err
}
