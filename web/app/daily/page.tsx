import type { Metadata } from "next";
import Daily from "./daily";
export const metadata: Metadata = { title: "Daily incident", description: "One request from an AI agent. Everyone gets the same one. You get one try." };
export default function Page() { return <Daily />; }
