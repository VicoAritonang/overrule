// Every sound is synthesised, so there is nothing to download. Off means silent.
let ctx: AudioContext | null = null, out: GainNode | null = null, on = true;
try { on = localStorage.getItem("overrule.sound") !== "off"; } catch {}
export const soundOn = () => on;
export function setSound(v: boolean) { on = v; try { localStorage.setItem("overrule.sound", v ? "on" : "off"); } catch {} if (v) { wake(); play("ready"); } }
/** Browsers only allow audio after a gesture, so call this from a click. */
export function wake() { if (!on) return; try { ctx ??= new AudioContext(); if (!out) { out = ctx.createGain(); out.gain.value = 0.16; const c = ctx.createDynamicsCompressor(); out.connect(c).connect(ctx.destination); } if (ctx.state === "suspended") ctx.resume(); } catch {} }
function tone(f: number, at: number, d: number, g = 1, type: OscillatorType = "sine", to?: number) {
  if (!ctx || !out) return; const t = ctx.currentTime + at, o = ctx.createOscillator(), a = ctx.createGain(); o.type = type; o.frequency.setValueAtTime(f, t); if (to) o.frequency.exponentialRampToValueAtTime(to, t + d);
  a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.008); a.gain.exponentialRampToValueAtTime(0.001, t + d); o.connect(a).connect(out); o.start(t); o.stop(t + d + 0.03);
}
function noise(d: number, f: number, g: number) {
  if (!ctx || !out) return; const b = ctx.createBuffer(1, ctx.sampleRate * d, ctx.sampleRate), x = b.getChannelData(0); for (let i = 0; i < x.length; i++) x[i] = (Math.random() * 2 - 1) * (1 - i / x.length) ** 2;
  const s = ctx.createBufferSource(), l = ctx.createBiquadFilter(), a = ctx.createGain(); s.buffer = b; l.type = "lowpass"; l.frequency.setValueAtTime(f, ctx.currentTime); l.frequency.exponentialRampToValueAtTime(120, ctx.currentTime + d); a.gain.value = g; s.connect(l).connect(a).connect(out); s.start();
}
export type Cue = "ready" | "scan" | "impact" | "commit" | "alarm" | "good" | "warn" | "message" | "cite";
export function play(c: Cue) {
  if (!on || !ctx || ctx.state !== "running") return;
  switch (c) {
    case "ready": tone(880, 0, 0.16, 0.35); tone(1318, 0.09, 0.26, 0.3); break;
    case "scan": tone(2100, 0, 0.05, 0.08, "triangle"); break;
    case "impact": tone(180, 0, 0.7, 0.5, "sine", 62); noise(0.5, 900, 0.35); break;
    case "commit": tone(120, 0, 0.16, 0.9, "triangle", 60); noise(0.09, 2600, 0.5); break;
    case "alarm": noise(1.3, 1500, 0.7); for (let i = 0; i < 4; i++) { tone(784, i * 0.26, 0.13, 0.3, "square"); tone(587, i * 0.26 + 0.13, 0.13, 0.3, "square"); } break;
    case "good": [523, 659, 784].forEach((f, i) => tone(f, i * 0.07, 0.7, 0.3)); break;
    case "warn": tone(440, 0, 0.22, 0.35, "triangle"); tone(415, 0.2, 0.36, 0.35, "triangle"); break;
    case "message": tone(1046, 0, 0.09, 0.2); tone(1174, 0.08, 0.12, 0.16); break;
    case "cite": tone(1568, 0, 0.06, 0.2); break;
  }
}
let hum: { o: OscillatorNode; a: GainNode } | null = null;
/** A rising tone while a switch is held. */
export function holding(v: boolean) {
  if (!v || !on || !ctx || !out) { if (hum && ctx) { hum.a.gain.linearRampToValueAtTime(0.0001, ctx.currentTime + 0.06); hum.o.stop(ctx.currentTime + 0.08); } hum = null; return; }
  const o = ctx.createOscillator(), a = ctx.createGain(); o.type = "triangle"; o.frequency.setValueAtTime(130, ctx.currentTime); o.frequency.exponentialRampToValueAtTime(420, ctx.currentTime + 0.62); a.gain.setValueAtTime(0.0001, ctx.currentTime); a.gain.linearRampToValueAtTime(0.3, ctx.currentTime + 0.5); o.connect(a).connect(out); o.start(); hum = { o, a };
}
