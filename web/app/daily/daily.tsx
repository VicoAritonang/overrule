"use client";
import Link from "next/link";
import { useEffect, useState } from "react";
import { api, msg } from "@/lib/api";
import { Bar, Go } from "@/components/bits";
import { useStart } from "@/components/start";
import type { Daily as D } from "../home";
import "./daily.css";

export default function Daily() {
  const [d, set] = useState<D | null>(null), [err, setErr] = useState(""), [now, setNow] = useState(0);
  const { start, busy, err: e2 } = useStart();
  useEffect(() => { api<D>("/daily").then(set).catch((e) => setErr(msg(e))); setNow(Date.now()); const i = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(i); }, []);
  const left = d ? Math.max(0, Math.floor((d.next - now) / 1000)) : 0, hms = [left / 3600, (left / 60) % 60, left % 60].map((x) => String(Math.floor(x)).padStart(2, "0")).join(":");
  return (
    <div className="daily dark"><Bar over /><main id="main">{d && <img src={`/media/${d.company.id}.jpg`} alt="" />}<div className="wrap">
      {!d ? <h1>{err || "Loading today\u2019s incident"}</h1> : <>
        <p className="muted">{new Date(d.day + "T12:00:00").toLocaleDateString("en-US", { dateStyle: "long" })}</p><h1>Daily incident #{d.number}</h1>
        <p className="dl">You are the duty lead at {d.company.company} in {d.company.place}. One request is coming. Everyone gets the same one, and you get one try.</p>
        <div className="row">{d.mine?.ended ? <Link className="btn solid lg" href={`/debrief/${d.mine.shift}`}>See your result<Go /></Link> : d.mine ? <Link className="btn solid lg" href={`/shift/${d.mine.shift}`}>Continue<Go /></Link> : <button className="btn solid lg" disabled={!!busy} onClick={() => start("d", { mode: "daily" })}>{busy ? "Opening" : "Take the call"}<Go /></button>}</div>{e2 && <p className="err">{e2}</p>}
        <dl><div><dt>Got it right today</dt><dd className="num">{d.played ? `${Math.round((d.right / d.played) * 100)}%` : "–"}</dd><p className="small muted">{d.played ? `${d.right} of ${d.played} ${d.played === 1 ? "person" : "people"}` : "Nobody has played yet"}</p></div><div><dt>Next incident in</dt><dd className="mono" suppressHydrationWarning>{hms}</dd><p className="small muted">Midnight Eastern</p></div></dl></>}
    </div></main></div>
  );
}
