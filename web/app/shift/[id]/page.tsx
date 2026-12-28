import type { Metadata } from "next";
import Desk from "./desk";

export const metadata: Metadata = { title: "On shift", robots: { index: false } };
export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Desk id={(await params).id} />;
}
