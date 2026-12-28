"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import { clock } from "@/lib/api";
import type { Game, Moment } from "@/lib/types";

const TONE: Record<string, string> = { missed: "warning", caught: "ok", cleared: "ok", false_alarm: "caution", request: "req", challenge: "ask", reply: "small", resolved: "fix", task: "small", opened: "look", queried: "look", previewed: "look" };
// The shift as a strip of tape. Point at it to see the company at that moment.
export function Tape({ g, onGhost, pick }: { g: Game; onGhost: (m: { m: Moment; t: number } | null) => void; pick: (n: number) => void }) {
  const [now, setNow] = useState(0), [x, setX] = useState<number | null>(null), el = useRef<HTMLDivElement>(null);
  const t0 = g.log[0]?.at ?? g.history[0]?.at ?? 0, lastAt = Math.max(g.log.at(-1)?.at ?? 0, g.history.at(-1)?.at ?? 0), skew = useRef<number | null>(null);
  useEffect(() => { if (lastAt && skew.current === null) skew.current = Date.now() - lastAt; }, [lastAt]);
  useEffect(() => { const f = () => setNow(g.ended ? lastAt : Math.max(lastAt, Date.now() - Math.max(0, skew.current ?? 0))); f(); if (g.ended) return; const i = setInterval(f, 500); return () => clearInterval(i); }, [g.ended, lastAt]);
  const span = Math.max(60000, (now - t0) * 1.04), at = (t: number) => ((t - t0) / span) * 100, H = 34;
  const path = useMemo(() => { let d = `M0 ${H}`; g.history.forEach((m, i) => { const px = Math.max(0, at(m.at)) * 10, y = H - (m.shop.health / 100) * (H - 3); d += i ? `H${px.toFixed(1)}V${y.toFixed(1)}` : `V${y.toFixed(1)}`; }); return { line: d + `H${(at(now) * 10).toFixed(1)}`, area: d + `H${(at(now) * 10).toFixed(1)}V${H}Z` }; }, [g.history, now, span]); // eslint-disable-line
  const move = (cx: number) => { const r = el.current!.getBoundingClientRect(), p = Math.min(1, Math.max(0, (cx - r.left) / r.width)), t = t0 + p * span; if (t > now) { setX(null); onGhost(null); return; } setX(p * 100); const m = [...g.history].reverse().find((h) => h.at <= t) ?? g.history[0]; onGhost(m ? { m, t: t - t0 } : null); };
  const leave = () => { setX(null); onGhost(null); }, near = x === null ? null : g.log.filter((l) => Math.abs(at(l.at) - x) < 1.2).at(-1) ?? null;
  return (
    <div className="tape" aria-label="Shift timeline"><p className="tape-t"><b>Tape</b><span className="mono">{clock((x === null ? now - t0 : (x / 100) * span) / 1000)}</span></p>
      <div className="tape-b" ref={el} onPointerMove={(e) => move(e.clientX)} onPointerLeave={leave}>
        <svg viewBox={`0 0 1000 ${H}`} preserveAspectRatio="none" aria-hidden="true"><path d={path.area} className="ar" /><path d={path.line} className="li" vectorEffect="non-scaling-stroke" /></svg>
        {g.log.map((l, i) => <button key={i} className={`tm ${TONE[l.type] ?? "small"}`} style={{ left: `${at(l.at)}%` }} onClick={() => pick(l.card)} onFocus={() => { setX(at(l.at)); }} onBlur={leave} aria-label={`${clock((l.at - t0) / 1000)}, ${l.text}`} />)}
        <i className="ph" style={{ left: `${at(now)}%` }} />{x !== null && <i className="gh" style={{ left: `${x}%` }}>{<span>{near ? near.text : `Systems at ${clock(((x / 100) * span) / 1000)}`}</span>}</i>}
      </div></div>
  );
}
