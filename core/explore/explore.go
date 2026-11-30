package explore

import (
	"fmt"
	"sort"
	"strings"

	"github.com/reihooneh/ghostlint/model"
)

// Step is one moment in a trace: what happened and what the house did.
type Step struct {
	Event string   `json:"event"`
	Runs  []RunLog `json:"runs,omitempty"`
	State Snapshot `json:"state"`
}

type Finding struct {
	Kind        string   `json:"kind"`
	Severity    string   `json:"severity"`
	Title       string   `json:"title"`
	Detail      string   `json:"detail"`
	Line        int      `json:"line,omitempty"`
	Automations []string `json:"automations,omitempty"`
	Entities    []string `json:"entities,omitempty"`
	Trace       []Step   `json:"trace,omitempty"`
	Path        []int    `json:"path,omitempty"` // state ids along the trace, when the graph is included
}

type Coverage struct {
	Automation string `json:"automation"`
	Line       int    `json:"line"`
	Fired      bool   `json:"fired"`
	Ran        bool   `json:"ran"`
}

type Stats struct {
	States    int  `json:"states"`
	Moves     int  `json:"moves"`
	Depth     int  `json:"depth"`
	Truncated bool `json:"truncated"`
}

type Report struct {
	Findings []Finding  `json:"findings"`
	Coverage []Coverage `json:"coverage"`
	Stats    Stats      `json:"stats"`
	Graph    *Graph     `json:"graph,omitempty"`
}

// Graph is the whole explored state space, included only when it is small
// enough to draw (the method page draws it).
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

type GraphNode struct {
	Depth  int               `json:"depth"`
	Values map[string]string `json:"values"`
	Bad    bool              `json:"bad"`
	Wait   string            `json:"wait,omitempty"`
}

type GraphEdge struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	Event string `json:"event"`
}

// MaxGraph is the largest state space returned for drawing.
const MaxGraph = 60

type pending struct {
	parent int32
	ev     Event
	at     int32 // the state the finding is about (for never/stuck), or -1
}

// Run explores every state reachable from the start, breadth first, so every
// trace it reports is a shortest one.
func Run(m *model.Model) Report {
	mc := NewMachine(m)
	size := mc.L.size
	var arena []byte
	index := map[string]int32{}
	var parent []int32
	var via []Event
	var depth []int32
	var src, dst []int32
	var edgeEv []Event
	evAt := func(i int) Event { return edgeEv[i] }

	add := func(s []byte, p int32, ev Event) (int32, bool) {
		if id, ok := index[string(s)]; ok {
			return id, false
		}
		id := int32(len(parent))
		index[string(s)] = id
		arena = append(arena, s...)
		parent = append(parent, p)
		via = append(via, ev)
		d := int32(0)
		if p >= 0 {
			d = depth[p] + 1
		}
		depth = append(depth, d)
		return id, true
	}
	state := func(i int32) []byte { return arena[int(i)*size : int(i+1)*size] }

	found := map[string]pending{}
	order := []string{}
	note := func(key string, p pending) {
		if _, ok := found[key]; !ok {
			found[key] = p
			order = append(order, key)
		}
	}
	fired := make([]bool, len(m.Automations))
	passed := make([]bool, len(m.Automations))

	checkNever := func(id int32) {
		s := state(id)
		for i, nv := range m.Never {
			all := true
			for k, e := range nv.Ent {
				if int(s[e]) != nv.Val[k] {
					all = false
					break
				}
			}
			if all {
				note(fmt.Sprintf("never:%d", i), pending{parent: id, at: id})
			}
		}
	}

	start, _ := add(mc.Initial(), -1, Event{})
	checkNever(start)
	var evs []Event
	var log Log
	truncated := false
	for head := int32(0); head < int32(len(parent)); head++ {
		s := state(head)
		evs = mc.Events(s, evs)
		for _, ev := range evs {
			log.reset(false)
			next := mc.Step(s, ev, &log)
			for _, a := range log.Fired {
				fired[a] = true
			}
			for _, a := range log.Passed {
				passed[a] = true
			}
			if log.Runaway {
				note("runaway", pending{parent: head, ev: ev, at: -1})
			}
			for _, a := range log.Dropped {
				note(fmt.Sprintf("dropped:%d", a), pending{parent: head, ev: ev, at: -1})
			}
			for _, f := range log.Fights() {
				note(fmt.Sprintf("fight:%d", f.Ent), pending{parent: head, ev: ev, at: -1})
			}
			if len(parent) >= m.MaxStates {
				if _, ok := index[string(next)]; !ok {
					truncated = true
					continue
				}
			}
			id, isNew := add(next, head, ev)
			src = append(src, head)
			dst = append(dst, id)
			edgeEv = append(edgeEv, ev)
			if isNew {
				checkNever(id)
			}
		}
	}

	rep := Report{Findings: []Finding{}, Coverage: []Coverage{}, Stats: Stats{States: len(parent), Moves: len(src), Truncated: truncated}}
	for _, d := range depth {
		if int(d) > rep.Stats.Depth {
			rep.Stats.Depth = int(d)
		}
	}

	// Stuck: a value some automation sets that, from some reachable state,
	// nothing can ever undo. Found with one backwards search per value.
	var stuck []pending
	var stuckKeys []string
	if !truncated {
		rev := make([][]int32, len(parent))
		for i := range src {
			rev[dst[i]] = append(rev[dst[i]], src[i])
		}
		for e, ent := range m.Entities {
			if !ent.Domain.Actuator() || ent.Manual || ent.Env {
				continue
			}
			for v := range ent.Values {
				if v == int(ent.Initial) || !setBySomeone(m, e, v) {
					continue
				}
				can := make([]bool, len(parent)) // can reach a state where e != v
				var q []int32
				for i := range parent {
					if int(state(int32(i))[e]) != v {
						can[i] = true
						q = append(q, int32(i))
					}
				}
				for len(q) > 0 {
					x := q[len(q)-1]
					q = q[:len(q)-1]
					for _, p := range rev[x] {
						if !can[p] {
							can[p] = true
							q = append(q, p)
						}
					}
				}
				best := int32(-1)
				for i := range parent {
					if !can[i] && (best < 0 || depth[i] < depth[best]) {
						best = int32(i)
					}
				}
				if best >= 0 {
					stuck = append(stuck, pending{parent: best, at: best})
					stuckKeys = append(stuckKeys, fmt.Sprintf("stuck:%d:%d", e, v))
				}
			}
		}
	}

	path := func(id int32) ([][]byte, []Event) {
		var ids []int32
		for x := id; x >= 0; x = parent[x] {
			ids = append(ids, x)
		}
		var states [][]byte
		var events []Event
		for i := len(ids) - 1; i >= 0; i-- {
			states = append(states, state(ids[i]))
			if i < len(ids)-1 {
				events = append(events, via[ids[i]])
			}
		}
		return states, events
	}
	// trace replays a path with the narrative switched on.
	small := len(parent) <= MaxGraph
	var lastPath []int
	trace := func(p pending) ([]Step, *Log) {
		states, events := path(p.parent)
		lastPath = nil
		if small {
			for _, st := range states {
				lastPath = append(lastPath, int(index[string(st)]))
			}
		}
		steps := []Step{{Event: "start", State: mc.Snapshot(states[0])}}
		var last Log
		cur := states[0]
		for i, ev := range events {
			last.reset(true)
			label := mc.Label(cur, ev)
			cur = mc.Step(cur, ev, &last)
			_ = i
			steps = append(steps, Step{Event: label, Runs: last.Runs, State: mc.Snapshot(cur)})
		}
		if p.at < 0 {
			last.reset(true)
			label := mc.Label(cur, p.ev)
			cur = mc.Step(cur, p.ev, &last)
			steps = append(steps, Step{Event: label, Runs: last.Runs, State: mc.Snapshot(cur)})
			if small {
				if id, ok := index[string(cur)]; ok {
					lastPath = append(lastPath, int(id))
				}
			}
		}
		return steps, &last
	}

	if len(parent) <= MaxGraph {
		g := &Graph{}
		bad := map[int32]bool{}
		for _, p := range found {
			if p.at >= 0 {
				bad[p.at] = true
			}
		}
		for i := range parent {
			snap := mc.Snapshot(state(int32(i)))
			node := GraphNode{Depth: int(depth[i]), Values: snap.Values, Bad: bad[int32(i)]}
			for _, t := range snap.Timers {
				node.Wait = fmt.Sprintf("%d min", t.Minutes)
			}
			g.Nodes = append(g.Nodes, node)
		}
		seen := map[[2]int32]bool{}
		for i := range src {
			k := [2]int32{src[i], dst[i]}
			if src[i] == dst[i] || seen[k] {
				continue
			}
			seen[k] = true
			g.Edges = append(g.Edges, GraphEdge{From: int(src[i]), To: int(dst[i]), Event: mc.Label(state(src[i]), evAt(i))})
		}
		rep.Graph = g
	}

	alias := func(a int) string { return m.Automations[a].Alias }
	for _, key := range order {
		p := found[key]
		steps, last := trace(p)
		f := Finding{Trace: steps, Path: lastPath}
		parts := strings.Split(key, ":")
		switch parts[0] {
		case "never":
			var i int
			fmt.Sscan(parts[1], &i)
			nv := m.Never[i]
			f.Kind, f.Severity, f.Line = "never", "high", nv.Line
			f.Title = "Your rule can be broken: " + nv.Text
			f.Detail = fmt.Sprintf("You said this must never happen. It can, after %d step%s; the trace shows the shortest way.", len(steps)-1, plural(len(steps)-1))
			for _, e := range nv.Ent {
				f.Entities = append(f.Entities, m.Entities[e].ID)
			}
		case "runaway":
			f.Kind, f.Severity = "loop", "high"
			f.Title = "Automations set each other off forever"
			f.Detail = fmt.Sprintf("One event starts a chain that is still going after %d automation runs and changes. In Home Assistant this shows up as flickering devices and a busy log.", RunawayLimit)
			seen := map[string]bool{}
			for _, r := range last.Runs {
				if !seen[r.Automation] {
					seen[r.Automation] = true
					f.Automations = append(f.Automations, r.Automation)
				}
			}
			if len(f.Trace) > 0 {
				lastStep := &f.Trace[len(f.Trace)-1]
				if len(lastStep.Runs) > 12 {
					lastStep.Runs = append(lastStep.Runs[:12], RunLog{Automation: "…", Did: []string{fmt.Sprintf("and so on, %d more", len(lastStep.Runs)-12)}})
				}
			}
		case "dropped":
			var a int
			fmt.Sscan(parts[1], &a)
			au := m.Automations[a]
			f.Kind, f.Severity, f.Line = "dropped", "medium", au.Line
			f.Automations = []string{au.Alias}
			if au.Mode == model.Queued {
				f.Title = au.Alias + ": a trigger is lost when the queue is full"
			} else {
				f.Title = au.Alias + ": a trigger is ignored while it is still running"
			}
			f.Detail = "It can be triggered again before it finishes. With mode: single the new trigger is dropped (and Home Assistant logs a warning). If the later trigger matters, use mode: restart or queued."
		case "fight":
			var e int
			fmt.Sscan(parts[1], &e)
			ent := m.Entities[e]
			f.Kind, f.Severity = "fight", "medium"
			f.Entities = []string{ent.ID}
			var autos []string
			for _, fi := range last.Fights() {
				if fi.Ent == e {
					for _, a := range fi.Autos {
						autos = append(autos, alias(a))
					}
				}
			}
			f.Automations = autos
			f.Title = ent.ID + " is switched back and forth in the same moment"
			f.Detail = "Two automations (or one automation and the chain it sets off) set it to different values at once. You see a flicker, and which one wins depends on timing."
		}
		rep.Findings = append(rep.Findings, f)
	}
	for i, p := range stuck {
		var e, v int
		fmt.Sscanf(stuckKeys[i], "stuck:%d:%d", &e, &v)
		ent := m.Entities[e]
		steps, _ := trace(p)
		rep.Findings = append(rep.Findings, Finding{
			Kind: "stuck", Severity: "medium", Entities: []string{ent.ID}, Trace: steps, Path: lastPath,
			Title:  fmt.Sprintf("%s can get stuck %s", ent.ID, ent.Values[v]),
			Detail: fmt.Sprintf("After the trace below, no automation and nothing that can happen in the house ever sets %s back. Someone has to fix it by hand.", ent.ID),
		})
	}
	for a, au := range m.Automations {
		rep.Coverage = append(rep.Coverage, Coverage{Automation: au.Alias, Line: au.Line, Fired: fired[a], Ran: passed[a]})
		if truncated {
			continue
		}
		switch {
		case !fired[a]:
			rep.Findings = append(rep.Findings, Finding{Kind: "dead", Severity: "medium", Line: au.Line, Automations: []string{au.Alias},
				Title:  au.Alias + " can never be triggered",
				Detail: "In every reachable situation, none of its triggers fire. Check the trigger values, quoting and which entities other automations actually change."})
		case !passed[a]:
			rep.Findings = append(rep.Findings, Finding{Kind: "dead", Severity: "medium", Line: au.Line, Automations: []string{au.Alias},
				Title:  au.Alias + " is triggered but its conditions are never true",
				Detail: "Its triggers do fire, but whenever they do, its conditions are false, so its actions never run."})
		}
	}
	for _, n := range m.Notes {
		rep.Findings = append(rep.Findings, Finding{Kind: "static", Severity: n.Severity, Line: n.Line, Title: n.Title, Detail: n.Detail})
	}
	rank := map[string]int{"high": 0, "medium": 1, "low": 2, "info": 3}
	sort.SliceStable(rep.Findings, func(i, j int) bool { return rank[rep.Findings[i].Severity] < rank[rep.Findings[j].Severity] })
	return rep
}

// setBySomeone: does any automation ever set entity e to value v?
func setBySomeone(m *model.Model, e, v int) bool {
	for _, a := range m.Automations {
		for _, act := range a.Actions {
			for _, t := range act.Targets {
				if t == e && (act.Kind == model.ActToggle || act.Value == v) {
					return true
				}
			}
		}
	}
	return false
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
