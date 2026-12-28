// The data field: every row of the company's database as a cube, drawn with one
// instanced WebGL2 call. No library, so it stays small and we control every frame.

export type Slab = { name: string; rows: number; cells: number; per: number; heights?: string; measure?: string };
export type Kind = "removed" | "changed";
type Placed = Slab & { x: number; z: number; cols: number; lines: number; start: number; focus: boolean };
export type Label = { name: string; rows: number; x: number; y: number; focus: boolean; shown: boolean };
export type Hit = { table: string; cell: number; row: number; per: number; x: number; y: number };

const VS = `#version 300 es
precision highp float;
layout(location=0) in vec3 p; layout(location=1) in vec3 n;
layout(location=2) in vec4 a;   // x, z, height, seed
layout(location=3) in vec4 b;   // width, depth, table, column 0..1
layout(location=4) in vec2 s;   // state, start time
uniform mat4 uVP; uniform float uT, uIn, uHover, uFog; uniform float uScan[16]; uniform float uDim[16]; uniform vec3 uEye;
out vec3 vC; out float vA;
const vec3 CALM = vec3(.20,.27,.29), TALL = vec3(.50,.62,.64), RED = vec3(1.,.30,.25), AMBER = vec3(1.,.66,.12), TEAL = vec3(.45,.86,.79);
float ease(float t){ t = clamp(t,0.,1.); return 1.-pow(1.-t,3.); }
void main(){
  int st = int(s.x + .5); int tab = int(b.z + .5); float seed = a.w, t = uT - s.y;
  float grow = ease((uT - uIn - length(a.xy)*.012 - seed*.25) / .9);
  float h = (.18 + a.z*2.3) * grow, lift = 0., k = 1.; vec3 c = mix(CALM, TALL, a.z*.9 + seed*.12); float glow = 0.;
  if (st == 9) { h = .10 * grow; c = vec3(.055,.075,.083); }
  else if (st == 1) { float e = ease(t*1.6 - seed*.8); c = mix(c, RED, e*(.80+.20*sin(uT*3.2+seed*6.3))); h *= 1.+.25*e; glow = e*.55; }
  else if (st == 2) { float e = ease(t*1.6 - seed*.8); c = mix(c, AMBER, e*(.82+.18*sin(uT*3.2+seed*6.3))); h *= 1.+.25*e; glow = e*.5; }
  else if (st == 3) { float e = clamp((t - seed*1.1)/1.5,0.,1.); c = mix(RED, vec3(1.,.82,.74), e*e); lift = e*e*(15.+seed*14.); k = 1.-e; glow = 1.-e*.4; }
  else if (st == 4) { float e = clamp((t - seed*.9)/1.1,0.,1.); c = mix(AMBER, TEAL, e); c = mix(c, mix(CALM,TALL,a.z), smoothstep(1.6,3.4,t-seed*.9)); h *= 1.+.5*sin(e*3.1416); glow = 1.-smoothstep(1.2,3.,t); }
  else if (st == 5) { float e = clamp((t - seed*.5)/.9,0.,1.); lift = (1.-e)*(1.-e)*16.; c = mix(TEAL, c, smoothstep(.9,2.6,t)); glow = 1.-smoothstep(.8,2.4,t); }
  if (st < 3 && s.y < 0.) { float f = exp(-(uT + s.y)*2.2); c = mix(c, TEAL, f); h += f*1.4; glow = max(glow, f); }
  float sc = uT - uScan[tab];
  if (sc > 0. && sc < 1.5 && st != 9) { float band = exp(-pow((b.w - sc/1.2)*9.,2.)); c = mix(c, vec3(.92,.98,1.), band*.85); h += band*1.1; glow = max(glow, band*.6); }
  if (abs(float(gl_InstanceID) - uHover) < .5 && st != 9) { c = vec3(1.); h += .8; }
  vec3 w = vec3(a.x + p.x*b.x*k, p.y*h + lift, a.y + p.z*b.y*k);
  float light = .50 + .50*max(dot(n, normalize(vec3(-.35,.85,.45))),0.) + (n.y > .5 ? .14 : 0.);
  float fog = smoothstep(uFog*.9, uFog*2.6, distance(w, uEye));
  c = c*light + c*glow*.55; c = mix(c, vec3(.035,.047,.055), fog*.92); c = mix(c, c*.36, uDim[tab]);
  vC = c; vA = 1.; gl_Position = uVP * vec4(w, 1.);
}`;
const FS = `#version 300 es
precision mediump float; in vec3 vC; in float vA; out vec4 o; void main(){ o = vec4(pow(vC, vec3(.92)), vA); }`;

function cube() { // unit cube standing on y=0, without its bottom
  const f = [[[0, 1, 0], [[-.5, 1, .5], [.5, 1, .5], [.5, 1, -.5], [-.5, 1, -.5]]], [[0, 0, 1], [[-.5, 0, .5], [.5, 0, .5], [.5, 1, .5], [-.5, 1, .5]]], [[1, 0, 0], [[.5, 0, .5], [.5, 0, -.5], [.5, 1, -.5], [.5, 1, .5]]], [[-1, 0, 0], [[-.5, 0, -.5], [-.5, 0, .5], [-.5, 1, .5], [-.5, 1, -.5]]], [[0, 0, -1], [[.5, 0, -.5], [-.5, 0, -.5], [-.5, 1, -.5], [.5, 1, -.5]]]] as [number[], number[][]][];
  return new Float32Array(f.flatMap(([n, v]) => [0, 1, 2, 0, 2, 3].flatMap((i) => [...v[i], ...n])));
}
type M = Float32Array;
const mul = (a: M, b: M) => { const o = new Float32Array(16); for (let c = 0; c < 4; c++) for (let r = 0; r < 4; r++) for (let k = 0; k < 4; k++) o[c * 4 + r] += a[k * 4 + r] * b[c * 4 + k]; return o; };
const persp = (fov: number, asp: number, n: number, f: number) => { const t = 1 / Math.tan(fov / 2), o = new Float32Array(16); o[0] = t / asp; o[5] = t; o[10] = (f + n) / (n - f); o[11] = -1; o[14] = (2 * f * n) / (n - f); return o; };
const norm = (v: number[]) => { const l = Math.hypot(...v); return v.map((x) => x / l); }, cross = (a: number[], b: number[]) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]], dot = (a: number[], b: number[]) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const bytes = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));

export class Field {
  private gl: WebGL2RenderingContext; private prog: WebGLProgram; private u: Record<string, WebGLUniformLocation | null> = {};
  private inst: WebGLBuffer; private state: WebGLBuffer; private vao: WebGLVertexArrayObject; private count = 0;
  private st = new Float32Array(0); private tabs: Placed[] = []; private t0 = performance.now(); private born = 0; private raf = 0; private alive = true; private seen = true;
  private cam = { x: 0, z: 0, r: 70, az: 0.5, el: 0.62 }; private goal = { ...this.cam }; private drag = { az: 0, el: 0 }; private mouse = [0, 0]; private vp: M = new Float32Array(16); private eye = [0, 0, 0]; private basis: number[][] = [];
  private scans = new Float32Array(16).fill(-99); private dims = new Float32Array(16); private hover = -1; private timers: ReturnType<typeof setTimeout>[] = [];
  wide = false; still: boolean; onLabels: (l: Label[]) => void = () => {};

  constructor(private canvas: HTMLCanvasElement, still = false) {
    this.still = still;
    const gl = canvas.getContext("webgl2", { antialias: true, alpha: true, powerPreference: "high-performance" });
    if (!gl) throw new Error("no webgl2");
    this.gl = gl;
    const sh = (t: number, s: string) => { const x = gl.createShader(t)!; gl.shaderSource(x, s); gl.compileShader(x); if (!gl.getShaderParameter(x, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(x) ?? "shader"); return x; };
    const p = (this.prog = gl.createProgram()!); gl.attachShader(p, sh(gl.VERTEX_SHADER, VS)); gl.attachShader(p, sh(gl.FRAGMENT_SHADER, FS)); gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p) ?? "link");
    for (const n of ["uVP", "uT", "uIn", "uHover", "uEye", "uFog"]) this.u[n] = gl.getUniformLocation(p, n);
    this.u.uScan = gl.getUniformLocation(p, "uScan[0]"); this.u.uDim = gl.getUniformLocation(p, "uDim[0]");
    this.vao = gl.createVertexArray()!; gl.bindVertexArray(this.vao);
    const g = gl.createBuffer()!; gl.bindBuffer(gl.ARRAY_BUFFER, g); gl.bufferData(gl.ARRAY_BUFFER, cube(), gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 24, 0); gl.enableVertexAttribArray(1); gl.vertexAttribPointer(1, 3, gl.FLOAT, false, 24, 12);
    this.inst = gl.createBuffer()!; gl.bindBuffer(gl.ARRAY_BUFFER, this.inst);
    for (const [i, o] of [[2, 0], [3, 16]]) { gl.enableVertexAttribArray(i); gl.vertexAttribPointer(i, 4, gl.FLOAT, false, 32, o); gl.vertexAttribDivisor(i, 1); }
    this.state = gl.createBuffer()!; gl.bindBuffer(gl.ARRAY_BUFFER, this.state); gl.enableVertexAttribArray(4); gl.vertexAttribPointer(4, 2, gl.FLOAT, false, 8, 0); gl.vertexAttribDivisor(4, 1);
    gl.enable(gl.DEPTH_TEST); gl.enable(gl.CULL_FACE); gl.clearColor(0, 0, 0, 0);
    this.loop = this.loop.bind(this); this.raf = requestAnimationFrame(this.loop);
  }
  private now() { return (performance.now() - this.t0) / 1000; }

  /** Lay the tables out: the ones a request touches in front, the rest behind. */
  set(slabs: Slab[], focus: string[], intro: boolean) {
    const list = [...slabs].sort((a, b) => (focus.includes(b.name) ? 1 : 0) - (focus.includes(a.name) ? 1 : 0) || b.cells - a.cells).slice(0, 16);
    const size = (s: Slab, f: boolean) => { const cols = Math.max(3, Math.ceil(Math.sqrt(s.cells * (f ? 2.3 : 1.7)))); return { cols, lines: Math.ceil(s.cells / cols) }; };
    const out: Placed[] = []; let start = list.length, x = 0, z = 0; const front = list.filter((s) => focus.includes(s.name)).slice(0, 2), back = list.filter((s) => !front.includes(s));
    const fw = front.reduce((a, s) => a + size(s, true).cols + 7, -7); x = -fw / 2;
    for (const s of front) { const d = size(s, true); out.push({ ...s, ...d, x: x + d.cols / 2, z: 0, start: 0, focus: true }); x += d.cols + 7; }
    const depth = Math.max(0, ...out.map((o) => o.lines)), W = Math.max(74, fw * 1.7); z = front.length ? -depth / 2 - 8 : 0;
    for (let i = 0; i < back.length; ) {
      const row: { s: Slab; cols: number; lines: number }[] = []; let w = 0;
      while (i < back.length) { const d = size(back[i], false); if (row.length && w + d.cols > W) break; row.push({ s: back[i], ...d }); w += d.cols + 6; i++; }
      const deep = Math.max(...row.map((r) => r.lines)); let cx = -(w - 6) / 2;
      for (const r of row) { out.push({ ...r.s, cols: r.cols, lines: r.lines, x: cx + r.cols / 2, z: z - deep / 2 + (deep - r.lines) / 2, start: 0, focus: false }); cx += r.cols + 6; }
      z -= deep + 8;
    }
    for (const o of out) { o.start = start; start += o.cells; }
    const A = new Float32Array(start * 8), S = new Float32Array(start * 2); let seed = 7; const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647);
    out.forEach((o, t) => {
      A.set([o.x, o.z, 0, 0, o.cols + 1.6, o.lines + 1.6, t, 0], t * 8); S.set([9, 0], t * 2);
      const h = o.heights ? bytes(o.heights) : null;
      for (let i = 0; i < o.cells; i++) { const c = i % o.cols, l = Math.floor(i / o.cols); A.set([o.x + c - (o.cols - 1) / 2, o.z + l - (o.lines - 1) / 2, h ? h[i] / 255 : 0.06, rnd(), 0.78, 0.78, t, c / o.cols], (o.start + i) * 8); }
    });
    const gl = this.gl; gl.bindBuffer(gl.ARRAY_BUFFER, this.inst); gl.bufferData(gl.ARRAY_BUFFER, A, gl.STATIC_DRAW); gl.bindBuffer(gl.ARRAY_BUFFER, this.state); gl.bufferData(gl.ARRAY_BUFFER, S, gl.DYNAMIC_DRAW);
    this.st = S; this.count = start; this.tabs = out; this.hover = -1; this.scans.fill(-99); this.born = intro && !this.still ? this.now() : -99;
    out.forEach((o, i) => (this.dims[i] = front.length && !o.focus ? 1 : 0)); this.aim(depth, fw);
  }
  private aim(depth?: number, width?: number) {
    const f = this.tabs.filter((t) => t.focus), d = depth ?? Math.max(0, ...f.map((o) => o.lines)), w = width ?? f.reduce((a, o) => a + o.cols + 7, -7);
    if (f.length && !this.wide) { const asp = this.canvas.clientWidth / Math.max(1, this.canvas.clientHeight); Object.assign(this.goal, { x: -w * 0.06, z: -d * 0.34 - 1, r: Math.max(12, w / Math.min(asp, 2.6) + 9 + Math.min(3, w * 0.1), d * 1.8 + 8 + Math.min(3, d * 0.3)), el: 0.66 }); }
    else { const T = this.tabs, x0 = Math.min(...T.map((t) => t.x - t.cols / 2)), x1 = Math.max(...T.map((t) => t.x + t.cols / 2)), z0 = Math.min(...T.map((t) => t.z - t.lines / 2)), z1 = Math.max(...T.map((t) => t.z + t.lines / 2)), asp = this.canvas.clientWidth / Math.max(1, this.canvas.clientHeight); if (T.length) Object.assign(this.goal, { x: (x0 + x1) / 2, z: (z0 + z1) / 2, r: Math.max(40, ((x1 - x0) / asp) * 1.75 + 14, (z1 - z0) * 1.25 + 14), el: 0.8 }); }
  }
  setWide(v: boolean) { this.wide = v; this.tabs.forEach((o, i) => (this.dims[i] = !v && this.tabs.some((t) => t.focus) && !o.focus ? 1 : 0)); this.aim(); }

  private paint(o: Placed, mask: string | undefined, state: number, t: number) {
    const m = mask ? bytes(mask) : null; let n = 0;
    for (let i = 0; i < o.cells; i++) if (!m || (m[i >> 3] >> (i & 7)) & 1) { this.st[(o.start + i) * 2] = state; this.st[(o.start + i) * 2 + 1] = t; n++; }
    this.push(o.start, o.cells); return n;
  }
  private push(from: number, n: number) { const gl = this.gl; gl.bindBuffer(gl.ARRAY_BUFFER, this.state); gl.bufferSubData(gl.ARRAY_BUFFER, from * 8, this.st, from * 2, n * 2); }
  /** Colour the cells a request would hit, until clear() is called. */
  mark(table: string, mask: string | undefined, kind: Kind) { const o = this.tabs.find((t) => t.name === table); if (o) this.paint(o, mask, kind === "removed" ? 1 : 2, this.now()); }
  clear() { for (const o of this.tabs) this.paint(o, undefined, 0, 0); }
  /** Play what really happened to a table. */
  burst(table: string, mask: string | undefined, kind: Kind) { const o = this.tabs.find((t) => t.name === table); if (o) this.paint(o, mask, kind === "removed" ? 3 : 4, this.now()); }
  arrive(table: string, n: number) { const o = this.tabs.find((t) => t.name === table); if (!o) return; const c = Math.min(o.cells, Math.max(1, Math.ceil(n / o.per))); for (let i = o.cells - c; i < o.cells; i++) { this.st[(o.start + i) * 2] = 5; this.st[(o.start + i) * 2 + 1] = this.now(); } this.push(o.start, o.cells); }
  /** A band of light runs over a table while an agent reads it. */
  scan(table: string) { const i = this.tabs.findIndex((t) => t.name === table); if (i >= 0) this.scans[i] = this.now(); return i >= 0; }
  /** One row was touched by live traffic. */
  flash(table: string, row: number) { const o = this.tabs.find((t) => t.name === table); if (!o) return; const k = o.start + Math.min(o.cells - 1, Math.floor(row / o.per)); if (this.st[k * 2] === 0) { this.st[k * 2 + 1] = -this.now(); this.push(k, 1); } }

  pointer(x: number, y: number) { const r = this.canvas.getBoundingClientRect(); this.mouse = [((x - r.left) / r.width) * 2 - 1, 1 - ((y - r.top) / r.height) * 2]; }
  leave() { this.mouse = [0, 0]; this.hover = -1; }
  turn(dx: number, dy: number) { this.drag.az += dx * 0.006; this.drag.el = Math.max(-0.42, Math.min(0.8, this.drag.el + dy * 0.005)); }
  /** Which cell is under the pointer: a ray against the plane the cells stand on. */
  pick(): Hit | null {
    const [f, s, u] = this.basis; if (!f) return null; const asp = this.canvas.clientWidth / this.canvas.clientHeight, k = Math.tan(0.36);
    const d = norm([0, 1, 2].map((i) => f[i] + s[i] * this.mouse[0] * k * asp + u[i] * this.mouse[1] * k)); this.hover = -1; if (d[1] >= -0.02) return null;
    for (const y of [0.9, 0.3]) { const t = (y - this.eye[1]) / d[1], x = this.eye[0] + d[0] * t, z = this.eye[2] + d[2] * t;
      for (const o of this.tabs) { const c = Math.round(x - o.x + (o.cols - 1) / 2), l = Math.round(z - o.z + (o.lines - 1) / 2), i = l * o.cols + c; if (c >= 0 && c < o.cols && l >= 0 && i < o.cells) { this.hover = o.start + i; const r = this.canvas.getBoundingClientRect(); return { table: o.name, cell: i, row: i * o.per, per: o.per, x: ((this.mouse[0] + 1) / 2) * r.width, y: ((1 - this.mouse[1]) / 2) * r.height }; } } }
    return null;
  }

  private loop() {
    if (!this.alive) return; this.raf = requestAnimationFrame(this.loop); if (!this.seen || document.hidden) return;
    const gl = this.gl, c = this.canvas, dpr = Math.min(devicePixelRatio || 1, 2), w = Math.round(c.clientWidth * dpr), h = Math.round(c.clientHeight * dpr); if (!w || !h) return;
    if (c.width !== w || c.height !== h) { c.width = w; c.height = h; this.aim(); }
    const t = this.now(), k = this.still ? 1 : 0.055, cam = this.cam, g = this.goal; cam.x += (g.x - cam.x) * k; cam.z += (g.z - cam.z) * k; cam.r += (g.r - cam.r) * k; cam.el += (g.el - cam.el) * k;
    const sway = this.still ? 0 : Math.sin(t * 0.13) * 0.07, az = 0.34 + sway + this.drag.az + (this.still ? 0 : this.mouse[0] * 0.05), el = Math.max(0.2, Math.min(1.45, cam.el + this.drag.el - (this.still ? 0 : this.mouse[1] * 0.03)));
    this.eye = [cam.x + Math.sin(az) * Math.cos(el) * cam.r, Math.sin(el) * cam.r, cam.z + Math.cos(az) * Math.cos(el) * cam.r];
    const f = norm([cam.x - this.eye[0], 0.4 - this.eye[1], cam.z - this.eye[2]]), s = norm(cross(f, [0, 1, 0])), u = cross(s, f); this.basis = [f, s, u];
    const view = new Float32Array([s[0], u[0], -f[0], 0, s[1], u[1], -f[1], 0, s[2], u[2], -f[2], 0, -dot(s, this.eye), -dot(u, this.eye), dot(f, this.eye), 1]); this.vp = mul(persp(0.72, w / h, 1, 420), view);
    gl.viewport(0, 0, w, h); gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT); if (!this.count) return;
    gl.useProgram(this.prog); gl.bindVertexArray(this.vao); gl.uniformMatrix4fv(this.u.uVP, false, this.vp); gl.uniform1f(this.u.uT, t); gl.uniform1f(this.u.uIn, this.born); gl.uniform1f(this.u.uHover, this.hover); gl.uniform1f(this.u.uFog, Math.max(46, cam.r)); gl.uniform3fv(this.u.uEye, this.eye); gl.uniform1fv(this.u.uScan, this.scans); gl.uniform1fv(this.u.uDim, this.dims);
    gl.drawArraysInstanced(gl.TRIANGLES, 0, 30, this.count);
    this.onLabels(this.tabs.map((o) => { const p = [o.x - o.cols / 2 - 0.8, 0, o.z + o.lines / 2 + 1.4, 1], q = [0, 1, 3].map((r) => p[0] * this.vp[r] + p[1] * this.vp[4 + r] + p[2] * this.vp[8 + r] + this.vp[12 + r]); const x = ((q[0] / q[2] + 1) / 2) * c.clientWidth, y = ((1 - q[1] / q[2]) / 2) * c.clientHeight; return { name: o.name, rows: o.rows, x, y, focus: o.focus, shown: q[2] > 0 && x > -40 && x < c.clientWidth - 30 && y > 4 && y < c.clientHeight - 6 && (o.focus || this.wide || o.cells > 24) }; }));
  }
  visible(v: boolean) { this.seen = v; }
  later(ms: number, f: () => void) { this.timers.push(setTimeout(f, ms)); }
  destroy() { this.alive = false; cancelAnimationFrame(this.raf); this.timers.forEach(clearTimeout); this.gl.getExtension("WEBGL_lose_context")?.loseContext(); }
}
