# How Ghostlint works

A walkthrough for reading the code or explaining it in an interview. Start with **§3 Key concepts**, then the file tour.

## 1. The problem in one paragraph

Home Assistant automations are event-driven programs that run at the same time, set each other off, and wait on timers. Bugs live in *orderings*: motion again during a two-minute delay, someone leaving one minute after arriving. Ghostlint turns the automations into a finite state machine and visits every reachable state, so it can say "this can happen, and here is the shortest way" or "this can never happen", instead of "it worked when I tried it".

## 2. Architecture

```
core/                                  site/
├─ yamlite/   safe YAML subset parser  ├─ src/engine/worker.js   loads Go's wasm, size cap
├─ model/     YAML → finite model      ├─ src/engine/client.js   promise wrapper
├─ explore/                            ├─ src/ui/house3d.js      doll's house (three.js)
│   ├─ machine.go  one event → quiet   ├─ src/ui/replay.js       timeline + state table
│   └─ explore.go  BFS, detectors      ├─ src/pages/*.js         overview, check, guide, method
├─ report.go  Check(): never panics    └─ pages/, partials/      HTML with a strict CSP
├─ cmd/wasm   exposes ghostlintCheck
└─ cmd/ghostlint  command-line tool
```

`Check(text)` is the only entry point. The worker sends text in and gets JSON back; nothing else crosses the boundary.

### File tour

| File | What to look at |
|---|---|
| `core/yamlite/yamlite.go` | Line-based block parser plus one-line flow lists/maps. `checkPlain` is where anchors, aliases, tags and block scalars are refused. Limits at the top. |
| `core/model/model.go` | `Build` reads automations into `Trigger`, `Cond` and `Action`. `value()` catches the boolean trap. `bandRange` and `finishTimes` turn thresholds and times into bands and slots once all are known. |
| `core/explore/machine.go` | The semantics. `Step` applies one event, then drains a queue of triggered automations: conditions, actions, delays, `mode`, `for:` timers. `Log` records what happened, cheaply unless a trace is being replayed. |
| `core/explore/explore.go` | `Run`: BFS with a state arena and a hash map; detectors; the backwards search for stuck devices; trace replay; the small-graph export. |
| `core/ghostlint_test.go` | Each ghost as a tiny test, plus error lines, budget and fuzzing. Reads like a spec. |
| `site/src/ui/house3d.js` | Rooms are chosen from entity names (`hall`, `kitchen`, `bath`, ...). Each domain has a device that knows how to show its value. |

## 3. Key concepts, explained simply

### State
A state is a snapshot of everything that can matter later: every entity's value, the time-of-day slot, and for each automation which action it's paused at, how many minutes are left, and whether a run is queued, plus each `for:` timer. It's a byte string, so it can be a hash-map key.

### Abstraction: why the state space is small
The real world has infinite states (temperatures, clock times). Ghostlint keeps only the distinctions your automations can see. A humidity sensor tested `above: 70` and `below: 60` only needs three values: below 60, 60–70, above 70. If automations mention 07:00 and 22:30, the day has two slots. This is **predicate abstraction**: anything the automations can't tell apart is merged, so the answers stay exact for these automations.

### One step = one event, then run to quiet
The environment does one thing (a sensor changes, a minute passes...). Then every automation it triggers runs, and every change they make can trigger more, until nothing is left to run. If that takes more than 64 runs and changes, it's a loop. This "macro step" matches how a house feels: events are slow, automations are fast.

### Breadth-first search and shortest counterexamples
Visit the start, then everything one event away, then two, and so on, remembering each state's parent. The first time a bad state appears, it's at the smallest possible depth, so following parents back gives a shortest trace. That matters for people: a 3-step story is easy to believe and fix.

### The stuck-device check is a backwards search
"Can light X ever turn off again from here?" is a question about *all futures*, not one path. After the search, reverse every edge and flood backwards from all states where X is off. Any reachable state with X on that the flood never reaches is stuck: no future turns it off. This is the CTL property `AG(on → EF off)`, checked in linear time.

### Detecting the boolean trap
YAML 1.1 (which Home Assistant uses) reads unquoted `on`, `off`, `yes`, `no` as booleans. Ghostlint's parser remembers whether a scalar was quoted, so the model can say "this `to: on` is really `to: true` and will never match".

## 4. Trade-offs

| Decision | Why | Cost |
|---|---|---|
| Hand-written YAML subset parser | No dependencies; refusing aliases and tags makes bombs impossible; exact line numbers | Exotic YAML (block scalars, multi-docs) is refused |
| Explicit-state BFS | Shortest traces; simple to make exactly right; easy to explain | Memory grows with states, so there's a budget (60,000 by default) |
| Minute-granularity timers | Real races ("motion again within 2 minutes") show up | Long delays add states; waits over 3 hours are clipped |
| Automations run in file order within a moment | Deterministic, reproducible traces | Misses bugs that need a different interleaving (on the roadmap) |
| Strict: unsupported features are errors | A clean report is trustworthy | Templates and scripts can't be checked yet |
| Go → wasm | One codebase for CLI, tests and browser | ~3.5 MB download, cached after the first visit |

## 5. Interview questions I should be ready for

**Q1. What's the difference between testing and model checking?**
Testing runs some executions and checks them. Model checking builds the set of *all* reachable states of a finite model and checks properties over it, so "no violation found" means none exists in the model. The price is that the model has to be finite and small, which is what the abstraction (bands, slots, minute timers) is for.

**Q2. How do you know the abstraction doesn't hide bugs?**
Automations can only observe what their triggers and conditions test. Two temperatures in the same band are indistinguishable to every automation, so merging them changes nothing they can do. What *can* hide bugs is what I left out on purpose (other interleavings, unsupported features), and those are listed as limits instead of being silently ignored.

**Q3. How big can the state space get, and what do you do about it?**
It's roughly the product of each entity's values, each timer's minutes and the slots, so it can blow up. Mitigations: abstraction keeps value sets minimal; the sun and clock vanish if unused; the search has a budget and says when it stopped early; and checks that need the whole graph (stuck, dead) are skipped rather than wrong when truncated. Next steps would be symmetry reduction and partial-order reduction.

**Q4. Why breadth-first rather than depth-first?**
DFS uses less memory and finds *a* counterexample, often a long, confusing one. BFS finds the shortest, and the trace is the product here: a person has to read it. With the budget, BFS's memory cost is bounded anyway.

**Q5. How is the site protected against hostile input?**
The parser refuses aliases (so no exponential expansion), tags (no `!include`/`!secret`/object construction), and caps bytes, lines, depth, nodes and scalar length; the search has a state cap. The worker caps size before calling the checker. Output reaches the page only through `textContent`. The CSP allows no inline code and no external hosts. Go code is fuzzed, and `Check` recovers from any panic and reports it instead of crashing.

## 6. Three extension ideas

1. **All interleavings.** When several automations fire in one moment, branch on every order (with partial-order reduction to keep it small) to find races that depend on scheduling.
2. **Liveness with fairness.** Check properties like "the hall light always eventually turns off", under the assumption that motion eventually stops, using SCC analysis on the state graph.
3. **Fix suggestions.** For a dropped trigger, re-run the check with `mode: restart` and report whether the ghost disappears, the start of automatic repair.
