import type { Metadata } from "next";
import Debrief from "./debrief";
export const metadata: Metadata = { title: "Debrief", description: "The company you left behind, next to the one you would have had." };
export default async function Page({ params }: { params: Promise<{ id: string }> }) { return <Debrief id={(await params).id} />; }
