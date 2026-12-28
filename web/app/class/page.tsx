import type { Metadata } from "next";
import Classes from "./classes";
export const metadata: Metadata = { title: "Classes", description: "See which mistakes slip past a class and plan its next shift." };
export default function Page() { return <Classes />; }
