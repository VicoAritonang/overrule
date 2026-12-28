"use client";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api, msg } from "@/lib/api";
import { Go } from "./bits";

export function useStart() {
  const router = useRouter();
  const [busy, setBusy] = useState(""), [err, setErr] = useState("");
  const start = async (key: string, body: Record<string, string>) => {
    if (busy) return;
    setBusy(key); setErr("");
    try { const { id } = await api<{ id: string }>("/shifts", body); router.push(`/shift/${id}`); } catch (e) { setErr(msg(e)); setBusy(""); }
  };
  return { start, busy, err };
}

export function StartButtons({ center }: { center?: boolean }) {
  const { start, busy, err } = useStart();
  return (
    <div className="startb" style={center ? { textAlign: "center" } : undefined}>
      <div className="row" style={center ? { justifyContent: "center" } : undefined}>
        <button className="btn solid lg" disabled={!!busy} onClick={() => start("quick", { mode: "quick" })}>{busy === "quick" ? "Opening" : "Start a shift"}<Go /></button>
        <button className="btn lg" disabled={!!busy} onClick={() => start("full", { mode: "full" })}>{busy === "full" ? "Opening" : "Full shift, 8 requests"}</button>
      </div>
      <p className="small muted" style={{ marginTop: ".9rem" }}>4 requests, about 4 minutes. No account needed.</p>
      {err && <p className="err" role="alert">{err}</p>}
    </div>
  );
}
