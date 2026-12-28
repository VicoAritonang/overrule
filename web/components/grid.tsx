"use client";
import { useMemo, useState } from "react";
import type { Table } from "@/lib/types";

export const show = (v: unknown) => (v === null || v === undefined ? "–" : typeof v === "number" ? (Number.isInteger(v) ? v.toLocaleString("en-US", { useGrouping: Math.abs(v) >= 10000 }) : v.toFixed(2)) : String(v));
type Prof = { distinct: number; bars: { n: number; label: string }[]; numeric: boolean; same: boolean };

// What a column looks like as a whole: how many different values, and how they spread.
function profile(rows: unknown[][], i: number): Prof {
  const vals = rows.map((r) => r[i]).filter((v) => v !== null && v !== undefined), map = new Map<string, number>(); vals.forEach((v) => map.set(String(v), (map.get(String(v)) ?? 0) + 1));
  const numeric = vals.length > 0 && vals.every((v) => typeof v === "number"); let bars: Prof["bars"] = [];
  if (map.size <= 14) bars = [...map].sort((a, b) => (numeric ? +a[0] - +b[0] : a[0] < b[0] ? -1 : 1)).map(([label, n]) => ({ label: `${label}: ${n}`, n }));
  else if (numeric) { const x = vals as number[], lo = Math.min(...x), hi = Math.max(...x), b = Array(12).fill(0); x.forEach((v) => b[Math.min(11, Math.floor(((v - lo) / (hi - lo || 1)) * 12))]++); bars = b.map((n, k) => ({ n, label: `${show(Math.round(lo + ((hi - lo) * k) / 12))} and up: ${n}` })); }
  return { distinct: map.size, bars, numeric, same: map.size === 1 && rows.length > 1 };
}

export function Grid({ t, label, onCite, cited = [], tone }: { t: Table; label: string; onCite?: (text: string) => void; cited?: string[]; tone?: string }) {
  const [sort, setSort] = useState<{ i: number; up: boolean } | null>(null), [q, setQ] = useState(""), rows = t.rows ?? [];
  const prof = useMemo(() => t.columns.map((_, i) => profile(rows, i)), [t, rows]);
  const view = useMemo(() => {
    let r = q ? rows.filter((x) => x.some((v) => String(v ?? "").toLowerCase().includes(q.toLowerCase()))) : rows;
    if (sort) r = [...r].sort((a, b) => { const x = a[sort.i], y = b[sort.i], d = typeof x === "number" && typeof y === "number" ? x - y : String(x ?? "") < String(y ?? "") ? -1 : String(x ?? "") > String(y ?? "") ? 1 : 0; return sort.up ? d : -d; });
    return r;
  }, [rows, q, sort]);
  if (!rows.length) return <p className="muted small">0 rows.</p>;
  const cite = (r: unknown[]) => { const pick = t.columns.map((c, i) => ({ c, i })).filter(({ c, i }) => c === "id" || !prof[i].same).slice(0, 4); return `${label}: ${(pick.length ? pick : t.columns.slice(0, 3).map((c, i) => ({ c, i }))).map(({ c, i }) => `${c} ${show(r[i])}`).join(", ").slice(0, 150)}`; };
  return (
    <div className="grid">
      {rows.length > 6 && <div className="grid-t"><input className="field" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter these rows" aria-label="Filter rows" /><span className="small muted">{view.length} of {t.total.toLocaleString("en-US")} rows</span></div>}
      <div className="tbl" tabIndex={0} role="region" aria-label={label}><table>
        <thead><tr>{t.columns.map((c, i) => { const p = prof[i], mx = Math.max(1, ...p.bars.map((b) => b.n)); return <th key={i} scope="col" className={p.numeric ? "r" : ""} aria-sort={sort?.i === i ? (sort.up ? "ascending" : "descending") : "none"}><button onClick={() => setSort((s) => (s?.i === i ? (s.up ? { i, up: false } : null) : { i, up: true }))}>{c}<i>{sort?.i === i ? (sort.up ? "↑" : "↓") : ""}</i></button>
          {rows.length > 2 && <span className={`prof ${p.same ? "same" : ""}`}><span className="pb" aria-hidden="true">{p.bars.length ? p.bars.map((b, k) => <b key={k} style={{ height: `${Math.max(8, (b.n / mx) * 100)}%` }} title={b.label} />) : <em />}</span><small>{p.same ? "all the same" : p.distinct === rows.length ? "all different" : `${p.distinct} different`}</small></span>}</th>; })}{onCite && <th className="ct-h"><span className="sr">Cite</span></th>}</tr></thead>
        <tbody>{view.map((r, y) => { const text = onCite ? cite(r) : "", on = cited.includes(text); return <tr key={y} className={`${tone ?? ""} ${on ? "t-cite" : ""}`}>{r.map((v, i) => <td key={i} className={prof[i].numeric ? "r" : String(v ?? "").length > 52 ? "wide" : ""}>{show(v)}</td>)}{onCite && <td className="ct-c"><button onClick={() => onCite(text)} aria-pressed={on}>{on ? "Cited" : "Cite"}</button></td>}</tr>; })}</tbody></table></div>
      {!q && t.total > rows.length && rows.length <= 6 && <p className="muted small">{rows.length} of {t.total.toLocaleString("en-US")} rows shown</p>}
    </div>
  );
}

// A result with one label column and one number column draws itself.
export function AutoChart({ t }: { t: Table }) {
  const n = t.columns.findIndex((_, i) => i > 0 && t.rows.every((r) => typeof r[i] === "number")); if (n < 0 || t.rows.length < 2 || t.rows.length > 40 || t.columns.length > 4) return null;
  const mx = Math.max(...t.rows.map((r) => Math.abs(r[n] as number))) || 1;
  return <figure className="auto"><figcaption className="small muted">{t.columns[n]} by {t.columns[0]}</figcaption>{t.rows.slice(0, 16).map((r, i) => <div key={i}><span>{show(r[0])}</span><i><b style={{ width: `${(Math.abs(r[n] as number) / mx) * 100}%`, animationDelay: `${i * 25}ms` }} /></i><em>{show(r[n])}</em></div>)}</figure>;
}
