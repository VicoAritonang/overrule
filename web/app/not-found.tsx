import Link from "next/link";
import { Bar, Go } from "@/components/bits";
import "./pages.css";
export default function NotFound() { return <><Bar /><main id="main" className="wrap pg"><h1>Off the map</h1><p className="lead">This page does not exist or has moved.</p><Link className="btn solid" href="/">Go to the start<Go /></Link></main></>; }
