package store

import (
	"context"
	"math"
	"sort"
	"time"
)

// ---------- Report types ----------

type ReportSet struct {
	WeightKg      float64  `json:"weight_kg"`
	Reps          int      `json:"reps"`
	Measure       string   `json:"measure"` // "reps" or "seconds"
	ExtraWeightKg *float64 `json:"extra_weight_kg,omitempty"`
}

type ReportExercise struct {
	Name        string      `json:"name"`
	MuscleGroup string      `json:"muscle_group"`
	Kind        string      `json:"kind"`
	Sets        []ReportSet `json:"sets"`
}

type ReportWorkout struct {
	ID          string           `json:"id"`
	Date        string           `json:"date"`    // "2026-12-03"
	Weekday     string           `json:"weekday"` // "Rabu"
	Kind        string           `json:"kind"`
	DurationMin int              `json:"duration_min"`
	Exercises   []ReportExercise `json:"exercises"`
}

type ReportWeek struct {
	WeekNum  int             `json:"week_num"`
	StartDay int             `json:"start_day"`
	EndDay   int             `json:"end_day"`
	Workouts []ReportWorkout `json:"workouts"`
}

type ExerciseStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type DayVolume struct {
	Date        string  `json:"date"`
	VolumeKg    float64 `json:"volume_kg"`
	DurationMin int     `json:"duration_min"`
}

type WeightOpportunity struct {
	Exercise   string  `json:"exercise"`
	CurrentMax float64 `json:"current_max"`
	Suggested  float64 `json:"suggested"`
}

type MonthlyReportData struct {
	Year             int                 `json:"year"`
	Month            int                 `json:"month"`
	TotalSessions    int                 `json:"total_sessions"`
	TotalDurationMin int                 `json:"total_duration_min"`
	TotalVolumeKg    float64             `json:"total_volume_kg"`
	Weeks            []ReportWeek        `json:"weeks"`
	TopExercises     []ExerciseStat      `json:"top_exercises"`
	LeastExercises   []ExerciseStat      `json:"least_exercises"`
	VolumeByDay      []DayVolume         `json:"volume_by_day"`
	WeightOps        []WeightOpportunity `json:"weight_opportunities"`
	Insights         string              `json:"insights"`
}

var weekdayID = [7]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

func (db *DB) GetMonthlyReportData(ctx context.Context, userID string, year, month int) (*MonthlyReportData, error) {
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	lastDay := end.AddDate(0, 0, -1).Day()

	// ---- Main query: workouts + exercises + sets ----
	rows, err := db.Query(ctx, `
		SELECT
			w.id, w.started_at, w.kind, COALESCE(w.duration_sec, 0),
			we.id,
			e.name, e.muscle_group, e.kind, e.measure,
			s.weight_kg::float8, s.reps, s.extra_weight_kg::float8
		FROM workouts w
		JOIN workout_exercises we ON we.workout_id = w.id
		JOIN exercises e ON e.id = we.exercise_id
		JOIN sets s ON s.workout_exercise_id = we.id
		WHERE w.user_id = $1::uuid
		  AND w.kind IN ('gym','bodyweight','mixed')
		  AND w.started_at >= $2 AND w.started_at < $3
		ORDER BY w.started_at, we.position, s.position
	`, userID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type pExercise struct {
		Name, MuscleGroup, Kind, Measure string
		Sets                             []ReportSet
	}
	type pWorkout struct {
		ID, Date, Weekday, Kind string
		DurationMin             int
		Exercises               []*pExercise
	}

	var pWorkouts []*pWorkout
	var cw *pWorkout
	var ce *pExercise
	var curWID, curWEID string

	for rows.Next() {
		var (
			wid, wKind, weID, eName, eMG, eKind, eMeasure string
			startedAt                                      time.Time
			durSec, reps                                   int
			weightKg                                       float64
			extraKg                                        *float64
		)
		if err := rows.Scan(&wid, &startedAt, &wKind, &durSec, &weID,
			&eName, &eMG, &eKind, &eMeasure, &weightKg, &reps, &extraKg); err != nil {
			return nil, err
		}

		if wid != curWID {
			cw = &pWorkout{
				ID:          wid,
				Date:        startedAt.UTC().Format("2006-01-02"),
				Weekday:     weekdayID[startedAt.UTC().Weekday()],
				Kind:        wKind,
				DurationMin: durSec / 60,
			}
			pWorkouts = append(pWorkouts, cw)
			curWID = wid
			curWEID = ""
			ce = nil
		}

		if weID != curWEID {
			ce = &pExercise{Name: eName, MuscleGroup: eMG, Kind: eKind, Measure: eMeasure}
			cw.Exercises = append(cw.Exercises, ce)
			curWEID = weID
		}

		ce.Sets = append(ce.Sets, ReportSet{
			WeightKg:      weightKg,
			Reps:          reps,
			Measure:       eMeasure,
			ExtraWeightKg: extraKg,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// ---- Build weeks ----
	weeks := []ReportWeek{
		{WeekNum: 1, StartDay: 1, EndDay: 7},
		{WeekNum: 2, StartDay: 8, EndDay: 14},
		{WeekNum: 3, StartDay: 15, EndDay: 21},
		{WeekNum: 4, StartDay: 22, EndDay: 28},
	}
	if lastDay >= 29 {
		weeks = append(weeks, ReportWeek{WeekNum: 5, StartDay: 29, EndDay: lastDay})
	}

	totalDur := 0
	totalVol := 0.0
	dayVolMap := map[string]*DayVolume{}

	for _, pw := range pWorkouts {
		// Volume for this workout
		vol := 0.0
		for _, pe := range pw.Exercises {
			if pe.Measure == "seconds" {
				continue
			}
			for _, s := range pe.Sets {
				if pe.Kind == "gym" {
					vol += s.WeightKg * float64(s.Reps)
				} else if s.ExtraWeightKg != nil {
					vol += *s.ExtraWeightKg * float64(s.Reps)
				}
			}
		}
		totalVol += vol
		totalDur += pw.DurationMin

		dv, ok := dayVolMap[pw.Date]
		if !ok {
			dv = &DayVolume{Date: pw.Date}
			dayVolMap[pw.Date] = dv
		}
		dv.VolumeKg += vol
		dv.DurationMin += pw.DurationMin

		// Assign to week
		t, _ := time.Parse("2006-01-02", pw.Date)
		day := t.Day()
		idx := (day - 1) / 7
		if idx >= len(weeks) {
			idx = len(weeks) - 1
		}

		rw := ReportWorkout{
			ID:          pw.ID,
			Date:        pw.Date,
			Weekday:     pw.Weekday,
			Kind:        pw.Kind,
			DurationMin: pw.DurationMin,
			Exercises:   make([]ReportExercise, len(pw.Exercises)),
		}
		for i, pe := range pw.Exercises {
			rw.Exercises[i] = ReportExercise{
				Name:        pe.Name,
				MuscleGroup: pe.MuscleGroup,
				Kind:        pe.Kind,
				Sets:        pe.Sets,
			}
		}
		weeks[idx].Workouts = append(weeks[idx].Workouts, rw)
	}

	// Sort and collect volume by day
	volumeByDay := make([]DayVolume, 0, len(dayVolMap))
	for _, v := range dayVolMap {
		volumeByDay = append(volumeByDay, *v)
	}
	sort.Slice(volumeByDay, func(i, j int) bool {
		return volumeByDay[i].Date < volumeByDay[j].Date
	})

	// ---- Exercise frequency stats ----
	freqRows, err := db.Query(ctx, `
		SELECT e.name, COUNT(DISTINCT we.workout_id) AS cnt
		FROM workout_exercises we
		JOIN workouts w ON w.id = we.workout_id
		JOIN exercises e ON e.id = we.exercise_id
		WHERE w.user_id = $1::uuid
		  AND w.kind IN ('gym','bodyweight','mixed')
		  AND w.started_at >= $2 AND w.started_at < $3
		GROUP BY e.name
		ORDER BY cnt DESC
	`, userID, start, end)
	if err != nil {
		return nil, err
	}
	defer freqRows.Close()

	var allStats []ExerciseStat
	for freqRows.Next() {
		var s ExerciseStat
		if err := freqRows.Scan(&s.Name, &s.Count); err != nil {
			return nil, err
		}
		allStats = append(allStats, s)
	}
	if err := freqRows.Err(); err != nil {
		return nil, err
	}

	topExercises := allStats
	if len(topExercises) > 5 {
		topExercises = topExercises[:5]
	}

	var leastExercises []ExerciseStat
	n := len(allStats)
	if n > 5 {
		start3 := max(5, n-3)
		for i := n - 1; i >= start3; i-- {
			leastExercises = append(leastExercises, allStats[i])
		}
	}

	// ---- Weight opportunities ----
	wRows, err := db.Query(ctx, `
		SELECT e.name, MAX(s.weight_kg)::float8
		FROM workout_exercises we
		JOIN workouts w ON w.id = we.workout_id
		JOIN exercises e ON e.id = we.exercise_id
		JOIN sets s ON s.workout_exercise_id = we.id
		WHERE w.user_id = $1::uuid
		  AND e.kind = 'gym'
		  AND e.measure = 'reps'
		  AND w.started_at >= $2 AND w.started_at < $3
		  AND s.weight_kg > 0
		GROUP BY e.name
		ORDER BY MAX(s.weight_kg) DESC
		LIMIT 5
	`, userID, start, end)
	if err != nil {
		return nil, err
	}
	defer wRows.Close()

	var weightOps []WeightOpportunity
	for wRows.Next() {
		var name string
		var maxW float64
		if err := wRows.Scan(&name, &maxW); err != nil {
			return nil, err
		}
		weightOps = append(weightOps, WeightOpportunity{
			Exercise:   name,
			CurrentMax: maxW,
			Suggested:  nextTarget(maxW),
		})
	}
	if err := wRows.Err(); err != nil {
		return nil, err
	}

	// Filter weeks with no workouts
	filledWeeks := make([]ReportWeek, 0, len(weeks))
	for _, w := range weeks {
		if len(w.Workouts) > 0 {
			filledWeeks = append(filledWeeks, w)
		}
	}
	if filledWeeks == nil {
		filledWeeks = []ReportWeek{}
	}

	return &MonthlyReportData{
		Year:             year,
		Month:            month,
		TotalSessions:    len(pWorkouts),
		TotalDurationMin: totalDur,
		TotalVolumeKg:    math.Round(totalVol),
		Weeks:            filledWeeks,
		TopExercises:     topExercises,
		LeastExercises:   leastExercises,
		VolumeByDay:      volumeByDay,
		WeightOps:        weightOps,
	}, nil
}

// DeleteAllWorkouts menghapus semua sesi latihan pengguna.
func (db *DB) DeleteAllWorkouts(ctx context.Context, userID string) error {
	_, err := db.Exec(ctx, `DELETE FROM workouts WHERE user_id = $1::uuid`, userID)
	return err
}

func nextTarget(w float64) float64 {
	step := 2.5
	if w >= 100 {
		step = 5.0
	}
	return math.Ceil((w+0.001)/step) * step
}
