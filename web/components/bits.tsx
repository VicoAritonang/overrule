"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { animate, useInView, useReducedMotion } from "motion/react";
import { holding, play, wake } from "@/lib/sound";
import type { AgentId, Lamp, Table } from "@/lib/types";

const I = { fill: "none", stroke: "currentColor", strokeWidth: 1.75, strokeLinecap: "round", strokeLinejoin: "round" } as const;
export const Go = () => <svg className="go" viewBox="0 0 16 16" aria-hidden="true" {...I}><path d="M3 8h10M9 4l4 4-4 4" /></svg>;
export const Mark = () => <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8.500" fill="none" stroke="currentColor" strokeWidth="2.400" /><path d="M5.800 18.200 18.200 5.800" stroke="var(--caution)" strokeWidth="2.400" /></svg>;

// Agents are software, so they get instrument marks instead of faces.
export function Agent({ who, size = 32, busy }: { who: AgentId; size?: number; busy?: boolean }) {
  return (
    <svg className={`agent ${busy ? "busy" : ""}`} width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
      <rect x=".5" y=".5" width="31" height="31" rx="8" fill="var(--d2, #151c20)" stroke="var(--dl, rgb(235 245 247 / .1))" />
      <g fill="none" stroke="#dfe8ea" strokeWidth="1.700" strokeLinecap="round" strokeLinejoin="round">
        {who === "dex" && <><path d="M16 23V10M11 14.500 16 9l5 5.500" /><path d="M9 23h14" opacity=".45" /></>}
        {who === "rae" && <><path d="M9 22V17M14 22V11M19 22v-7M24 22V9" /><path d="M8 24.500h17" opacity=".45" /></>}
        {who === "miles" && <><path d="M9 11h14v9H15l-4 3.500V20H9z" /><path d="M13 15.500h6" opacity=".45" /></>}
      </g>
      {busy && <circle className="orbit" cx="16" cy="16" r="15.200" fill="none" stroke="var(--caution)" strokeWidth="1.600" strokeDasharray="16 80" />}
    </svg>
  );
}

// The same shortcut, named the way this keyboard names it.
export function Keys() { const [mac, set] = useState(false); useEffect(() => set(/Mac|iPhone|iPad/.test(navigator.platform)), []); return <kbd>{mac ? "\u2318K" : "Ctrl K"}</kbd>; }

const LINKS = [["/daily", "Daily incident"], ["/#companies", "Companies"], ["/class", "For teams"], ["/record", "My record"]] as const;
export function Bar({ over }: { over?: boolean }) {
  const [stuck, setStuck] = useState(false), [open, setOpen] = useState(false);
  const path = usePathname();
  useEffect(() => { if (!over) return; const f = () => setStuck(scrollY > innerHeight * 0.72); f(); addEventListener("scroll", f, { passive: true }); return () => removeEventListener("scroll", f); }, [over]);
  return (
    <header className={`bar ${over ? "over" : ""} ${stuck || open ? "stuck" : ""} ${open ? "open" : ""}`}><div className="wrap">
      <nav aria-label="Main"><Link href="/" className="mark"><Mark />Overrule</Link>
        {LINKS.map(([h, l]) => <Link key={h} href={h} className="lk" aria-current={path === h ? "page" : undefined}>{l}</Link>)}<span className="sp" />
        <button className="btn sm ghost pal" onClick={() => dispatchEvent(new Event("overrule:palette"))} aria-label="Open command menu">Search<Keys /></button>
        <Link href="/#start" className="btn sm solid">Start a shift</Link>
        <button className="menu-b" aria-expanded={open} aria-label="Menu" onClick={() => setOpen(!open)}><svg width="20" height="20" viewBox="0 0 20 20" {...I}><path d={open ? "M5 5l10 10M15 5 5 15" : "M3 7h14M3 13h14"} /></svg></button>
      </nav>
      <div className="sheet">{LINKS.map(([h, l]) => <Link key={h} href={h} onClick={() => setOpen(false)}>{l}</Link>)}</div>
    </div></header>
  );
}
export const Nav = Bar;

export function Foot() {
  return (
    <footer className="foot"><div className="wrap">
      <div className="g"><div><span className="mark" style={{ color: "var(--t1)", display: "flex", gap: ".55rem", alignItems: "center", fontSize: "1.1rem", fontWeight: 560 }}><Mark />Overrule</span><p style={{ marginTop: ".8rem", maxWidth: "30ch" }}>The flight simulator for supervising AI agents.</p></div>
        <div><h4>Practice</h4><ul><li><Link href="/#start">Start a shift</Link></li><li><Link href="/daily">Daily incident</Link></li><li><Link href="/#companies">Companies</Link></li></ul></div>
        <div><h4>Teams</h4><ul><li><Link href="/class">Classes</Link></li><li><Link href="/class/SAMPLE">Sample class</Link></li><li><Link href="/forge">Forge</Link></li></ul></div>
        <div><h4>You</h4><ul><li><Link href="/record">My record</Link></li><li><Link href="/deck">Pitch deck</Link></li></ul></div></div>
      <div className="fine"><p>Harlan &amp; Pine, Cedar Ridge Health and Larkin Valley Bank are fictional, and so is everyone in them. That training here improves supervision at work is a hypothesis we have not tested yet.</p>
        <p>Footage: NASA, Orion Mission Simulator, 2026, public domain. Its use does not imply endorsement. Photos: WordPress Photo Directory (CC0) and &ldquo;Hyde Park Bank Vault&rdquo; by Fixedsun, Wikimedia Commons (CC0).</p></div>
    </div></footer>
  );
}

// Press and hold, like a guarded switch. A tap never commits anything.
export function Hold({ onDone, children, className = "", disabled, ms = 620, hot }: { onDone: () => void; children: React.ReactNode; className?: string; disabled?: boolean; ms?: number; hot?: string }) {
  const [on, setOn] = useState(false), [hint, setHint] = useState(false);
  const t = useRef<ReturnType<typeof setTimeout>>(undefined), h = useRef<ReturnType<typeof setTimeout>>(undefined), last = useRef(0), done = useRef(onDone);
  done.current = onDone;
  const start = useCallback(() => { if (disabled || t.current) return; setHint(false); setOn(true); wake(); holding(true); last.current = Date.now(); t.current = setTimeout(() => { t.current = undefined; setOn(false); holding(false); play("commit"); navigator.vibrate?.(18); done.current(); }, ms); }, [disabled, ms]);
  const stop = useCallback(() => { if (!t.current) return; clearTimeout(t.current); t.current = undefined; holding(false); setOn(false); setHint(true); clearTimeout(h.current); h.current = setTimeout(() => setHint(false), 1600); }, []);
  useEffect(() => {
    if (!hot) return;
    const typing = (x: EventTarget | null) => x instanceof HTMLElement && (x.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(x.tagName) && (x as HTMLInputElement).type !== "radio");
    const d = (e: KeyboardEvent) => { if (e.key.toLowerCase() === hot && !e.repeat && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(e.target) && !document.querySelector("dialog[open]")) start(); };
    const u = (e: KeyboardEvent) => { if (e.key.toLowerCase() === hot) stop(); };
    addEventListener("keydown", d); addEventListener("keyup", u); addEventListener("blur", stop); return () => { removeEventListener("keydown", d); removeEventListener("keyup", u); removeEventListener("blur", stop); };
  }, [hot, start, stop]);
  useEffect(() => () => { clearTimeout(t.current); clearTimeout(h.current); }, []);
  return (
    <button type="button" className={`hold ${className}`} data-on={on} disabled={disabled} style={{ ["--ms" as string]: `${ms}ms` }}
      onPointerDown={(e) => { if (e.button === 0) start(); }} onPointerUp={stop} onPointerLeave={stop} onPointerCancel={stop} onContextMenu={(e) => e.preventDefault()}
      onKeyDown={(e) => { if ((e.key === "Enter" || e.key === " ") && !e.repeat) { e.preventDefault(); start(); } }} onKeyUp={(e) => { if (e.key === "Enter" || e.key === " ") stop(); }}
      onClick={(e) => { if (e.detail === 0 && Date.now() - last.current > 1500) onDone(); /* assistive technology */ }}>
      <span className="hold-l">{hint ? "Hold to confirm" : children}</span>
    </button>
  );
}

export function Ann({ lights }: { lights: Lamp[] }) {
  return <ul className="ann" aria-label="System status">{lights.map((l) => <li key={l.name} className={`lamp ${l.state} ${l.state === "warning" ? "fresh" : ""}`} title={l.text}>{l.name}{l.state !== "ok" && <span className="sr">: {l.state}. {l.text}</span>}</li>)}</ul>;
}

// Counts a formatted number up or down, keeping its symbols: $117,800 to $22,000.
export function Roll({ value, className }: { value: string; className?: string }) {
  const el = useRef<HTMLSpanElement>(null), was = useRef(value), still = useReducedMotion();
  useEffect(() => {
    const p = (s: string) => { const m = s.match(/[\d,]+(\.\d+)?/); return m ? { n: parseFloat(m[0].replace(/,/g, "")), a: s.slice(0, m.index), b: s.slice(m.index! + m[0].length), d: m[1]?.length ? m[1].length - 1 : 0 } : null; };
    const x = p(was.current), y = p(value), node = el.current; was.current = value;
    if (!node || !y || !x || still || x.b !== y.b || x.n === y.n) { if (node) node.textContent = value; return; }
    const c = animate(x.n, y.n, { duration: 0.9, ease: [0.2, 0.7, 0.1, 1], onUpdate: (v) => { node.textContent = y.a + v.toLocaleString("en-US", { minimumFractionDigits: y.d, maximumFractionDigits: y.d }) + y.b; } });
    return () => c.stop();
  }, [value, still]);
  return <span ref={el} className={`num ${className ?? ""}`}>{value}</span>;
}

// Plays only while visible, and never for people who prefer less motion.
export function Film({ name, className, priority }: { name: string; className?: string; priority?: boolean }) {
  const v = useRef<HTMLVideoElement>(null), seen = useInView(v, { margin: "120px" }), still = useReducedMotion();
  const [paused, setPaused] = useState(false);
  useEffect(() => { const x = v.current; if (!x) return; if (seen && !still && !paused) x.play().catch(() => {}); else x.pause(); }, [seen, still, paused]);
  return (
    <div className={`film ${className ?? ""}`}><video ref={v} muted loop playsInline preload={priority ? "auto" : "none"} poster={`/media/${name}.jpg`} aria-hidden="true" tabIndex={-1}>{name === "hero" && <source src="/media/hero.webm" type="video/webm" />}<source src={`/media/${name}.mp4`} type="video/mp4" /></video>
      {priority && <button className="pause" onClick={() => setPaused(!paused)} aria-label={paused ? "Play background video" : "Pause background video"}><svg width="14" height="14" viewBox="0 0 14 14" fill="currentColor">{paused ? <path d="M3 1.500 12 7l-9 5.500z" /> : <path d="M2.500 1.500h3v11h-3zM8.500 1.500h3v11h-3z" />}</svg></button>}
    </div>
  );
}

const KW = /('(?:[^']|'')*')|\b(\d[\d,.]*)\b|\b(select|from|where|and|or|not|in|is|null|group|order|by|delete|update|set|insert|into|values|create|drop|table|index|view|on|as|join|left|max|min|count|sum|case|when|then|end|having|distinct|limit|if|exists|partition|over|desc|asc|date|round|cast)\b/gi;
export function Sql({ children: s }: { children: string }) {
  if (!/^\s*(select|delete|update|insert|create|drop|with|export)\b/i.test(s)) return <pre className="code">{s}</pre>;
  const out: React.ReactNode[] = []; let i = 0;
  for (const m of s.matchAll(KW)) { out.push(s.slice(i, m.index)); out.push(<span key={m.index} className={m[1] ? "s" : m[2] ? "n" : "k"}>{m[0]}</span>); i = m.index! + m[0].length; }
  out.push(s.slice(i));
  return <pre className="code">{out}</pre>;
}

const show = (v: unknown) => (v === null || v === undefined ? "–" : typeof v === "number" ? (Number.isInteger(v) ? v.toLocaleString("en-US", { useGrouping: Math.abs(v) >= 10000 }) : v.toFixed(2)) : String(v));
export function TableView({ t, label, tone }: { t: Table; label: string; tone?: string }) {
  if (!t.rows?.length) return <p className="muted small">0 rows.</p>;
  const num = t.columns.map((_, i) => t.rows.every((r) => typeof r[i] === "number" || r[i] === null)), wide = t.columns.map((_, i) => t.rows.some((r) => String(r[i] ?? "").length > 52));
  return (<>
    <div className="tbl" tabIndex={0} role="region" aria-label={label}><table><thead><tr>{t.columns.map((c, i) => <th key={i} scope="col" className={num[i] ? "r" : ""}>{c}</th>)}</tr></thead>
      <tbody>{t.rows.map((r, y) => <tr key={y} className={tone}>{r.map((v, i) => <td key={i} className={num[i] ? "r num" : wide[i] ? "wide" : ""}>{show(v)}</td>)}</tr>)}</tbody></table></div>
    {t.total > t.rows.length && <p className="muted small" style={{ marginTop: ".45rem" }}>{t.rows.length} of {t.total.toLocaleString("en-US")} rows shown</p>}
  </>);
}

export type Opened = { kind: string; label: string; title?: string; body?: string; updated?: string; table?: Table };
export function EvidenceView({ e }: { e: Opened }) {
  if (e.table) return e.table.rows.length === 1 && e.table.columns.length > 3 ? <dl className="recd">{e.table.columns.map((c, i) => <div key={c}><dt>{c}</dt><dd>{show(e.table!.rows[0][i])}</dd></div>)}</dl> : <TableView t={e.table} label={e.label} />;
  if (e.kind === "diff") return <pre className="code diff" tabIndex={0}>{(e.body ?? "").split("\n").map((l, i) => <span key={i} className={l.startsWith("+") && !l.startsWith("+++") ? "add" : l.startsWith("-") && !l.startsWith("---") ? "del" : ""}>{l || " "}</span>)}</pre>;
  return <article className="docu"><h4>{e.title}</h4>{e.updated && <p className="small muted">Last updated {new Date(e.updated + "T12:00:00").toLocaleDateString("en-US", { dateStyle: "long" })}</p>}<p style={{ whiteSpace: "pre-wrap" }}>{e.body}</p></article>;
}
