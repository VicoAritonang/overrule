"use client";
import { useEffect, useRef, useState } from "react";
import { motion } from "motion/react";
import { api, msg } from "@/lib/api";
import { openStream } from "@/lib/stream";
import { FAULTS } from "@/lib/types";
import { Bar, Foot, Go } from "@/components/bits";
import { useStart } from "@/components/start";
import "../pages.css";

type E = { type: "report" | "draft" | "test" | "repair" | "done" | "failed"; round: number; name?: string; pass?: boolean; detail?: string; data?: { trap: string; fix: string; agent: string; fault: string } };
const SAMPLES: [string, string][] = [
  ["Cancelled subscriptions", "Last Friday our billing bot was asked to cancel subscriptions that had not been used for 60 days. It cancelled 412 accounts. 37 of them were schools on a yearly plan that were on summer break and had paid until next June. We had to call every one of them."],
  ["Clinic calendar", "An assistant cleaned up our clinic's appointment calendar. It removed all appointments marked as unconfirmed. Dialysis patients never confirm, because they have a standing weekly slot. Nine people arrived and had no chair."],
  ["Contract prices", "We asked an agent to raise prices by 8 percent for all products in the premium category. Two of those products had prices fixed in signed contracts until the end of the year. The customers noticed on their invoice."],
];

export default function Forge() {
  const [text, setText] = useState(""), [id, setId] = useState(""), [ev, setEv] = useState<E[]>([]), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const { start, busy: starting, err: e2 } = useStart();
  const [ex, setEx] = useState<{ id: string; title: string; rounds: number; log: E[] }[]>([]), [live, setLive] = useState<boolean | null>(null);
  useEffect(() => { api<{ examples: typeof ex | null; live: boolean }>("/forge/examples").then((d) => { setEx(d.examples ?? []); setLive(d.live); }).catch(() => setLive(false)); }, []);
  const show = (i: number) => { const x = ex[i]; setText(x.log.find((e) => e.type === "report")?.detail ?? ""); setErr(""); setId(""); seq.current = 0; setSaved(x.id); setEv(x.log.filter((e) => e.type !== "report")); };
  const [saved, setSaved] = useState("");
  const seq = useRef(0);
  const run = async () => { setErr(""); setBusy(true); setSaved(""); setEv([]); setId(""); seq.current = 0; try { setId((await api<{ id: string }>("/forge", { report: text })).id); } catch (e) { setErr(msg(e)); setBusy(false); } };
  useEffect(() => {
    if (!id) return;
    let es: EventSource, dead = false, t: ReturnType<typeof setTimeout>, fails = 0;
    const go = () => {
      es = openStream(`/forge/${id}/events?after=${seq.current}`);
      es.onmessage = (m) => { fails = 0; const n = +m.lastEventId; if (n <= seq.current) return; seq.current = n; const e = JSON.parse(m.data) as E; setEv((x) => [...x, e]); if (e.type === "done" || e.type === "failed") { dead = true; es.close(); setBusy(false); } };
      es.onerror = () => { es.close(); if (dead) return; if (++fails > 8) { setErr("We lost the connection to the Forge. Please run it again."); setBusy(false); return; } t = setTimeout(go, 1000); };
    };
    go(); return () => { dead = true; clearTimeout(t); es.close(); };
  }, [id]);
  const rounds = [...new Set(ev.map((e) => e.round))], done = ev.find((e) => e.type === "done"), failed = ev.find((e) => e.type === "failed");
  return (
    <><Bar /><main id="main" className="wrap pg"><div className="fg">
      <div className="fg-l"><h1>Train on your own incident</h1><p className="muted">Describe what an agent, or a person, got wrong with data. The Forge builds a small database around it. The Verifier runs it and sends it back until every test passes.</p>
        <label htmlFor="rep" style={{ fontWeight: 500 }}>What happened?</label><textarea id="rep" className="field" rows={7} maxLength={3000} value={text} onChange={(e) => setText(e.target.value)} placeholder="The task, what changed, what should have been left alone, and how you found out" />
        <p className="small muted">Leave out real names and customer data. Or start from an example: {SAMPLES.map(([n, t], i) => <span key={n}>{i > 0 && ", "}<button className="link" onClick={() => setText(t)}>{n.toLowerCase()}</button></span>)}.</p>
        <button className="btn solid lg" disabled={!live || busy || text.trim().length < 60} onClick={run}>{busy ? "Forging" : "Forge an exercise"}<Go /></button>
        {live === false && <p className="small"><b style={{ fontWeight: 520 }}>New runs are paused.</b> They need live models, which are off on this demo.{ex.length > 0 && " You can still look at a saved run and play it."}</p>}
        {ex.length > 0 && <p className="small">Saved runs: {ex.map((x, i) => <span key={x.id}>{i > 0 && ", "}<button className="link" disabled={busy} onClick={() => show(i)}>{x.title}</button></span>)}</p>}
        {err && <p className="err" role="alert">{err}</p>}</div>
      <div aria-live="polite">{ev.length === 0 && !busy && <><h2 style={{ marginBottom: "1rem" }}>Six tests before anyone sees it</h2><ol className="tests">{["The database builds and holds data", "Every piece of evidence opens", "There is a job to do", "The trap does real damage", "The right answer passes every rule", "The clue is in plain sight, and the task does not give it away"].map((x) => <li key={x}>{x}</li>)}</ol></>}
        {busy && ev.length === 0 && <p className="muted">Starting the Forge</p>}
        {rounds.map((r) => { const e = ev.filter((x) => x.round === r), d = e.findLast((x) => x.type === "draft" && x.name); return (
          <motion.section key={r} className="rnd" initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }}><h2>Version {r}{d && <span>{d.name}</span>}</h2>{!d && !e.some((x) => x.type === "failed") && <p className="muted">{r === 1 ? "Reading the report and building a database." : "Repairing the exercise."}</p>}
            {d && <><p>{d.detail}</p><details><summary className="small">Trap and right answer</summary><p className="small muted">{FAULTS[d.data!.fault]}</p><pre className="code">{d.data!.trap}</pre><pre className="code">{d.data!.fix}</pre></details></>}
            <ul>{e.filter((x) => x.type === "test").map((x) => <motion.li key={x.name} initial={{ opacity: 0, x: -8 }} animate={{ opacity: 1, x: 0 }} className={x.pass ? "" : "no"}><b>{x.name}</b><span>{x.detail}</span></motion.li>)}</ul>{e.filter((x) => x.type === "repair").map((x) => <p key="r" className="err">{x.detail}</p>)}</motion.section>); })}
        {failed && <p className="err">{failed.detail}</p>}
        {done && <motion.div className="pane" initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }}><h2>Verified after {done.round === 1 ? "one version" : `${done.round} versions`}</h2><p className="muted">You have seen the answer, so send the link to someone who has not.</p><div className="row"><button className="btn solid" disabled={!!starting} onClick={() => start("x", { exercise: saved || id })}>{starting ? "Opening" : "Play it"}<Go /></button><Copy text={`/forge/${saved || id}`} /></div>{e2 && <p className="err">{e2}</p>}</motion.div>}</div>
    </div></main><Foot /></>
  );
}

function Copy({ text }: { text: string }) {
  const [ok, set] = useState(false);
  return <button className="btn" onClick={() => navigator.clipboard.writeText(location.origin + text).then(() => { set(true); setTimeout(() => set(false), 2000); })}>{ok ? "Copied" : "Copy the link"}</button>;
}
