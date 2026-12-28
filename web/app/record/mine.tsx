"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { api, msg } from "@/lib/api";
import { Bar, Foot, Go } from "@/components/bits";
import { StartButtons } from "@/components/start";
import { Faults, Skill, type Sk, type WL } from "./parts";
import "../pages.css";

type D = { name: string; score: Sk; needed: number; behaviour?: { decided_without_opening_evidence: number; by_fault: Record<string, WL> }; shifts: { id: string; mode: string; ended: boolean; started: string; summary: { caught: number; missed: number; false_alarms: number; cleared: number } }[] | null };
export default function Mine() {
  const router = useRouter();
  const [d, set] = useState<D | null>(null), [err, setErr] = useState(""), [name, setName] = useState(""), [busy, setBusy] = useState(false);
  useEffect(() => { api<D>("/me").then((x) => { set(x); setName(x.name ?? ""); }).catch((e) => setErr(msg(e))); }, []);
  const issue = async (e: React.FormEvent) => { e.preventDefault(); setBusy(true); setErr(""); try { router.push(`/verify/${(await api<{ id: string }>("/records", { name })).id}`); } catch (x) { setErr(msg(x)); setBusy(false); } };
  const n = d ? d.score.faulty + d.score.sound : 0;
  return (
    <><Bar /><main id="main" className="wrap pg"><h1>My record</h1>
      {!d && <p className="lead">{err || "Loading your decisions"}</p>}
      {d && n === 0 && <><p className="lead">Your decisions are kept under this browser. There are none yet.</p><StartButtons /></>}
      {d && n > 0 && <><Skill s={d.score} needed={d.needed} />
        <section><h2>By type of mistake</h2><Faults by={d.behaviour?.by_fault ?? {}} /></section>
        <section><h2>Sign it</h2><p className="lead" style={{ margin: ".7rem 0 0" }}>An Oversight Record is a signed summary of these numbers with a public link. It says what you did, not whether someone should hire you.</p><form className="sf" onSubmit={issue}><label className="sr" htmlFor="nm">Name on the record</label><input id="nm" className="field" value={name} maxLength={40} placeholder="Name on the record" autoComplete="name" onChange={(e) => setName(e.target.value)} /><button className="btn solid" disabled={!name.trim() || busy}>{busy ? "Signing" : "Sign my record"}<Go /></button></form>{err && <p className="err" role="alert">{err}</p>}</section>
        <section><h2>Shifts</h2><ul className="shl">{d.shifts?.map((s) => <li key={s.id}><Link className="link" href={s.ended ? `/debrief/${s.id}` : `/shift/${s.id}`}>{new Date(s.started).toLocaleString("en-US", { dateStyle: "medium", timeStyle: "short" })}</Link><span className="muted num">{s.ended ? `Stopped ${s.summary.caught} of ${s.summary.caught + s.summary.missed} bad, refused ${s.summary.false_alarms} of ${s.summary.false_alarms + s.summary.cleared} good` : "Not finished"}</span></li>)}</ul></section></>}
    </main><Foot /></>
  );
}
