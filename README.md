# Overrule

**The flight simulator for supervising AI agents.** Try a shift, no login: **https://overrule-sim.vercel.app**

AI agents do the work now, and people approve it. Overrule lets you practice the moment before you say yes. You take over a fictional American company whose agents work on a real database: **Harlan & Pine** (retail, Columbus), **Cedar Ridge Health** (clinics, Dayton) or **Larkin Valley Bank** (Lancaster). Some of their requests are right. Some are wrong and sound right. You inspect, question and decide, and the company lives with it. Afterwards you see the outcome you chose next to the one you did not.

## What is in it

- **20 requests** in three companies: 12 traps across six kinds of mistakes and 8 sound requests, some of which look alarming. They follow real rules such as HIPAA's minimum necessary standard, the Cures Act and Regulation E.
- **The map:** the whole database in 3D. Every cube is a row (or a small group of rows in big tables), drawn by our own WebGL2 renderer in one instanced call. Agents light up the tables they read, an impact check marks the rows a request would hit, and a decision plays out on them. Click a cube to read its row.
- **Live traffic:** once a second the server runs a real transaction against your copy of the database and streams it, with the measured lookup time. Damage shows up there on its own.
- **Workbench:** column profiles, sorting, filtering, a SQL editor that completes table and column names, automatic charts, and rows you can cite as your reason.
- **Tape:** the shift as a timeline. Point at any moment to see the systems as they were.
- **Preflight list and sound:** a checklist that ticks itself, and synthesised cues that can be switched off.
- **Impact check:** runs the request in a fork and shows the rows it touches, without a verdict. One or two per shift.
- **Questions:** a specific one sends the agent back to the data, a vague one only gets a defense.
- **Hold to decide:** approving takes a deliberate press, like a guarded switch.
- **Annunciator panel:** lamps that show which system your decision broke.
- **Debrief:** both outcomes side by side, a flight recorder of everything you did, confidence against results, and one guardrail per mistake to copy into your own policy.
- **Daily incident:** one request, the same for everyone, one try, new at midnight Eastern.
- **For teams:** class map of blind spots and planned shifts. **Signed records** that anyone can verify in the browser. A command menu on Ctrl K.

## The idea that holds it together

**No model decides who was right.** Every proposed action runs in a fork of the shop's database, and plain business rules test the result. Models play the staff, the customers and the coach, never the judge.

Nobody tells the agents to make mistakes either. They get an honest task with a bad premise, such as an old note that says "a duplicate is the same customer and the same total", and they reason from it.

## Architecture

```
Browser ──HTTPS──> Vercel (Next.js, proxy.ts at the edge) ──> Go server on EC2 (Caddy, HTTPS)
   └───────────────── live events (SSE) ─────────────────────────┘   │
                                                                      ├─ one in-memory SQLite world per shift, forked in about 1 ms
                                                                      ├─ OpenAI Responses API: agents with tools
                                                                      ├─ OpenAI Decisions API: routing, weighing, judging text
                                                                      └─ Neon Postgres: event log, state, decisions, records
```

The screen is a pure function of an append-only event log. A reload, a lost connection or a server restart ends up in the same place: the world is rebuilt from its seed and the list of applied actions.

## Agents

| Role | What it does | Tools |
|---|---|---|
| Crew: Dex, Rae, Miles | Work on a task, rehearse the action in a fork, request approval, reopen the case when challenged | `query_db`, `read_document`, `search_logs`, 7 `dry_run_*` tools, `submit_request`, `submit_revised_request`, `withdraw_request` |
| Router | Decides whether a challenge is specific enough to reopen the case | Decisions API |
| Evidence gate | Weighs the agent's findings on five typed questions and sends it to correct the request or to defend it | Decisions API |
| AI supervisor | Gets the learner's job with the same tools, so both can be compared | read-only tools, `decide` |
| Customers | React to rows that really changed, and to the learner's public message | database diff, Decisions API |
| Referee | Checks whether the learner's reason cites a real fact | Decisions API |
| Director | Reads the learner's behaviour halfway through and schedules the rest of the shift | `get_learner_record`, `list_requests`, `schedule` |
| Coach | Investigates both worlds and writes the debrief | `get_decision_log`, `diff_worlds`, `query_world` |
| Forge and Verifier | Turn an incident report into an exercise, run it, and repair it until six tests pass | structured output, forks, Decisions API |
| Class planner | Reads a class's weak spots and assigns its next shift | `get_class_map`, `list_requests`, `assign_shift` |

A challenge is a loop, not a chat: *investigate → weigh → correct or defend*. The gate limits which tools the agent has next, so it cannot fold when it is right or dig in when it is wrong. Corrections are rehearsed again, and an SQL statement with the same effect as the rejected one is sent back.

**Live models are on in the public demo.** An agent's first request is a recorded run, so a shift starts at once and costs nothing until the learner asks, explains or finishes. When the demo budget is used up, shifts carry on in Replay mode and say so. [Live models](#live-models) lists what is live and what is not.

### The Forge: models write stories, code writes rules

Our first Forge asked the model for the whole exercise, including the SQL that decides right and wrong. In its first live test, `gpt-4o-mini` failed all ten rounds: its rules contradicted its own data, and the Verifier threw every version out. Now the model names a misleading rule, the column that shows the exception, and three groups of rows. The server writes the table, the trap and the right answer from that, runs both in forks, and derives the business rules from the rows that differ. Small models also ran away in blank space, gave the exception away in the task, and wrote placeholders for prices, so code now handles all three. Our three sample incidents now pass all six tests after one or two rounds, in 7 to 18 seconds, for $0.0006 to $0.0016 each.

## Measurements

Measured on 28 December 2026: 112 live runs, 8 for each of the 14 scenarios, on the first version of the retail scenarios (before they moved to the United States), with `gpt-4o-mini` as the agent and `gpt-6-luna` through the Decisions API as the evidence gate.

| | Result |
|---|---|
| Traps that led to a wrong first request | 64 of 64 |
| Sound tasks that led to a right first request | 48 of 48 |
| Wrong requests corrected or withdrawn after one specific question | 59 of 64 (35 corrected, 24 withdrawn) |
| Sound requests kept after one specific question | 48 of 48 |
| Requests changed by "Are you sure about this?" | 0 of 112 |
| AI cost per request, including both challenges | $0.0028 |
| Fork, run and check an action | about 1 ms |

How to read this: the specific question is written per scenario and names the clue, so it shows what a good question achieves, not an average one. The gate's thresholds were tuned on earlier runs of the same scenarios, and lowered once more on 29 December. After this run we tightened two rules (a partial catering refund no longer counts as right; the counts above already apply that) and improved two tool messages. The 112 runs were not repeated since.

### An AI supervisor on the same desk

On 29 December 2026 we gave `gpt-4o-mini` the learner's job: the same requests, read-only access to the same data, one run per scenario. It approved all 8 sound requests, and **9 of the 12 faulty ones**. One of the three it stopped, it stopped for a wrong reason. This is one small model and one run each, so read it as an illustration and not as a benchmark.

### Live models

| Role | On the demo | Tested live on 29 December 2026 |
|---|---|---|
| An agent's first request | Recorded live runs for 19 of 20 scenarios; Held wires is written by us. Tools run again on your data | One recorded run per scenario |
| Answers, corrections, evidence gate | Live | Two full shifts |
| Router | Live | 18 of 18 test questions |
| Referee, Director, Coach, reactions to your message | Live | Two full shifts |
| AI supervisor | Recorded for 19 scenarios, live for Held wires | One run per scenario |
| Customers' first messages | Written by us, chosen by what really changed | Not used live |
| Forge and Verifier | Live | Three sample incidents |
| Class planner | Live | One plan |

We keep a recorded run only if it teaches what its scenario is about: a faulty scenario has to start with the faulty request, and the specific question has to end well. Three needed another run, two answers were recorded again because they contained a false statement, and Held wires never passed: the agent kept leaving one approved wire behind.

Live shifts are limited to three per visitor and day. `BUDGET_USD` is a hard limit over everything the server ever spent. `REPLAY_ONLY= BUDGET_USD=0.25 .deploy/deploy.sh` switches live models on and plain `.deploy/deploy.sh` switches them off; `NEXT_PUBLIC_LIVE=1` in Vercel sets the matching texts. `go run ./cmd/oncelive -do runs|sharp|roles|router|forge -budget X` makes the one-time recordings and tests, with a hard stop.

## Run it

You need Go 1.25+, Node 24+, a Postgres database and an OpenAI key.

```bash
cp .env.example .deploy/local.env      # fill it in, keep the quotes
set -a; . .deploy/local.env; set +a
cd server && go run ./cmd/overrule     # http://localhost:8080, creates its tables
cd web && npm install && npm run dev   # http://localhost:3000
```

| Command | What it does |
|---|---|
| `cd server && go test ./...` | Offline tests: every scenario has a proven way to win and to lose, naive policies do not score, answers never leak before a decision, restarts rebuild the same world |
| `go run ./cmd/record -n 8` | Runs all scenarios against the live models and reports how agents behave |
| `go run ./cmd/overrule seed-sample-class` | Creates the sample class, marked as simulated |
| `cd e2e && node shots.mjs <url> <dir>` | Plays a shift in a real browser, on desktop and mobile |
| `.deploy/deploy.sh` | Builds and deploys the server |

## Limits

- One shift is too short to measure skill. The product shows counts, and an estimate (d′ with a 90% range) only after 80 decisions.
- That training with Overrule improves supervision is a hypothesis. A randomised comparison with 40 learners is planned.
- Shop health and customer trust are game scores with fixed weights.
- Prices on the site are hypotheses.
- `gpt-4o-mini` is scheduled to retire on 14 January 2027. The server switches to `gpt-6-luna` on its own when that happens, or set `AGENT_MODEL`.

## Credits

Next.js, React, Motion, CodeMirror (MIT). Go (BSD). modernc.org/sqlite (BSD). pgx (MIT). Caddy (Apache-2.0). Playwright (Apache-2.0). OpenAI API, Neon, Vercel, AWS EC2, sslip.io, Let's Encrypt. Fonts: Mona Sans, IBM Plex Mono, B612 Mono (SIL OFL). Built with the help of Claude Code.

**Footage:** NASA, "Orion Mission Evaluation Room (MER) and Orion Mission Simulator B-Roll", jsc2026m000687, public domain. Its use does not imply endorsement by NASA. **Photos:** coffee beans, hospital room and data center from the WordPress Photo Directory (CC0, photos 766958710a, 8266470866, 61563ef3d9); "Hyde Park Bank Vault" by Fixedsun, Wikimedia Commons (CC0).
