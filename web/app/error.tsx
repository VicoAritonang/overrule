"use client";
import Link from "next/link";
import { useEffect } from "react";
import { Mark } from "@/components/bits";

// The usual cause is a tab that was open while a new version went live. Loading the
// page once more fixes that, and a shift picks up exactly where it was.
export default function Trouble({ error }: { error: Error & { digest?: string } }) {
  useEffect(() => { try { const k = "overrule.reloaded", last = +(sessionStorage.getItem(k) ?? 0); if (Date.now() - last > 20000) { sessionStorage.setItem(k, String(Date.now())); location.reload(); } } catch {} }, [error]);
  return <main id="main" className="dark" style={{ minHeight: "100dvh", display: "grid", placeContent: "center", justifyItems: "center", gap: "1.2rem", textAlign: "center", padding: "2rem" }}><span style={{ width: 44 }}><Mark /></span><h1 style={{ fontSize: "2.4rem" }}>We lost the picture</h1><p className="muted">Your shift is safe. Load the page again to continue.</p><div className="row"><button className="btn solid" onClick={() => location.reload()}>Load again</button><Link className="btn" href="/">Home</Link></div></main>;
}
