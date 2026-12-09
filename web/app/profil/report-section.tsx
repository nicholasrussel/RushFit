"use client";

import { useState, useTransition } from "react";
import { deleteAllWorkouts } from "./report-actions";

const MONTH_NAMES = [
  "Januari", "Februari", "Maret", "April", "Mei", "Juni",
  "Juli", "Agustus", "September", "Oktober", "November", "Desember",
];

function buildMonthOptions() {
  const now = new Date();
  const opts: { year: number; month: number; label: string }[] = [];
  for (let i = 0; i < 12; i++) {
    const d = new Date(now.getFullYear(), now.getMonth() - i, 1);
    opts.push({
      year: d.getFullYear(),
      month: d.getMonth() + 1,
      label: `${MONTH_NAMES[d.getMonth()]} ${d.getFullYear()}`,
    });
  }
  return opts;
}

export function ReportSection() {
  const now = new Date();
  const [year, setYear] = useState(now.getFullYear());
  const [month, setMonth] = useState(now.getMonth() + 1);
  const [downloading, setDownloading] = useState(false);
  const [downloadError, setDownloadError] = useState<string | null>(null);
  const [showConfirm, setShowConfirm] = useState(false);
  const [deleting, startDeleting] = useTransition();
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [deleted, setDeleted] = useState(false);

  const monthOptions = buildMonthOptions();

  async function handleDownload() {
    setDownloading(true);
    setDownloadError(null);
    try {
      const res = await fetch(`/api/reports/monthly?year=${year}&month=${month}`);
      if (!res.ok) {
        const text = await res.text().catch(() => "");
        throw new Error(text || `Gagal memuat laporan (${res.status})`);
      }
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `laporan-latihan-${year}-${String(month).padStart(2, "0")}.pdf`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch (e) {
      setDownloadError(e instanceof Error ? e.message : "Gagal mengunduh laporan.");
    } finally {
      setDownloading(false);
    }
  }

  function handleDeleteConfirm() {
    setDeleteError(null);
    startDeleting(async () => {
      const result = await deleteAllWorkouts();
      if (result?.error) {
        setDeleteError(result.error);
      } else {
        setDeleted(true);
        setShowConfirm(false);
      }
    });
  }

  return (
    <div className="rounded-2xl border border-line bg-card p-5 space-y-4">
      <p className="text-sm font-medium text-muted">Laporan Bulanan</p>

      {/* Month selector */}
      <select
        value={`${year}-${month}`}
        onChange={(e) => {
          const [y, m] = e.target.value.split("-").map(Number);
          setYear(y);
          setMonth(m);
        }}
        className="w-full rounded-xl border border-line bg-paper px-3 py-2.5 text-sm text-ink focus:outline-none focus:ring-2 focus:ring-accent/50"
      >
        {monthOptions.map((o) => (
          <option key={`${o.year}-${o.month}`} value={`${o.year}-${o.month}`}>
            {o.label}
          </option>
        ))}
      </select>

      <p className="text-xs text-muted">
        PDF berisi log latihan mingguan, grafik intensitas, dan analisis AI.
      </p>

      {downloadError && (
        <p className="rounded-xl bg-danger/10 px-3 py-2 text-xs text-danger">{downloadError}</p>
      )}

      {/* Action buttons */}
      <div className="flex gap-2">
        <button
          onClick={handleDownload}
          disabled={downloading}
          className="flex-1 rounded-xl bg-ink py-2.5 text-sm font-medium text-paper transition-opacity hover:opacity-90 disabled:opacity-50"
        >
          {downloading ? "Membuat PDF…" : "⬇ Unduh PDF"}
        </button>
        <button
          onClick={() => { setShowConfirm(true); setDeleteError(null); }}
          className="rounded-xl border border-danger px-4 py-2.5 text-sm font-medium text-danger transition-colors hover:bg-danger/5"
        >
          Hapus
        </button>
      </div>

      {/* Delete confirmation */}
      {showConfirm && (
        <div className="rounded-xl border border-danger bg-danger/5 p-4 space-y-3">
          <p className="text-sm font-semibold text-danger">Hapus semua data latihan?</p>
          <p className="text-xs text-muted leading-relaxed">
            Semua sesi latihan akan dihapus permanen. Pastikan sudah mengunduh laporan yang diperlukan sebelum melanjutkan.
          </p>
          {deleteError && <p className="text-xs text-danger">{deleteError}</p>}
          <div className="flex gap-2">
            <button
              onClick={handleDeleteConfirm}
              disabled={deleting}
              className="rounded-lg bg-danger px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
            >
              {deleting ? "Menghapus…" : "Ya, Hapus Semua"}
            </button>
            <button
              onClick={() => setShowConfirm(false)}
              disabled={deleting}
              className="rounded-lg border border-line px-3 py-1.5 text-xs font-medium text-muted hover:bg-line/50"
            >
              Batal
            </button>
          </div>
        </div>
      )}

      {deleted && (
        <p className="rounded-xl bg-paper px-3 py-2 text-xs text-muted">
          Semua data latihan telah dihapus.
        </p>
      )}
    </div>
  );
}
