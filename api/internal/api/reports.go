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
	setColor(pdf, 17, 24, 39)
	pdf.Cell(contentW, 9, "Laporan Latihan Bulanan")
	pdf.Ln(9)
	pdf.SetFont("Helvetica", "", 10)
	setColor(pdf, 107, 114, 128)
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
		calStr = "–"
	}
	drawStatBox(pdf, pMargin+3*(boxW+gap), startY, boxW, "Total Kalori", calStr)
	pdf.SetY(startY + 20)
	pdf.Ln(5)

	// ---- Weekly volume chart ----
	weekVols, weekLabels := computeWeeklyVolumes(d)
	hasVol := false
	for _, v := range weekVols {
		if v > 0 {
			hasVol = true
			break
		}
	}
	if hasVol {
		sectionHeader(pdf, "Volume Latihan per Minggu")
		drawWeeklyBarChart(pdf, pMargin, pdf.GetY(), contentW, 35, weekVols, weekLabels)
		pdf.SetY(pdf.GetY() + 35 + 8) // chart + label space below
		pdf.Ln(2)
	}

	// ---- AI Insights ----
	if d.Insights != "" {
		sectionHeader(pdf, "Analisis AI")
		pdf.SetFont("Helvetica", "", 9)
		setColor(pdf, 55, 65, 81)
		pdf.MultiCell(contentW, 5, d.Insights, "", "L", false)
		pdf.Ln(4)
	}

	// ---- Two-column: exercise frequency + weight opportunities ----
	colW := (contentW - 6) / 2
	topY := pdf.GetY()

	// Left: semua latihan
	xLeft := pMargin
	xRight := pMargin + colW + 6
	pdf.SetXY(xLeft, topY)
	sectionHeaderAt(pdf, xLeft, colW, "Frekuensi Latihan")
	for i, e := range d.AllExercises {
		fill := i%2 == 0
		drawTwoColRow(pdf, xLeft, colW, e.Name, fmt.Sprintf("%dx", e.Count), fill)
	}
	leftEndY := pdf.GetY()

	// Right: peluang naik beban
	pdf.SetXY(xRight, topY)
	sectionHeaderAt(pdf, xRight, colW, "Peluang Naik Beban")
	for i, o := range d.WeightOps {
		fill := i%2 == 0
		drawTwoColRow(pdf, xRight, colW,
			o.Exercise,
			fmt.Sprintf("%s -> %s kg", fmtWeight(o.CurrentMax), fmtWeight(o.Suggested)),
			fill)
	}
	rightEndY := pdf.GetY()

	pdf.SetY(max(leftEndY, rightEndY))
	pdf.Ln(6)

	// ---- Weekly log ----
	sectionHeader(pdf, "Log Mingguan")
	for _, week := range d.Weeks {
		if len(week.Workouts) == 0 {
			continue
		}
		// Week header bar
		pdf.SetFillColor(229, 231, 235)
		setColor(pdf, 55, 65, 81)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetX(pMargin)
		pdf.CellFormat(contentW, 6,
			fmt.Sprintf("  Minggu %d  |  %d - %d %s", week.WeekNum, week.StartDay, week.EndDay, mName),
			"", 1, "L", true, 0, "")
		pdf.Ln(2)

		for _, w := range week.Workouts {
			// Workout header
			pdf.SetFont("Helvetica", "B", 9)
			setColor(pdf, 17, 24, 39)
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

func setColor(pdf *fpdf.Fpdf, r, g, b int) {
	pdf.SetTextColor(r, g, b)
}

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

func sectionHeaderAt(pdf *fpdf.Fpdf, x, w float64, title string) {
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(17, 24, 39)
	pdf.SetX(x)
	pdf.Cell(w, 5, title)
	pdf.Ln(5)
	pdf.SetDrawColor(229, 231, 235)
	pdf.Line(x, pdf.GetY(), x+w, pdf.GetY())
	pdf.Ln(3)
}

// drawTwoColRow renders one row in the two-column sections (exercise freq / weight ops).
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

// drawExerciseTable renders exercises as a bordered table.
func drawExerciseTable(pdf *fpdf.Fpdf, exercises []store.ReportExercise) {
	nameW := 60.0
	muscleW := 32.0
	setsW := contentW - nameW - muscleW
	rowH := 5.0

	// Header row
	pdf.SetFillColor(243, 244, 246)
	pdf.SetFont("Helvetica", "B", 7)
	pdf.SetTextColor(107, 114, 128)
	pdf.SetX(pMargin)
	pdf.CellFormat(nameW, rowH, "Latihan", "B", 0, "L", true, 0, "")
	pdf.CellFormat(muscleW, rowH, "Kelompok Otot", "B", 0, "L", true, 0, "")
	pdf.CellFormat(setsW, rowH, "Detail Set", "B", 1, "L", true, 0, "")

	// Data rows
	pdf.SetFont("Helvetica", "", 8)
	for i, ex := range exercises {
		setStr := sanitizeText(formatSets(ex))
		fill := i%2 == 1
		if fill {
			pdf.SetFillColor(249, 250, 251)
		}
		pdf.SetTextColor(17, 24, 39)
		pdf.SetX(pMargin)
		pdf.CellFormat(nameW, rowH, ex.Name, "B", 0, "L", fill, 0, "")
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(107, 114, 128)
		pdf.CellFormat(muscleW, rowH, ex.MuscleGroup, "B", 0, "L", fill, 0, "")
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(55, 65, 81)
		pdf.CellFormat(setsW, rowH, setStr, "B", 1, "L", fill, 0, "")
	}
	pdf.Ln(1)
}

// computeWeeklyVolumes aggregates DayVolume into per-week totals.
func computeWeeklyVolumes(d *store.MonthlyReportData) ([]float64, []string) {
	mName := monthNames[d.Month-1]
	vols := make([]float64, len(d.Weeks))
	labels := make([]string, len(d.Weeks))
	for i, w := range d.Weeks {
		labels[i] = fmt.Sprintf("Mgg %d\n%d-%d %s", w.WeekNum, w.StartDay, w.EndDay, mName[:3])
	}
	for _, dv := range d.VolumeByDay {
		t, _ := time.Parse("2006-01-02", dv.Date)
		day := t.Day()
		idx := (day - 1) / 7
		if idx >= len(vols) {
			idx = len(vols) - 1
		}
		vols[idx] += dv.VolumeKg
	}
	return vols, labels
}

// drawWeeklyBarChart draws a bar chart with one bar per week.
func drawWeeklyBarChart(pdf *fpdf.Fpdf, x, y, w, h float64, vols []float64, labels []string) {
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
	if maxVol == 0 {
		return
	}

	gap := 8.0
	barW := (w - float64(n-1)*gap) / float64(n)

	// Baseline
	pdf.SetDrawColor(229, 231, 235)
	pdf.Line(x, y+h, x+w, y+h)

	for i, v := range vols {
		bx := x + float64(i)*(barW+gap)

		if v > 0 {
			bh := (v / maxVol) * h

			// Bar
			pdf.SetFillColor(37, 99, 235)
			pdf.Rect(bx, y+h-bh, barW, bh, "F")

			// Volume label above bar
			volLabel := fmtVol(v)
			pdf.SetFont("Helvetica", "", 6)
			pdf.SetTextColor(107, 114, 128)
			pdf.SetXY(bx, y+h-bh-5)
			pdf.CellFormat(barW, 4, volLabel, "", 0, "C", false, 0, "")
		} else {
			// Empty bar placeholder (light gray)
			pdf.SetFillColor(229, 231, 235)
			pdf.Rect(bx, y+h-1, barW, 1, "F")
		}

		// Week label below baseline (two lines: "Mgg 1" and "1-7 Jan")
		parts := strings.SplitN(labels[i], "\n", 2)
		pdf.SetFont("Helvetica", "B", 7)
		pdf.SetTextColor(55, 65, 81)
		pdf.SetXY(bx, y+h+2)
		pdf.CellFormat(barW, 4, parts[0], "", 0, "C", false, 0, "")
		if len(parts) > 1 {
			pdf.SetFont("Helvetica", "", 6)
			pdf.SetTextColor(156, 163, 175)
			pdf.SetXY(bx, y+h+6)
			pdf.CellFormat(barW, 3, parts[1], "", 0, "C", false, 0, "")
		}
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
