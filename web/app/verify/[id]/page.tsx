import type { Metadata } from "next";
import Check from "./check";
export const metadata: Metadata = { title: "Oversight Record", description: "A signed record of how someone supervised AI agents in Overrule. The signature is checked in your browser." };
export default async function Page({ params }: { params: Promise<{ id: string }> }) { return <Check id={(await params).id} />; }
