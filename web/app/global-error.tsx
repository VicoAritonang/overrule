"use client";
import { useEffect } from "react";
export default function Trouble() {
  useEffect(() => { try { const k = "overrule.reloaded", last = +(sessionStorage.getItem(k) ?? 0); if (Date.now() - last > 20000) { sessionStorage.setItem(k, String(Date.now())); location.reload(); } } catch {} }, []);
  return <html lang="en"><body style={{ margin: 0, minHeight: "100vh", display: "grid", placeContent: "center", gap: 16, background: "#090c0e", color: "#eef2f2", font: "17px/1.5 system-ui, sans-serif", textAlign: "center" }}><h1 style={{ margin: 0, fontWeight: 500 }}>We lost the picture</h1><p style={{ margin: 0, color: "#a3b0b5" }}>Your shift is safe. Load the page again to continue.</p><button onClick={() => location.reload()} style={{ justifySelf: "center", height: 44, padding: "0 20px", borderRadius: 9, border: 0, font: "inherit", cursor: "pointer" }}>Load again</button></body></html>;
}
