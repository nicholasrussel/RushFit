package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tripleboys27/rushfit/api/internal/store"
)

// ========== Pattern analysis ==========

type muscleFreq struct {
	MuscleGroup  string
	SessionCount int
}

type workoutPattern struct {
	TotalSessions  int
	AvgPerWeek     float64
	MuscleFreqs    []muscleFreq
	MissingMuscles []string
}

var allMuscleGroups = []string{"Dada", "Punggung", "Bahu", "Lengan", "Kaki", "Perut", "Betis"}

func (s *Server) analyzePattern(ctx context.Context, userID string) (*workoutPattern, error) {
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM workouts
		WHERE user_id = $1::uuid
		  AND kind IN ('gym','bodyweight','mixed')
		  AND started_at >= now() - interval '28 days'
	`, userID).Scan(&total); err != nil {
		return nil, err
	}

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

	trained := map[string]bool{}
	var freqs []muscleFreq
	for rows.Next() {
		var mf muscleFreq
		if err := rows.Scan(&mf.MuscleGroup, &mf.SessionCount); err != nil {
			return nil, err
		}
		freqs = append(freqs, mf)
		trained[mf.MuscleGroup] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var missing []string
	for _, g := range allMuscleGroups {
		if !trained[g] {
			missing = append(missing, g)
		}
	}

	avg := 0.0
	if total > 0 {
		avg = float64(total) / 4.0
	}

	return &workoutPattern{
		TotalSessions:  total,
		AvgPerWeek:     avg,
		MuscleFreqs:    freqs,
		MissingMuscles: missing,
	}, nil
}

func patternToPrompt(p *workoutPattern) string {
	var buf bytes.Buffer
	buf.WriteString("Kamu adalah pelatih kebugaran yang menganalisis pola latihan pengguna.\n\n")
	buf.WriteString(fmt.Sprintf("Data latihan 4 minggu terakhir:\n- Total sesi: %d (rata-rata %.1f per minggu)\n", p.TotalSessions, p.AvgPerWeek))

	if len(p.MuscleFreqs) > 0 {
		buf.WriteString("- Kelompok otot yang dilatih (jumlah sesi):\n")
		for _, mf := range p.MuscleFreqs {
			buf.WriteString(fmt.Sprintf("  · %s: %d sesi\n", mf.MuscleGroup, mf.SessionCount))
		}
	}

	if len(p.MissingMuscles) > 0 {
		buf.WriteString(fmt.Sprintf("- Belum dilatih sama sekali: %v\n", p.MissingMuscles))
	}

	buf.WriteString("\nBerikan tepat 3 saran latihan yang spesifik, singkat, dan bisa langsung dilakukan dalam Bahasa Indonesia.\n")
	buf.WriteString("Fokus pada ketidakseimbangan, kelompok otot yang jarang dilatih, atau variasi yang bermanfaat.\n")
	buf.WriteString("Format jawaban: JSON array berisi 3 string saja. Contoh:\n")
	buf.WriteString(`["Saran satu.", "Saran dua.", "Saran tiga."]` + "\n")
	buf.WriteString("Hanya balas dengan JSON array tersebut, tanpa teks lain.")
	return buf.String()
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

// POST /v1/recommendations/refresh — paksa regenerasi
func (s *Server) refreshRecommendations(c *gin.Context) {
	uid := currentUser(c).ID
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

	text, err := callGeminiText(ctx, patternToPrompt(pattern), 512)
	if err != nil {
		return err
	}

	var recs []string
	if err := json.Unmarshal([]byte(stripGeminiFence(text)), &recs); err != nil {
		return fmt.Errorf("gemini: parse saran JSON: %w (resp: %.200s)", err, text)
	}
	if len(recs) == 0 {
		return fmt.Errorf("gemini: tidak ada saran yang dihasilkan")
	}

	_, err = s.db.CreateRecommendations(ctx, userID, recs)
	return err
}
