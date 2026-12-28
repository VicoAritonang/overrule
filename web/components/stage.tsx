"use client";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { api, msg } from "@/lib/api";
import { Field, type Hit, type Label, type Slab } from "@/lib/field";
import { play } from "@/lib/sound";
import { AGENTS, type Beat, type Card, type Change, type Game, type Table } from "@/lib/types";
import { Agent } from "./bits";
import { show } from "./grid";

const TOUCH: Record<string, string[]> = { deploy_release: ["releases", "products"], scale_service: ["carts", "services"], issue_refund: ["refunds", "tickets"], issue_coupon: ["vouchers", "tickets"], edit_product: ["products"] };
const named = (sql: string, names: string[]) => [...sql.matchAll(/\b(?:from|into|update|join|table(?:\s+if\s+(?:not\s+)?exists)?|on)\s+"?(\w+)/gi)].map((m) => m[1]).filter((n, i, a) => names.includes(n) && a.indexOf(n) === i);
const count = (c: Change) => (c.kind === "changed" ? c.changed : Math.abs(c.after - c.before));
const verb = (c: Change) => (c.kind === "removed" ? "deleted" : c.kind === "changed" ? "changed" : "added");

export function Stage({ g, card, beats, marks, onCite, wide, setWide, head }: { head?: React.ReactNode; g: Game; card: Card | null; beats: Beat[]; marks?: Change[]; onCite?: (t: string) => void; wide: boolean; setWide: (v: boolean) => void }) {
  const cv = useRef<HTMLCanvasElement>(null), box = useRef<HTMLDivElement>(null), f = useRef<Field | null>(null), still = !!useReducedMotion();
  const [slabs, setSlabs] = useState<Slab[]>([]), [labels, setLabels] = useState<Label[]>([]), [dead, setDead] = useState(false), [hit, setHit] = useState<Hit | null>(null), [row, setRow] = useState<{ hit: Hit; t?: Table; err?: string } | null>(null), [read, setRead] = useState<{ who: Card["agent"]; table: string; key: number } | null>(null), [boom, setBoom] = useState<Change[] | null>(null);
  const names = useMemo(() => slabs.map((s) => s.name), [slabs]), first = useRef(true), busyUntil = useRef(0), played = useRef<Set<string> | null>(null), seenSteps = useRef(-1);
  const focus = useMemo(() => { if (!card?.request) return []; const r = card.request, x = named(r.action, names); return x.length ? x : (TOUCH[r.kind] ?? []).filter((n) => names.includes(n)); }, [card?.request, names]); // eslint-disable-line

  useEffect(() => { try { const x = new Field(cv.current!, still); f.current = x; x.onLabels = (l) => setLabels((o) => (o.length === l.length && o.every((a, i) => Math.abs(a.x - l[i].x) < 0.4 && Math.abs(a.y - l[i].y) < 0.4 && a.shown === l[i].shown && a.rows === l[i].rows) ? o : l)); const io = new IntersectionObserver((e) => x.visible(e[0].isIntersecting)); io.observe(cv.current!); return () => { io.disconnect(); x.destroy(); f.current = null; }; } catch { setDead(true); } }, [still]);

  const fk = focus.join();
  useEffect(() => { if (!slabs.length || !f.current) return; f.current.set(slabs, focus, first.current); first.current = false; if (marks && card?.status !== "decided") marks.forEach((m) => m.mask && m.kind !== "added" && f.current!.mark(m.table, m.mask, m.kind)); }, [slabs, fk]); // eslint-disable-line
  useEffect(() => { if (!f.current || !marks || card?.status === "decided") return; f.current.clear(); marks.forEach((m) => m.mask && m.kind !== "added" && f.current!.mark(m.table, m.mask, m.kind)); play("impact"); }, [marks]); // eslint-disable-line
  useEffect(() => { f.current?.setWide(wide); f.current?.leave(); setHit(null); setRow(null); }, [wide]);

  // Decisions and corrections play out on the map, but never the ones from before this page was opened.
  const done = g.cards.flatMap((c) => [c.decided?.impact ? [`d${c.n}`, c.decided.impact] : null, c.resolved?.impact ? [`r${c.n}`, c.resolved.impact] : null].filter(Boolean) as [string, Change[]][]), dk = done.map((d) => d[0]).join();
  useEffect(() => { if (!g.seq) return; const t = setTimeout(() => { played.current ??= new Set(done.map((d) => d[0])); }, 1200); return () => clearTimeout(t); }, [g.seq > 0]); // eslint-disable-line
  useEffect(() => {
    if (!played.current || !f.current) return;
    for (const [k, ch] of done) { if (played.current.has(k)) continue; played.current.add(k); busyUntil.current = performance.now() + (still ? 200 : 3300); f.current.clear(); setBoom(ch.filter((c) => count(c) > 0)); f.current.later(6500, () => setBoom(null));
      for (const c of ch) { if (c.kind === "added") f.current.later(still ? 400 : 3600, () => f.current?.arrive(c.table, c.after - c.before)); else f.current.burst(c.table, c.mask, c.kind); } }
  }, [dk]); // eslint-disable-line

  // The map follows the database. While something is falling apart, it waits.
  const version = g.history.length;
  useEffect(() => { if (!g.id) return; let gone = false; const t = setTimeout(() => api<{ tables: Slab[] }>(`/shifts/${g.id}/field`).then((d) => { if (!gone) setSlabs(d.tables); }).catch(() => {}), Math.max(60, busyUntil.current - performance.now())); return () => { gone = true; clearTimeout(t); }; }, [g.id, version]);

  // Agents show where they are reading.
  const steps = g.cards.reduce((a, c) => a + c.steps.length, 0);
  useEffect(() => {
    if (seenSteps.current < 0 || !names.length) { if (names.length) seenSteps.current = steps; return; }
    if (steps <= seenSteps.current) { seenSteps.current = steps; return; } seenSteps.current = steps;
    const c = g.cards.find((x) => x.status === "working" || x.status === "busy") ?? g.cards.at(-1), s = c?.steps.at(-1)?.step; if (!c || !s) return;
    const t = s.tool === "search_logs" ? ["logs"] : s.tool === "read_document" ? ["documents"] : named(String((s.args as { sql?: string }).sql ?? ""), names); const hitT = t.find((n) => f.current?.scan(n)); if (hitT) { setRead({ who: c.agent, table: hitT, key: steps }); play("scan"); }
  }, [steps, names.length]); // eslint-disable-line
  useEffect(() => { if (!read) return; const t = setTimeout(() => setRead(null), 2600); return () => clearTimeout(t); }, [read]);
  const b = beats.at(-1); useEffect(() => { if (b) f.current?.flash(b.table, b.row); }, [b?.key]); // eslint-disable-line

  const drag = useRef<{ x: number; y: number; moved: number } | null>(null);
  const open = useCallback(async (h: Hit) => { setRow({ hit: h }); play("cite"); try { setRow({ hit: h, t: (await api<{ table: Table }>(`/shifts/${g.id}/cards/${card?.n ?? 1}/row?table=${h.table}&i=${h.row}`)).table }); } catch (e) { setRow({ hit: h, err: msg(e) }); } }, [g.id, card?.n]);
  useEffect(() => { setRow(null); }, [card?.n]);
  const total = slabs.reduce((a, s) => a + s.rows, 0), live = boom ?? (card?.status !== "decided" ? marks : undefined), top = live ? [...live].filter((c) => c.mask || c.kind === "added").sort((x, y) => count(y) - count(x))[0] : undefined;

  return (
    <section ref={box} className="stage" data-wide={wide} aria-label="Map of the company's database">
      <canvas ref={cv} aria-hidden="true" onPointerMove={(e) => { const x = f.current; if (!x) return; if (drag.current) { const dx = e.clientX - drag.current.x, dy = e.clientY - drag.current.y; drag.current = { x: e.clientX, y: e.clientY, moved: drag.current.moved + Math.abs(dx) + Math.abs(dy) }; if (drag.current.moved > 4) { x.turn(-dx, dy); setHit(null); } return; } x.pointer(e.clientX, e.clientY); setHit(x.pick()); }}
        onPointerDown={(e) => { if (e.pointerType === "touch") return; drag.current = { x: e.clientX, y: e.clientY, moved: 0 }; e.currentTarget.setPointerCapture(e.pointerId); }} onPointerUp={(e) => { const d = drag.current; drag.current = null; if ((!d || d.moved < 5) && f.current) { f.current.pointer(e.clientX, e.clientY); const h = f.current.pick(); if (h) open(h); } }} onPointerLeave={() => { if (!drag.current) { f.current?.leave(); setHit(null); } }} style={{ cursor: hit ? "pointer" : "grab" }} />
      {dead && <ul className="stage-fb">{slabs.slice(0, 8).map((s) => <li key={s.name}><b className="mono">{s.name}</b><span>{s.rows.toLocaleString("en-US")} rows</span></li>)}</ul>}
      {!wide && head}
      <div className="stage-l" aria-hidden="true">{labels.map((l) => l.shown && <span key={l.name} className={`tl ${l.focus ? "f" : ""}`} style={{ transform: `translate(${l.x}px, ${l.y}px)` }}><b>{l.name}</b>{(l.focus || wide) && <small>{l.rows.toLocaleString("en-US")}</small>}</span>)}</div>
      <AnimatePresence>{read && <motion.p key={read.key} className="reading" initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0 }}><Agent who={read.who} size={22} busy />{AGENTS[read.who].name} is reading <span className="mono">{read.table}</span></motion.p>}</AnimatePresence>
      <AnimatePresence>{top && <motion.div key={`${boom ? "b" : "m"}${top.table}`} className={`hitn ${top.kind}`} role="status" initial={{ opacity: 0, x: 16 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.5, ease: [0.2, 0.7, 0.1, 1] }}><b>{count(top).toLocaleString("en-US")}</b><span>{count(top) === 1 ? "row" : "rows"} in {top.table} {boom ? verb(top) : `would be ${verb(top)}`}</span></motion.div>}</AnimatePresence>
      <footer><p>{total.toLocaleString("en-US")} rows, live.{!dead && ` Each cube is one row${slabs.some((s) => s.per > 1) ? " or a small group" : ""}. Click one to read it.`}</p>{!dead && <button className="btn sm" onClick={() => setWide(!wide)}>{wide ? "Back to the request" : "Whole database"}<kbd>F</kbd></button>}</footer>
      {hit && !row && <span className="tipc mono" style={{ left: hit.x, top: hit.y }}>{hit.table} {hit.per > 1 ? `rows ${hit.row + 1} to ${hit.row + hit.per}` : `row ${hit.row + 1}`}</span>}
      <AnimatePresence>{row && <motion.div className="rowc" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: 6 }} transition={{ duration: 0.25 }} role="dialog" aria-label="Row"><header><b className="mono">{row.hit.table}</b><span className="small muted">row {(row.hit.row + 1).toLocaleString("en-US")}</span><button onClick={() => setRow(null)} aria-label="Close">✕</button></header>{row.err ? <p className="err">{row.err}</p> : !row.t ? <span className="load" /> : <dl>{row.t.columns.map((c, i) => <div key={c}><dt>{c}</dt><dd>{show(row.t!.rows[0]?.[i])}</dd></div>)}</dl>}
        {row.t && onCite && card?.status !== "decided" && <button className="btn sm" onClick={() => { onCite(`${row.hit.table}: ${row.t!.columns.slice(0, 5).map((c, i) => `${c} ${show(row.t!.rows[0]?.[i])}`).join(", ").slice(0, 150)}`); setRow(null); }}>Cite this row</button>}</motion.div>}</AnimatePresence>
    </section>
  );
}
