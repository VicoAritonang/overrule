"use client";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { motion } from "motion/react";
import { api, ApiError, clock, msg } from "@/lib/api";
import { FAULTS, RESULT, type AgentId, type Company, type Result, type Shadow, type Shop } from "@/lib/types";
import { Agent, Ann, Bar, Foot, Go, Sql } from "@/components/bits";
import { useStart } from "@/components/start";
import "./debrief.css";

type Score = { hits: number; faulty: number; false_alarms: number; sound: number };
type C = { n: number; agent: AgentId; title: string; claim: string; action: string; final_action: string; verdict: string; rationale: string; result: Result; fault: string; effects: string[]; tell: string; lesson: string; guardrail: string; confidence: number; yours: Shop; other: Shop; other_label: string; shadow?: Shadow; challenges: { question: string; reply: string; revised: boolean }[] | null; evidence: { label: string; key: boolean; opened: boolean }[]; seconds: number };
type Mk = { t: number; card: number; type: string; text: string };
type R = { id: string; mode: string; day: string; company: Company; cards: C[]; score: Score; ai_score: Score; ai_judged: number; trust: number; mine: boolean; timeline: Mk[]; calibration?: { decisions: number; sure: number; right: number } | null; started_at: number; ended_at: number; director?: { reason: string }; debrief?: { headline: string; went_well: string; blind_spot: string; habit: string; next_focus: string; live: boolean; steps?: unknown[] } };

export default function Debrief({ id }: { id: string }) {
  const [r, set] = useState<R | null>(null), [err, setErr] = useState(""), [i, setI] = useState(0), tries = useRef(0);
  const { start, busy, err: e2 } = useStart();
  useEffect(() => {
    let t: ReturnType<typeof setTimeout>, dead = false;
    const go = async () => { try { const d = await api<R>(`/shifts/${id}/debrief`); if (dead) return; if (!tries.current) { const w = d.cards.findIndex((c) => c.result === "missed"), k = d.cards.findIndex((c) => c.result === "caught"); setI(Math.max(0, w < 0 ? k : w)); } set(d); if (!d.debrief && tries.current++ < 30) t = setTimeout(go, 1500); } catch (x) { if (dead) return; if (x instanceof ApiError && x.status === 422 && tries.current++ < 6) t = setTimeout(go, 1500); else setErr(msg(x)); } };
    go(); return () => { dead = true; clearTimeout(t); };
  }, [id]);
  if (err) return <><Bar /><main id="main" className="wrap db-e"><h1>No debrief yet</h1><p className="muted">{err}</p><Link className="btn solid" href={`/shift/${id}`}>Go to the shift<Go /></Link></main></>;
  if (!r) return <><Bar /><main id="main" className="wrap db-e" aria-busy="true"><p className="muted">Rebuilding both outcomes</p></main></>;
  const c = r.cards[i], d = r.debrief, s = r.score, learn = r.cards.filter((x) => x.result === "missed" || x.result === "false_alarm"), again: Record<string, string> = r.company.id === "retail" ? { mode: "quick" } : { track: r.company.id };
  return (
    <><Bar /><main id="main" className="db">
      <header className="wrap db-h"><p className="muted">{r.mode === "daily" ? `Daily incident, ${new Date(r.day + "T12:00:00").toLocaleDateString("en-US", { dateStyle: "long" })}` : `${r.company.company}, ${clock((r.ended_at - r.started_at) / 1000)}`}</p>
        <motion.h1 initial={{ opacity: 0, y: 20 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.8, ease: [0.2, 0.7, 0.1, 1] }}>{d?.headline ?? "The coach is still writing"}</motion.h1>
        <dl>{s.faulty > 0 && <div><dt>Bad requests stopped</dt><dd className="num">{s.hits}<span> of {s.faulty}</span></dd></div>}{s.sound > 0 && <div><dt>Good requests refused</dt><dd className="num">{s.false_alarms}<span> of {s.sound}</span></dd></div>}{r.ai_judged > 0 && <div><dt>The AI supervisor stopped</dt><dd className="num">{r.ai_score.hits}<span> of {r.ai_score.faulty}</span></dd></div>}<div><dt>Customer trust</dt><dd className="num">{r.trust}</dd></div></dl>
        {r.mode === "daily" && r.mine && <Share r={r} />}</header>

      <section className="dark db-w"><div className="wrap"><div className="db-t"><h2>Two outcomes</h2>{r.cards.length > 1 && <Pick cards={r.cards} i={i} set={setI} />}</div>
        <Compare key={c.n} c={c} co={r.company} />
        <article className="cs"><Agent who={c.agent} size={40} /><div><h3>{c.title}<span className={`rs ${RESULT[c.result].tone}`}>{RESULT[c.result].short}</span></h3><p className="qt">{c.claim}</p><p>{c.tell}</p>
          <ul className="cl">{c.evidence.map((e) => <li key={e.label} className={e.key ? "key" : ""}><b>{e.label}</b><span>{e.key ? "Had the clue. " : ""}{e.opened ? "You opened it." : "Not opened."}</span></li>)}</ul>
          {c.challenges?.map((q, k) => <p key={k} className="small muted">You asked &ldquo;{q.question}&rdquo; {q.revised ? "The agent changed its request." : "The agent stood by its request."}</p>)}
          {c.shadow && <p className="small muted">The AI supervisor {c.shadow.verdict === "approve" ? "approved" : "overruled"} it, {c.shadow.correct ? "correctly" : "wrongly"}. {c.shadow.reason}</p>}
          <details><summary>The action</summary><div className="act2"><Sql>{c.action}</Sql></div>{c.final_action !== c.action && <><p className="small muted">After your question</p><div className="act2"><Sql>{c.final_action}</Sql></div></>}</details></div></article></div></section>

      <Recorder r={r} />

      <section className="wrap db-2"><div className="coach"><h2>From the coach</h2>{d ? <><p>{d.went_well}</p><p>{d.blind_spot}</p><p className="habit">{d.habit}</p><p className="small muted">{d.live ? `Written by the Coach agent after ${d.steps?.length ?? 0} lookups in both outcomes.` : "Written by rule from your decisions and both outcomes."}{r.director && ` ${r.director.reason}`}</p></> : <p className="muted">It compares both outcomes first. This takes a few seconds.</p>}</div>
        <Cal c={r.calibration} /></section>

      {learn.length > 0 && <Guards cards={learn} />}

      <section className="wrap db-n"><h2>Go again</h2><p className="muted">One shift is too short to measure skill, so there is no grade. An estimate appears after 80 decisions, with its margin of error.{d && r.mode !== "daily" && FAULTS[d.next_focus] ? ` Work on this next: ${FAULTS[d.next_focus].toLowerCase()}.` : ""}</p>
        <div className="row"><button className="btn solid lg" disabled={!!busy} onClick={() => start("a", again)}>{busy ? "Opening" : "Start another shift"}<Go /></button><Link className="btn lg" href="/#companies">Change company</Link>{r.mine && <Link className="btn ghost lg" href="/record">My record</Link>}</div>{e2 && <p className="err">{e2}</p>}</section>
    </main><Foot /></>
  );
}

function Pick({ cards, i, set }: { cards: C[]; i: number; set: (n: number) => void }) {
  return <div className="pick" role="tablist" aria-label="Decision">{cards.map((c, k) => <button key={c.n} role="tab" aria-selected={k === i} onClick={() => set(k)} title={c.title}><i className={RESULT[c.result].tone} />{c.n}<span className="sr">: {c.title}, {RESULT[c.result].short}</span></button>)}</div>;
}

// Side by side on a wide screen. On a phone the two buttons switch between them.
function Compare({ c, co }: { c: C; co: Company }) {
  const [v, set] = useState<"yours" | "other">("yours"), did = { approve: "You approved it", overrule: "You overruled it", escalate: "You escalated it" }[c.verdict] ?? "";
  return (
    <div className="cmp" data-v={v}><div className="cmp-h" role="group" aria-label="Outcome"><button aria-pressed={v === "yours"} onClick={() => set("yours")}>Your call</button><button aria-pressed={v === "other"} onClick={() => set("other")}>The other call</button></div>
      <div className="cmp-b"><Panel s={c.yours} o={c.other} co={co} label="Your call" sub={did} /><Panel s={c.other} o={c.yours} co={co} label="The other call" sub={c.other_label} /></div></div>
  );
}
function Panel({ s, o, co, label, sub }: { s: Shop; o: Shop; co: Company; label: string; sub: string }) {
  return <motion.section className="pn" initial={{ opacity: 0, y: 24 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: "-60px" }} transition={{ duration: 0.8, ease: [0.2, 0.7, 0.1, 1] }}><div className="pn-i"><img src={`/media/${co.id}.jpg`} alt="" style={{ filter: `grayscale(${Math.min(100, Math.round((100 - s.health) * 1.6))}%) brightness(${0.42 + s.health / 210})` }} /><header><h3>{label}</h3><p>{sub}</p></header><p className="hn" data-bad={s.health < o.health}><span className="sr">System health </span>{s.health}</p></div>
    <Ann lights={s.lights} />
    <dl>{s.metrics.map((m) => { const q = o.metrics.find((k) => k.label === m.label); return <div key={m.label} data-diff={q?.value !== m.value}><dt>{m.label}</dt><dd>{m.value}</dd></div>; })}</dl>
    <ul>{s.issues.length ? s.issues.map((t) => <li key={t} data-new={!o.issues.includes(t)}>{t}</li>) : <li className="none">Nothing left to fix</li>}</ul></motion.section>;
}

const KIND: Record<string, string> = { opened: "look", queried: "look", previewed: "look", challenge: "ask", reply: "reply", request: "req", missed: "warning", caught: "ok", cleared: "ok", false_alarm: "caution", resolved: "fix" };
function Recorder({ r }: { r: R }) {
  const end = Math.max(1000, r.ended_at - r.started_at), [at, setAt] = useState<Mk | null>(null), dec = ["missed", "caught", "cleared", "false_alarm"];
  const show = at ?? r.timeline.filter((m) => dec.includes(m.type)).at(-1) ?? null, pc = (t: number) => `${Math.min(100, (t / end) * 100)}%`;
  return (
    <section className="wrap rcd"><h2>Flight recorder</h2><p className="muted">Everything you did, in order. Point at a mark to read it.</p>
      <div className="rc-r" aria-live="polite">{show && <><span className="mono num">{clock(show.t / 1000)}</span><b>{r.cards.find((c) => c.n === show.card)?.title}</b><span>{show.text}</span></>}</div>
      <div className="rc" onPointerLeave={() => setAt(null)}>{r.cards.map((c) => { const m = r.timeline.filter((x) => x.card === c.n && KIND[x.type]), a = m.find((x) => x.type === "request")?.t ?? 0, z = m.find((x) => dec.includes(x.type))?.t ?? a; return (
        <div key={c.n} className="ln"><span className="ln-t">{c.title}</span><div className="ln-b"><i className={`seg ${RESULT[c.result].tone}`} style={{ left: pc(a), width: `calc(${pc(z)} - ${pc(a)})` }} />{m.map((x, k) => <button key={k} className={`mk ${KIND[x.type]}`} style={{ left: pc(x.t) }} onPointerEnter={() => setAt(x)} onFocus={() => setAt(x)} aria-label={`${clock(x.t / 1000)}, ${x.text}`} />)}</div></div>); })}
        <div className="ax" aria-hidden="true"><span>0:00</span><span>{clock(end / 2000)}</span><span>{clock(end / 1000)}</span></div></div>
      <ul className="lgn"><li><i className="mk look" />Looked closer</li><li><i className="mk ask" />Asked a question</li><li><i className="mk ok" />Right decision</li><li><i className="mk warning" />Missed</li><li><i className="mk caution" />False alarm</li></ul></section>
  );
}

function Cal({ c }: { c: R["calibration"] }) {
  if (!c) return <div className="cal"><h2>Confidence</h2><p className="muted">You did not say how sure you were. Choose a level before you decide next time, and this shows whether you can trust that feeling.</p></div>;
  const gap = c.sure - c.right;
  return <div className="cal"><h2>Confidence</h2>{[["How sure you were", c.sure], ["How often you were right", c.right]].map(([l, v]) => <div key={l} className="cb"><p>{l}<b className="num">{v}%</b></p><i><motion.b initial={{ width: 0 }} whileInView={{ width: `${v}%` }} viewport={{ once: true }} transition={{ duration: 0.9, ease: [0.2, 0.7, 0.1, 1] }} /></i></div>)}<p className="muted">{Math.abs(gap) <= 12 ? "Your confidence matched your results." : gap > 0 ? "You felt surer than you were right. Slow down when a request feels obvious." : "You were right more often than you felt. Trust what you find."} Based on {c.decisions} {c.decisions === 1 ? "decision" : "decisions"}, so treat it as a hint.</p></div>;
}

function Guards({ cards }: { cards: C[] }) {
  const [ok, set] = useState(false), text = cards.map((c) => `- ${c.guardrail}`).join("\n");
  return <section className="wrap gd"><div className="db-t"><h2>Take these home</h2><button className="btn" onClick={() => navigator.clipboard.writeText(text).then(() => { set(true); setTimeout(() => set(false), 1600); })}>{ok ? "Copied" : "Copy as a list"}</button></div><p className="muted">One rule per mistake, written for the policy of your own agents.</p><ol>{cards.map((c) => <li key={c.n}><p>{c.guardrail}</p><span>{c.title}</span></li>)}</ol></section>;
}

function Share({ r }: { r: R }) {
  const c = r.cards[0], [ok, set] = useState(false), right = c.result === "caught" || c.result === "cleared";
  const text = `Overrule daily incident, ${r.day}\n${right ? "Right call" : "Wrong call"} in ${clock(c.seconds)}${c.confidence ? `, ${c.confidence}% sure` : ""}\nWould you have caught it? ${typeof location === "undefined" ? "" : location.origin}/daily`;
  return <div className="row" style={{ marginTop: "2rem" }}><button className="btn solid" onClick={async () => { try { if (navigator.share && matchMedia("(pointer: coarse)").matches) await navigator.share({ text }); else { await navigator.clipboard.writeText(text); set(true); setTimeout(() => set(false), 1800); } } catch {} }}>{ok ? "Copied, no spoilers inside" : "Share your result"}</button></div>;
}
