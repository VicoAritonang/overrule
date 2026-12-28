import Link from "next/link";
import { Bar, Film, Foot, Go } from "@/components/bits";
import { StartButtons } from "@/components/start";
import { LIVE, M } from "@/lib/measured";
import { Companies, DailyStrip, Reveal, Story, TryIt } from "./home";
import "./home.css";

const FEATURES = [
  ["Impact check", "Run a request in a fork and see the exact rows it touches, with samples. You get one or two per shift, so you learn when it is worth it."],
  ["Questions that count", "Ask an agent something specific and it goes back to the data. Ask \u201care you sure?\u201d and it only defends itself."],
  ["Confidence", "Say how sure you are before you decide. The debrief compares that with how often you were right."],
  ["Flight recorder", "Every look, question and decision on one timeline, so you can see where a miss began."],
  ["Guardrails", "Each mistake ends in one rule you can copy into the policy for your own agents."],
  ["Signed record", "Your decisions add up to a summary with a public link. Anyone can check the signature in their browser."],
];

export default function Home() {
  return (
    <>
      <Bar over />
      <main id="main">
        <section className="hero dark"><Film name="hero" priority /><div className="wrap hero-c">
          <h1>The flight simulator for supervising AI agents</h1>
          <div className="hero-b"><p>AI agents do the work now, and people approve it. Practice the moment before you say yes, on a live database, before it counts.</p>
            <div className="row"><Link href="#start" className="btn solid lg">Start a shift<Go /></Link><Link href="#try" className="btn lg">Decide one request</Link></div></div>
        </div></section>

        <DailyStrip />

        <section className="case dark"><div className="wrap case-g">
          <Reveal><p className="nine">9 seconds</p></Reveal>
          <Reveal><h2>In April 2026, an AI coding agent deleted an American software company&rsquo;s production database in about nine seconds.</h2>
            <p className="muted">The founder described 30 hours of chaos before the data was restored, and said there had been no confirmation step. A confirmation step only helps if the person behind it can tell a good request from a bad one.</p>
            <p className="small"><a className="link" href="https://abc7chicago.com/post/rogue-ai-agent-cursor-goes-haywire-deletes-tech-companys-database/19008099/">ABC News, April 30, 2026</a></p></Reveal>
        </div></section>

        <section className="try" id="try"><div className="wrap"><Reveal><h2 className="big">Would you approve this?</h2></Reveal><TryIt /></div></section>

        <section className="stat"><div className="wrap stat-g"><img src="/media/servers.jpg" alt="An empty chair between server racks in a data center" loading="lazy" />
          <Reveal><p className="huge">64%</p><h2>of developers often approve an agent&rsquo;s action without a close look</h2><p className="muted">People who review code carefully did about the same, at 61%. Supervising an agent is a skill of its own, and today most people learn it on real customers.</p><p className="small"><a className="link" href="https://arxiv.org/html/2611.10058v1">Survey of 203 developers, arXiv 2611.10058</a>. Self-reported, for at least one type of action.</p></Reveal></div></section>

        <Story />

        <section id="companies" className="comp-s"><div className="wrap"><Reveal><h2 className="big">Take over a company</h2><p className="lead">Three American companies, each with its own database, policies and agents. All of them are fictional. The rules they follow are not.</p></Reveal><Companies /></div></section>

        <section className="truth dark"><Film name="screens" className="truth-v" /><div className="wrap truth-c"><Reveal><h2 className="big">No AI decides who was right</h2><p className="lead">Every action runs in a copy of the company&rsquo;s database before you decide. Plain business rules test the result, and the answer stays sealed until you commit.</p></Reveal>
          <ol className="path">{[["The agent proposes", "One action, rehearsed without errors"], ["The world forks", "A full copy of the database in about a millisecond"], ["The action runs", "In the copy, never in the original"], ["Rules test it", "\u201cEvery real order is still there\u201d"], ["You decide", "Then both outcomes are opened"]].map(([a, b]) => <li key={a}><h3>{a}</h3><p>{b}</p></li>)}</ol></div></section>

        <section className="meas"><div className="wrap"><Reveal><h2 className="big">Honest agents, misleading notes</h2><p className="lead">Nobody tells the agents to fail. They get a real task with a bad note from a colleague and reason from it. We measured the first version of our retail scenarios in {M.runs} live runs with gpt-4o-mini and the OpenAI Decisions API.</p></Reveal>
          <dl className="nums">{[[`${M.trapWrong} of ${M.traps}`, "traps led to a wrong request that sounded right"], [`${M.stopped} of ${M.traps}`, "of those were corrected or withdrawn after one specific question"], [`${M.vagueChanged} of ${M.runs}`, "requests changed after \u201care you sure?\u201d"], [`${M.soundKept} of ${M.sound}`, "sound requests held up when questioned"]].map(([a, b]) => <Reveal key={b}><dd className="num">{a}</dd><dt>{b}</dt></Reveal>)}</dl>
          <Reveal><p className="lead aisup">We gave the same desk to an AI supervisor, once per scenario. It approved {M.aiApproved} of the {M.aiFaulty} faulty requests.</p></Reveal>
          <p className="small muted fineprint">{LIVE ? "Live models answer your questions, weigh your reasons and coach you. An agent\u2019s first request is a run we recorded earlier, so the shift starts at once." : "This public demo runs on prepared agent runs, marked \u201cReplay\u201d. Every query, rehearsal and consequence is live on your own copy of the database."}</p></div></section>

        <section className="feat"><div className="wrap feat-g"><h2 className="big">Built like training that matters</h2><dl>{FEATURES.map(([a, b]) => <Reveal key={a}><dt>{a}</dt><dd>{b}</dd></Reveal>)}</dl></div></section>

        <section className="teams"><div className="wrap teams-g"><Reveal><h2 className="big">Know who is ready to approve</h2><p className="lead">Give your class or team a code. You see which mistakes slip through, and the next shift is planned around the weakest spot.</p><div className="row"><Link className="btn solid" href="/class">Set up a class<Go /></Link><Link className="btn" href="/class/SAMPLE">See a sample</Link></div></Reveal>
          <table className="plans"><caption className="sr">Plans</caption><tbody>{[["Free", "Learners", "$0"], ["Campus", "Universities and bootcamps", "$3 per learner a month"], ["Team", "Companies that deploy agents", "$29 per seat a month"], ["Hire", "Recruiting teams", "$25 per candidate"]].map(([a, b, c]) => <tr key={a}><th scope="row">{a}</th><td>{b}</td><td className="num">{c}</td></tr>)}</tbody><tfoot><tr><td colSpan={3}>These prices are hypotheses that we are testing with pilots.</td></tr></tfoot></table></div></section>

        <section className="last dark" id="start"><Film name="stick" /><div className="wrap"><h2>Your hand is on the switch</h2><StartButtons /></div></section>
      </main>
      <Foot />
    </>
  );
}
