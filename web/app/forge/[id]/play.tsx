"use client";
import { Bar, Go } from "@/components/bits";
import { useStart } from "@/components/start";
import "../../pages.css";
export default function Play({ id }: { id: string }) {
  const { start, busy, err } = useStart();
  return <><Bar /><main id="main" className="wrap pg"><h1>Someone sent you a request to check</h1><p className="lead">It is based on something that really happened. An AI agent will ask for your approval. Look at the evidence before you decide.</p><button className="btn solid lg" disabled={!!busy} onClick={() => start("x", { exercise: id })}>{busy ? "Opening" : "Take the desk"}<Go /></button>{err && <p className="err" role="alert">{err}</p>}</main></>;
}
