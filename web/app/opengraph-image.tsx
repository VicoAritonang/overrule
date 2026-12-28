import { ImageResponse } from "next/og";

export const alt = "Two people in a flight simulator. The flight simulator for supervising AI agents.";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

export default async function Image() {
  const font = async (w: number) => { const css = await (await fetch(`https://fonts.googleapis.com/css2?family=Mona+Sans:wght@${w}`)).text(); return (await fetch(css.match(/src: url\((.+?)\) format\('truetype'\)/)![1])).arrayBuffer(); };
  const [base, bold, photo] = await Promise.all([font(400), font(500), fetch(new URL("/media/hero.jpg", process.env.NEXT_PUBLIC_SITE_URL ?? "https://overrule-sim.vercel.app")).then((r) => (r.ok ? r.arrayBuffer() : null)).catch(() => null)]);
  return new ImageResponse(
    <div style={{ width: "100%", height: "100%", display: "flex", background: "#090c0e", color: "#eef2f2", fontFamily: "mona" }}>
      {photo && <img src={`data:image/jpeg;base64,${Buffer.from(photo).toString("base64")}`} width={1200} height={675} style={{ position: "absolute", top: 0, left: 0, objectFit: "cover" }} />}
      <div style={{ position: "absolute", inset: 0, display: "flex", background: "linear-gradient(rgba(9,12,14,.35), rgba(9,12,14,.93) 88%)" }} />
      <div style={{ position: "relative", display: "flex", flexDirection: "column", justifyContent: "flex-end", padding: 68, width: "100%" }}>
        <div style={{ fontSize: 34, fontWeight: 500, color: "#ffb224" }}>Overrule</div>
        <div style={{ fontSize: 84, lineHeight: 1, letterSpacing: "-0.04em", fontWeight: 500, marginTop: 14, maxWidth: 960 }}>The flight simulator for supervising AI agents</div>
      </div>
    </div>,
    { ...size, fonts: [{ name: "mona", data: base, weight: 400 }, { name: "mona", data: bold, weight: 500 }] },
  );
}
