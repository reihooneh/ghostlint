<h1 align="center">👻 Ghostlint</h1>

<p align="center"><b>Find the ghosts in your smart home before they find you.</b><br>
A model checker for Home Assistant automations: it plays your YAML through every situation your house can get into and shows the shortest story behind each bug.</p>

<p align="center">
  <a href="https://github.com/reihooneh/ghostlint/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/reihooneh/ghostlint/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://reihooneh.github.io/ghostlint/"><img alt="Live demo" src="https://img.shields.io/badge/live-demo-8ff0c4?labelColor=201829"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white">
  <img alt="WebAssembly" src="https://img.shields.io/badge/WebAssembly-654FF0?logo=webassembly&logoColor=white">
  <img alt="three.js" src="https://img.shields.io/badge/three.js-0.170-000000?logo=threedotjs">
  <a href="LICENSE"><img alt="MIT licence" src="https://img.shields.io/badge/licence-MIT-b9a3ff"></a>
</p>

<p align="center"><a href="https://reihooneh.github.io/ghostlint/"><b>▶ Try it live</b></a> · <a href="HOW-IT-WORKS.md">How it works</a> · <a href="SECURITY.md">Security</a></p>

![Ghostlint overview: a doll's house at night replaying how the front door gets left unlocked](docs/screenshots/overview.png)

## Why I built this

Home automations are small programs that run concurrently, react to each other and to the world, and wait on timers. That is exactly the kind of software where bugs hide in the timing: the hall light that switches off on someone who walked back in, the door that unlocks for an arrival and stays unlocked when they leave again a minute later, two automations that flip a lamp on and off in the same instant.

People find these by living with them. Testing a few scenarios by hand doesn't help much, because the bug is always in the scenario you didn't think of. Model checking is how chip designers and protocol engineers deal with the same problem: you don't test situations, you enumerate *all* of them. I wanted to bring that to something as ordinary as `automations.yaml`, and make the result something anyone can understand: a short story, replayed in a little house.

## What it finds

| Ghost | What it means |
|---|---|
| **The broken promise** | A rule you wrote under `never:` (say, *front door unlocked while nobody's home*) can be broken. You get the shortest sequence of events that breaks it. |
| **The poltergeist loop** | Automations trigger each other and never settle. |
| **The tug of war** | Two automations set the same device to different values in the same moment, so it flickers. |
| **The lost knock** | A trigger arrives while a `mode: single` automation is still running (or its queue is full) and is silently dropped. |
| **The stuck switch** | After some sequence of events, nothing can ever set a device back. Found with a backwards search over the whole state graph. |
| **The sleeping automation** | Its triggers never fire, or never fire while its conditions are true. |
| **The boolean trap** | Unquoted `on`/`off`/`yes`/`no` are booleans in YAML 1.1, so the trigger never matches. |

Every finding comes with a trace you can step through: a timeline of events, what each automation did, the state of every entity, and a 3-D doll's house that acts it out.

| Checker and replay | Field guide |
|---|---|
| ![The checker: findings on the right, the replay below](docs/screenshots/check.png) | ![Seven small files, each hiding one ghost, checked live](docs/screenshots/ghosts.png) |
| **The state graph of a motion light** | **On a phone** |
| ![Every situation of a two-automation house, with the path to the ghost in red](docs/screenshots/graph.png) | <img src="docs/screenshots/phone.png" alt="The checker on a phone" width="260"> |

## How it works

```mermaid
flowchart LR
  subgraph Browser
    E["YAML editor"] --> W["Web Worker<br/>(size cap)"]
    W --> R["Findings · timeline<br/>3-D doll's house (three.js)<br/>state graph (SVG)"]
  end
  subgraph "Go → WebAssembly"
    Y["yamlite<br/>safe YAML subset<br/>no aliases, tags, bombs"] --> M["model<br/>entities → small value sets<br/>sensors → threshold bands<br/>day → time slots"]
    M --> X["explore/machine<br/>one event → run automations<br/>until quiet (modes, delays, for:)"]
    X --> B["explore<br/>breadth-first search<br/>shortest traces · state budget"]
    B --> D["detectors<br/>never · loop · fight · dropped<br/>stuck (backwards search) · dead"]
  end
  W -- "text" --> Y
  D -- "JSON report" --> W
```

1. **A finite house.** Each entity gets its few values (on/off, locked/unlocked, home/away). Numeric sensors are cut into bands at the exact thresholds your automations use. Time of day becomes the slots between the times you mention. Delays and `for:` timers count down in minutes. A whole situation packs into a few dozen bytes.
2. **Exhaustive search.** From a quiet house, Ghostlint tries everything that can happen next: sensors change, people come and go, the sun sets, the clock moves on, a minute passes. For each event it runs every automation that fires, with Home Assistant's `mode` rules, until the house is quiet. New situations go on a queue; the search ends when there are none left.
3. **Shortest stories.** The search is breadth-first, so the first time a ghost appears is along a shortest path. Parent links turn it into the trace you replay.

The full walkthrough is in **[HOW-IT-WORKS.md](HOW-IT-WORKS.md)**.

## Stack

| Part | Choice |
|---|---|
| Checker | **Go 1.24**, no dependencies, compiled to `js/wasm`; runs in a Web Worker |
| YAML | `yamlite`: a hand-written parser for the safe subset automations use (fuzzed) |
| Page | ES modules bundled by esbuild, SVG for the state graph |
| 3-D | **three.js 0.170**, self-hosted |
| Fonts | Unbounded, Outfit, Fira Code, self-hosted from `@fontsource` |
| Tests | `go test` with fuzzing, `node:test` against the real wasm, Playwright 1.63 at 390, 820 and 1440 px |
| CI/CD | GitHub Actions: vet, tests, fuzzing, browser tests, then deploy to GitHub Pages |

## Run it

```bash
npm ci
npm run build        # Go → wasm, then the site into dist/
npm run serve        # http://127.0.0.1:4174
```

Or from the command line:

```bash
cd core
go run ./cmd/ghostlint ../examples/haunted-house.yaml
```

## Tests

```bash
npm run test:core    # go vet + 17 Go tests: every ghost, shortest traces, modes, timers, time and sun
                     # conditions, error line numbers, YAML bombs, state budget (fuzz targets seeded)
npm run test:unit    # the real wasm checker in Node: field guide ghosts, clean house, hostile input
npx playwright install chromium
npm run test:e2e     # each page at 390/820/1440 px: no overlapping text or controls, no sideways
                     # scroll, SVG text inside its drawing, no console errors, no external requests,
                     # strict CSP; plus replay, clean house and hostile-input checks
```

## Writing rules for your house

Add an optional `ghostlint:` section next to `automation:`:

```yaml
ghostlint:
  never:                      # combinations that must never happen
    - lock.front_door: unlocked
      person.sam: not_home
  manual: [lock.back_door]    # things people also change by hand
  initial: {person.sam: not_home}
  max_states: 100000          # search budget, up to 150,000
```

## Security

Your configuration never leaves your browser. The YAML parser refuses anchors, aliases and tags, so "billion laughs" bombs, `!include` and `!secret` can't do anything; every input is bounded in size, depth, node count and search budget. Output only reaches the page through `textContent`, and the site ships a strict Content Security Policy with no inline code and no third-party requests. See **[SECURITY.md](SECURITY.md)**.

## Roadmap

- `choose`, `if/then`, `repeat` and `wait_for_trigger` steps.
- Weekday conditions and `input_number`/`input_select` helpers.
- Fairness assumptions ("motion eventually stops") for liveness properties like "the light eventually turns off".
- Interleaving automations in every possible order, not just the order they appear.
- A Home Assistant add-on that checks `automations.yaml` on save.

## Licence

[MIT](LICENSE) © Reihaneh Rahmati. Not affiliated with Home Assistant or the Open Home Foundation.
