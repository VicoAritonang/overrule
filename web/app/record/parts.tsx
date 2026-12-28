import { FAULTS } from "@/lib/types";
export type Sk = { hits: number; faulty: number; false_alarms: number; sound: number; ready: boolean; d_prime?: number; criterion?: number; low?: number; high?: number };
export type WL = { caught: number; missed: number };
export function Skill({ s, needed }: { s: Sk; needed: number }) {
  const n = s.faulty + s.sound;
  return (
    <><dl className="k3"><div><dt>Bad requests stopped</dt><dd className="num">{s.hits} of {s.faulty}</dd></div><div><dt>Good requests refused</dt><dd className="num">{s.false_alarms} of {s.sound}</dd></div>
      <div><dt>Sensitivity (d&prime;)</dt><dd className="num">{s.ready ? s.d_prime!.toFixed(2) : `${n} of ${needed}`}</dd><p className="small muted">{s.ready ? `90% range ${s.low!.toFixed(2)} to ${s.high!.toFixed(2)}. ${Math.abs(s.criterion!) < .2 ? "No clear lean towards yes or no." : s.criterion! > 0 ? "Leans towards approving." : "Leans towards refusing."}` : "decisions until an estimate means something"}</p></div></dl></>
  );
}
export function Faults({ by }: { by: Record<string, WL> }) {
  return <ul className="flt">{Object.entries(FAULTS).filter(([k]) => k !== "approving_good_requests").map(([k, l]) => { const w = by[k] ?? { caught: 0, missed: 0 }, n = w.caught + w.missed; return <li key={k}><span>{l}</span><span className="dots" role="img" aria-label={n ? `Caught ${w.caught} of ${n}` : "Not met yet"}>{Array.from({ length: Math.min(n, 24) }, (_, i) => <i key={i} className={i < Math.round((w.caught / n) * Math.min(n, 24)) ? "c" : "m"} />)}</span><span className="num muted">{n ? `caught ${w.caught} of ${n}` : "not met yet"}</span></li>; })}</ul>;
}
