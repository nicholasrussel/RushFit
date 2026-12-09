import { type NextRequest, NextResponse } from "next/server";
import { goFetch } from "@/lib/go-api";
import { currentEmail } from "@/lib/session";

export async function GET(request: NextRequest) {
  const email = await currentEmail();
  if (!email) return new NextResponse("Unauthorized", { status: 401 });

  const { searchParams } = new URL(request.url);
  const year = searchParams.get("year") ?? "";
  const month = searchParams.get("month") ?? "";

  const res = await goFetch(`/v1/reports/monthly/pdf?year=${year}&month=${month}`, email);

  if (!res.ok) {
    const body = await res.text().catch(() => "Gagal mengambil laporan");
    return new NextResponse(body, { status: res.status });
  }

  const headers = new Headers();
  headers.set("Content-Type", "application/pdf");
  const disposition = res.headers.get("Content-Disposition");
  if (disposition) headers.set("Content-Disposition", disposition);

  return new NextResponse(res.body, { status: 200, headers });
}
