"use client";
import Link from "next/link";
import { useEffect, useState } from "react";
import { api, msg } from "@/lib/api";
import { AGENTS, FAULTS, type AgentId } from "@/lib/types";
import { LIVE } from "@/lib/measured";
import { Bar, Foot, Go } from "@/components/bits";
import "../../pages.css";

type WL = { caught: number; missed: number };
type D = { class: { code: string; name: string; simulated: boolean; assignment?: { finding: string; note: string; cards: string[] } }; owner: boolean; fault_order: string[]; map: (WL & { fault: string })[]; members: { name: string; decisions: number; caught: number; missed: number; false_alarms: number; cleared: number; by_fault: Record<string, WL> }[] };
type P = { plan: { finding: string; note: string; live: boolean }; cards: { title: string; agent: AgentId; fault: string }[]; saved: boolean };
// One hue, light to dark: the darker the cell, the more slipped through.
const RAMP = ["#fbeeec", "#f6d0cb", "#eda59d", "#dc6f65", "#b93a30"];
const shade = (w: WL) => { const n = w.caught + w.missed; if (!n) return { background: "transparent" }; const r = w.missed / n, i = Math.min(4, Math.floor(r * 5)); return { background: RAMP[i], color: i === 4 ? "#fff" : "var(--ink)" }; };

export default function View({ code }: { code: string }) {
  const [d, set] = useState<D | null>(null), [err, setErr] = useState(""), [p, setP] = useState<P | null>(null), [busy, setBusy] = useState(false);
  useEffect(() => { let t: ReturnType<typeof setTimeout>, dead = false; const go = () => api<D>(`/classes/${code}`).then((x) => { if (dead) return; set(x); if (!x.class.simulated) t = setTimeout(go, 8000); }).catch((e) => { if (!dead) setErr(msg(e)); }); go(); return () => { dead = true; clearTimeout(t); }; }, [code]);
  const plan = async () => { setBusy(true); setErr(""); try { setP(await api<P>(`/classes/${code}/plan`, {})); } catch (e) { setErr(msg(e)); } setBusy(false); };
  if (!d) return <><Bar /><main id="main" className="wrap pg"><p className="muted">{err || "Opening the class"}</p>{err && <Link className="btn" href="/class">Back to classes</Link>}</main></>;
  const total = d.members.reduce((a, m) => a + m.decisions, 0), note = p?.plan.note ?? d.class.assignment?.note, finding = p?.plan.finding ?? d.class.assignment?.finding;
  return (
    <><Bar /><main id="main" className="wrap pg"><h1>{d.class.name}</h1>
      <p style={{ marginTop: "1.2rem" }}>{d.class.simulated ? <span className="sim">Simulated data. These 18 learners are generated to show the page.</span> : <>Class code<b className="cd">{d.class.code}</b>Learners enter it on the <Link className="link" href="/class">classes page</Link>.</>}</p>
      {total === 0 ? <p className="lead">Nobody has played yet. The map fills in as soon as the first learner decides.</p> :
        <section><h2>Bad requests that slipped through</h2><div className="heat"><table><thead><tr><th scope="col">Learner</th>{d.fault_order.map((f) => <th key={f} scope="col">{FAULTS[f]}</th>)}<th scope="col">Good requests refused</th></tr></thead>
          <tbody><tr className="sum"><th scope="row">Whole class</th>{d.map.map((c) => <Cell key={c.fault} w={c} who="Whole class" f={c.fault} />)}<td className="num fa2">{d.members.reduce((a, m) => a + m.false_alarms, 0)} of {d.members.reduce((a, m) => a + m.false_alarms + m.cleared, 0)}</td></tr>
            {d.members.map((m, i) => <tr key={i}><th scope="row">{m.name}</th>{d.fault_order.map((f) => <Cell key={f} w={m.by_fault[f] ?? { caught: 0, missed: 0 }} who={m.name} f={f} />)}<td className="num fa2">{m.false_alarms} of {m.false_alarms + m.cleared}</td></tr>)}</tbody></table></div>
          <p className="lgd small muted">0% {RAMP.map((c) => <i key={c} style={{ background: c }} />)} 100% missed. A dash means that this learner has not met the mistake yet. A few decisions per person are too few for a grade.</p></section>}
      {(d.owner || d.class.simulated) && <section className="plan"><h2>Plan the next shift</h2><p className="lead" style={{ margin: ".7rem 0 1.3rem" }}>{LIVE ? "An agent reads the map, picks the weakest spot and assembles eight requests around it." : "Finds the weakest spot on the map and assembles eight requests around it."}</p><button className="btn solid" disabled={busy} onClick={plan}>{busy ? "Reading the map" : p || d.class.assignment ? "Plan again" : "Plan the shift"}<Go /></button>{err && <p className="err" role="alert">{err}</p>}
        {finding && <blockquote>{finding}</blockquote>}{note && <p>Note for learners: {note}</p>}
        {p && <><ol>{p.cards.map((c) => <li key={c.title}><b style={{ fontWeight: 500 }}>{c.title}</b><span>{AGENTS[c.agent].name}</span><span className={c.fault ? "f" : "s"}>{c.fault ? FAULTS[c.fault] : "Sound request"}</span></li>)}</ol><p className="small muted">{p.saved ? "Assigned. Everyone who enters the class code now gets this shift." : "This is the sample class, so the plan was not saved."}</p></>}</section>}
    </main><Foot /></>
  );
}

function Cell({ w, who, f }: { w: WL; who: string; f: string }) {
  const n = w.caught + w.missed;
  return <td className="num cell" style={shade(w)} title={n ? `${who}, ${FAULTS[f].toLowerCase()}: missed ${w.missed} of ${n}` : undefined}>{n ? `${Math.round((w.missed / n) * 100)}%` : "–"}</td>;
}
