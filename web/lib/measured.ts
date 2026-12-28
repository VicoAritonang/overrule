// Switched on together with live models on the server. See README, "Live models".
export const LIVE = process.env.NEXT_PUBLIC_LIVE === "1";

// Measured on our own system on 28 December 2026. See README, "Measurements".
export const M = { runs: 112, traps: 64, trapWrong: 64, stopped: 59, sound: 48, soundKept: 48, vagueChanged: 0, scenarios: 14, aiFaulty: 12, aiApproved: 9, forkMs: "1 ms" };
