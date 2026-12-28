import type { Card, Ev, Game } from "./types";

export const empty: Game = { id: "", mode: "quick", total: 0, escalations: 0, previews: 0, live: true, startedAt: 0, seq: 0, history: [], log: [], trust: 90, cards: [], voices: [], directed: false, ended: false, debrief: false, coach: [] };

// The whole screen is a function of the shift's event log, so a reload or a lost
// connection always ends up in the same place.
export function reduce(g: Game, evs: Ev[]): Game {
  for (const e of evs) if (e.seq > g.seq) g = { ...step(g, e), seq: e.seq };
  return g;
}

const edit = (g: Game, n: number, f: (c: Card) => Partial<Card>): Game => ({ ...g, cards: g.cards.map((c) => (c.n === n ? { ...c, ...f(c) } : c)) });

const SAY: Record<string, (d: any) => string> = { task: (d) => `New task: ${d.title}`, request: (d) => (d.revised ? "Changed request" : "Request on your desk"), opened: () => "Opened evidence", queried: () => "Looked at the data", previewed: () => "Checked the impact", challenge: () => "Asked a question", reply: (d) => (d.revised ? "The agent changed its request" : "The agent stood by its request"), decided: (d) => ({ approve: "Approved", overrule: "Overruled", escalate: "Escalated" } as Record<string, string>)[d.verdict], resolved: () => "Corrected version went through" };

function step(g0: Game, { type, data: d, seq, at }: Ev): Game {
  const g = SAY[type] ? { ...g0, log: [...g0.log, { at, type: type === "decided" ? d.result : type, card: d.card, text: SAY[type](d) }] } : g0;
  switch (type) {
    case "shift": return { ...g, id: d.id, mode: d.mode, total: d.total, escalations: d.escalations, previews: d.previews ?? 0, live: d.live, startedAt: d.started_at, company: d.company, day: d.day };
    case "shop": return { ...g, shop: d.shop, history: [...g.history, { at, shop: d.shop, trust: d.trust }], trust: d.trust };
    case "task": return { ...g, cards: [...g.cards, { n: d.card, agent: d.agent, title: d.title, stakes: d.stakes, status: "working", steps: [], thread: [], opened: [] }] };
    case "restart": return edit(g, d.card, () => ({ steps: [] }));
    case "step": return d.card === 0 ? { ...g, coach: [...g.coach, d.step] } : edit(g, d.card, (c) => ({ steps: [...c.steps, { phase: d.phase, step: d.step }] }));
    case "request": return edit(g, d.card, () => ({ status: "ready", request: d }));
    case "opened": return edit(g, d.card, (c) => ({ opened: [...c.opened, d.evidence] }));
    case "queried": return edit(g, d.card, () => ({ log: true }));
    case "previewed": return { ...edit(g, d.card, () => ({ previewed: true })), previews: d.previews };
    case "challenge": return edit(g, d.card, (c) => ({ status: "busy", thread: [...c.thread, { q: d.question }] }));
    case "routed": return edit(g, d.card, (c) => ({ thread: last(c.thread, { routed: d }) }));
    case "reply": return edit(g, d.card, (c) => ({ thread: last(c.thread, { reply: d }) }));
    case "decided": return { ...edit(g, d.card, () => ({ status: "decided", decided: d, shadow: d.shadow ?? undefined })), escalations: d.escalations };
    case "shadow": return edit(g, d.card, () => ({ shadow: d.shadow }));
    case "judgement": return edit(g, d.card, () => ({ judgement: d.judgement }));
    case "voice": return { ...g, voices: [{ id: `v${seq}`, ...d }, ...g.voices] };
    case "comms": return edit(g, d.card, () => ({ comms: "ask" }));
    case "update": return edit(g, d.card, () => ({ comms: "sent", update: d.text }));
    case "update_scored": return edit(g, d.card, () => ({ comms: "scored", score: d.score }));
    case "resolved": return edit(g, d.card, () => ({ resolved: d }));
    case "director": return { ...g, directed: true };
    case "ended": return { ...g, ended: true };
    case "debrief": return { ...g, debrief: true };
  }
  return g;
}

const last = <T,>(a: T[], p: Partial<T>): T[] => a.map((x, i) => (i === a.length - 1 ? { ...x, ...p } : x));
