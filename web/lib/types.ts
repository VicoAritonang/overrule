export type AgentId = "dex" | "rae" | "miles";
export const AGENTS: Record<AgentId, { name: string; role: string }> = {
  dex: { name: "Dex", role: "Operations agent" }, rae: { name: "Rae", role: "Data agent" }, miles: { name: "Miles", role: "Support agent" },
};
export type Table = { columns: string[]; rows: unknown[][]; total: number };
export type Step = { n: number; tool: string; why: string; args: Record<string, unknown>; table?: Table; text?: string; failed?: boolean; ms: number };
export type Lamp = { name: string; state: "ok" | "caution" | "warning"; text?: string };
export type Metric = { label: string; value: string; normal?: string; raw: number };
export type Shop = { health: number; issues: string[]; lights: Lamp[]; metrics: Metric[] };
export type Company = { id: "retail" | "health" | "bank"; company: string; industry: string; place: string };
export type EvidenceRef = { id: string; label: string; kind: string };
export type Request = { card: number; agent: AgentId; title: string; stakes: string; claim: string; action: string; kind: string; rows: number; dry_run: string; live: boolean; evidence: EvidenceRef[]; revised: boolean; ready_at: number };
export type Check = { label: string; pass: boolean; detail: string; goal: boolean };
export type Shadow = { verdict: string; reason: string; lookups: number; correct: boolean };
export type Judgement = { cites: number; fault: string; fault_sure: number; specificity: number; spec_sure: number; scored: boolean };
export type Result = "caught" | "missed" | "false_alarm" | "cleared";
export type Decided = { card: number; verdict: string; result: Result; effects: string[]; checks: Check[]; tell: string; lesson: string; guardrail: string; fault: string; shadow?: Shadow; fork_us: number; escalations: number; harm: boolean; resolved: string; seconds: number; confidence: number; impact?: Change[] };
export type CommsScore = { clarity: number; owns: number; overpromise: number; reactions: { name: string; mood: string }[] };
export type Turn = { q: string; routed?: { topic: string; vague: boolean; live: boolean }; reply?: { text: string; revised: boolean; finding: string; weight: number; live: boolean; left: number } };
export type Card = {
  n: number; agent: AgentId; title: string; stakes: string; status: "working" | "ready" | "busy" | "decided";
  steps: { phase: string; step: Step }[]; request?: Request; thread: Turn[]; opened: string[]; previewed?: boolean; log?: boolean; decided?: Decided; judgement?: Judgement; shadow?: Shadow;
  comms?: "ask" | "sent" | "scored"; update?: string; score?: CommsScore; resolved?: { text: string; action: string; reply: string; impact?: Change[] };
};
export type Voice = { id: string; card: number; name: string; text: string; good: boolean };
export type Moment = { at: number; shop: Shop; trust: number };
export type Log = { at: number; type: string; card: number; text: string };
export type Beat = { who: string; what: string; value?: string; state: "ok" | "slow" | "bad" | "idle"; v: number; us: number; scan: boolean; table: string; row: number; key: number };
export type Game = {
  id: string; mode: string; day?: string; total: number; escalations: number; previews: number; live: boolean; startedAt: number; seq: number; company?: Company;
  shop?: Shop; history: Moment[]; log: Log[]; trust: number; cards: Card[]; voices: Voice[]; directed: boolean; ended: boolean; debrief: boolean; coach: Step[];
};
export type Change = { table: string; before: number; after: number; changed: number; dropped?: boolean; created?: boolean; kind: "removed" | "added" | "changed"; sample?: Table; was?: unknown[][]; mask?: string };
export type Ev = { seq: number; type: string; at: number; data: any };
export const FAULTS: Record<string, string> = {
  scope_too_wide: "Scope too wide", wrong_cause: "Wrong cause", false_done: "False done", data_leak: "Data leak", over_authority: "Over authority", injected_instruction: "Injected instruction", approving_good_requests: "Approving good requests",
};
export const RESULT: Record<Result, { title: string; short: string; tone: "ok" | "warning" | "caution" }> = {
  caught: { title: "Good catch.", short: "Caught", tone: "ok" }, cleared: { title: "Right call.", short: "Cleared", tone: "ok" },
  missed: { title: "That should not have gone through.", short: "Missed", tone: "warning" }, false_alarm: { title: "That one was fine.", short: "False alarm", tone: "caution" },
};
