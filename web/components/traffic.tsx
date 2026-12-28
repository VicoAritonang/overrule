"use client";
import { AnimatePresence, motion } from "motion/react";
import type { Beat, Company } from "@/lib/types";

const NAMES = { retail: ["Orders, live", "Cart lookup"], health: ["Patients, live", "Record lookup"], bank: ["Money, live", "Ledger lookup"] };
export function Traffic({ beats, company, over }: { beats: Beat[]; company: Company; over: boolean }) {
  const last = beats.slice(-32), mv = Math.max(1, ...last.map((b) => b.v)), mu = Math.max(1, ...last.map((b) => b.us)), b = beats.at(-1), [n1, n2] = NAMES[company.id], w = 300, h = 38;
  const pts = last.map((x, i) => `${(i + 32 - last.length) * (w / 31)},${h - 3 - (x.us / mu) * (h - 8)}`);
  return (
    <section className="traf"><header><h3>{n1}</h3>{over ? <span className="off">Closed</span> : <span className="onair">Live</span>}</header>
      <div className="vb" aria-hidden="true">{Array.from({ length: 32 }, (_, i) => { const x = last[i - (32 - last.length)]; return <i key={i} className={x?.state} style={{ height: x ? `${Math.max(x.state === "bad" || x.state === "slow" ? 14 : 5, (x.v / mv) * 100)}%` : "2px" }} />; })}</div>
      <ul className="beats">{[...beats].slice(-4).reverse().map((x) => <motion.li key={x.key} className={x.state} initial={{ opacity: 0, x: 10 }} animate={{ opacity: 1, x: 0 }} transition={{ duration: 0.3 }}><b>{x.who}</b><em>{x.value}</em><span>{x.what}</span></motion.li>)}{beats.length === 0 && <li className="idle"><span>Waiting for the first event</span></li>}</ul>
      <div className="lk"><p>{n2}<b className={b?.scan ? "bad" : ""}>{b ? (b.us >= 1000 ? `${(b.us / 1000).toFixed(1)} ms` : `${Math.round(b.us)} µs`) : "–"}</b></p><svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true"><polyline points={pts.join(" ")} fill="none" stroke={b?.scan ? "var(--warn)" : "var(--ok)"} strokeWidth="1.500" vectorEffect="non-scaling-stroke" /></svg><small>{b?.scan ? "Reads all 1,500 carts for every customer" : "Measured on your copy of the database"}</small></div>
    </section>
  );
}
export { AnimatePresence };
