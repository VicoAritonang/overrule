import type { Metadata } from "next";
import Forge from "./forge";
export const metadata: Metadata = { title: "Forge", description: "Turn an incident with an AI agent into a verified exercise." };
export default function Page() { return <Forge />; }
