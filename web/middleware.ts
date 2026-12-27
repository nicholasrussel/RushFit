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
    const loginUrl = new URL("/login", req.nextUrl);
    return NextResponse.redirect(loginUrl);
  }

  return NextResponse.next();
});

export const config = {
  matcher: [
    // Jalankan middleware di semua path kecuali static assets
    "/((?!_next/static|_next/image|favicon\\.ico).*)",
  ],
};
