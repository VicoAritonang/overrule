"use client";
import { useEffect, useRef, useState } from "react";
import { empty, reduce } from "./game";
import { openStream } from "./stream";
import type { Beat, Ev, Game } from "./types";

export function useGame(id: string) {
  const [g, set] = useState<Game>(empty);
  const [link, setLink] = useState<"connecting" | "open" | "lost" | "gone">("connecting");
  const [beats, setBeats] = useState<Beat[]>([]);
  const seq = useRef(0), tick = useRef(0);
  useEffect(() => {
    let es: EventSource | null = null, timer: ReturnType<typeof setTimeout>, dead = false, tries = 0, buf: Ev[] = [], raf: ReturnType<typeof setTimeout> | null = null;
    const flush = () => { raf = null; const b = buf; buf = []; set((x) => reduce(x, b)); };
    const connect = () => {
      es = openStream(`/shifts/${id}/events?after=${seq.current}`);
      es.onopen = () => { tries = 0; setLink("open"); };
      es.onmessage = (m) => {
        const e = JSON.parse(m.data) as Ev;
        if (e.seq <= seq.current) return;
        seq.current = e.seq; buf.push(e);
        raf ??= setTimeout(flush, 16);
      };
      es.addEventListener("pulse", (m) => { const b = JSON.parse((m as MessageEvent).data) as Beat; b.key = ++tick.current; setBeats((x) => [...x.slice(-47), b]); });
      es.onerror = () => {
        es?.close();
        if (dead) return;
        tries++;
        if (tries > 1) setLink("lost");
        if (tries > 2 && seq.current === 0) fetch(`/api/shifts/${id}/debrief`).then((r) => r.status === 404 && (setLink("gone"), (dead = true))).catch(() => {});
        timer = setTimeout(connect, Math.min(400 * tries, 4000));
      };
    };
    connect();
    return () => { dead = true; clearTimeout(timer); if (raf) clearTimeout(raf); es?.close(); };
  }, [id]);
  return { g, link, beats };
}
