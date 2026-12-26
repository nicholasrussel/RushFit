import { Suspense } from "react";
import { redirect } from "next/navigation";
import Link from "next/link";
import { PageHeader } from "@/components/ui/page-header";
import { BottomNav } from "@/components/ui/bottom-nav";
import { goFetch } from "@/lib/go-api";
import { currentEmail } from "@/lib/session";

export const instant = false;

// ---------- Types ----------

type ReportSet = {
  weight_kg: number;
  reps: number;
  measure: string;
  extra_weight_kg?: number;
};
type ReportExercise = {
  name: string;
  muscle_group: string;
  kind: string;
  sets: ReportSet[];
};
type ReportWorkout = {
  id: string;
  date: string;
  weekday: string;
  kind: string;
  duration_min: number;
  calories_est: number;
  exercises: ReportExercise[];
};
type ReportWeek = {
  week_num: number;
  start_day: number;
  end_day: number;
  workouts: ReportWorkout[];
};
type DayVolume = { date: string; volume_kg: number };
type ExerciseStat = { name: string; count: number };
type WeightOpportunity = { exercise: string; current_max: number; suggested: number };

type InsightData = {
  year: number;
  month: number;
  total_sessions: number;
  total_duration_min: number;
  total_volume_kg: number;
  total_calories: number;
  weeks: ReportWeek[];
  all_exercises: ExerciseStat[];
  volume_by_day: DayVolume[];
  weight_opportunities: WeightOpportunity[];
  insights: string;
};

// ---------- Helpers ----------

const MONTHS = [
  "Januari","Februari","Maret","April","Mei","Juni",
  "Juli","Agustus","September","Oktober","November","Desember",
];
const KIND_LABEL: Record<string, string> = { gym: "Gym", bodyweight: "Bodyweight", mixed: "Gym+BW" };

function fmtWeight(kg: number): string {
  return kg === Math.trunc(kg) ? String(kg) : kg.toFixed(1);
}

function fmtVol(kg: number): string {
  if (kg >= 1000) return `${(kg / 1000).toFixed(1)}t`;
  return `${Math.round(kg)}kg`;
}

function prevMonth(y: number, m: number) {
  return m === 1 ? { year: y - 1, month: 12 } : { year: y, month: m - 1 };
}
function nextMonth(y: number, m: number) {
  return m === 12 ? { year: y + 1, month: 1 } : { year: y, month: m + 1 };
}

// ---------- Bar chart (SVG) ----------

function WeekBarChart({
  startDay, endDay, year, month, volumeByDay,
}: {
  startDay: number; endDay: number; year: number; month: number;
  volumeByDay: DayVolume[];
}) {
  const dayVolMap = new Map(volumeByDay.map((d) => [d.date, d.volume_kg]));
  const numDays = endDay - startDay + 1;
  const vols = Array.from({ length: numDays }, (_, i) => {
    const day = startDay + i;
    const date = `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
    return dayVolMap.get(date) ?? 0;
  });
  const maxVol = Math.max(...vols, 1);

  const slotW = 20;
  const barW = 12;
  const chartH = 44;
  const totalH = 58;
  const totalW = numDays * slotW;

  return (
    <svg viewBox={`0 0 ${totalW} ${totalH}`} className="w-full h-14" aria-hidden>
      <line x1={0} y1={chartH} x2={totalW} y2={chartH} stroke="#e5e7eb" strokeWidth={0.5} />
      {vols.map((v, i) => {
        const bh = Math.max((v / maxVol) * chartH, v > 0 ? 2 : 0);
        const bx = i * slotW + (slotW - barW) / 2;
        const hasVol = v > 0;
        return (
          <g key={i}>
            {hasVol && (
              <rect
                x={bx} y={chartH - bh}
                width={barW} height={bh}
                rx={1.5} fill="#2563eb"
              />
            )}
            {hasVol && (
              <text
                x={bx + barW / 2} y={chartH - bh - 2}
                textAnchor="middle" fontSize={5} fill="#6b7280"
              >
                {fmtVol(v)}
              </text>
            )}
            <text
              x={bx + barW / 2} y={totalH - 1}
              textAnchor="middle" fontSize={6}
              fill={hasVol ? "#374151" : "#d1d5db"}
            >
              {startDay + i}
            </text>
          </g>
        );
      })}
    </svg>
  );
}

// ---------- Exercise detail ----------

function ExerciseRows({ ex }: { ex: ReportExercise }) {
  return (
    <div className="mb-2 last:mb-0">
      <div className="bg-blue-50 dark:bg-blue-950/40 px-3 py-1.5 rounded-t">
        <p className="text-xs font-semibold text-blue-800 dark:text-blue-300">
          {ex.name}
          {ex.muscle_group && (
            <span className="font-normal opacity-70"> ({ex.muscle_group})</span>
          )}
        </p>
      </div>
      <div className="border border-t-0 border-line rounded-b overflow-hidden">
        <div className="grid grid-cols-3 bg-paper/60 px-2 py-1">
          <span className="text-[10px] text-muted text-center">Set</span>
          <span className="text-[10px] text-muted">Rep / Waktu</span>
          <span className="text-[10px] text-muted">Beban</span>
        </div>
        {ex.sets.map((s, i) => {
          const repStr = s.measure === "seconds" ? `${s.reps} detik` : `${s.reps} rep`;
          let weightStr = "";
          if (ex.kind === "gym" && s.weight_kg > 0) {
            weightStr = `${fmtWeight(s.weight_kg)} kg`;
          } else if (s.extra_weight_kg && s.extra_weight_kg > 0) {
            weightStr = `+${fmtWeight(s.extra_weight_kg)} kg`;
          }
          return (
            <div
              key={i}
              className={`grid grid-cols-3 px-2 py-1 ${i % 2 === 1 ? "bg-paper/40" : ""}`}
            >
              <span className="text-xs text-muted text-center">{i + 1}</span>
              <span className="text-xs text-ink">{repStr}</span>
              <span className="text-xs text-ink">{weightStr || "—"}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

// ---------- Main content ----------

async function InsightContent({
  email, year, month,
}: {
  email: string; year: number; month: number;
}) {
  let data: InsightData | null = null;
  let errorMsg = "";

  try {
    const res = await goFetch(
      `/v1/reports/monthly/data?year=${year}&month=${month}`,
      email,
    );
    if (res.status === 404) {
      errorMsg = "Belum ada data latihan untuk bulan ini.";
    } else if (!res.ok) {
      errorMsg = "Gagal memuat data.";
    } else {
      data = await res.json();
    }
  } catch {
    errorMsg = "Server belum bisa dihubungi.";
  }

  if (errorMsg || !data) {
    return (
      <div className="py-16 text-center space-y-1">
        <p className="text-sm font-medium text-ink">{errorMsg || "Data tidak tersedia"}</p>
        <p className="text-xs text-muted">Coba bulan lain atau catat sesi latihan terlebih dahulu.</p>
      </div>
    );
  }

  const mName = MONTHS[data.month - 1];
  const volStr =
    data.total_volume_kg >= 1000
      ? `${(data.total_volume_kg / 1000).toFixed(1)} ton`
      : `${Math.round(data.total_volume_kg)} kg`;

  return (
    <div className="space-y-5">
      {/* Stat cards */}
      <div className="grid grid-cols-2 gap-3">
        {[
          { label: "Total Sesi", value: `${data.total_sessions}` },
          { label: "Total Durasi", value: `${data.total_duration_min} mnt` },
          { label: "Total Volume", value: volStr },
          {
            label: "Total Kalori",
            value: data.total_calories > 0 ? `${Math.round(data.total_calories)} kkal` : "—",
          },
        ].map((s) => (
          <div key={s.label} className="rounded-2xl border border-line bg-card px-4 py-3">
            <p className="text-xs text-muted">{s.label}</p>
            <p className="text-lg font-semibold text-ink mt-0.5">{s.value}</p>
          </div>
        ))}
      </div>

      {/* AI Insights */}
      {data.insights && (
        <div className="rounded-2xl border border-line bg-card px-4 py-4 space-y-2">
          <p className="text-xs font-semibold uppercase tracking-wide text-muted">Analisis AI</p>
          <p className="text-sm text-ink leading-relaxed whitespace-pre-line">{data.insights}</p>
        </div>
      )}

      {/* Volume charts */}
      {data.weeks.length > 0 && (
        <div className="space-y-3">
          <p className="text-xs font-semibold uppercase tracking-wide text-muted">
            Volume per Hari
          </p>
          <div className="grid grid-cols-2 gap-3">
            {data.weeks.map((w) => (
              <div key={w.week_num} className="rounded-2xl border border-line bg-card px-3 py-3">
                <p className="text-xs font-medium text-muted mb-2">
                  Minggu {w.week_num} ({w.start_day}–{w.end_day} {mName})
                </p>
                <WeekBarChart
                  startDay={w.start_day}
                  endDay={w.end_day}
                  year={data.year}
                  month={data.month}
                  volumeByDay={data.volume_by_day}
                />
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Frekuensi latihan */}
      {data.all_exercises?.length > 0 && (
        <div className="rounded-2xl border border-line bg-card overflow-hidden">
          <div className="px-4 py-3 border-b border-line">
            <p className="text-xs font-semibold uppercase tracking-wide text-muted">
              Frekuensi Latihan
            </p>
          </div>
          {data.all_exercises.map((e, i) => (
            <div
              key={e.name}
              className={`flex justify-between px-4 py-2 ${i % 2 === 1 ? "bg-paper/60" : ""}`}
            >
              <span className="text-sm text-ink">{e.name}</span>
              <span className="text-sm font-medium text-muted">{e.count}×</span>
            </div>
          ))}
        </div>
      )}

      {/* Peluang naik beban */}
      {data.weight_opportunities?.length > 0 && (
        <div className="rounded-2xl border border-line bg-card overflow-hidden">
          <div className="px-4 py-3 border-b border-line">
            <p className="text-xs font-semibold uppercase tracking-wide text-muted">
              Peluang Naik Beban
            </p>
          </div>
          {data.weight_opportunities.map((o, i) => (
            <div
              key={o.exercise}
              className={`flex justify-between items-center px-4 py-2 ${i % 2 === 1 ? "bg-paper/60" : ""}`}
            >
              <span className="text-sm text-ink">{o.exercise}</span>
              <span className="text-sm font-medium text-muted shrink-0 ml-2">
                {fmtWeight(o.current_max)} → {fmtWeight(o.suggested)} kg
              </span>
            </div>
          ))}
        </div>
      )}

      {/* Log mingguan */}
      {data.weeks.length > 0 && (
        <div className="space-y-3">
          <p className="text-xs font-semibold uppercase tracking-wide text-muted">Log Mingguan</p>
          {data.weeks.map((w) => (
            <div key={w.week_num} className="space-y-2">
              <div className="rounded-lg bg-line/40 px-3 py-1.5">
                <p className="text-xs font-semibold text-muted">
                  Minggu {w.week_num} — {w.start_day}–{w.end_day} {mName}
                </p>
              </div>
              {w.workouts.map((wo) => (
                <div key={wo.id} className="rounded-2xl border border-line bg-card px-4 py-3 space-y-3">
                  {/* Workout header */}
                  <div>
                    <p className="text-sm font-semibold text-ink">
                      {wo.weekday}, {wo.date.slice(8)} {mName}
                    </p>
                    <p className="text-xs text-muted mt-0.5">
                      {KIND_LABEL[wo.kind] ?? wo.kind}
                      {wo.duration_min > 0 && ` · ${wo.duration_min} mnt`}
                      {wo.calories_est > 0 && ` · ${Math.round(wo.calories_est)} kkal`}
                    </p>
                  </div>
                  {/* Exercises */}
                  {wo.exercises.length > 0 && (
                    <div>
                      {wo.exercises.map((ex) => (
                        <ExerciseRows key={ex.name} ex={ex} />
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

// ---------- Page ----------

export default async function InsightPage({
  searchParams,
}: {
  searchParams: Promise<{ year?: string; month?: string }>;
}) {
  const email = await currentEmail();
  if (!email) redirect("/login");

  const params = await searchParams;
  const now = new Date();
  const year = Number(params.year) || now.getUTCFullYear();
  const month = Number(params.month) || now.getUTCMonth() + 1;

  const prev = prevMonth(year, month);
  const next = nextMonth(year, month);
  const isFuture =
    next.year > now.getUTCFullYear() ||
    (next.year === now.getUTCFullYear() && next.month > now.getUTCMonth() + 1);

  return (
    <main className="min-h-dvh bg-paper px-4 pb-28 pt-2">
      <div className="mx-auto w-full max-w-md space-y-5">
        <PageHeader title="Laporan Bulanan" backHref="/progres" />

        {/* Month navigation */}
        <div className="flex items-center justify-between">
          <Link
            href={`/progres/insight?year=${prev.year}&month=${prev.month}`}
            className="rounded-lg border border-line bg-card px-3 py-1.5 text-sm text-ink hover:bg-paper transition-colors"
          >
            ‹ {MONTHS[prev.month - 1]}
          </Link>
          <p className="text-sm font-semibold text-ink">
            {MONTHS[month - 1]} {year}
          </p>
          {!isFuture ? (
            <Link
              href={`/progres/insight?year=${next.year}&month=${next.month}`}
              className="rounded-lg border border-line bg-card px-3 py-1.5 text-sm text-ink hover:bg-paper transition-colors"
            >
              {MONTHS[next.month - 1]} ›
            </Link>
          ) : (
            <div className="w-20" />
          )}
        </div>

        <Suspense
          fallback={
            <div className="space-y-3">
              {[1, 2, 3, 4].map((i) => (
                <div key={i} className="h-20 animate-pulse rounded-2xl bg-line/60" />
              ))}
            </div>
          }
        >
          <InsightContent email={email} year={year} month={month} />
        </Suspense>
      </div>
      <BottomNav active="progres" />
    </main>
  );
}
