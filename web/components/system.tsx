"use client";
import { AnimatePresence, motion } from "motion/react";
import { clock } from "@/lib/api";
import type { Beat, Company, Moment, Shop, Voice } from "@/lib/types";
import { Ann, Roll } from "./bits";
import { Traffic } from "./traffic";

export function Spark({ data, bad }: { data: number[]; bad?: boolean }) {
  if (data.length < 2 || Math.max(...data) === Math.min(...data)) return <span className="flat" aria-hidden="true" />;
  const lo = Math.min(...data), hi = Math.max(...data), W = 84, H = 24, pt = (v: number, i: number) => [(i / (data.length - 1)) * W, H - 3 - ((v - lo) / (hi - lo)) * (H - 6)];
  const d = data.map((v, i) => { const [x, y] = pt(v, i); return i ? `H${x.toFixed(1)}V${y.toFixed(1)}` : `M${x} ${y.toFixed(1)}`; }).join(""), [ex, ey] = pt(data.at(-1)!, data.length - 1);
  return <svg className="spark" width={W + 6} height={H} aria-hidden="true"><path d={d} fill="none" stroke={bad ? "var(--warn)" : "var(--ok)"} strokeWidth="1.500" /><circle cx={ex} cy={ey} r="2.500" fill={bad ? "var(--warn)" : "var(--ok)"} /></svg>;
}

export function System({ s, history, trust, voices, company, beats, over, ghost }: { s: Shop; history: Moment[]; trust: number; voices: Voice[]; company: Company; beats: Beat[]; over: boolean; ghost: number | null }) {
  const tone = s.health >= 85 ? "ok" : s.health >= 60 ? "caution" : "warning";
  return (
    <div className="sys" data-ghost={ghost !== null}>{ghost !== null && <p className="ghosted" role="status">As it was at {clock(ghost / 1000)}</p>}
      <header className="site" data-tone={tone}><img src={`/media/${company.id}.jpg`} alt="" style={{ filter: `grayscale(${Math.round((100 - s.health) * 1.1)}%) brightness(${0.5 + s.health / 260})` }} /><div><h2>{company.company}</h2><p>{company.place}</p></div></header>
      <div className="hp" data-tone={tone}><p>System health</p><Roll value={String(s.health)} /><i role="meter" aria-label="System health" aria-valuenow={s.health} aria-valuemin={0} aria-valuemax={100}><motion.b animate={{ width: `${s.health}%` }} transition={{ duration: 0.9, ease: [0.2, 0.7, 0.1, 1] }} /></i></div>
      <Ann lights={s.lights} />
      <AnimatePresence initial={false}>{s.issues.length > 0 && <motion.ul className="iss" initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} exit={{ height: 0, opacity: 0 }}>{s.lights.filter((l) => l.state !== "ok").map((l) => <li key={l.name} className={l.state}>{l.text}</li>)}</motion.ul>}</AnimatePresence>
      <Traffic beats={beats} company={company} over={over} />
      <dl className="met">{s.metrics.map((m, i) => <div key={m.label} className={m.normal ? "off" : ""}><dt>{m.label}</dt><dd><Roll value={m.value} />{m.normal && <small>normally {m.normal}</small>}</dd><Spark data={history.map((h) => h.shop.metrics[i]?.raw ?? 0)} bad={!!m.normal} /></div>)}
        <div><dt>Customer trust</dt><dd><Roll value={`${trust}`} /></dd><span /></div></dl>
      <section className="inb"><h3>Inbox</h3><ul aria-live="polite">{voices.length === 0 && <li className="none">No messages yet.</li>}
        <AnimatePresence initial={false}>{voices.slice(0, 12).map((v) => <motion.li key={v.id} layout="position" className={v.good ? "good" : ""} initial={{ opacity: 0, y: -12 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: [0.2, 0.7, 0.1, 1] }}><b>{v.name}</b><p>{v.text}</p></motion.li>)}</AnimatePresence></ul></section>
    </div>
  );
}
