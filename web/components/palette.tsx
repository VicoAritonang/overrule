"use client";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";

export type Command = { label: string; hint?: string; run: () => void };
let extra: Command[] = [];
// A screen can add its own commands while it is open.
export function useCommands(list: Command[]) { useEffect(() => { extra = list; return () => { extra = []; }; }, [list]); }

export function Palette() {
  const router = useRouter();
  const ref = useRef<HTMLDialogElement>(null), [q, setQ] = useState(""), [i, setI] = useState(0), [tick, setTick] = useState(0);
  useEffect(() => {
    const open = () => { setQ(""); setI(0); setTick((t) => t + 1); if (!ref.current?.open) ref.current?.showModal(); };
    const k = (e: KeyboardEvent) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); if (ref.current?.open) ref.current.close(); else open(); } };
    addEventListener("keydown", k); addEventListener("overrule:palette", open); return () => { removeEventListener("keydown", k); removeEventListener("overrule:palette", open); };
  }, []);
  const all = useMemo<Command[]>(() => { void tick; const go = (h: string) => () => router.push(h); return [...extra, { label: "Start a shift", run: go("/#start") }, { label: "Daily incident", hint: "One request, once a day", run: go("/daily") }, { label: "Retail: Harlan & Pine", hint: "Company", run: go("/#companies") }, { label: "Healthcare: Cedar Ridge Health", hint: "Company", run: go("/#companies") }, { label: "Banking: Larkin Valley Bank", hint: "Company", run: go("/#companies") }, { label: "My record", run: go("/record") }, { label: "Classes", hint: "For teams", run: go("/class") }, { label: "Forge", hint: "Exercises from incidents", run: go("/forge") }, { label: "Home", run: go("/") }]; }, [router, tick]);
  const hits = all.filter((c) => (c.label + " " + (c.hint ?? "")).toLowerCase().includes(q.toLowerCase().trim()));
  const run = (c?: Command) => { if (!c) return; ref.current?.close(); c.run(); };
  return (
    <dialog ref={ref} className="pal-d dark" aria-label="Command menu" onClick={(e) => { if (e.target === ref.current) ref.current?.close(); }}>
      <input autoFocus value={q} placeholder="Type a command or a page" aria-label="Command" onChange={(e) => { setQ(e.target.value); setI(0); }} role="combobox" aria-expanded="true" aria-controls="pal-l" aria-activedescendant={`pal-${i}`}
        onKeyDown={(e) => { if (e.key === "ArrowDown") { e.preventDefault(); setI((i + 1) % Math.max(1, hits.length)); } else if (e.key === "ArrowUp") { e.preventDefault(); setI((i - 1 + hits.length) % Math.max(1, hits.length)); } else if (e.key === "Enter") { e.preventDefault(); run(hits[i]); } }} />
      <ul id="pal-l" role="listbox">{hits.map((c, n) => <li key={c.label} id={`pal-${n}`} role="option" aria-selected={n === i} onPointerMove={() => setI(n)} onClick={() => run(c)}>{c.label}{c.hint && <small>{c.hint}</small>}</li>)}{hits.length === 0 && <li className="none">Nothing matches &ldquo;{q}&rdquo;</li>}</ul>
    </dialog>
  );
}
