// Package explore runs a model through every reachable situation and
// reports the ghosts: automations that fight, loop, drop triggers, never
// run, leave things stuck, or break a rule you said must never happen.
package explore

import (
	"fmt"
	"strings"

	"github.com/reihooneh/ghostlint/model"
)

// RunawayLimit is how many automation runs and state changes one moment may
// cause before it counts as a loop that never settles.
const RunawayLimit = 64

// Layout says where each part of the state lives in the byte string.
//
//	[entities][clock slot][per automation: next action+1, minutes left, queued][per "for" trigger: minutes left]
type Layout struct {
	clock int // -1 if no times of day are used
	auto  int
	forAt [][]int // [automation][trigger] -> byte index, or -1
	size  int
}

type EvKind uint8

const (
	EvSet   EvKind = iota // an entity changes because of the outside world
	EvClock               // time of day moves to the next slot
	EvTick                // a minute passes
)

type Event struct {
	Kind EvKind
	Ent  int16
	Val  uint8
}

type trigRef struct{ a, t int }

type Machine struct {
	M      *model.Model
	L      Layout
	byEnt  [][]trigRef
	hasFor bool
}

func NewMachine(m *model.Model) *Machine {
	mc := &Machine{M: m, byEnt: make([][]trigRef, len(m.Entities))}
	n := len(m.Entities)
	mc.L.clock = -1
	if len(m.Times) > 0 {
		mc.L.clock = n
		n++
	}
	mc.L.auto = n
	n += 3 * len(m.Automations)
	mc.L.forAt = make([][]int, len(m.Automations))
	for a, au := range m.Automations {
		mc.L.forAt[a] = make([]int, len(au.Triggers))
		for t, tr := range au.Triggers {
			mc.L.forAt[a][t] = -1
			if tr.For > 0 {
				mc.L.forAt[a][t] = n
				n++
				mc.hasFor = true
			}
			if tr.Kind == model.TrigState || tr.Kind == model.TrigBand || tr.Kind == model.TrigSun {
				mc.byEnt[tr.Ent] = append(mc.byEnt[tr.Ent], trigRef{a, t})
			}
		}
	}
	mc.L.size = n
	return mc
}

func (mc *Machine) pc(a int) int  { return mc.L.auto + 3*a }
func (mc *Machine) rem(a int) int { return mc.L.auto + 3*a + 1 }
func (mc *Machine) que(a int) int { return mc.L.auto + 3*a + 2 }

func (mc *Machine) Initial() []byte {
	s := make([]byte, mc.L.size)
	for i, e := range mc.M.Entities {
		s[i] = e.Initial
	}
	return s
}

// Events lists everything that can happen next from state s.
func (mc *Machine) Events(s []byte, out []Event) []Event {
	out = out[:0]
	for i, e := range mc.M.Entities {
		if !e.Env && !e.Manual {
			continue
		}
		v := int(s[i])
		if e.Domain == model.Sensor {
			if v > 0 {
				out = append(out, Event{Kind: EvSet, Ent: int16(i), Val: uint8(v - 1)})
			}
			if v+1 < len(e.Values) {
				out = append(out, Event{Kind: EvSet, Ent: int16(i), Val: uint8(v + 1)})
			}
			continue
		}
		for w := range e.Values {
			if w != v {
				out = append(out, Event{Kind: EvSet, Ent: int16(i), Val: uint8(w)})
			}
		}
	}
	if mc.L.clock >= 0 && len(mc.M.Times) > 1 {
		out = append(out, Event{Kind: EvClock})
	}
	if mc.timersRunning(s) {
		out = append(out, Event{Kind: EvTick})
	}
	return out
}

func (mc *Machine) timersRunning(s []byte) bool {
	for a := range mc.M.Automations {
		if s[mc.rem(a)] > 0 {
			return true
		}
	}
	for _, fs := range mc.L.forAt {
		for _, f := range fs {
			if f >= 0 && s[f] > 0 {
				return true
			}
		}
	}
	return false
}

// Log records what one step did. Detail turns on the human-readable story,
// used only when replaying a trace.
type Log struct {
	Detail  bool
	Steps   int
	Runaway bool
	Fired   []int
	Passed  []int
	Dropped []int
	writes  map[int][]write
	changes map[int]int
	Runs    []RunLog
	current map[int]int // automation -> index in Runs
}

type write struct{ a, v int }

type RunLog struct {
	Automation string   `json:"automation"`
	Did        []string `json:"did"`
}

func (l *Log) reset(detail bool) {
	// Reuse the maps: this runs once per move, millions of times on big houses.
	w, c := l.writes, l.changes
	if w == nil {
		w, c = map[int][]write{}, map[int]int{}
	} else {
		clear(w)
		clear(c)
	}
	*l = Log{Detail: detail, writes: w, changes: c, Fired: l.Fired[:0], Passed: l.Passed[:0], Dropped: l.Dropped[:0]}
}

func (l *Log) say(mc *Machine, a int, text string) {
	if !l.Detail {
		return
	}
	name := mc.M.Automations[a].Alias
	// Keep the story in order: a new entry whenever a different automation acts.
	if n := len(l.Runs); n > 0 && l.Runs[n-1].Automation == name {
		l.Runs[n-1].Did = append(l.Runs[n-1].Did, text)
		return
	}
	l.Runs = append(l.Runs, RunLog{Automation: name, Did: []string{text}})
}

// Fight is two automations setting one entity to different values, or one
// entity flipping back and forth, within a single moment.
type Fight struct {
	Ent   int
	Autos []int
	Flips int
}

func (l *Log) Fights() []Fight {
	var out []Fight
	for e, ws := range l.writes {
		vals := map[int]bool{}
		autos := map[int]bool{}
		for _, w := range ws {
			vals[w.v] = true
			autos[w.a] = true
		}
		if (len(vals) > 1 && len(autos) > 1) || l.changes[e] >= 3 {
			f := Fight{Ent: e, Flips: l.changes[e]}
			for _, w := range ws {
				if !containsInt(f.Autos, w.a) {
					f.Autos = append(f.Autos, w.a)
				}
			}
			out = append(out, f)
		}
	}
	return out
}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

type qItem struct {
	a        int
	resume   int // >=0: continue at this action after a delay
	dequeued bool
}

// Step applies one event and runs every automation it sets off until the
// house is quiet again (or the runaway limit is hit). It returns a new state.
func (mc *Machine) Step(src []byte, ev Event, l *Log) []byte {
	s := append([]byte(nil), src...)
	m := mc.M
	var queue []qItem

	var changed func(e, old, nw int)
	changed = func(e, old, nw int) {
		l.changes[e]++
		for _, tr := range mc.byEnt[e] {
			t := &m.Automations[tr.a].Triggers[tr.t]
			if t.Never {
				continue
			}
			hit := triggerMatches(t, old, nw)
			if fi := mc.L.forAt[tr.a][tr.t]; fi >= 0 {
				if hit && s[fi] == 0 {
					s[fi] = byte(t.For)
				} else if !triggerHolds(t, nw) {
					s[fi] = 0
				}
				continue
			}
			if hit {
				queue = append(queue, qItem{a: tr.a, resume: -1})
			}
		}
	}

	switch ev.Kind {
	case EvSet:
		e := int(ev.Ent)
		old := int(s[e])
		s[e] = ev.Val
		changed(e, old, int(ev.Val))
	case EvClock:
		slot := (int(s[mc.L.clock]) + 1) % len(m.Times)
		s[mc.L.clock] = byte(slot)
		for a, au := range m.Automations {
			for _, t := range au.Triggers {
				if t.Kind == model.TrigTime && t.Slot == slot && !t.Never {
					queue = append(queue, qItem{a: a, resume: -1})
				}
			}
		}
	case EvTick:
		for a := range m.Automations {
			if s[mc.rem(a)] > 0 {
				s[mc.rem(a)]--
				if s[mc.rem(a)] == 0 {
					queue = append(queue, qItem{a: a, resume: int(s[mc.pc(a)]) - 1})
				}
			}
		}
		for a, fs := range mc.L.forAt {
			for _, f := range fs {
				if f >= 0 && s[f] > 0 {
					s[f]--
					if s[f] == 0 {
						queue = append(queue, qItem{a: a, resume: -1})
					}
				}
			}
		}
	}

	var run func(a, k int)
	finish := func(a int) {
		s[mc.pc(a)] = 0
		s[mc.rem(a)] = 0
		if s[mc.que(a)] == 1 {
			s[mc.que(a)] = 0
			queue = append(queue, qItem{a: a, resume: -1, dequeued: true})
		}
	}
	start := func(a int) {
		au := m.Automations[a]
		if au.Cond != nil && !mc.eval(au.Cond, s) {
			l.say(mc, a, "triggered, but its conditions are false")
			return
		}
		l.Passed = append(l.Passed, a)
		run(a, 0)
	}
	run = func(a, k int) {
		acts := m.Automations[a].Actions
		for ; k < len(acts); k++ {
			act := acts[k]
			switch act.Kind {
			case model.ActSet, model.ActToggle:
				for _, e := range act.Targets {
					old := int(s[e])
					nw := act.Value
					if act.Kind == model.ActToggle {
						nw = 1 - old
					}
					l.writes[e] = append(l.writes[e], write{a, nw})
					if old != nw {
						s[e] = byte(nw)
						l.say(mc, a, fmt.Sprintf("%s → %s", m.Entities[e].ID, m.Entities[e].Values[nw]))
						l.Steps++
						changed(e, old, nw)
					} else {
						l.say(mc, a, fmt.Sprintf("%s is already %s", m.Entities[e].ID, m.Entities[e].Values[nw]))
					}
				}
			case model.ActDelay:
				if act.Minutes > 0 {
					s[mc.pc(a)] = byte(k + 2)
					s[mc.rem(a)] = byte(act.Minutes)
					l.say(mc, a, act.Text)
					return
				}
			case model.ActCond:
				if !mc.eval(act.Cond, s) {
					l.say(mc, a, "stops: a condition in its actions is false")
					finish(a)
					return
				}
			}
			if l.Steps > RunawayLimit {
				l.Runaway = true
				return
			}
		}
		finish(a)
	}

	for len(queue) > 0 && !l.Runaway {
		it := queue[0]
		queue = queue[1:]
		l.Steps++
		if l.Steps > RunawayLimit {
			l.Runaway = true
			break
		}
		a := it.a
		au := m.Automations[a]
		switch {
		case it.resume >= 0:
			l.say(mc, a, "continues after waiting")
			run(a, it.resume)
		case it.dequeued:
			l.say(mc, a, "starts its queued run")
			start(a)
		default:
			l.Fired = append(l.Fired, a)
			if s[mc.pc(a)] != 0 {
				switch au.Mode {
				case model.Single:
					l.Dropped = append(l.Dropped, a)
					l.say(mc, a, "triggered again while still running: this trigger is dropped (mode: single)")
					continue
				case model.Restart:
					s[mc.pc(a)], s[mc.rem(a)] = 0, 0
					l.say(mc, a, "restarts (mode: restart)")
				case model.Queued:
					if s[mc.que(a)] == 1 {
						l.Dropped = append(l.Dropped, a)
						l.say(mc, a, "triggered again with a run already queued: dropped")
					} else {
						s[mc.que(a)] = 1
						l.say(mc, a, "queues another run (mode: queued)")
					}
					continue
				}
			}
			start(a)
		}
	}
	return s
}

func triggerMatches(t *model.Trigger, old, nw int) bool {
	switch t.Kind {
	case model.TrigBand:
		return !(old >= t.Lo && old <= t.Hi) && nw >= t.Lo && nw <= t.Hi
	default:
		if old == nw {
			return false
		}
		if t.From >= 0 && old != t.From {
			return false
		}
		return t.To < 0 || nw == t.To
	}
}

func triggerHolds(t *model.Trigger, v int) bool {
	if t.Kind == model.TrigBand {
		return v >= t.Lo && v <= t.Hi
	}
	return t.To < 0 || v == t.To
}

func (mc *Machine) eval(c *model.Cond, s []byte) bool {
	switch c.Kind {
	case model.CondState:
		return c.Set&(1<<uint(s[c.Ent])) != 0
	case model.CondSlots:
		if mc.L.clock < 0 {
			return true
		}
		return c.Set&(1<<uint(s[mc.L.clock])) != 0
	case model.CondAnd:
		for _, k := range c.Kids {
			if !mc.eval(k, s) {
				return false
			}
		}
		return true
	case model.CondOr:
		for _, k := range c.Kids {
			if mc.eval(k, s) {
				return true
			}
		}
		return false
	case model.CondNot:
		for _, k := range c.Kids {
			if mc.eval(k, s) {
				return false
			}
		}
		return true
	}
	return false
}

// Label describes an event in words.
func (mc *Machine) Label(s []byte, ev Event) string {
	switch ev.Kind {
	case EvSet:
		e := mc.M.Entities[ev.Ent]
		switch {
		case e.Domain == model.Sun && ev.Val == 0:
			return "the sun sets"
		case e.Domain == model.Sun:
			return "the sun rises"
		case e.Manual && !e.Env:
			return fmt.Sprintf("someone sets %s to %s by hand", e.ID, e.Values[ev.Val])
		case e.Domain == model.Person:
			if ev.Val == 0 {
				return fmt.Sprintf("%s arrives home", strings.TrimPrefix(strings.TrimPrefix(e.ID, "person."), "device_tracker."))
			}
			return fmt.Sprintf("%s leaves", strings.TrimPrefix(strings.TrimPrefix(e.ID, "person."), "device_tracker."))
		}
		return fmt.Sprintf("%s → %s", e.ID, e.Values[ev.Val])
	case EvClock:
		slot := (int(s[mc.L.clock]) + 1) % len(mc.M.Times)
		t := mc.M.Times[slot]
		return fmt.Sprintf("the clock reaches %02d:%02d", t/60, t%60)
	default:
		return "a minute passes"
	}
}

// Snapshot is a readable copy of a state.
type Snapshot struct {
	Values map[string]string `json:"values"`
	Clock  string            `json:"clock,omitempty"`
	Timers []Timer           `json:"timers,omitempty"`
}

type Timer struct {
	Automation string `json:"automation"`
	Minutes    int    `json:"minutes"`
	Kind       string `json:"kind"`
}

func (mc *Machine) Snapshot(s []byte) Snapshot {
	snap := Snapshot{Values: map[string]string{}}
	for i, e := range mc.M.Entities {
		if e.Domain == model.Sun && !e.Env {
			continue
		}
		snap.Values[e.ID] = e.Values[s[i]]
	}
	if mc.L.clock >= 0 {
		snap.Clock = mc.M.SlotLabel(int(s[mc.L.clock]))
	}
	for a, au := range mc.M.Automations {
		if r := s[mc.rem(a)]; r > 0 {
			snap.Timers = append(snap.Timers, Timer{Automation: au.Alias, Minutes: int(r), Kind: "delay"})
		}
		for _, f := range mc.L.forAt[a] {
			if f >= 0 && s[f] > 0 {
				snap.Timers = append(snap.Timers, Timer{Automation: au.Alias, Minutes: int(s[f]), Kind: "for"})
			}
		}
	}
	return snap
}
