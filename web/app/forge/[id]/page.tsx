import type { Metadata } from "next";
import Play from "./play";
export const metadata: Metadata = { title: "An exercise for you", robots: { index: false } };
export default async function Page({ params }: { params: Promise<{ id: string }> }) { return <Play id={(await params).id} />; }
