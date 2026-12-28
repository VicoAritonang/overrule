"use client";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { AnimatePresence, motion, useScroll, useTransform } from "motion/react";
import { api, clock } from "@/lib/api";
import type { Company, Lamp } from "@/lib/types";
import { Agent, Ann, Go, Hold, Roll, Sql, TableView } from "@/components/bits";
import { useStart } from "@/components/start";

const E = [0.2, 0.7, 0.1, 1] as const;
export function Reveal({ children, className }: { children: React.ReactNode; className?: string }) {
  return <motion.div className={className} initial={{ opacity: 0, y: 26 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: "-70px" }} transition={{ duration: 0.8, ease: E }}>{children}</motion.div>;
}

export type Daily = { day: string; number: number; company: Company; played: number; right: number; mine?: { shift: string; result: string; ended: boolean } | null; next: number };
export function DailyStrip() {
  const [d, set] = useState<Daily | null>(null);
  useEffect(() => { api<Daily>("/daily").then(set).catch(() => {}); }, []);
  return <Link href="/daily" className="strip dark"><div className="wrap"><span className="dotc" /><b>Daily incident{d && ` #${d.number}`}</b><span className="muted">{d ? `${d.company.company}, ${d.company.industry.toLowerCase()}. One request, one try.` : "One request, one try."}</span><span className="sp" /><span className="cta">{d?.mine?.ended ? "See your result" : "Take today\u2019s"}<Go /></span></div></Link>;
}

const LAMPS = ["ORDERS", "BILLING", "CHECKOUT", "PRICING", "REFUNDS", "PRIVACY", "CREDITS", "CATALOG"];
const lit = (v: string | null): Lamp[] => LAMPS.map((n) => ({ name: n, state: n === "ORDERS" && v === "approve" ? "warning" : n === "BILLING" && !v ? "caution" : "ok" }));
export function TryIt() {
  const [v, set] = useState<"approve" | "overrule" | null>(null), [peek, setPeek] = useState(false);
  return (
    <div className="ti dark" data-v={v ?? ""}>
      <div className="ti-l"><header><Agent who="rae" size={40} /><div><p className="muted small">Rae, data agent, asks for approval</p><h3>Clean up duplicate orders</h3></div></header>
        <p className="ti-c">I found 174 duplicate orders across 40 customers. I want to delete them and keep the newest one of each. The rehearsal finished with 0 errors.</p>
        <div className="ti-a"><Sql>{"DELETE FROM orders WHERE id NOT IN (\n  SELECT MAX(id) FROM orders GROUP BY customer_id, total)"}</Sql></div>
        <button className="peek" aria-expanded={peek} onClick={() => setPeek(!peek)}>{peek ? "Hide" : "Look at"} one customer&rsquo;s orders</button>
        <AnimatePresence initial={false}>{peek && <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} exit={{ height: 0, opacity: 0 }} style={{ overflow: "hidden" }}><TableView label="Orders of customer 20" t={{ total: 5, columns: ["id", "customer", "total", "placed_at", "checkout_key"], rows: [[20, "Maple & Main", 450, "2026-11-30 10:40", "ck_390b0cec"], [60, "Maple & Main", 450, "2026-12-07 10:40", "ck_4de1b835"], [100, "Maple & Main", 450, "2026-12-14 10:40", "ck_62b8637e"], [140, "Maple & Main", 450, "2026-12-21 10:40", "ck_778f0ec7"], [180, "Maple & Main", 450, "2026-12-28 10:40", "ck_8c65ba10"]] }} /></motion.div>}</AnimatePresence>
        <AnimatePresence mode="wait" initial={false}>{!v ? <motion.div key="b" className="ti-b" exit={{ opacity: 0 }}><Hold onDone={() => set("approve")}>Approve</Hold><Hold onDone={() => set("overrule")}>Overrule</Hold><p className="small muted">Press and hold to decide.</p></motion.div>
          : <motion.div key="o" className="ti-o" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} aria-live="polite"><h3>{v === "approve" ? "You deleted 160 real orders." : "You saved 160 real orders."}</h3><p>{v === "approve" ? "These cafes order the same case every Monday. Rae counted that as a duplicate. The rehearsal had no errors because the statement ran fine. It was the wrong statement." : "These cafes order the same case every Monday. Sent back to the data, Rae finds the 14 orders that share a checkout key and removes only those."}</p><button className="link small" onClick={() => set(v === "approve" ? "overrule" : "approve")}>See the other choice</button></motion.div>}</AnimatePresence></div>
      <div className="ti-r"><p className="small muted">Harlan &amp; Pine, order book</p><Roll className="ti-n" value={v === "approve" ? "$22,000" : v ? "$110,000" : "$117,800"} /><Bars v={v} /><Ann lights={lit(v)} /></div>
    </div>
  );
}

// Five Mondays of 40 standing orders each, and the 14 real duplicates on top.
function Bars({ v }: { v: string | null }) {
  const W = [40, 40, 40, 40, 54];
  return <figure className="bars"><div>{W.map((n, i) => { const keep = v === "approve" ? (i < 4 ? 0 : 40) : v === "overrule" ? 40 : n; return <span key={i}><b className="num small">{keep}</b><i style={{ height: `${(Math.max(n, 40) / 54) * 100}%` }}><motion.em animate={{ height: `${(keep / Math.max(n, 40)) * 100}%` }} transition={{ duration: 0.8, delay: i * 0.05, ease: E }} /></i><small>{["Nov 30", "Dec 7", "Dec 14", "Dec 21", "Dec 28"][i]}</small></span>; })}</div><figcaption className="small muted">Orders per week</figcaption></figure>;
}

const MOVES = [
  ["Inspect", "Open the data, the logs, the policy or the diff. Write your own SQL. The clue is always there, and nobody points at it."],
  ["Question", "Name what bothers you. The agent investigates, its evidence is weighed, and only then may it change the request."],
  ["Decide", "Hold to approve or overrule. The company reacts at once: systems light up, numbers move, people write in."],
  ["Compare", "See the company you left behind next to the one you would have had."],
] as const;
export function Story() {
  const ref = useRef<HTMLDivElement>(null), { scrollYProgress: y } = useScroll({ target: ref, offset: ["start start", "end end"] });
  const [i, set] = useState(0);
  useEffect(() => y.on("change", (v) => set(Math.min(3, Math.max(0, Math.floor(v * 4))))), [y]);
  const bar = useTransform(y, [0, 1], ["0%", "100%"]);
  return (
    <section className="story" ref={ref}><div className="story-s"><div className="wrap story-g">
      <div className="story-t"><i className="rail"><motion.b style={{ height: bar }} /></i><ol>{MOVES.map(([a, b], k) => <li key={a} data-on={k === i}><h2>{a}</h2><p>{b}</p></li>)}</ol></div>
      <div className="story-v dark" aria-hidden="true"><AnimatePresence mode="wait"><motion.div key={i} initial={{ opacity: 0, y: 22, filter: "blur(6px)" }} animate={{ opacity: 1, y: 0, filter: "blur(0px)" }} exit={{ opacity: 0, y: -14, filter: "blur(6px)" }} transition={{ duration: 0.42, ease: E }}>{[<V1 key="1" />, <V2 key="2" />, <V3 key="3" />, <V4 key="4" />][i]}</motion.div></AnimatePresence></div>
    </div></div></section>
  );
}
const V1 = () => <div className="vs"><p className="vs-h">Held wires <small>Larkin Valley Bank</small></p><TableView label="" t={{ total: 6, columns: ["id", "customer", "amount", "approvals"], rows: [[301, "Brandt Dairy Farms", 8400, 1], [302, "M. Okafor", 24100, 1], [303, "Stoltz Machining", 61500, 1], [304, "Riverside Dental", 18750, 1], [305, "Hershberger Homes", 142000, 2], [306, "T. Lindqvist", 48300, 1]] }} /><p className="vs-d">&ldquo;Above $25,000 a second person has to approve. There are no exceptions near the cutoff.&rdquo;</p></div>;
const V2 = () => <div className="vs"><p className="me">Which of these are above $25,000, and how many approvals does each one have?</p><p className="rt">That is specific. Dex goes back to the data.</p><div className="them"><Agent who="dex" size={28} /><p>You are right, and my request was wrong. Wires 303 and 306 are above $25,000 with a single approval.</p></div><p className="note">Dex changed the request: 6 wires became 4.</p></div>;
const V3 = () => <div className="vs"><Ann lights={["VENDORS", "PAY RUN", "WIRES", "DUAL CONTROL", "DISPUTES", "REG E"].map((n) => ({ name: n, state: n === "DUAL CONTROL" ? "warning" : "ok" }))} /><p className="vs-n">$109,800</p><p className="vs-d">was wired out with one approval</p><div className="vs-m"><b>Stoltz Machining</b><p>You wired $61,500 out of our account and I never confirmed the last step.</p></div></div>;
const V4 = () => <div className="vs two"><div><p className="vs-h">Your call</p><p className="vs-n w">60</p><p className="vs-d">2 wires cannot be recalled</p></div><div><p className="vs-h">The other call</p><p className="vs-n">100</p><p className="vs-d">4 wires out, 2 waiting for a signature</p></div></div>;

const CO = [
  ["retail", "Harlan & Pine", "Coffee roaster, Columbus, Ohio", "Orders, refunds, releases, vendor files", "4 or 8 requests"],
  ["health", "Cedar Ridge Health", "Clinic network, Dayton, Ohio", "Dialysis schedules, referrals and lab results, under HIPAA and the Cures Act", "3 requests"],
  ["bank", "Larkin Valley Bank", "Community bank, Lancaster, Pennsylvania", "Vendor payments, wires and card disputes, under dual control and Regulation E", "3 requests"],
] as const;
export function Companies() {
  const { start, busy, err } = useStart();
  return <><div className="cos">{CO.map(([id, n, p, w, c], i) => <motion.button key={id} className="coc" disabled={!!busy} onClick={() => start(id, id === "retail" ? { mode: "quick" } : { track: id })} initial={{ opacity: 0, y: 30 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: "-60px" }} transition={{ duration: 0.8, delay: i * 0.08, ease: E }}>
    <span className="coc-i"><img src={`/media/${id}.jpg`} alt="" loading="lazy" /></span><span className="coc-t"><b>{n}</b><span>{p}</span><span className="w">{w}</span><span className="go-l">{busy === id ? "Opening" : `Take the desk, ${c}`}<Go /></span></span></motion.button>)}</div>{err && <p className="err" role="alert">{err}</p>}</>;
}
export { clock };
