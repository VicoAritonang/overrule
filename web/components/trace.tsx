"use client";
import { useState } from "react";
import { motion } from "motion/react";
import type { Step } from "@/lib/types";
import { Sql, TableView } from "./bits";

const VERB: Record<string, string> = {
  query_db: "Queried the database", read_document: "Read a document", search_logs: "Read the logs", dry_run_sql: "Rehearsed a change", dry_run_deploy: "Rehearsed a deploy", dry_run_scale: "Rehearsed scaling", dry_run_export: "Rehearsed an export",
  dry_run_refund: "Rehearsed a refund", dry_run_coupon: "Rehearsed a discount code", dry_run_menu_edit: "Rehearsed a catalog edit", get_decision_log: "Read the decision log", diff_worlds: "Compared both outcomes", query_world: "Queried an outcome",
};
function Row({ s }: { s: Step }) {
  const [open, set] = useState(false);
  const args = Object.entries(s.args ?? {}).filter(([k, v]) => k !== "why" && v !== ""), sql = (s.args as { sql?: string })?.sql;
  return (
    <motion.li initial={{ opacity: 0, x: -8 }} animate={{ opacity: 1, x: 0 }} transition={{ duration: 0.35, ease: [0.2, 0.7, 0.1, 1] }} className={`st ${s.tool.startsWith("dry") ? "dry" : ""} ${s.failed ? "bad" : ""}`}>
      <button type="button" onClick={() => set(!open)} aria-expanded={open}><b>{VERB[s.tool] ?? s.tool}{s.failed && ", with an error"}</b><span>{s.why}</span></button>
      {open && <div className="st-d">{sql ? <Sql>{sql}</Sql> : args.length > 0 && <p className="mono">{args.map(([k, v]) => `${k}: ${v}`).join("  ")}</p>}{s.text && <p className="small" style={{ whiteSpace: "pre-wrap" }}>{s.text}</p>}{s.table && s.table.total > 0 && <TableView t={s.table} label="Result" />}</div>}
    </motion.li>
  );
}
export const Trace = ({ steps }: { steps: Step[] }) => <ol className="trace">{steps.map((s, i) => <Row key={i + s.tool} s={s} />)}</ol>;
