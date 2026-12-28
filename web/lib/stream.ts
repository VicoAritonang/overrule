// Live events come straight from the server that holds the world. If a network
// blocks that address, the same stream is available through our own domain.
const DIRECT = process.env.NEXT_PUBLIC_STREAM_URL ?? "";
let direct = !!DIRECT;

export function openStream(path: string): EventSource {
  const used = direct;
  const es = new EventSource((used ? DIRECT : "") + "/api" + path);
  let opened = false;
  es.addEventListener("open", () => { opened = true; });
  es.addEventListener("error", () => { if (used && !opened) direct = false; });
  return es;
}
