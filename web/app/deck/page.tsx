import type { Metadata } from "next";
import Deck from "./deck";
export const metadata: Metadata = { title: "Pitch", description: "Overrule in ten slides." };
export default function Page() { return <Deck />; }
