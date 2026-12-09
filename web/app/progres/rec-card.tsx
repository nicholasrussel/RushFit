"use client";

import { useState, useTransition } from "react";
import { dismissRec, starRec, refreshRecs } from "./rec-actions";

export type RecExercise = {
  name: string;
  sets: number;
  reps: number;
  weight_kg?: number;
  measure?: string;
};

export type WorkoutPlan = {
  title: string;
  note?: string;
  exercises: RecExercise[];
};

export type Recommendation = {
  id: string;
  content: string;
  workout_plan?: WorkoutPlan | null;
  generated_at: string;
  starred_at?: string | null;
  dismissed_at?: string | null;
};

function ExerciseTable({ exercises }: { exercises: RecExercise[] }) {
  return (
    <table className="w-full text-xs mt-2">
      <thead>
        <tr className="border-b border-line">
          <th className="text-left pb-1 font-medium text-muted">Latihan</th>
          <th className="text-center pb-1 font-medium text-muted w-10">Set</th>
          <th className="text-center pb-1 font-medium text-muted w-14">Rep</th>
          <th className="text-right pb-1 font-medium text-muted w-16">Beban</th>
        </tr>
      </thead>
      <tbody>
        {exercises.map((e, i) => (
          <tr key={i} className={i % 2 === 1 ? "bg-surface/50" : ""}>
            <td className="py-1 pr-2 text-ink leading-tight">{e.name}</td>
            <td className="py-1 text-center text-muted">{e.sets}</td>
            <td className="py-1 text-center text-muted">
              {e.measure === "seconds" ? `${e.reps}″` : `${e.reps}`}
            </td>
            <td className="py-1 text-right text-muted">
              {e.weight_kg ? `${e.weight_kg} kg` : "–"}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function RecItem({ rec }: { rec: Recommendation }) {
  const [pending, startTransition] = useTransition();
  const [expanded, setExpanded] = useState(false);
  const starred = !!rec.starred_at;
  const plan = rec.workout_plan;

  return (
    <div
      className={`rounded-2xl border transition-opacity ${
        starred ? "border-accent/40 bg-accent/5" : "border-line bg-card"
      } ${pending ? "opacity-50 pointer-events-none" : ""}`}
    >
      {/* Header row */}
      <div className="flex gap-3 items-start px-4 py-3">
        <button
          onClick={() => plan?.exercises?.length && setExpanded((v) => !v)}
          className="flex-1 text-left min-w-0"
          disabled={!plan?.exercises?.length}
        >
          {plan ? (
            <>
              <p className="font-semibold text-sm text-ink">{plan.title}</p>
              {plan.note && (
                <p className="text-xs text-muted mt-0.5 leading-relaxed">{plan.note}</p>
              )}
              {plan.exercises?.length > 0 && (
                <p className="text-xs text-accent mt-1">
                  {plan.exercises.length} latihan{" "}
                  <span className="opacity-60">{expanded ? "▲" : "▼"}</span>
                </p>
              )}
            </>
          ) : (
            <p className="text-sm text-ink leading-relaxed">{rec.content}</p>
          )}
        </button>

        <div className="flex gap-1 shrink-0 mt-0.5">
          <button
            aria-label={starred ? "Lepas bintang" : "Simpan"}
            onClick={() => startTransition(() => starRec(rec.id))}
            className={`h-7 w-7 rounded-lg flex items-center justify-center text-sm transition-colors ${
              starred
                ? "text-accent bg-accent/10 hover:bg-accent/20"
                : "text-muted hover:text-ink hover:bg-surface"
            }`}
          >
            {starred ? "★" : "☆"}
          </button>
          {!starred && (
            <button
              aria-label="Abaikan"
              onClick={() => startTransition(() => dismissRec(rec.id))}
              className="h-7 w-7 rounded-lg flex items-center justify-center text-sm text-muted hover:text-ink hover:bg-surface transition-colors"
            >
              ✕
            </button>
          )}
        </div>
      </div>

      {/* Expandable exercise table */}
      {expanded && plan?.exercises?.length && (
        <div className="px-4 pb-3 border-t border-line">
          <ExerciseTable exercises={plan.exercises} />
        </div>
      )}
    </div>
  );
}

export function RecSection({
  recs,
  error,
  showRefresh = true,
}: {
  recs: Recommendation[];
  error?: string;
  showRefresh?: boolean;
}) {
  const [pending, startTransition] = useTransition();

  if (error) {
    return (
      <div className="rounded-2xl border border-line bg-card px-4 py-3">
        <p className="text-xs text-muted">
          Rekomendasi tidak tersedia: {error}
        </p>
      </div>
    );
  }

  if (recs.length === 0) return null;

  const starred = recs.filter((r) => r.starred_at);
  const active = recs.filter((r) => !r.starred_at);

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <p className="text-xs font-semibold uppercase tracking-wide text-muted">
          Rekomendasi Latihan
        </p>
        {showRefresh && (
          <button
            onClick={() => startTransition(() => refreshRecs())}
            disabled={pending}
            className="text-xs text-accent hover:underline disabled:opacity-50"
          >
            {pending ? "Memuat…" : "Perbarui"}
          </button>
        )}
      </div>

      {starred.length > 0 && (
        <div className="space-y-2">
          <p className="text-xs text-muted">★ Tersimpan</p>
          {starred.map((r) => (
            <RecItem key={r.id} rec={r} />
          ))}
        </div>
      )}

      {active.length > 0 && (
        <div className="space-y-2">
          {starred.length > 0 && (
            <p className="text-xs text-muted">Saran baru</p>
          )}
          {active.map((r) => (
            <RecItem key={r.id} rec={r} />
          ))}
        </div>
      )}
    </div>
  );
}
