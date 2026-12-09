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

	// Generate AI insights
	insights, err := buildInsightsPrompt(data)
	if err == nil {
		text, gerr := callGeminiText(c.Request.Context(), insights, 800)
		if gerr == nil {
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

func buildInsightsPrompt(d *store.MonthlyReportData) (string, error) {
	if d.TotalSessions == 0 {
		return "", fmt.Errorf("no data")
	}
	mName := monthNames[d.Month-1]
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Kamu adalah pelatih kebugaran. Buat laporan singkat performa latihan pengguna bulan %s %d.\n\n", mName, d.Year))
	sb.WriteString(fmt.Sprintf("Data:\n- Total sesi: %d (rata-rata %.1f/minggu)\n",
		d.TotalSessions, float64(d.TotalSessions)/4.0))
	sb.WriteString(fmt.Sprintf("- Total durasi: %d menit\n", d.TotalDurationMin))
	if d.TotalVolumeKg > 0 {
		sb.WriteString(fmt.Sprintf("- Total volume: %.0f kg\n", d.TotalVolumeKg))
	}
	if len(d.TopExercises) > 0 {
		sb.WriteString("- Latihan terbanyak: ")
		parts := make([]string, 0, len(d.TopExercises))
		for _, e := range d.TopExercises {
			parts = append(parts, fmt.Sprintf("%s (%dx)", e.Name, e.Count))
		}
		sb.WriteString(strings.Join(parts, ", ") + "\n")
	}
	if len(d.LeastExercises) > 0 {
		sb.WriteString("- Latihan paling jarang: ")
		parts := make([]string, 0, len(d.LeastExercises))
		for _, e := range d.LeastExercises {
			parts = append(parts, fmt.Sprintf("%s (%dx)", e.Name, e.Count))
		}
		sb.WriteString(strings.Join(parts, ", ") + "\n")
	}
	if len(d.WeightOps) > 0 {
		sb.WriteString("- Potensi naik beban: ")
		parts := make([]string, 0, len(d.WeightOps))
		for _, o := range d.WeightOps {
			parts = append(parts, fmt.Sprintf("%s (%.1f -> %.1f kg)", o.Exercise, o.CurrentMax, o.Suggested))
		}
		sb.WriteString(strings.Join(parts, ", ") + "\n")
	}
	sb.WriteString("\nTulis 2-3 paragraf ringkas dalam Bahasa Indonesia: (1) ringkasan pencapaian, (2) analisis pola latihan, (3) rekomendasi bulan depan. Gunakan hanya huruf dan tanda baca biasa, tanpa tanda bintang, poin, atau format lain.")
	return sb.String(), nil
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
	pageH    = 297.0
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

	// ---- Summary stats (3 boxes) ----
	boxW := (contentW - 8) / 3
	drawStatBox(pdf, pMargin, pdf.GetY(), boxW, "Total Sesi", fmt.Sprintf("%d", d.TotalSessions))
	drawStatBox(pdf, pMargin+boxW+4, pdf.GetY(), boxW, "Total Durasi", fmt.Sprintf("%d mnt", d.TotalDurationMin))
	volStr := fmt.Sprintf("%.1f ton", d.TotalVolumeKg/1000)
	if d.TotalVolumeKg < 1000 {
		volStr = fmt.Sprintf("%.0f kg", d.TotalVolumeKg)
	}
	drawStatBox(pdf, pMargin+2*(boxW+4), pdf.GetY(), boxW, "Total Volume", volStr)
	pdf.SetY(pdf.GetY() + 20)
	pdf.Ln(4)

	// ---- Volume chart ----
	if len(d.VolumeByDay) > 0 {
		sectionHeader(pdf, "Intensitas Latihan (Volume per Hari)")
		drawBarChart(pdf, pMargin, pdf.GetY(), contentW, 28, d.VolumeByDay)
		pdf.SetY(pdf.GetY() + 28)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(156, 163, 175)
		pdf.Cell(contentW, 4, "Volume (kg) = beban x repetisi untuk latihan gym")
		pdf.Ln(8)
	}

	// ---- AI Insights ----
	if d.Insights != "" {
		sectionHeader(pdf, "Analisis AI")
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(55, 65, 81)
		pdf.MultiCell(contentW, 5, d.Insights, "", "L", false)
		pdf.Ln(4)
	}

	// ---- Two-column: exercise stats + weight opportunities ----
	colW := (contentW - 6) / 2
	topY := pdf.GetY()

	// Left: top exercises
	pdf.SetXY(pMargin, topY)
	sectionHeaderAt(pdf, pMargin, colW, "Latihan Terbanyak")
	for _, e := range d.TopExercises {
		drawTableRow(pdf, pMargin, colW, e.Name, fmt.Sprintf("%dx", e.Count))
	}
	leftEndY := pdf.GetY()

	// Right: weight opportunities
	pdf.SetXY(pMargin+colW+6, topY)
	sectionHeaderAt(pdf, pMargin+colW+6, colW, "Peluang Naik Beban")
	for _, o := range d.WeightOps {
		drawTableRow(pdf, pMargin+colW+6, colW,
			o.Exercise,
			fmt.Sprintf("%s -> %s kg", fmtWeight(o.CurrentMax), fmtWeight(o.Suggested)))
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
		pdf.SetFillColor(243, 244, 246)
		pdf.SetTextColor(55, 65, 81)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetX(pMargin)
		pdf.CellFormat(contentW, 6,
			fmt.Sprintf("  Minggu %d  |  %d - %d %s", week.WeekNum, week.StartDay, week.EndDay, mName),
			"", 1, "L", true, 0, "")
		pdf.Ln(1)

		for _, w := range week.Workouts {
			// Workout header
			pdf.SetFont("Helvetica", "B", 9)
			pdf.SetTextColor(17, 24, 39)
			durStr := ""
			if w.DurationMin > 0 {
				durStr = fmt.Sprintf("  |  %d mnt", w.DurationMin)
			}
			kindLabel := map[string]string{"gym": "Gym", "bodyweight": "Bodyweight", "mixed": "Gym+BW"}[w.Kind]
			day := w.Date[8:]
			pdf.SetX(pMargin + 2)
			pdf.Cell(contentW-2, 5, fmt.Sprintf("%s, %s %s  |  %s%s", w.Weekday, day, mName, kindLabel, durStr))
			pdf.Ln(5)

			for _, ex := range w.Exercises {
				sets := formatSets(ex)
				line := fmt.Sprintf("    %s (%s): %s", ex.Name, ex.MuscleGroup, sets)
				pdf.SetFont("Helvetica", "", 8)
				pdf.SetTextColor(75, 85, 99)
				pdf.SetX(pMargin + 4)
				pdf.MultiCell(contentW-4, 4, sanitizeText(line), "", "L", false)
			}
			pdf.Ln(1)
		}
		pdf.Ln(2)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return &buf, nil
}

// drawStatBox draws a labeled stat box at (x, y) with the current PDF Y kept for the row.
func drawStatBox(pdf *fpdf.Fpdf, x, y, w float64, label, value string) {
	pdf.SetDrawColor(229, 231, 235)
	pdf.SetFillColor(249, 250, 251)
	pdf.Rect(x, y, w, 18, "FD")
	pdf.SetFont("Helvetica", "", 7)
	pdf.SetTextColor(107, 114, 128)
	pdf.SetXY(x+2, y+2)
	pdf.Cell(w-4, 4, label)
	pdf.SetFont("Helvetica", "B", 13)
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

func drawTableRow(pdf *fpdf.Fpdf, x, w float64, left, right string) {
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(55, 65, 81)
	leftW := w * 0.65
	rightW := w * 0.35
	pdf.SetX(x)
	pdf.Cell(leftW, 5, left)
	pdf.SetFont("Helvetica", "B", 8)
	pdf.SetX(x + leftW)
	pdf.Cell(rightW, 5, right)
	pdf.Ln(5)
}

func drawBarChart(pdf *fpdf.Fpdf, x, y, w, h float64, data []store.DayVolume) {
	if len(data) == 0 {
		return
	}
	maxVol := 0.0
	for _, d := range data {
		if d.VolumeKg > maxVol {
			maxVol = d.VolumeKg
		}
	}
	if maxVol == 0 {
		return
	}

	n := float64(len(data))
	barW := (w - (n-1)*1.5) / n
	if barW < 1 {
		barW = 1
	}

	// Draw baseline
	pdf.SetDrawColor(229, 231, 235)
	pdf.Line(x, y+h, x+w, y+h)

	// Draw bars
	pdf.SetFillColor(37, 99, 235)
	for i, d := range data {
		if d.VolumeKg == 0 {
			continue
		}
		bh := (d.VolumeKg / maxVol) * h
		bx := x + float64(i)*(barW+1.5)
		pdf.Rect(bx, y+h-bh, barW, bh, "F")
	}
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
