"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api, msg } from "@/lib/api";
import { Bar, Foot, Go } from "@/components/bits";
import { useStart } from "@/components/start";
import "../pages.css";

export default function Classes() {
  const router = useRouter();
  const [name, setName] = useState(""), [code, setCode] = useState(""), [who, setWho] = useState(""), [err, setErr] = useState("");
  const { start, busy, err: e2 } = useStart();
  const create = async (e: React.FormEvent) => { e.preventDefault(); setErr(""); try { router.push(`/class/${(await api<{ code: string }>("/classes", { name })).code}`); } catch (x) { setErr(msg(x)); } };
  return (
    <><Bar /><main id="main" className="wrap pg"><h1>See which mistakes your team lets through</h1><p className="lead">Everyone plays a shift with your code. You get one map of what slipped past them, and a next shift built around the weakest spot.</p>
      <div className="duo">
        <form className="pane" onSubmit={create}><h2>For teachers and team leads</h2><p className="muted">Create a class and share its code.</p><label htmlFor="cn">Class name</label><input id="cn" className="field" maxLength={40} value={name} onChange={(e) => setName(e.target.value)} placeholder="Platform team, Q1" /><div className="row"><button className="btn solid" disabled={!name.trim()}>Create class<Go /></button><Link href="/class/SAMPLE" className="btn">See a sample</Link></div>{err && <p className="err" role="alert">{err}</p>}</form>
        <form className="pane" onSubmit={(e) => { e.preventDefault(); start("j", { mode: "full", class: code, name: who }); }}><h2>For learners</h2><p className="muted">Enter the code you were given.</p><label htmlFor="cc">Class code</label><input id="cc" className="field mono" value={code} maxLength={8} autoCapitalize="characters" autoComplete="off" onChange={(e) => setCode(e.target.value.toUpperCase())} /><label htmlFor="cw">Name your teacher will see</label><input id="cw" className="field" value={who} maxLength={40} autoComplete="name" onChange={(e) => setWho(e.target.value)} /><button className="btn solid" disabled={code.trim().length < 4 || !who.trim() || !!busy}>{busy ? "Opening" : "Start the class shift"}<Go /></button>{e2 && <p className="err" role="alert">{e2}</p>}</form>
      </div></main><Foot /></>
  );
}
