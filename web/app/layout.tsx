import type { Metadata, Viewport } from "next";
import { B612_Mono, IBM_Plex_Mono, Mona_Sans } from "next/font/google";
import { Palette } from "@/components/palette";
import "./globals.css";

const sans = Mona_Sans({ subsets: ["latin"], axes: ["wdth"], variable: "--f-sans" });
const mono = IBM_Plex_Mono({ subsets: ["latin"], weight: ["400", "500"], variable: "--f-mono" });
// B612 was drawn for aircraft cockpit displays. It labels the annunciator lamps.
const lamp = B612_Mono({ subsets: ["latin"], weight: ["400", "700"], variable: "--f-lamp" });

export const metadata: Metadata = {
  metadataBase: new URL(process.env.NEXT_PUBLIC_SITE_URL ?? "https://overrule-sim.vercel.app"),
  title: { default: "Overrule | The flight simulator for supervising AI agents", template: "%s | Overrule" },
  description: "AI agents do the work now, and people approve it. Practice the moment before you say yes, on a live database, before it counts.",
};
export const viewport: Viewport = { themeColor: "#090c0e" };

export default function Root({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={`${sans.variable} ${mono.variable} ${lamp.variable}`}>
      <body><a className="skip" href="#main">Skip to content</a>{children}<Palette /></body>
    </html>
  );
}
