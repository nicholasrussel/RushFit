package api

import (
	"bytes"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	fpdf "github.com/go-pdf/fpdf"
	"github.com/tripleboys27/rushfit/api/internal/store"
)

var monthNames = [12]string{
	"Januari", "Februari", "Maret", "April", "Mei", "Juni",
	"Juli", "Agustus", "September", "Oktober", "November", "Desember",
}

// GET /v1/reports/monthly/pdf?year=YYYY&month=M
func (s *Server) getMonthlyReportPDF(c *gin.Context) {
	year, month, ok := parseYearMonth(c)
	if !ok {
		return
	}

	uid := currentUser(c).ID
	data, err := s.db.GetMonthlyReportData(c.Request.Context(), uid, year, month)
	if err != nil {
		fail(c, err)
		return
	}

	if data.TotalSessions == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "tidak ada data latihan untuk bulan ini"})
		return
	}

	// Generate AI insights (best-effort; PDF tetap dibuat walau gagal)
	if prompt := buildInsightsPrompt(data); prompt != "" {
		if text, gerr := callGeminiText(c.Request.Context(), prompt, 800); gerr == nil {
			data.Insights = sanitizeText(strings.TrimSpace(text))
		}
	}

	buf, err := buildPDF(data)
	if err != nil {
		fail(c, err)
		return
	}

	mName := monthNames[month-1]
	filename := fmt.Sprintf("laporan-latihan-%s-%d.pdf", strings.ToLower(mName), year)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/pdf", buf.Bytes())
}

// GET /v1/reports/monthly/data?year=YYYY&month=M
func (s *Server) getMonthlyReportData(c *gin.Context) {
	year, month, ok := parseYearMonth(c)
	if !ok {
		return
	}
	uid := currentUser(c).ID
	data, err := s.db.GetMonthlyReportData(c.Request.Context(), uid, year, month)
	if err != nil {
		fail(c, err)
		return
	}
	if data.TotalSessions == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "tidak ada data latihan untuk bulan ini"})
		return
	}
	if prompt := buildInsightsPrompt(data); prompt != "" {
		if text, gerr := callGeminiText(c.Request.Context(), prompt, 800); gerr == nil {
			data.Insights = strings.TrimSpace(text)
		}
	}
	c.JSON(http.StatusOK, data)
}

// DELETE /v1/workouts — hapus semua sesi latihan pengguna
func (s *Server) deleteAllWorkouts(c *gin.Context) {
	uid := currentUser(c).ID
	if err := s.db.DeleteAllWorkouts(c.Request.Context(), uid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

// ---------- Helpers ----------

func parseYearMonth(c *gin.Context) (int, int, bool) {
	now := time.Now().UTC()
	year, _ := strconv.Atoi(c.DefaultQuery("year", strconv.Itoa(now.Year())))
	month, _ := strconv.Atoi(c.DefaultQuery("month", strconv.Itoa(int(now.Month()))))
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "year atau month tidak valid"})
		return 0, 0, false
	}
	return year, month, true
}

func buildInsightsPrompt(d *store.MonthlyReportData) string {
	if d.TotalSessions == 0 {
		return ""
	}
	mName := monthNames[d.Month-1]
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Kamu adalah pelatih kebugaran. Buat laporan singkat performa latihan pengguna bulan %s %d.\n\n", mName, d.Year))
	sb.WriteString(fmt.Sprintf("Data:\n- Total sesi: %d (rata-rata %.1f/minggu)\n",
		d.TotalSessions, float64(d.TotalSessions)/4.0))
	sb.WriteString(fmt.Sprintf("- Total durasi: %d menit\n", d.TotalDurationMin))
	if d.TotalCalories > 0 {
		sb.WriteString(fmt.Sprintf("- Total kalori: %.0f kkal\n", d.TotalCalories))
	}
	if d.TotalVolumeKg > 0 {
		sb.WriteString(fmt.Sprintf("- Total volume: %.0f kg\n", d.TotalVolumeKg))
	}
	if len(d.AllExercises) > 0 {
		top := d.AllExercises
		if len(top) > 5 {
			top = top[:5]
		}
		parts := make([]string, 0, len(top))
		for _, e := range top {
			parts = append(parts, fmt.Sprintf("%s (%dx)", e.Name, e.Count))
		}
		sb.WriteString("- Latihan terbanyak: " + strings.Join(parts, ", ") + "\n")
	}
	if len(d.AllExercises) > 5 {
		last := d.AllExercises[len(d.AllExercises)-3:]
		if len(d.AllExercises)-3 < 5 {
			last = d.AllExercises[5:]
		}
		parts := make([]string, 0, len(last))
		for _, e := range last {
			parts = append(parts, fmt.Sprintf("%s (%dx)", e.Name, e.Count))
		}
		sb.WriteString("- Latihan paling jarang: " + strings.Join(parts, ", ") + "\n")
	}
	if len(d.WeightOps) > 0 {
		top := d.WeightOps
		if len(top) > 5 {
			top = top[:5]
		}
		parts := make([]string, 0, len(top))
		for _, o := range top {
			parts = append(parts, fmt.Sprintf("%s (%.1f -> %.1f kg)", o.Exercise, o.CurrentMax, o.Suggested))
		}
		sb.WriteString("- Potensi naik beban: " + strings.Join(parts, ", ") + "\n")
	}
	sb.WriteString("\nTulis 2-3 paragraf ringkas dalam Bahasa Indonesia: (1) ringkasan pencapaian, (2) analisis pola latihan, (3) rekomendasi bulan depan. Gunakan hanya huruf dan tanda baca biasa, tanpa tanda bintang, poin, atau format lain.")
	return sb.String()
}

// sanitizeText removes non-Latin-1 characters for PDF compatibility.
func sanitizeText(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r < 256 {
			sb.WriteRune(r)
		} else if unicode.IsSpace(r) {
			sb.WriteRune(' ')
		} else {
			sb.WriteRune('?')
		}
	}
	return sb.String()
}

// ---------- PDF builder ----------

const (
	pMargin  = 15.0
	pageW    = 210.0
	contentW = pageW - 2*pMargin
)

func buildPDF(d *store.MonthlyReportData) (*bytes.Buffer, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pMargin, pMargin, pMargin)
	pdf.SetAutoPageBreak(true, pMargin)
	pdf.AddPage()

	mName := monthNames[d.Month-1]

	// ---- Title ----
	pdf.SetFont("Helvetica", "B", 18)
	pdf.SetTextColor(17, 24, 39)
	pdf.Cell(contentW, 9, "Laporan Latihan Bulanan")
	pdf.Ln(9)
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(107, 114, 128)
	pdf.Cell(contentW, 6, fmt.Sprintf("%s %d  |  RushFit", mName, d.Year))
	pdf.Ln(10)

	// ---- Summary stats (4 boxes) ----
	gap := 4.0
	boxW := (contentW - 3*gap) / 4
	startY := pdf.GetY()
	drawStatBox(pdf, pMargin, startY, boxW, "Total Sesi", fmt.Sprintf("%d", d.TotalSessions))
	drawStatBox(pdf, pMargin+boxW+gap, startY, boxW, "Total Durasi", fmt.Sprintf("%d mnt", d.TotalDurationMin))
	volStr := fmt.Sprintf("%.1f ton", d.TotalVolumeKg/1000)
	if d.TotalVolumeKg < 1000 {
		volStr = fmt.Sprintf("%.0f kg", d.TotalVolumeKg)
	}
	drawStatBox(pdf, pMargin+2*(boxW+gap), startY, boxW, "Total Volume", volStr)
	calStr := fmt.Sprintf("%.0f kkal", d.TotalCalories)
	if d.TotalCalories == 0 {
		calStr = "-"
	}
	drawStatBox(pdf, pMargin+3*(boxW+gap), startY, boxW, "Total Kalori", calStr)
	pdf.SetY(startY + 20)
	pdf.Ln(5)

	// ---- Volume charts: 1 mini chart per week, 2 per row ----
	if len(d.VolumeByDay) > 0 {
		sectionHeader(pdf, "Volume Latihan per Hari")

		dayVolMap := map[string]float64{}
		for _, dv := range d.VolumeByDay {
			dayVolMap[dv.Date] = dv.VolumeKg
		}

		const chartsPerRow = 2
		chartW := (contentW - float64(chartsPerRow-1)*6) / float64(chartsPerRow)
		const chartTitleH = 6.0
		const chartH = 28.0
		const labelH = 7.0 // space for day labels below chart
		const rowTotalH = chartTitleH + chartH + labelH + 3

		for i := 0; i < len(d.Weeks); i += chartsPerRow {
			rowStartY := pdf.GetY()
			// Check page break before drawing the row
			if rowStartY+rowTotalH > 282 {
				pdf.AddPage()
				rowStartY = pMargin
				pdf.SetY(rowStartY)
			}

			for col := 0; col < chartsPerRow && i+col < len(d.Weeks); col++ {
				week := d.Weeks[i+col]
				cx := pMargin + float64(col)*(chartW+6)

				// Chart title
				pdf.SetFont("Helvetica", "B", 8)
				pdf.SetTextColor(55, 65, 81)
				pdf.SetXY(cx, rowStartY)
				pdf.CellFormat(chartW, chartTitleH,
					fmt.Sprintf("Minggu %d  (%d-%d %s)", week.WeekNum, week.StartDay, week.EndDay, mName),
					"", 0, "L", false, 0, "")

				// Build daily volumes for this week
				numDays := week.EndDay - week.StartDay + 1
				dayVols := make([]float64, numDays)
				dayLabels := make([]string, numDays)
				for j := 0; j < numDays; j++ {
					day := week.StartDay + j
					date := fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, day)
					dayVols[j] = dayVolMap[date]
					dayLabels[j] = fmt.Sprintf("%d", day)
				}

				drawDailyBarChart(pdf, cx, rowStartY+chartTitleH, chartW, chartH, dayVols, dayLabels)
			}

			pdf.SetY(rowStartY + rowTotalH)
		}
		pdf.Ln(4)
	}

	// ---- AI Insights ----
	if d.Insights != "" {
		sectionHeader(pdf, "Analisis AI")
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(55, 65, 81)
		pdf.MultiCell(contentW, 5, d.Insights, "", "J", false)
		pdf.Ln(4)
	}

	// ---- Exercise frequency ----
	sectionHeader(pdf, "Frekuensi Latihan")
	for i, e := range d.AllExercises {
		fill := i%2 == 0
		drawTwoColRow(pdf, pMargin, contentW, e.Name, fmt.Sprintf("%dx", e.Count), fill)
	}
	pdf.Ln(6)

	// ---- Weight opportunities ----
	if len(d.WeightOps) > 0 {
		sectionHeader(pdf, "Peluang Naik Beban")
		for i, o := range d.WeightOps {
			fill := i%2 == 0
			drawTwoColRow(pdf, pMargin, contentW,
				o.Exercise,
				fmt.Sprintf("%s -> %s kg", fmtWeight(o.CurrentMax), fmtWeight(o.Suggested)),
				fill)
		}
		pdf.Ln(6)
	}

	// ---- Weekly log ----
	sectionHeader(pdf, "Log Mingguan")
	for _, week := range d.Weeks {
		if len(week.Workouts) == 0 {
			continue
		}
		// Week header bar
		pdf.SetFillColor(229, 231, 235)
		pdf.SetTextColor(55, 65, 81)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetX(pMargin)
		pdf.CellFormat(contentW, 6,
			fmt.Sprintf("  Minggu %d  |  %d - %d %s", week.WeekNum, week.StartDay, week.EndDay, mName),
			"", 1, "L", true, 0, "")
		pdf.Ln(2)

		for _, w := range week.Workouts {
			// Workout header
			pdf.SetFont("Helvetica", "B", 9)
			pdf.SetTextColor(17, 24, 39)
			durStr := ""
			if w.DurationMin > 0 {
				durStr = fmt.Sprintf("  |  %d mnt", w.DurationMin)
			}
			calStr := ""
			if w.CaloriesEst > 0 {
				calStr = fmt.Sprintf("  |  %.0f kkal", w.CaloriesEst)
			}
			kindLabel := map[string]string{"gym": "Gym", "bodyweight": "Bodyweight", "mixed": "Gym+BW"}[w.Kind]
			day := w.Date[8:]
			pdf.SetX(pMargin + 2)
			pdf.Cell(contentW-2, 5,
				fmt.Sprintf("%s, %s %s  |  %s%s%s", w.Weekday, day, mName, kindLabel, durStr, calStr))
			pdf.Ln(5)

			if len(w.Exercises) > 0 {
				drawExerciseTable(pdf, w.Exercises)
			}
			pdf.Ln(3)
		}
		pdf.Ln(2)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return &buf, nil
}

// ---------- PDF helper functions ----------

func drawStatBox(pdf *fpdf.Fpdf, x, y, w float64, label, value string) {
	pdf.SetDrawColor(229, 231, 235)
	pdf.SetFillColor(249, 250, 251)
	pdf.Rect(x, y, w, 18, "FD")
	pdf.SetFont("Helvetica", "", 7)
	pdf.SetTextColor(107, 114, 128)
	pdf.SetXY(x+2, y+2)
	pdf.Cell(w-4, 4, label)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.SetTextColor(17, 24, 39)
	pdf.SetXY(x+2, y+7)
	pdf.Cell(w-4, 8, value)
}

func sectionHeader(pdf *fpdf.Fpdf, title string) {
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(17, 24, 39)
	pdf.SetX(pMargin)
	pdf.Cell(contentW, 5, title)
	pdf.Ln(5)
	pdf.SetDrawColor(229, 231, 235)
	pdf.Line(pMargin, pdf.GetY(), pMargin+contentW, pdf.GetY())
	pdf.Ln(3)
}

func drawTwoColRow(pdf *fpdf.Fpdf, x, w float64, left, right string, fill bool) {
	leftW := w * 0.63
	rightW := w * 0.37
	if fill {
		pdf.SetFillColor(249, 250, 251)
	}
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(55, 65, 81)
	pdf.SetX(x)
	pdf.CellFormat(leftW, 5, left, "", 0, "L", fill, 0, "")
	pdf.SetFont("Helvetica", "B", 8)
	pdf.CellFormat(rightW, 5, right, "", 1, "R", fill, 0, "")
}

// drawExerciseTable renders exercises as a table where each set is its own row.
// Structure: exercise name header row → column header row → one row per set.
func drawExerciseTable(pdf *fpdf.Fpdf, exercises []store.ReportExercise) {
	const (
		setColW    = 15.0
		repColW    = 55.0
		weightColW = contentW - setColW - repColW // 110mm
		rowH       = 5.0
	)

	for _, ex := range exercises {
		// Exercise name header (full-width, light blue background)
		pdf.SetFillColor(219, 234, 254) // blue-100
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetTextColor(30, 58, 138) // blue-900
		pdf.SetX(pMargin)
		label := ex.Name
		if ex.MuscleGroup != "" {
			label += "  (" + ex.MuscleGroup + ")"
		}
		pdf.CellFormat(contentW, rowH, "  "+label, "B", 1, "L", true, 0, "")

		// Column header row
		pdf.SetFillColor(243, 244, 246)
		pdf.SetFont("Helvetica", "B", 7)
		pdf.SetTextColor(107, 114, 128)
		pdf.SetX(pMargin)
		pdf.CellFormat(setColW, rowH-1, "Set", "B", 0, "C", true, 0, "")
		pdf.CellFormat(repColW, rowH-1, "Repetisi / Waktu", "B", 0, "L", true, 0, "")
		pdf.CellFormat(weightColW, rowH-1, "Beban", "B", 1, "L", true, 0, "")

		// One row per set
		pdf.SetFont("Helvetica", "", 8)
		for i, s := range ex.Sets {
			fill := i%2 == 1
			if fill {
				pdf.SetFillColor(249, 250, 251)
			}
			pdf.SetTextColor(17, 24, 39)
			pdf.SetX(pMargin)

			// Set number
			pdf.CellFormat(setColW, rowH, fmt.Sprintf("%d", i+1), "B", 0, "C", fill, 0, "")

			// Reps or seconds
			var repStr string
			if s.Measure == "seconds" {
				repStr = fmt.Sprintf("%d detik", s.Reps)
			} else {
				repStr = fmt.Sprintf("%d rep", s.Reps)
			}
			pdf.CellFormat(repColW, rowH, repStr, "B", 0, "L", fill, 0, "")

			// Beban
			var weightStr string
			if ex.Kind == "gym" && s.WeightKg > 0 {
				weightStr = fmtWeight(s.WeightKg) + " kg"
			} else if s.ExtraWeightKg != nil && *s.ExtraWeightKg > 0 {
				weightStr = "+" + fmtWeight(*s.ExtraWeightKg) + " kg (ekstra)"
			}
			pdf.CellFormat(weightColW, rowH, weightStr, "B", 1, "L", fill, 0, "")
		}
		pdf.Ln(1)
	}
}

// drawDailyBarChart draws a bar chart showing volume for each day in a week.
// Days with no workout get a dimmed label; days with workout get a blue bar.
func drawDailyBarChart(pdf *fpdf.Fpdf, x, y, w, h float64, vols []float64, labels []string) {
	n := len(vols)
	if n == 0 {
		return
	}
	maxVol := 0.0
	for _, v := range vols {
		if v > maxVol {
			maxVol = v
		}
	}

	slotW := w / float64(n)
	barW := slotW * 0.6

	// Baseline
	pdf.SetDrawColor(229, 231, 235)
	pdf.Line(x, y+h, x+w, y+h)

	for i, v := range vols {
		bx := x + float64(i)*slotW + (slotW-barW)/2

		if v > 0 && maxVol > 0 {
			bh := (v / maxVol) * h

			// Bar
			pdf.SetFillColor(37, 99, 235)
			pdf.Rect(bx, y+h-bh, barW, bh, "F")

			// Volume label above bar
			pdf.SetFont("Helvetica", "", 5)
			pdf.SetTextColor(107, 114, 128)
			pdf.SetXY(bx, y+h-bh-4)
			pdf.CellFormat(barW, 3, fmtVol(v), "", 0, "C", false, 0, "")
		}

		// Day label below baseline
		if v > 0 {
			pdf.SetFont("Helvetica", "B", 6)
			pdf.SetTextColor(55, 65, 81)
		} else {
			pdf.SetFont("Helvetica", "", 6)
			pdf.SetTextColor(200, 200, 200)
		}
		pdf.SetXY(bx, y+h+1)
		pdf.CellFormat(barW, 4, labels[i], "", 0, "C", false, 0, "")
	}
}

func fmtVol(kg float64) string {
	if kg >= 1000 {
		return fmt.Sprintf("%.1ft", kg/1000)
	}
	return fmt.Sprintf("%.0fkg", kg)
}

func formatSets(ex store.ReportExercise) string {
	type group struct {
		reps    int
		weight  float64
		extra   *float64
		measure string
		count   int
	}

	var groups []group
	for _, s := range ex.Sets {
		if len(groups) > 0 {
			last := &groups[len(groups)-1]
			sameExtra := (last.extra == nil && s.ExtraWeightKg == nil) ||
				(last.extra != nil && s.ExtraWeightKg != nil && *last.extra == *s.ExtraWeightKg)
			if last.reps == s.Reps && last.weight == s.WeightKg && sameExtra && last.measure == s.Measure {
				last.count++
				continue
			}
		}
		g := group{reps: s.Reps, weight: s.WeightKg, extra: s.ExtraWeightKg, measure: s.Measure, count: 1}
		groups = append(groups, g)
	}

	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		prefix := ""
		if g.count > 1 {
			prefix = fmt.Sprintf("%d*", g.count)
		}
		if g.measure == "seconds" {
			parts = append(parts, fmt.Sprintf("%s%d det", prefix, g.reps))
			continue
		}
		if ex.Kind == "gym" {
			if g.weight > 0 {
				parts = append(parts, fmt.Sprintf("%s%drep x %skg", prefix, g.reps, fmtWeight(g.weight)))
			} else {
				parts = append(parts, fmt.Sprintf("%s%drep", prefix, g.reps))
			}
		} else {
			if g.extra != nil && *g.extra > 0 {
				parts = append(parts, fmt.Sprintf("%s%drep (+%skg)", prefix, g.reps, fmtWeight(*g.extra)))
			} else {
				parts = append(parts, fmt.Sprintf("%s%drep", prefix, g.reps))
			}
		}
	}
	return strings.Join(parts, ", ")
}

func fmtWeight(kg float64) string {
	if kg == math.Trunc(kg) {
		return fmt.Sprintf("%.0f", kg)
	}
	return fmt.Sprintf("%.1f", kg)
}
