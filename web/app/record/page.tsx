import type { Metadata } from "next";
import Mine from "./mine";
export const metadata: Metadata = { title: "My record" };
export default function Page() { return <Mine />; }
