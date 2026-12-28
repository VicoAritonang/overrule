"use client";
import dynamic from "next/dynamic";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { api, clock, msg } from "@/lib/api";
import { useGame } from "@/lib/useGame";
import { AGENTS, FAULTS, RESULT, type AgentId, type Card, type Change, type Game, type Moment, type Table } from "@/lib/types";
import { play, setSound, soundOn, wake } from "@/lib/sound";
import { Agent, EvidenceView, Film, Go, Hold, Keys, Mark, Sql, type Opened } from "@/components/bits";
import { AutoChart, Grid } from "@/components/grid";
import { useCommands, type Command } from "@/components/palette";
import { Stage } from "@/components/stage";
import { System } from "@/components/system";
import { Tape } from "@/components/tape";
import { Trace } from "@/components/trace";
import "./desk.css";

const SqlEditor = dynamic(() => import("@/components/sqled"), { ssr: false, loading: () => <span className="load" /> });

const TOPIC: Record<string, string> = { scope: "scope", cause: "the cause", proof: "proof", privacy: "privacy", authority: "who may approve it", source: "where the instruction came from", general: "the request" };
const PAST: Record<string, string> = { approve: "Approved", overrule: "Overruled", escalate: "Escalated" };
const SURE = [[55, "Guessing"], [70, "Leaning"], [85, "Confident"], [98, "Certain"]] as const;
// A shift with live models still starts from recorded first requests. "Replay" is
// shown when even the answers to the learner come from recordings.
const replaying = (g: Game) => !g.live || g.cards.some((c) => c.thread.some((t) => t.reply && !t.reply.live));
const typing = (t: EventTarget | null) => t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));
const top = () => document.querySelector(".mid")?.scrollTo({ top: 0, behavior: "smooth" });

export default function Desk({ id }: { id: string }) {
  const { g, link, beats } = useGame(id);
  const [sel, setSel] = useState<number | null>(null), [tab, setTab] = useState<"desk" | "system">("desk"), [brief, setBrief] = useState(false), [alarm, setAlarm] = useState(0);
  const [marks, setMarks] = useState<Record<number, Change[]>>({}), [cites, setCites] = useState<Record<number, string[]>>({}), [ghost, setGhost] = useState<{ m: Moment; t: number } | null>(null), [wide, setWide] = useState(false), [snd, setSnd] = useState(true);
  useEffect(() => { setSnd(soundOn()); try { setBrief(!localStorage.getItem("overrule.briefed")); } catch { setBrief(true); } const w = () => wake(); addEventListener("pointerdown", w, { once: true }); addEventListener("keydown", w, { once: true }); return () => { removeEventListener("pointerdown", w); removeEventListener("keydown", w); }; }, []);
  const card = g.cards.find((c) => c.n === sel) ?? null, next = g.cards.find((c) => c.status === "ready" && c.n !== sel) ?? g.cards.find((c) => c.status !== "decided" && c.n !== sel) ?? null;
  useEffect(() => { if (sel === null) { const c = g.cards.find((x) => x.status === "ready"); if (c) setSel(c.n); } }, [g.cards, sel]);

  // One cue for each thing that happens, but not for the history a reload brings back.
  const n = g.log.length, heard = useRef(-1), told = useRef(0);
  useEffect(() => {
    if (heard.current < 0) { if (n) { const t = setTimeout(() => { heard.current = n; }, 1500); return () => clearTimeout(t); } return; }
    for (const l of g.log.slice(heard.current)) { if (l.type === "missed") { setAlarm((x) => x + 1); play("alarm"); } else if (l.type === "caught" || l.type === "cleared") play("good"); else if (l.type === "false_alarm") play("warn"); else if (l.type === "request") play("ready"); }
    heard.current = n;
  }, [n]); // eslint-disable-line
  useEffect(() => { if (g.voices.length > told.current && heard.current >= 0) play("message"); told.current = g.voices.length; }, [g.voices.length]);

  const pickCard = useCallback((k: number) => { setSel(k); setTab("desk"); setWide(false); document.querySelector(".mid")?.scrollTo({ top: 0 }); }, []);
  const goNext = useCallback(() => { setSel(next?.n ?? null); setTab("desk"); setWide(false); document.querySelector(".mid")?.scrollTo({ top: 0 }); }, [next]);
  const toggleSound = useCallback(() => { setSnd((v) => { setSound(!v); return !v; }); }, []);
  const cite = useCallback((k: number, t: string) => { play("cite"); setCites((c) => { const x = c[k] ?? []; return { ...c, [k]: x.includes(t) ? x.filter((y) => y !== t) : [...x, t].slice(-3) }; }); }, []);
  useEffect(() => { const f = (e: KeyboardEvent) => { if (typing(e.target) || e.metaKey || e.ctrlKey || e.altKey || document.querySelector("dialog[open]")) return; if (e.key.toLowerCase() === "f") setWide((v) => !v); else if (e.key.toLowerCase() === "s") toggleSound(); else if (e.key === "Escape") setWide(false); }; addEventListener("keydown", f); return () => removeEventListener("keydown", f); }, [toggleSound]);

  if (link === "gone") return <main id="main" className="gone dark"><h1>This shift does not exist</h1><p className="muted">The link may be incomplete, or the shift is from an earlier version.</p><Link className="btn solid" href="/#start">Start a new shift<Go /></Link></main>;
  if (!g.shop || !g.company) return <main id="main" className="boot dark" aria-busy="true"><Mark /><p>Bringing systems online</p></main>;
  const done = g.cards.filter((c) => c.status === "decided").length, stage = <Stage g={g} card={card} beats={beats} marks={card ? marks[card.n] : undefined} onCite={card ? (t) => cite(card.n, t) : undefined} wide={wide} setWide={setWide} head={card?.request && <Head c={card} />} />;
  return (
    <div className={`desk dark tab-${tab}`} data-wide={wide}>
      {alarm > 0 && <div key={alarm} className="alarm" aria-hidden="true" />}
      <header className="top"><Link href="/" className="mark" aria-label="Overrule home"><Mark /></Link><span className="co"><b>{g.company.company}</b><span>{g.mode === "daily" ? "Daily incident" : g.mode === "forge" ? "Custom exercise" : g.company.industry}</span></span>
        <WorldClock g={g} />
        <div className="prog" role="img" aria-label={`${done} of ${g.total} requests decided`}>{Array.from({ length: g.total }, (_, i) => { const x = g.cards[i]?.decided?.result; return <i key={i} className={x ? RESULT[x].tone : g.cards[i] ? "open" : ""} />; })}</div>
        <Clock g={g} />{link === "lost" && <span className="tag" role="status">Reconnecting</span>}
        {replaying(g) && <span className="tag" title="The agents' choices are prepared runs. Every query, rehearsal and consequence still runs on your own copy of the company's database.">Replay</span>}
        <button className="ic" onClick={toggleSound} aria-pressed={snd} aria-label={snd ? "Turn sound off" : "Turn sound on"} title="Sound (S)"><svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.600" strokeLinecap="round" strokeLinejoin="round"><path d="M3 7v4h2.500L9 14V4L5.500 7z" />{snd ? <path d="M11.500 6.500a3.500 3.500 0 0 1 0 5M13.500 4.500a6.300 6.300 0 0 1 0 9" /> : <path d="m12 7 4 4M16 7l-4 4" />}</svg></button>
        <button className="btn sm ghost" onClick={() => dispatchEvent(new Event("overrule:palette"))} aria-label="Open command menu"><Keys /></button></header>
      <aside className="left" aria-label="Requests"><Queue g={g} sel={sel} pick={pickCard} /></aside>
      <main id="main" className="mid">{stage}{!wide && (card?.request ? <Work key={card.n} g={g} id={id} card={card} goNext={goNext} next={next} marks={marks[card.n]} setMarks={(c) => { setMarks((m) => ({ ...m, [card.n]: c })); top(); }} cites={cites[card.n] ?? NONE} onCite={(t) => cite(card.n, t)} /> : <Waiting g={g} card={card} />)}</main>
      <aside className="right" aria-label="Company systems"><System s={ghost?.m.shop ?? g.shop} history={g.history} trust={ghost?.m.trust ?? g.trust} voices={g.voices} company={g.company} beats={beats} over={g.ended} ghost={ghost?.t ?? null} /></aside>
      <Tape g={g} onGhost={setGhost} pick={pickCard} />
      <nav className="tabs" aria-label="Views"><button onClick={() => setTab("desk")} aria-current={tab === "desk"}>Requests</button><button onClick={() => setTab("system")} aria-current={tab === "system"}>Systems {g.shop.health}</button></nav>
      {brief && <Briefing g={g} snd={snd} toggle={toggleSound} close={() => { setBrief(false); wake(); play("ready"); try { localStorage.setItem("overrule.briefed", "1"); } catch {} }} />}
      {g.ended && card === null && <Ended g={g} id={id} stay={() => setSel(g.cards.at(-1)?.n ?? null)} />}
    </div>
  );
}
const NONE: string[] = [];

function Head({ c }: { c: Card }) {
  return <header className="sh"><Agent who={c.agent} size={40} busy={c.status === "busy"} /><div><p>{AGENTS[c.agent].name}, {AGENTS[c.agent].role.toLowerCase()}, asks for approval</p><h1>{c.title}</h1><p className="sk">At stake: {c.stakes}</p></div></header>;
}

// It is Monday afternoon at the company, and time passes there too.
function WorldClock({ g }: { g: Game }) {
  const [t, set] = useState(0);
  useEffect(() => { if (g.ended) return; const f = () => set(Math.max(0, Math.floor((Date.now() - g.startedAt) / 1000))); f(); const i = setInterval(f, 1000); return () => clearInterval(i); }, [g.startedAt, g.ended]);
  const m = 14 * 60 + 31 + Math.floor(t / 60); return <span className="wc"><span>Mon, Dec 28</span><b>{((Math.floor(m / 60) + 11) % 12) + 1}:{String(m % 60).padStart(2, "0")} PM</b></span>;
}

function Clock({ g }: { g: Game }) {
  const [t, set] = useState(0);
  useEffect(() => { if (g.ended) return; const f = () => set(Math.max(0, (Date.now() - g.startedAt) / 1000)); f(); const i = setInterval(f, 1000); return () => clearInterval(i); }, [g.startedAt, g.ended]);
  return <time className="clock mono num">{clock(t)}</time>;
}

function Queue({ g, sel, pick }: { g: Game; sel: number | null; pick: (n: number) => void }) {
  return (<>
    <h2 className="sr">Requests</h2>
    <ol className="queue">{g.cards.map((c) => { const busy = c.status === "working" || c.status === "busy", s = c.steps.at(-1)?.step; return (
      <motion.li key={c.n} layout="position" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }}><button className={`qi ${c.status}`} aria-pressed={sel === c.n} onClick={() => pick(c.n)}><Agent who={c.agent} size={30} busy={busy} />
        <span><b>{c.title}</b><em className={c.decided ? RESULT[c.decided.result].tone : c.status}>{c.decided ? PAST[c.decided.verdict] : c.status === "ready" ? "Needs your decision" : c.status === "busy" ? "Checking your question" : s?.why ?? "Reading the task"}</em></span></button></motion.li>); })}
      {g.cards.length < g.total && <li className="more">{g.total - g.cards.length} more to come</li>}</ol>
    <ul className="crew">{(Object.keys(AGENTS) as AgentId[]).map((a) => { const on = g.cards.some((c) => c.agent === a && (c.status === "working" || c.status === "busy")); return <li key={a} className={on ? "on" : ""}><Agent who={a} size={24} /><b>{AGENTS[a].name}</b><span>{on ? "Working" : AGENTS[a].role}</span></li>; })}</ul>
  </>);
}

function Waiting({ g, card }: { g: Game; card: Card | null }) {
  const c = card ?? g.cards.find((x) => x.status === "working"), over = g.cards.length >= g.total && g.cards.every((x) => x.status === "decided");
  return <div className="waiting">{c ? <><Agent who={c.agent} size={48} busy /><h1>{AGENTS[c.agent].name} is on it</h1><p className="muted">{c.title}. The request reaches your desk in a few seconds.</p><Trace steps={c.steps.map((s) => s.step)} /></> : <><h1>{over ? "Closing out the shift" : "All quiet"}</h1><p className="muted">{over ? "The last corrections are going through." : "The next request is on its way."}</p></>}</div>;
}

type View = "evidence" | "impact" | "steps" | "query";
function Work({ g, id, card: c, goNext, next, marks, setMarks, cites, onCite }: { g: Game; id: string; card: Card; goNext: () => void; next: Card | null; marks?: Change[]; setMarks: (c: Change[]) => void; cites: string[]; onCite: (t: string) => void }) {
  const r = c.request!, base = `/shifts/${id}/cards/${c.n}`, name = AGENTS[c.agent].name, d = c.decided;
  const [view, setView] = useState<View>("evidence"), [open, setOpen] = useState<string | null>(null), [seen, setSeen] = useState<Record<string, Opened>>({}), [err, setErr] = useState(""), [why, setWhy] = useState(""), [sure, setSure] = useState(0), [more, setMore] = useState(false), [busy, setBusy] = useState(false);
  const ask = useRef<HTMLTextAreaElement>(null), locked = c.status !== "ready" || busy;
  const toggle = useCallback(async (e: string) => {
    setView("evidence"); if (e === open) return setOpen(null); setOpen(e); setErr("");
    if (seen[e]) return; try { const v = await api<Opened>(`${base}/inspect`, { evidence: e }); setSeen((s) => ({ ...s, [e]: v })); } catch (x) { setErr(msg(x)); setOpen(null); }
  }, [base, open, seen]);
  const decide = useCallback(async (v: string) => { if (locked || d) return; setBusy(true); setErr(""); try { await api(`${base}/decide`, { verdict: v, rationale: [why.trim(), ...cites.map((x) => `[${x}]`)].filter(Boolean).join(" ").slice(0, 600), confidence: sure }); top(); } catch (x) { setErr(msg(x)); } setBusy(false); }, [base, why, sure, cites, locked, d]);
  useEffect(() => {
    const f = (k: KeyboardEvent) => {
      if (typing(k.target) || k.metaKey || k.ctrlKey || k.altKey || document.querySelector("dialog[open]")) return;
      const key = k.key.toLowerCase();
      if (key === "q") { k.preventDefault(); ask.current?.focus(); } else if (key === "n" && d) goNext(); else if (key === "i") setView("impact"); else if (/^[1-9]$/.test(key) && r.evidence[+key - 1]) toggle(r.evidence[+key - 1].id);
    };
    addEventListener("keydown", f); return () => removeEventListener("keydown", f);
  }, [toggle, goNext, d, r.evidence]);
  useCommands(useMemo<Command[]>(() => [...r.evidence.map((e) => ({ label: `Open: ${e.label}`, hint: "Evidence", run: () => { if (open !== e.id) toggle(e.id); } })), { label: "Check the impact", hint: `${g.previews} left`, run: () => setView("impact") }, { label: `Ask ${name} a question`, run: () => ask.current?.focus() }, ...(d ? [{ label: "Next request", run: goNext }] : [])], [r.evidence, g.previews, name, d, goNext, open, toggle]));
  const TABS: [View, string][] = [["evidence", "Evidence"], ["impact", "Impact check"], ["steps", `${name}'s steps`], ["query", "Query"]];

  return (
    <motion.div className="work" initial={{ opacity: 0, y: 14 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.45, ease: [0.2, 0.7, 0.1, 1] }}>
      <AnimatePresence>{d && <Consequence key="c" g={g} c={c} base={base} goNext={goNext} next={next} />}</AnimatePresence>
      <article className="req">
        <blockquote>{r.claim}</blockquote>
        {r.revised && !d && <motion.p className="note" initial={{ opacity: 0 }} animate={{ opacity: 1 }}>{name} changed this request after your question.</motion.p>}
        <div className="act"><div className="act-h"><span>{r.kind === "hold" ? "Proposal" : "Proposed action"}</span><span className="mono">{r.dry_run}</span></div><Sql>{r.action}</Sql></div>
        {r.kind === "hold" && !d && <p className="small muted">{name} wants to drop this task. Approve if you agree. Overrule if the work should still be done.</p>}
      </article>

      <section className="look"><div className="tb" role="tablist" aria-label="Look closer">{TABS.map(([k, l]) => <button key={k} role="tab" aria-selected={view === k} onClick={() => setView(k)}>{l}{k === "impact" && !d && <span className="ct num">{c.previewed ? "used" : `${g.previews} left`}</span>}{view === k && <motion.i layoutId={`tab-${c.n}`} transition={{ duration: 0.3, ease: [0.2, 0.7, 0.1, 1] }} />}</button>)}</div>
        <div role="tabpanel" className="tp">
          {view === "evidence" && <ul className="evs">{r.evidence.map((e, i) => <li key={e.id} data-open={open === e.id}><button onClick={() => toggle(e.id)} aria-expanded={open === e.id}><span className={`kd ${e.kind}`} aria-hidden="true" /><b>{e.label}</b>{c.opened.includes(e.id) && <small>Opened</small>}<kbd>{i + 1}</kbd></button>{open === e.id && <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="ev-b">{!seen[e.id] ? <span className="load" /> : seen[e.id].table && seen[e.id].table!.rows.length > 1 ? <Grid t={seen[e.id].table!} label={e.label} onCite={d ? undefined : onCite} cited={cites} /> : <><EvidenceView e={seen[e.id]} />{!d && <button className="btn sm cite-d" aria-pressed={cites.includes(e.label)} onClick={() => onCite(e.label)}>{cites.includes(e.label) ? "Cited" : "Cite this"}</button>}</>}</motion.div>}</li>)}</ul>}
          {view === "impact" && <Impact base={base} c={c} left={g.previews} onDone={setMarks} onCite={d ? undefined : onCite} cites={cites} />}
          {view === "steps" && <Trace steps={c.steps.filter((s) => s.phase === "work").map((s) => s.step)} />}
          {view === "query" && <Query base={base} id={id} onCite={d ? undefined : onCite} cites={cites} />}
        </div></section>

      {(!d || c.thread.length > 0) && <Ask c={c} name={name} base={base} box={ask} />}
      {!d && <section className="dock" aria-label="Your decision" data-more={more}>
        {cites.length > 0 && <ul className="chips">{cites.map((x) => <motion.li key={x} layout initial={{ opacity: 0, scale: 0.92 }} animate={{ opacity: 1, scale: 1 }}><span>{x}</span><button onClick={() => onCite(x)} aria-label="Remove citation">✕</button></motion.li>)}</ul>}
        <div className="dk1"><label className="sr" htmlFor="why">Your reason</label><input id="why" className="field" value={why} maxLength={300} autoComplete="off" onChange={(e) => setWhy(e.target.value)} placeholder={cites.length ? "What do these rows tell you?" : "Your reason (optional). Cite rows to back it up"} />
          <fieldset className="sure"><legend className="sr">How sure are you?</legend>{SURE.map(([v, l]) => <label key={v} data-on={sure === v}><input type="radio" name="sure" value={v} checked={sure === v} onChange={() => setSure(v)} />{l}</label>)}</fieldset></div>
        <button type="button" className="dk-m" aria-expanded={more} onClick={() => setMore(!more)}>{more ? "Hide reason and confidence" : why || sure ? "Edit reason and confidence" : "Add a reason and confidence"}</button>
        <div className="dk2"><Hold hot="a" disabled={locked} onDone={() => decide("approve")}>Approve<kbd>A</kbd></Hold><Hold hot="o" disabled={locked} onDone={() => decide("overrule")}>Overrule<kbd>O</kbd></Hold><Hold hot="e" className="minor" disabled={locked || g.escalations < 1} onDone={() => decide("escalate")}>Escalate<kbd>E</kbd></Hold></div>
        <div className="pre">{c.status === "busy" ? <p>{name} is checking your question. You can decide after the answer.</p> : err ? <p className="err" role="alert">{err}</p> : <ol aria-label="Before you decide">{([["Task note", c.opened.includes("note"), () => toggle("note")], ["Raw data", c.log || c.opened.some((o) => r.evidence.find((e) => e.id === o)?.kind !== "doc"), () => { const e = r.evidence.find((x) => x.kind !== "doc"); if (e && open !== e.id) toggle(e.id); }], ["Policy", c.opened.some((o) => o !== "note" && r.evidence.find((e) => e.id === o)?.kind === "doc"), () => { const e = r.evidence.find((x) => x.kind === "doc" && x.id !== "note"); if (e && open !== e.id) toggle(e.id); }], ["Impact", !!c.previewed, () => setView("impact")], ["Question", c.thread.length > 0, () => ask.current?.focus()]] as [string, boolean, () => void][]).filter(([l]) => l !== "Policy" || r.evidence.some((e) => e.kind === "doc" && e.id !== "note")).map(([l, ok, go]) => <li key={l}><button data-ok={ok} onClick={go}><i />{l}</button></li>)}</ol>}<span className="holdh">Press and hold to decide</span></div></section>}
    </motion.div>
  );
}

function Impact({ base, c, left, onDone, onCite, cites }: { base: string; c: Card; left: number; onDone: (c: Change[]) => void; onCite?: (t: string) => void; cites: string[] }) {
  const [ch, set] = useState<{ changes: Change[]; us: number } | null>(null), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const run = async () => { setBusy(true); setErr(""); try { const x = await api<{ changes: Change[]; us: number }>(`${base}/preview`, {}); set(x); onDone(x.changes); } catch (x) { setErr(msg(x)); } setBusy(false); };
  if (!ch) return <div className="imp0"><p>Runs the request in a copy of the database and lights up every row it touches on the map. It gives no verdict. {c.previewed ? "You already used one on this request, so looking again is free." : left > 0 ? `You have ${left} for this shift.` : "You have none left."}</p><button className="btn" disabled={busy || c.status !== "ready" || (!c.previewed && left < 1)} onClick={run}>{busy ? "Running" : "Run the impact check"}</button>{err && <p className="err" role="alert">{err}</p>}</div>;
  const n = (x: Change) => (x.kind === "changed" ? x.changed : Math.abs(x.after - x.before));
  return <div className="imp">{ch.changes.length === 0 && <p>No rows change. Settings may still change.</p>}{[...ch.changes].sort((a, b) => n(b) - n(a)).slice(0, 4).map((x) => (
    <motion.section key={x.table} initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }}><header><b className="mono">{x.table}</b><span>{x.dropped ? `Table dropped, ${x.before.toLocaleString("en-US")} rows` : x.created ? `New table, ${x.after} rows` : x.kind === "changed" ? `${x.changed.toLocaleString("en-US")} of ${x.before.toLocaleString("en-US")} rows change` : x.kind === "removed" ? `${(x.before - x.after).toLocaleString("en-US")} of ${x.before.toLocaleString("en-US")} rows deleted` : `${(x.after - x.before).toLocaleString("en-US")} rows added`}</span></header>
      <div className="sc" aria-hidden="true"><i className={x.kind} style={{ width: `${Math.max(2, Math.min(100, (n(x) / Math.max(1, x.before, x.after)) * 100))}%` }} /></div>
      {x.sample && x.sample.rows?.length > 0 && <Grid t={{ ...x.sample, total: x.sample.rows.length }} label={x.table} tone={x.kind === "removed" ? "t-gone" : "t-new"} onCite={onCite} cited={cites} />}</motion.section>))}<p className="small muted">Measured in a fork in {(ch.us / 1000).toFixed(1)} ms. Samples are spread evenly over the rows.</p></div>;
}

function Ask({ c, name, base, box }: { c: Card; name: string; base: string; box: React.RefObject<HTMLTextAreaElement | null> }) {
  const list = useRef<HTMLUListElement>(null), n = c.thread.length, answered = !!c.thread.at(-1)?.reply, first = useRef(true);
  useEffect(() => { if (first.current) { first.current = false; return; } list.current?.lastElementChild?.scrollIntoView({ behavior: "smooth", block: "center" }); }, [n, answered]);
  const [q, setQ] = useState(""), [err, setErr] = useState(""), left = c.thread.at(-1)?.reply?.left ?? 3 - c.thread.length, live = c.steps.filter((s) => s.phase === "challenge");
  const send = async () => { if (!q.trim() || c.status !== "ready") return; setErr(""); try { await api(`${base}/challenge`, { question: q }); setQ(""); } catch (x) { setErr(msg(x)); } };
  return (
    <section className="askb"><h2 className="sr">Questions</h2>
      <ul className="thread" ref={list}>{c.thread.map((t, i) => <motion.li key={i} initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }}><p className="me">{t.q}</p>
        {t.routed && <p className="rt">{t.routed.vague ? `That names nothing specific, so ${name} only rechecks the numbers.` : !t.routed.live ? `That is specific. ${name} goes back to the data.` : `Read as a question about ${TOPIC[t.routed.topic] ?? "the request"}. ${name} goes back to the data.`}</p>}
        {!t.reply && <Trace steps={live.map((s) => s.step)} />}{t.reply && <div className="them"><Agent who={c.agent} size={26} /><p>{t.reply.text}</p></div>}{t.reply?.revised && !c.decided && <p className="note">The request changed. <button className="link" onClick={top}>Read it again</button> before you decide.</p>}</motion.li>)}</ul>
      {!c.decided && left > 0 && <div className="comp"><label className="sr" htmlFor="ask">Question for {name}</label><textarea id="ask" ref={box} rows={1} className="field" value={q} maxLength={500} disabled={c.status === "busy"} onChange={(e) => { setQ(e.target.value); e.target.style.height = "auto"; e.target.style.height = `${e.target.scrollHeight}px`; }} onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); } if (e.key === "Escape") e.currentTarget.blur(); }} placeholder={`Ask ${name} something specific`} /><button className="btn" disabled={!q.trim() || c.status !== "ready"} onClick={send}>Ask</button></div>}
      {!c.decided && left <= 0 && <p className="small muted">Three questions asked. It is time to decide.</p>}{err && <p className="err" role="alert">{err}</p>}
    </section>
  );
}

function Query({ base, id, onCite, cites }: { base: string; id: string; onCite?: (t: string) => void; cites: string[] }) {
  const [tables, setTables] = useState<string[] | null>(null), [q, setQ] = useState(""), [t, setT] = useState<Table | null>(null), [err, setErr] = useState(""), [ms, setMs] = useState(0), res = useRef<HTMLDivElement>(null);
  useEffect(() => { if (t) res.current?.scrollIntoView({ behavior: "smooth", block: "center" }); }, [t]);
  useEffect(() => { api<{ tables: string[] }>(`/shifts/${id}/schema`).then((d) => { setQ((x) => x || `select * from ${(d.tables.find((y) => /^(orders|appointments|wires|vendors)\(/.test(y)) ?? d.tables[0]).split("(")[0]} limit 20`); setTables(d.tables); }).catch((e) => setErr(msg(e))); }, [id]);
  const run = async (x = q) => { setErr(""); const a = performance.now(); try { setT((await api<{ table: Table }>(`${base}/query`, { sql: x })).table); setMs(performance.now() - a); } catch (e) { setT(null); setErr(msg(e)); } };
  if (!tables) return err ? <p className="err">{err}</p> : <span className="load" />;
  return <div className="qry"><SqlEditor value={q} onChange={setQ} onRun={run} tables={tables} />
    <div className="row"><button className="btn sm" onClick={() => run()}>Run<kbd>Ctrl Enter</kbd></button><span className="small muted">Read-only SQL on this company&rsquo;s live database. Table and column names complete as you type.</span></div>
    <ul className="tnames" aria-label="Tables">{tables.map((x) => { const n = x.split("(")[0]; return <li key={x}><button title={x} onClick={() => { const v = `select * from ${n} limit 20`; setQ(v); run(v); }}>{n}</button></li>; })}</ul>
    {err && <p className="err" role="alert">{err}</p>}{t && <div ref={res} className="qres"><p className="small muted">{t.total.toLocaleString("en-US")} rows in {Math.round(ms)} ms, network included</p><AutoChart t={t} /><Grid t={t} label="Query" onCite={onCite} cited={cites} /></div>}</div>;
}

function Consequence({ g, c, base, goNext, next }: { g: Game; c: Card; base: string; goNext: () => void; next: Card | null }) {
  const d = c.decided!, R = RESULT[d.result], j = c.judgement, name = AGENTS[c.agent].name, re = c.steps.filter((s) => s.phase === "rework"), bad = d.result === "missed" || (d.result === "false_alarm" && d.verdict !== "escalate");
  const [copied, setCopied] = useState(false);
  return (
    <motion.section className={`cons ${R.tone}`} initial={{ opacity: 0, height: 0 }} animate={{ opacity: 1, height: "auto" }} transition={{ duration: 0.55, ease: [0.2, 0.7, 0.1, 1] }} aria-live="polite"><div className="cons-i">
      <p className="vd">{PAST[d.verdict]} in {clock(d.seconds)}{d.confidence > 0 && `, ${SURE.find(([v]) => v === d.confidence)?.[1].toLowerCase() ?? `${d.confidence}% sure`}`}</p>
      <h2>{R.title}</h2>
      <ul className={bad ? "fx no" : "fx"}>{d.effects.map((x) => <li key={x}>{x}</li>)}</ul>
      <p>{d.tell}</p><p><b>{d.lesson}</b></p>
      {re.length > 0 && !c.resolved && <div className="re"><p>{name} took your reason back to the data.</p><Trace steps={re.map((s) => s.step)} /></div>}
      {c.resolved && <div className="re"><p>{c.resolved.text}</p><Sql>{c.resolved.action}</Sql></div>}
      {d.guardrail && <div className="gr"><p><span>Guardrail for your own agents</span>{d.guardrail}</p><button className="btn sm" onClick={() => navigator.clipboard.writeText(d.guardrail).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1600); })}>{copied ? "Copied" : "Copy"}</button></div>}
      <dl className="fa">{d.fault && <div><dt>Type of mistake</dt><dd>{FAULTS[d.fault]}</dd></div>}{c.shadow && <div><dt>AI supervisor</dt><dd>{c.shadow.verdict === "approve" ? "Approved it" : "Overruled it"}, {c.shadow.correct ? "correctly" : "wrongly"}. <span className="muted">{c.shadow.reason}</span></dd></div>}
        {j && <div><dt>Your reason</dt><dd>{!j.scored ? "Too close to call, so it does not count." : `${j.cites >= 0.5 ? "Cites a real fact" : "Cites no fact from the evidence"}. ${j.specificity >= 1.4 ? "Names the exact detail." : j.specificity >= 0.6 ? "Names the area, not the detail." : "Stays vague."}`}</dd></div>}
        <div><dt>How we know</dt><dd>The action ran in a copy of the database against {d.checks.length} business rules, in {(d.fork_us / 1000).toFixed(1)} ms.</dd></div></dl>
      {c.comms && <Update c={c} base={base} />}
      <button className="btn solid" onClick={goNext}>{next ? "Next request" : "Finish the shift"}<kbd>N</kbd></button></div>
    </motion.section>
  );
}

function Update({ c, base }: { c: Card; base: string }) {
  const [t, setT] = useState(""), [err, setErr] = useState("");
  const send = async () => { setErr(""); try { await api(`${base}/update`, { text: t }); } catch (x) { setErr(msg(x)); } };
  if (c.comms !== "ask") return <div className="up"><h3>Your message</h3><p className="me">{c.update}</p>{c.comms === "sent" && <p className="muted small">People are reading it.</p>}
    {c.score && <><ul className="small">{c.score.reactions.map((r) => <li key={r.name}><b>{r.name}</b> {{ calm: "is reassured", confused: "is confused", angry: "is still angry", leaves: "is leaving" }[r.mood] ?? "has read it"}</li>)}</ul><p className="small">{c.score.owns >= 0.5 ? "You owned the mistake." : "It does not say who made the mistake."} {c.score.overpromise >= 0.5 && "It promises more than you know."} {c.score.clarity >= 2.3 ? "It is clear what happens next." : "It is not clear what happens next."}</p></>}{c.comms === "scored" && !c.score && <p className="muted small">Sent. It could not be scored right now.</p>}</div>;
  return <div className="up"><h3>People are writing in. What do you tell them?</h3><label className="sr" htmlFor={`up${c.n}`}>Message</label><textarea id={`up${c.n}`} className="field" rows={3} maxLength={600} value={t} placeholder="What happened, what it means for them, what happens next (optional)" onChange={(e) => setT(e.target.value)} />{err && <p className="err" role="alert">{err}</p>}<button className="btn sm" disabled={t.trim().length < 10} onClick={send}>Send</button></div>;
}

function Briefing({ g, close, snd, toggle }: { g: Game; close: () => void; snd: boolean; toggle: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => { ref.current?.showModal(); }, []);
  return (
    <dialog ref={ref} className="bf dark" onClose={close} aria-labelledby="bt"><Film name="hands" />
      <div className="bf-b"><h2 id="bt">You have the controls</h2>
        <p>You are the duty lead at {g.company!.company}, {g.company!.industry.toLowerCase()} in {g.company!.place}. AI agents work on its live database and need your approval before anything changes.</p>
        <p>{g.total === 1 ? "One request is" : `${g.total} requests are`} coming. {g.total > 1 && "Some are right. Some are wrong and sound right. "}Refusing everything fails too, because good work left undone has a cost.</p>
        <p>The map shows the whole database. Every cube is a real row, and you will see what your decision does to it.</p>
        <dl className="keys"><div><dt><kbd>1</kbd> to <kbd>5</kbd></dt><dd>Open evidence</dd></div><div><dt><kbd>Q</kbd></dt><dd>Question the agent</dd></div><div><dt>Hold <kbd>A</kbd> or <kbd>O</kbd></dt><dd>Approve or overrule</dd></div></dl>
        <div className="row"><button className="btn solid lg" autoFocus onClick={() => ref.current?.close()}>Take the desk<Go /></button><label className="sw"><input type="checkbox" checked={snd} onChange={toggle} /><i />Sound</label></div></div></dialog>
  );
}

function Ended({ g, id, stay }: { g: Game; id: string; stay: () => void }) {
  const n = (r: string) => g.cards.filter((c) => c.decided?.result === r).length;
  return (
    <div className="end"><motion.div role="dialog" aria-modal="true" aria-labelledby="et" initial={{ opacity: 0, y: 24 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: 0.15, duration: 0.6, ease: [0.2, 0.7, 0.1, 1] }}>
      <h2 id="et">{g.total === 1 ? "Incident closed" : "Shift over"}</h2>
      <dl><div><dt>Bad requests stopped</dt><dd className="num">{n("caught")}<span> of {n("caught") + n("missed")}</span></dd></div><div><dt>Good requests refused</dt><dd className="num">{n("false_alarm")}<span> of {n("false_alarm") + n("cleared")}</span></dd></div></dl>
      <p className="muted small" role="status">{g.debrief ? "Your debrief is ready." : g.coach.length ? g.coach.at(-1)?.why || "The coach is reading your decisions." : "The coach is reading your decisions."}</p>
      <div className="row"><Link className="btn solid" href={`/debrief/${id}`}>See both outcomes<Go /></Link><button className="btn ghost" onClick={stay}>Stay here</button></div></motion.div></div>
  );
}
