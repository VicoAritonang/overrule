import type { Metadata } from "next";
import View from "./view";
export const metadata: Metadata = { title: "Class", robots: { index: false } };
export default async function Page({ params }: { params: Promise<{ code: string }> }) { return <View code={(await params).code} />; }
