import { redirect } from "next/navigation";
import { PageHeader } from "@/components/ui/page-header";
import { goFetch } from "@/lib/go-api";
import { currentEmail } from "@/lib/session";
import { BottomNav } from "@/components/ui/bottom-nav";
import { formatDateShort } from "@/lib/format";

export const instant = false;

type PRRecord = {
  id: string;
  workout_id: string;
  achieved_at: string;
  weight_kg?: number | null;
  extra_kg?: number | null;
  reps: number;
  measure: string;
};

type ExercisePRHistory = {
  exercise_id: string;
  name: string;
  muscle_group: string;
  kind: string;
  records: PRRecord[];
};

function prLabel(ex: ExercisePRHistory, r: PRRecord): string {
  if (r.measure === "seconds") return `${r.reps} dtk`;
  if (ex.kind === "gym" && r.weight_kg) return `${r.weight_kg} kg × ${r.reps} rep`;
  if (r.extra_kg) return `+${r.extra_kg} kg × ${r.reps} rep`;
  return `${r.reps} rep`;
}

function ExerciseCard({ ex }: { ex: ExercisePRHistory }) {
  const latest = ex.records[ex.records.length - 1];
  const prev = ex.records.slice(0, -1);

  return (
    <div className="rounded-2xl border border-line bg-card px-4 py-4 space-y-3">
      {/* Header */}
      <div className="flex items-start justify-between gap-3">
        <div>
          <p className="font-medium text-ink">{ex.name}</p>
          <p className="text-xs text-muted mt-0.5">{ex.muscle_group}</p>
        </div>
        <div className="text-right shrink-0">
          <p className="font-semibold text-sm text-accent">{prLabel(ex, latest)}</p>
          <p className="text-xs text-muted mt-0.5">{formatDateShort(latest.achieved_at)}</p>
        </div>
      </div>

      {/* Riwayat PR sebelumnya */}
      {prev.length > 0 && (
        <div className="border-t border-line pt-2 space-y-1">
          {prev.map((r, i) => (
            <div key={r.id} className="flex justify-between text-xs text-muted">
              <span className="flex items-center gap-1.5">
                <span className="text-[10px]">
                  {i === 0 ? "Awal" : "▲"}
                </span>
                {prLabel(ex, r)}
              </span>
              <span>{formatDateShort(r.achieved_at)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export default async function PRPage() {
  const email = await currentEmail();
  if (!email) redirect("/login");

  let data: ExercisePRHistory[] = [];
  try {
    const res = await goFetch("/v1/personal-records", email);
    if (res.ok) data = await res.json();
  } catch {
    /* best-effort */
  }

  // Group by muscle group
  const groups = new Map<string, ExercisePRHistory[]>();
  for (const ex of data) {
    const list = groups.get(ex.muscle_group) ?? [];
    list.push(ex);
    groups.set(ex.muscle_group, list);
  }
  const sortedGroups = [...groups.entries()].sort(([a], [b]) => a.localeCompare(b));

  return (
    <main className="min-h-dvh bg-paper px-4 pb-28 pt-2">
      <div className="mx-auto w-full max-w-md space-y-5">
        <PageHeader title="Rekor Pribadi" backHref="/profil" />

        {data.length === 0 ? (
          <div className="py-16 text-center space-y-2">
            <p className="text-sm font-medium text-ink">Belum ada rekor</p>
            <p className="text-xs text-muted">
              Rekor akan muncul setelah kamu mencatat sesi latihan.
            </p>
          </div>
        ) : (
          <div className="space-y-6">
            {sortedGroups.map(([group, exercises]) => (
              <div key={group} className="space-y-3">
                <p className="text-xs font-semibold uppercase tracking-wide text-muted">
                  {group}
                </p>
                <div className="space-y-2">
                  {exercises.map((ex) => (
                    <ExerciseCard key={ex.exercise_id} ex={ex} />
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
      <BottomNav active="profil" />
    </main>
  );
}
