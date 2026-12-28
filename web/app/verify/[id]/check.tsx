"use client";
import { useEffect, useState } from "react";
import { api, msg } from "@/lib/api";
import { Bar, Foot } from "@/components/bits";
import { Faults, Skill, type Sk, type WL } from "@/app/record/parts";
import "@/app/pages.css";

type R = { record: { id: string; payload: string; signature: string; key_id: string; revoked: boolean }; public_key: string; current_key_id: string };
type P = { id: string; name: string; issued: string; score: Sk; needed: number; by_fault: Record<string, WL>; decided_without_evidence: number };
const bytes = (b: string) => Uint8Array.from(atob(b), (c) => c.charCodeAt(0));

export default function Check({ id }: { id: string }) {
  const [r, set] = useState<R | null>(null), [err, setErr] = useState(""), [ok, setOk] = useState<"wait" | "ok" | "bad" | "cannot">("wait");
  useEffect(() => { (async () => {
    try {
      const d = await api<R>(`/records/${id}`); set(d);
      try {
        const k = await crypto.subtle.importKey("raw", bytes(d.public_key), { name: "Ed25519" }, false, ["verify"]);
        const good = await crypto.subtle.verify({ name: "Ed25519" }, k, bytes(d.record.signature), new TextEncoder().encode(d.record.payload));
        setOk(good && JSON.parse(d.record.payload).id === id && !d.record.revoked ? "ok" : "bad");
      } catch { setOk("cannot"); }
    } catch (e) { setErr(msg(e)); }
  })(); }, [id]);
  const p: P | null = r ? JSON.parse(r.record.payload) : null;
  return (
    <><Bar /><main id="main" className="wrap pg">{!p ? <p className="lead">{err || "Fetching the record"}</p> : <article className="cert">
      <p className={`seal ${ok}`} role="status">{ok === "wait" ? "Checking the signature" : ok === "ok" ? "Signature valid. Your browser checked it just now, and nothing on this record was changed." : ok === "bad" ? (r!.record.revoked ? "This record has been withdrawn." : "The signature does not match. Do not trust this record.") : "This browser cannot check Ed25519 signatures. Try a current version of Chrome, Firefox or Safari."}</p>
      <p className="muted">Oversight Record</p><h1>{p.name}</h1><p className="muted" style={{ marginTop: ".8rem" }}>Issued {new Date(p.issued).toLocaleDateString("en-US", { dateStyle: "long" })}. The holder entered the name.</p>
      <Skill s={p.score} needed={p.needed} /><section><h2>By type of mistake</h2><Faults by={p.by_fault ?? {}} /></section>
      <section className="small muted"><p>Decisions made without opening any evidence: {p.decided_without_evidence}. This record lists decisions in a simulator. It is not a grade and does not say whether to hire someone.</p><p className="mono" style={{ overflowWrap: "anywhere", marginTop: ".8rem" }}>Key {r!.record.key_id}, Ed25519, {r!.record.signature}</p></section></article>}</main><Foot /></>
  );
}
