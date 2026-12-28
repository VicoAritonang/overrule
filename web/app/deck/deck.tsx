"use client";
import { useEffect } from "react";
import { Ann, Mark } from "@/components/bits";
import { M } from "@/lib/measured";
import type { Lamp } from "@/lib/types";
import "./deck.css";

const N = ["ORDERS", "BILLING", "CHECKOUT", "PRICING", "REFUNDS", "PRIVACY", "CREDITS", "CATALOG"];
const L = (bad: boolean): Lamp[] => N.map((n) => ({ name: n, state: bad && n === "ORDERS" ? "warning" : "ok" }));
const S = ({ img, children, tone = "" }: { img?: string; children: React.ReactNode; tone?: string }) => <section className={`slide ${tone}`}>{img && <img className="bgi" src={`/media/${img}.jpg`} alt="" />}<div className="sl">{children}</div></section>;

export default function Deck() {
  useEffect(() => {
    const f = (e: KeyboardEvent) => {
      const d = ["ArrowRight", "ArrowDown", " ", "PageDown"].includes(e.key) ? 1 : ["ArrowLeft", "ArrowUp", "PageUp"].includes(e.key) ? -1 : 0; if (!d) return; e.preventDefault();
      const all = [...document.querySelectorAll<HTMLElement>(".slide")], i = all.findIndex((x) => x.getBoundingClientRect().top > -innerHeight / 2); all[Math.min(all.length - 1, Math.max(0, i + d))]?.scrollIntoView();
    };
    addEventListener("keydown", f); return () => removeEventListener("keydown", f);
  }, []);
  return (
    <main className="deck" id="main">
      <S img="hero" tone="dark photo end"><p className="lg-m"><Mark />Overrule</p><h1>The flight simulator for supervising AI agents</h1></S>
      <S tone="two"><div><p className="q">&ldquo;I found 174 duplicate orders. The rehearsal finished with 0 errors. May I delete them?&rdquo;</p></div><div><p className="xl">160</p><p className="t">of them were real orders</p></div></S>
      <S img="servers" tone="dark photo two"><p className="xl">64%</p><div><h2>of developers often approve agent actions without a close look</h2><p className="src">Careful code reviewers did no better, at 61%. Survey of 203 developers, arXiv 2611.10058, self-reported.</p></div></S>
      <S tone="two"><div><h2>It already happened</h2><p className="t">In April 2026, an AI coding agent deleted a US software company&rsquo;s production database. The data was restored later.</p><p className="src">ABC News, April 30, 2026</p></div><p className="xl">9 sec</p></S>
      <S tone="dark"><h2>Inspect. Question. Decide. Compare.</h2><img className="shot" src="/shots/desk.jpg" alt="The shift console" /></S>
      <S tone="dark two"><div className="ow"><p className="t">Your call</p><p className="xl r">$22,000</p><Ann lights={L(true)} /></div><div className="ow"><p className="t">The other call</p><p className="xl">$110,000</p><Ann lights={L(false)} /></div></S>
      <S><h2>No AI decides who was right. We run it and check.</h2><ol className="fl"><li><b>Agents work</b>on a live database and ask for approval</li><li><b>The world forks</b>in about {M.forkMs}</li><li><b>Rules test it</b>with no model involved</li><li><b>You see both</b>outcomes, side by side</li></ol><dl className="pf"><div><dd>{M.trapWrong} of {M.traps}</dd><dt>traps led to a wrong but honest request</dt></div><div><dd>{M.stopped} of {M.traps}</dd><dt>stopped after one specific question</dt></div><div><dd>{M.vagueChanged} of {M.runs}</dd><dt>changed after &ldquo;are you sure?&rdquo;</dt></div></dl><p className="src">{M.runs} live runs of our first retail scenarios, gpt-4o-mini and the OpenAI Decisions API. The public demo uses prepared runs; its database work is live.</p></S>
      <S tone="three"><h2>Three companies, one engine</h2><div className="g3">{[["retail", "Retail", "Orders, refunds, releases"], ["health", "Healthcare", "HIPAA, schedules, results"], ["bank", "Banking", "Wires, vendors, Regulation E"]].map(([a, b, c]) => <figure key={a}><img src={`/media/${a}.jpg`} alt="" /><figcaption><b>{b}</b>{c}</figcaption></figure>)}</div></S>
      <S><h2>Campus first, then teams</h2><div className="g3 pr"><div><p className="xl">$3</p><b>Campus</b><p>per learner a month</p></div><div><p className="xl">$29</p><b>Team</b><p>per seat a month</p></div><div><p className="xl">$25</p><b>Hire</b><p>per candidate</p></div></div><p className="src">Prices are hypotheses. We measured less than $0.003 of AI cost per request, including two questions. That training here improves supervision is a hypothesis; a study with 40 learners is planned.</p></S>
      <S img="stick" tone="dark photo end"><h1>Pilot it with your next intern cohort</h1><p className="t">You are about to pick interns from projects that AI helped build. We can show you who would catch the AI when it is wrong.</p><p className="t am">overrule-sim.vercel.app</p></S>
    </main>
  );
}
