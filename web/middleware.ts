import { auth } from "@/auth";
import { NextResponse } from "next/server";

export default auth((req) => {
  const isLoggedIn = !!req.auth;
  const { pathname } = req.nextUrl;

  // Halaman publik yang tidak butuh login
  const isPublic =
    pathname === "/login" ||
    pathname === "/denied" ||
    pathname.startsWith("/api/auth");

  if (!isLoggedIn && !isPublic) {
    // API routes dikembalikan 401 JSON, bukan redirect HTML.
    // Redirect ke /login pada API route akan menyebabkan fetch() di client
    // menerima HTML login page (200) alih-alih error yang bisa diparse.
    if (pathname.startsWith("/api/")) {
      return new NextResponse(JSON.stringify({ error: "Unauthorized" }), {
        status: 401,
        headers: { "Content-Type": "application/json" },
      });
    }
    return NextResponse.redirect(new URL("/login", req.nextUrl));
  }

  return NextResponse.next();
});

export const config = {
  matcher: [
    // Jalankan middleware di semua path kecuali static assets
    "/((?!_next/static|_next/image|favicon\\.ico).*)",
  ],
};
