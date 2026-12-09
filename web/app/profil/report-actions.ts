"use server";

import { redirect } from "next/navigation";
import { revalidatePath } from "next/cache";
import { goFetch } from "@/lib/go-api";
import { currentEmail } from "@/lib/session";

export async function deleteAllWorkouts(): Promise<{ error: string } | undefined> {
  const email = await currentEmail();
  if (!email) redirect("/login");
  const res = await goFetch("/v1/workouts", email, { method: "DELETE" });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    return { error: (body as { error?: string }).error ?? "Gagal menghapus data latihan." };
  }
  revalidatePath("/riwayat");
  revalidatePath("/dashboard");
}
