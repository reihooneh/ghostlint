// Package model turns Home Assistant automation YAML into a small, finite
// machine that can be explored exhaustively: every entity gets a handful of
// possible values, numeric sensors are cut into bands at the thresholds the
// automations actually use, and time of day becomes the slots between the
// times they mention.
package model

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/reihooneh/ghostlint/yamlite"
)

// Limits keep every model small enough to explore in a browser.
const (
	MaxAutomations = 40
	MaxEntities    = 48
	MaxTriggers    = 12 // per automation
	MaxActions     = 24 // per automation
	MaxMinutes     = 180
	MaxThresholds  = 6 // per numeric sensor
	MaxTimes       = 12
)

type Domain int

const (
	Light Domain = iota
	Switch
	Fan
	InputBoolean
	Lock
	Cover
	BinarySensor
	Person
	Sensor
	Sun
)

var domainNames = map[string]Domain{
	"light": Light, "switch": Switch, "fan": Fan, "input_boolean": InputBoolean, "lock": Lock,
	"cover": Cover, "binary_sensor": BinarySensor, "person": Person, "device_tracker": Person,
	"sensor": Sensor, "sun": Sun,
}

func (d Domain) String() string {
	for k, v := range domainNames {
		if v == d && k != "device_tracker" {
			return k
		}
	}
	return "?"
}

// Actuator domains are changed by automations (and by hand if marked manual).
func (d Domain) Actuator() bool { return d <= Cover }

type Entity struct {
	ID         string
	Domain     Domain
	Values     []string
	Env        bool // changed by the outside world
	Manual     bool // people also change it by hand
	Initial    uint8
	Thresholds []float64
	Line       int
}

func (e *Entity) Index(v string) int {
	for i, x := range e.Values {
		if x == v {
			return i
		}
	}
	return -1
}

type TrigKind int

const (
	TrigState TrigKind = iota
	TrigBand
	TrigSun
	TrigTime
)

type Trigger struct {
	Kind   TrigKind
	Ent    int
	From   int // -1: any
	To     int // -1: any change
	For    int // minutes
	Lo, Hi int // band range that satisfies a numeric trigger
	Slot   int
	Line   int
	Never  bool // can never fire (e.g. the boolean trap)
}

type CondKind int

const (
	CondState CondKind = iota
	CondSlots
	CondAnd
	CondOr
	CondNot
)

type Cond struct {
	Kind CondKind
	Ent  int
	Set  uint64 // allowed values (state/band) or slots
	Kids []*Cond
	Line int
}

type ActKind int

const (
	ActSet ActKind = iota
	ActToggle
	ActDelay
	ActCond
)

type Action struct {
	Kind    ActKind
	Targets []int
	Value   int
	Minutes int
	Cond    *Cond
	Text    string
	Line    int
}

type Mode int

const (
	Single Mode = iota
	Restart
	Queued
)

type Automation struct {
	ID       string
	Alias    string
	Mode     Mode
	Triggers []Trigger
	Cond     *Cond // nil: always
	Actions  []Action
	Line     int
}

// Never is a combination of values that must never hold at the same time.
type Never struct {
	Ent  []int
	Val  []int
	Text string
	Line int
}

type Note struct {
	Line     int
	Severity string
	Title    string
	Detail   string
}

type Model struct {
	Entities    []*Entity
	Automations []*Automation
	Times       []int // slot start times in minutes after midnight, sorted
	Never       []Never
	Notes       []Note // problems found just by reading the file
	MaxStates   int
	byID        map[string]int
}

func (m *Model) Entity(id string) (int, bool) {
	i, ok := m.byID[id]
	return i, ok
}

// SlotLabel names a time-of-day slot, e.g. "22:30–06:00".
func (m *Model) SlotLabel(s int) string {
	if len(m.Times) == 0 {
		return ""
	}
	a := m.Times[s]
	b := m.Times[(s+1)%len(m.Times)]
	return hhmm(a) + "–" + hhmm(b)
}

func hhmm(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// Error is a problem that stops the file being checked.
type Error struct {
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

func (e Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

type builder struct {
	m       *Model
	errs    []Error
	times   map[int]bool
	bandFix []bandFix
	timeFix []timeFix
}

func (b *builder) fail(line int, f string, a ...any) {
	if len(b.errs) < 20 {
		b.errs = append(b.errs, Error{Line: line, Msg: fmt.Sprintf(f, a...)})
	}
}

// Build parses YAML text into a model. It returns every problem it can find
// (up to 20) rather than stopping at the first.
func Build(src string) (*Model, []Error) {
	root, err := yamlite.Parse(src)
	if err != nil {
		if ye, ok := err.(*yamlite.Error); ok {
			return nil, []Error{{Line: ye.Line, Msg: ye.Msg}}
		}
		return nil, []Error{{Msg: err.Error()}}
	}
	b := &builder{m: &Model{byID: map[string]int{}, MaxStates: 60000}, times: map[int]bool{}}
	var autos, opts *yamlite.Node
	switch root.Kind {
	case yamlite.Seq:
		autos = root
	case yamlite.Map:
		for i, k := range root.Keys {
			switch k {
			case "automation", "automations":
				autos = root.Vals[i]
			case "ghostlint":
				opts = root.Vals[i]
			default:
				b.fail(root.Vals[i].Line, "unknown top-level key %q (expected automation: and ghostlint:)", k)
			}
		}
	default:
		b.fail(1, "expected a list of automations")
	}
	if autos == nil || autos.Kind != yamlite.Seq {
		if len(b.errs) == 0 {
			b.fail(1, "no list of automations found")
		}
		return nil, b.errs
	}
	if len(autos.Items) > MaxAutomations {
		b.fail(autos.Line, "at most %d automations can be checked at once", MaxAutomations)
		return nil, b.errs
	}
	b.entity("sun.sun", 0) // always present so sun triggers and conditions work
	if opts != nil {
		b.declare(opts)
	}
	for _, a := range autos.Items {
		b.automation(a)
	}
	if opts != nil {
		b.options(opts)
	}
	b.finishTimes()
	b.unusedSun()
	if len(b.errs) > 0 {
		return nil, b.errs
	}
	return b.m, nil
}

// declare reads ghostlint.manual first so entities get the right flags.
func (b *builder) declare(opts *yamlite.Node) {
	if opts.Kind != yamlite.Map {
		b.fail(opts.Line, "ghostlint: must be a map")
		return
	}
	if man := opts.Get("manual"); man != nil {
		for _, id := range b.ids(man) {
			if e := b.entity(id, man.Line); e >= 0 {
				b.m.Entities[e].Manual = true
			}
		}
	}
}

func (b *builder) options(opts *yamlite.Node) {
	for i, k := range opts.Keys {
		v := opts.Vals[i]
		switch k {
		case "manual":
		case "never":
			if v.Kind != yamlite.Seq {
				b.fail(v.Line, "never: must be a list")
				continue
			}
			for _, item := range v.Items {
				b.never(item)
			}
		case "initial":
			if v.Kind != yamlite.Map {
				b.fail(v.Line, "initial: must map entities to values")
				continue
			}
			for j, id := range v.Keys {
				e, ok := b.m.byID[id]
				if !ok {
					b.fail(v.Vals[j].Line, "initial: %s is not used by any automation", id)
					continue
				}
				val := b.m.Entities[e].Index(scalar(v.Vals[j]))
				if val < 0 {
					b.fail(v.Vals[j].Line, "%s cannot be %q (it can be %s)", id, scalar(v.Vals[j]), strings.Join(b.m.Entities[e].Values, ", "))
					continue
				}
				b.m.Entities[e].Initial = uint8(val)
			}
		case "max_states":
			n, err := strconv.Atoi(scalar(v))
			if err != nil || n < 1000 || n > 150000 {
				b.fail(v.Line, "max_states must be a whole number from 1000 to 150000")
				continue
			}
			b.m.MaxStates = n
		default:
			b.fail(v.Line, "unknown ghostlint option %q (use never, manual, initial, max_states)", k)
		}
	}
}

func (b *builder) never(n *yamlite.Node) {
	if n.Kind != yamlite.Map || len(n.Keys) == 0 || len(n.Keys) > 6 {
		b.fail(n.Line, "each never: item maps 1 to 6 entities to values, e.g. {lock.front_door: unlocked, person.sam: not_home}")
		return
	}
	nv := Never{Line: n.Line}
	var parts []string
	for i, id := range n.Keys {
		e, ok := b.m.byID[id]
		if !ok {
			e = b.entity(id, n.Vals[i].Line)
			if e < 0 {
				continue
			}
		}
		ent := b.m.Entities[e]
		val := ent.Index(scalar(n.Vals[i]))
		if val < 0 {
			b.fail(n.Vals[i].Line, "%s cannot be %q (it can be %s)", id, scalar(n.Vals[i]), strings.Join(ent.Values, ", "))
			continue
		}
		nv.Ent = append(nv.Ent, e)
		nv.Val = append(nv.Val, val)
		parts = append(parts, id+" is "+ent.Values[val])
	}
	nv.Text = strings.Join(parts, " while ")
	b.m.Never = append(b.m.Never, nv)
}

func scalar(n *yamlite.Node) string {
	if n == nil || n.Kind != yamlite.Scalar {
		return ""
	}
	return n.Value
}

// ids reads an entity_id field: a string, a comma list, or a YAML list.
func (b *builder) ids(n *yamlite.Node) []string {
	var out []string
	switch n.Kind {
	case yamlite.Scalar:
		for _, p := range strings.Split(n.Value, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	case yamlite.Seq:
		for _, it := range n.Items {
			out = append(out, b.ids(it)...)
		}
	default:
		b.fail(n.Line, "entity_id must be a name or a list of names")
	}
	return out
}

// entity finds or creates an entity, or reports why it can't.
func (b *builder) entity(id string, line int) int {
	if e, ok := b.m.byID[id]; ok {
		return e
	}
	dot := strings.IndexByte(id, '.')
	if dot <= 0 || dot == len(id)-1 || len(id) > 64 || !validID(id) {
		b.fail(line, "%q is not an entity id like light.kitchen", id)
		return -1
	}
	d, ok := domainNames[id[:dot]]
	if !ok {
		b.fail(line, "%s: the %q domain is not supported yet (supported: light, switch, fan, input_boolean, lock, cover, binary_sensor, person, device_tracker, sensor, sun)", id, id[:dot])
		return -1
	}
	if len(b.m.Entities) >= MaxEntities {
		b.fail(line, "at most %d entities can be checked at once", MaxEntities)
		return -1
	}
	e := &Entity{ID: id, Domain: d, Line: line}
	switch d {
	case Lock:
		e.Values = []string{"locked", "unlocked"}
	case Cover:
		e.Values = []string{"closed", "open"}
	case Person:
		e.Values = []string{"home", "not_home"}
		e.Env = true
	case BinarySensor:
		e.Values = []string{"off", "on"}
		e.Env = true
	case Sensor:
		e.Env = true
		e.Values = []string{"any"}
	case Sun:
		e.Values = []string{"below_horizon", "above_horizon"}
		e.Env = true
	default:
		e.Values = []string{"off", "on"}
	}
	b.m.Entities = append(b.m.Entities, e)
	b.m.byID[id] = len(b.m.Entities) - 1
	return len(b.m.Entities) - 1
}

func validID(id string) bool {
	for _, c := range id {
		if !(c == '_' || c == '.' || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return strings.Count(id, ".") == 1
}

func list(n *yamlite.Node) []*yamlite.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yamlite.Seq {
		return n.Items
	}
	if n.Kind == yamlite.Scalar && n.Value == "" {
		return nil
	}
	return []*yamlite.Node{n}
}

func first(n *yamlite.Node, keys ...string) *yamlite.Node {
	for _, k := range keys {
		if v := n.Get(k); v != nil {
			return v
		}
	}
	return nil
}

func (b *builder) automation(n *yamlite.Node) {
	if n.Kind != yamlite.Map {
		b.fail(n.Line, "each automation must be a map with trigger and action")
		return
	}
	a := &Automation{Line: n.Line, ID: scalar(n.Get("id")), Alias: scalar(n.Get("alias"))}
	if a.Alias == "" {
		a.Alias = a.ID
	}
	if a.Alias == "" {
		a.Alias = fmt.Sprintf("automation on line %d", n.Line)
	}
	if len(a.Alias) > 120 {
		a.Alias = a.Alias[:120]
	}
	for i, k := range n.Keys {
		switch k {
		case "id", "alias", "description", "trigger", "triggers", "condition", "conditions", "action", "actions", "mode", "max", "max_exceeded", "initial_state", "variables", "trace":
		default:
			b.fail(n.Vals[i].Line, "unsupported automation option %q", k)
		}
	}
	if v := n.Get("variables"); v != nil {
		b.fail(v.Line, "variables are not supported (they need templates)")
	}
	switch mode := scalar(n.Get("mode")); mode {
	case "", "single":
		a.Mode = Single
	case "restart":
		a.Mode = Restart
	case "queued":
		a.Mode = Queued
	case "parallel":
		a.Mode = Restart
		b.m.Notes = append(b.m.Notes, Note{Line: n.Get("mode").Line, Severity: "info", Title: "parallel runs are checked as restart",
			Detail: a.Alias + " uses mode: parallel. Ghostlint keeps one run per automation, so it checks it as if each new trigger restarts it."})
	default:
		b.fail(n.Get("mode").Line, "unknown mode %q", mode)
	}
	trig := first(n, "triggers", "trigger")
	if trig == nil {
		b.fail(n.Line, "%s has no trigger", a.Alias)
	}
	for _, t := range list(trig) {
		b.trigger(a, t)
	}
	if len(a.Triggers) > MaxTriggers {
		b.fail(n.Line, "%s has more than %d triggers", a.Alias, MaxTriggers)
	}
	if c := first(n, "conditions", "condition"); c != nil {
		var kids []*Cond
		for _, cn := range list(c) {
			if k := b.cond(cn); k != nil {
				kids = append(kids, k)
			}
		}
		if len(kids) > 0 {
			a.Cond = &Cond{Kind: CondAnd, Kids: kids, Line: c.Line}
		}
	}
	act := first(n, "actions", "action")
	if act == nil {
		b.fail(n.Line, "%s has no action", a.Alias)
	}
	for _, s := range list(act) {
		b.action(a, s)
	}
	if len(a.Actions) > MaxActions {
		b.fail(n.Line, "%s has more than %d actions", a.Alias, MaxActions)
	}
	b.m.Automations = append(b.m.Automations, a)
}

// value reads a state value, catching YAML's boolean trap: unquoted on/off
// become True/False when Home Assistant loads the file, and then never match.
func (b *builder) value(n *yamlite.Node, e int, what string) (int, bool) {
	v := scalar(n)
	ent := b.m.Entities[e]
	if !n.Quoted {
		switch strings.ToLower(v) {
		case "on", "off", "yes", "no", "true", "false", "y", "n":
			b.m.Notes = append(b.m.Notes, Note{Line: n.Line, Severity: "high", Title: "unquoted " + v + " is read as a boolean",
				Detail: fmt.Sprintf("Home Assistant's YAML reads unquoted %s as a true/false value, not the text %q, so this %s on %s never matches. Write \"%s\" in quotes.", v, strings.ToLower(v), what, ent.ID, strings.ToLower(v))})
			return -1, false
		}
	}
	i := ent.Index(v)
	if i < 0 {
		b.fail(n.Line, "%s cannot be %q (it can be %s)", ent.ID, v, strings.Join(ent.Values, ", "))
		return -1, false
	}
	return i, true
}

func (b *builder) trigger(a *Automation, n *yamlite.Node) {
	if n.Kind != yamlite.Map {
		b.fail(n.Line, "a trigger must be a map")
		return
	}
	kind := scalar(first(n, "trigger", "platform"))
	switch kind {
	case "state":
		ids := n.Get("entity_id")
		if ids == nil {
			b.fail(n.Line, "state trigger needs entity_id")
			return
		}
		for _, id := range b.ids(ids) {
			e := b.entity(id, ids.Line)
			if e < 0 {
				continue
			}
			if b.m.Entities[e].Domain == Sensor {
				b.fail(ids.Line, "%s is a numeric sensor: use a numeric_state trigger", id)
				continue
			}
			t := Trigger{Kind: TrigState, Ent: e, From: -1, To: -1, Line: n.Line}
			if f := n.Get("from"); f != nil {
				if v, ok := b.value(f, e, "trigger"); ok {
					t.From = v
				} else {
					t.Never = true
				}
			}
			if to := n.Get("to"); to != nil {
				if v, ok := b.value(to, e, "trigger"); ok {
					t.To = v
				} else {
					t.Never = true
				}
			}
			if d := n.Get("for"); d != nil {
				t.For = b.minutes(d)
			}
			a.Triggers = append(a.Triggers, t)
		}
	case "numeric_state":
		ids := n.Get("entity_id")
		if ids == nil {
			b.fail(n.Line, "numeric_state trigger needs entity_id")
			return
		}
		for _, id := range b.ids(ids) {
			e := b.entity(id, ids.Line)
			if e < 0 {
				continue
			}
			if b.m.Entities[e].Domain != Sensor {
				b.fail(ids.Line, "%s is not a numeric sensor", id)
				continue
			}
			lo, hi, ok := b.bandRange(n, e)
			if !ok {
				continue
			}
			t := Trigger{Kind: TrigBand, Ent: e, Lo: lo, Hi: hi, Line: n.Line}
			if d := n.Get("for"); d != nil {
				t.For = b.minutes(d)
			}
			a.Triggers = append(a.Triggers, t)
		}
	case "sun":
		ev := scalar(n.Get("event"))
		sun := b.m.byID["sun.sun"]
		switch ev {
		case "sunset":
			a.Triggers = append(a.Triggers, Trigger{Kind: TrigSun, Ent: sun, From: -1, To: 0, Line: n.Line})
		case "sunrise":
			a.Triggers = append(a.Triggers, Trigger{Kind: TrigSun, Ent: sun, From: -1, To: 1, Line: n.Line})
		default:
			b.fail(n.Line, "sun trigger event must be sunset or sunrise")
		}
	case "time":
		for _, at := range list(n.Get("at")) {
			m, ok := b.clock(at)
			if !ok {
				continue
			}
			// Slot holds minutes until finishTimes turns it into a slot index.
			a.Triggers = append(a.Triggers, Trigger{Kind: TrigTime, Slot: m, Line: n.Line})
		}
	case "":
		b.fail(n.Line, "trigger needs platform: (or trigger:)")
	default:
		b.fail(n.Line, "%q triggers are not supported yet (supported: state, numeric_state, sun, time)", kind)
	}
}

// bandRange turns above/below into a range of band indices for entity e.
// Thresholds are added to the sensor first; the range is fixed up once all
// thresholds are known, so here we store thresholds as placeholders.
func (b *builder) bandRange(n *yamlite.Node, e int) (int, int, bool) {
	ent := b.m.Entities[e]
	above, hasA := b.number(n.Get("above"))
	below, hasB := b.number(n.Get("below"))
	if !hasA && !hasB {
		b.fail(n.Line, "numeric_state needs above:, below: or both")
		return 0, 0, false
	}
	if hasA && hasB && above >= below {
		b.fail(n.Line, "above must be less than below")
		return 0, 0, false
	}
	for _, v := range []struct {
		x  float64
		ok bool
	}{{above, hasA}, {below, hasB}} {
		if v.ok && !containsF(ent.Thresholds, v.x) {
			if len(ent.Thresholds) >= MaxThresholds {
				b.fail(n.Line, "%s uses more than %d different thresholds", ent.ID, MaxThresholds)
				return 0, 0, false
			}
			ent.Thresholds = append(ent.Thresholds, v.x)
			sort.Float64s(ent.Thresholds)
		}
	}
	// Encode as thresholds; resolved to band indices in finishTimes.
	lo, hi := math.Inf(-1), math.Inf(1)
	if hasA {
		lo = above
	}
	if hasB {
		hi = below
	}
	b.bandFix = append(b.bandFix, bandFix{e: e, lo: lo, hi: hi})
	return len(b.bandFix) - 1, -1, true
}

type bandFix struct {
	e      int
	lo, hi float64
}

func containsF(xs []float64, x float64) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func (b *builder) number(n *yamlite.Node) (float64, bool) {
	if n == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(scalar(n), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e6 {
		b.fail(n.Line, "%q is not a number", scalar(n))
		return 0, false
	}
	return v, true
}

// minutes parses a delay or for: duration, rounding up to whole minutes.
func (b *builder) minutes(n *yamlite.Node) int {
	secs := 0
	switch n.Kind {
	case yamlite.Map:
		for i, k := range n.Keys {
			v, err := strconv.Atoi(scalar(n.Vals[i]))
			if err != nil || v < 0 || v > 100000 {
				b.fail(n.Vals[i].Line, "%s must be a whole number", k)
				return 0
			}
			switch k {
			case "hours":
				secs += v * 3600
			case "minutes":
				secs += v * 60
			case "seconds":
				secs += v
			case "milliseconds":
				secs += (v + 999) / 1000
			default:
				b.fail(n.Vals[i].Line, "unknown duration part %q", k)
			}
		}
	case yamlite.Scalar:
		s := n.Value
		if strings.Contains(s, "{{") {
			b.fail(n.Line, "templates are not supported")
			return 0
		}
		if v, err := strconv.Atoi(s); err == nil && v >= 0 && v <= 1000000 {
			secs = v
			break
		}
		parts := strings.Split(s, ":")
		if len(parts) < 2 || len(parts) > 3 {
			b.fail(n.Line, "%q is not a duration like 00:05:00", s)
			return 0
		}
		mult := []int{3600, 60, 1}
		if len(parts) == 2 {
			mult = []int{3600, 60}
		}
		for i, p := range parts {
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 || v > 100000 {
				b.fail(n.Line, "%q is not a duration like 00:05:00", s)
				return 0
			}
			secs += v * mult[i]
		}
	default:
		b.fail(n.Line, "a duration must be text like 00:05:00 or a map of hours/minutes/seconds")
		return 0
	}
	m := (secs + 59) / 60
	if m > MaxMinutes {
		b.m.Notes = append(b.m.Notes, Note{Line: n.Line, Severity: "info", Title: "long wait shortened",
			Detail: fmt.Sprintf("Waits longer than %d minutes are checked as %d minutes; the order of events is what matters.", MaxMinutes, MaxMinutes)})
		m = MaxMinutes
	}
	return m
}

// clock parses "22:30" or "22:30:00" to minutes after midnight.
func (b *builder) clock(n *yamlite.Node) (int, bool) {
	s := scalar(n)
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		b.fail(n.Line, "%q is not a time like 22:30:00 (helpers and sensors are not supported here)", s)
		return 0, false
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		b.fail(n.Line, "%q is not a time like 22:30:00", s)
		return 0, false
	}
	t := h*60 + m
	if !b.times[t] {
		if len(b.times) >= MaxTimes {
			b.fail(n.Line, "at most %d different times of day can be checked", MaxTimes)
			return 0, false
		}
		b.times[t] = true
	}
	return t, true
}

func (b *builder) cond(n *yamlite.Node) *Cond {
	if n.Kind != yamlite.Map {
		b.fail(n.Line, "a condition must be a map")
		return nil
	}
	switch kind := scalar(n.Get("condition")); kind {
	case "state":
		ids := n.Get("entity_id")
		st := n.Get("state")
		if ids == nil || st == nil {
			b.fail(n.Line, "state condition needs entity_id and state")
			return nil
		}
		var kids []*Cond
		for _, id := range b.ids(ids) {
			e := b.entity(id, ids.Line)
			if e < 0 {
				continue
			}
			c := &Cond{Kind: CondState, Ent: e, Line: n.Line}
			for _, sv := range list(st) {
				if v, ok := b.value(sv, e, "condition"); ok {
					c.Set |= 1 << uint(v)
				}
			}
			kids = append(kids, c)
		}
		return and(kids, n.Line)
	case "numeric_state":
		ids := n.Get("entity_id")
		if ids == nil {
			b.fail(n.Line, "numeric_state condition needs entity_id")
			return nil
		}
		var kids []*Cond
		for _, id := range b.ids(ids) {
			e := b.entity(id, ids.Line)
			if e < 0 || b.m.Entities[e].Domain != Sensor {
				if e >= 0 {
					b.fail(ids.Line, "%s is not a numeric sensor", id)
				}
				continue
			}
			fix, _, ok := b.bandRange(n, e)
			if !ok {
				continue
			}
			c := &Cond{Kind: CondState, Ent: e, Line: n.Line, Set: uint64(fix) | 1<<63}
			kids = append(kids, c)
		}
		return and(kids, n.Line)
	case "sun":
		sun := b.m.byID["sun.sun"]
		after, before := scalar(n.Get("after")), scalar(n.Get("before"))
		// Between sunset and sunrise the sun is below the horizon.
		var set uint64
		switch {
		case after == "sunset" || before == "sunrise":
			set = 1 << 0
		case after == "sunrise" || before == "sunset":
			set = 1 << 1
		default:
			b.fail(n.Line, "sun condition needs after: or before: sunset/sunrise")
			return nil
		}
		return &Cond{Kind: CondState, Ent: sun, Set: set, Line: n.Line}
	case "time":
		c := &Cond{Kind: CondSlots, Line: n.Line, Ent: -1, Set: 0}
		after, before := -1, -1
		if v := n.Get("after"); v != nil {
			if t, ok := b.clock(v); ok {
				after = t
			}
		}
		if v := n.Get("before"); v != nil {
			if t, ok := b.clock(v); ok {
				before = t
			}
		}
		if n.Get("weekday") != nil {
			b.fail(n.Line, "weekday conditions are not supported yet")
		}
		if after < 0 && before < 0 {
			b.fail(n.Line, "time condition needs after: or before:")
			return nil
		}
		b.timeFix = append(b.timeFix, timeFix{c: c, after: after, before: before})
		return c
	case "and", "or", "not":
		var kids []*Cond
		for _, k := range list(n.Get("conditions")) {
			if c := b.cond(k); c != nil {
				kids = append(kids, c)
			}
		}
		if len(kids) == 0 {
			b.fail(n.Line, "%s condition needs conditions:", kind)
			return nil
		}
		k := map[string]CondKind{"and": CondAnd, "or": CondOr, "not": CondNot}[kind]
		return &Cond{Kind: k, Kids: kids, Line: n.Line}
	case "template":
		b.fail(n.Line, "template conditions are not supported (they can't be checked exhaustively)")
	case "":
		b.fail(n.Line, "condition needs condition: (state, numeric_state, sun, time, and, or, not)")
	default:
		b.fail(n.Line, "%q conditions are not supported yet", kind)
	}
	return nil
}

type timeFix struct {
	c             *Cond
	after, before int
}

func and(kids []*Cond, line int) *Cond {
	if len(kids) == 0 {
		return nil
	}
	if len(kids) == 1 {
		return kids[0]
	}
	return &Cond{Kind: CondAnd, Kids: kids, Line: line}
}

var services = map[string]struct {
	kind  ActKind
	value string
}{
	"turn_on": {ActSet, "on"}, "turn_off": {ActSet, "off"}, "toggle": {ActToggle, ""},
	"lock": {ActSet, "locked"}, "unlock": {ActSet, "unlocked"},
	"open_cover": {ActSet, "open"}, "close_cover": {ActSet, "closed"}, "toggle_cover": {ActToggle, ""},
}

func (b *builder) action(a *Automation, n *yamlite.Node) {
	if n.Kind != yamlite.Map {
		b.fail(n.Line, "an action must be a map")
		return
	}
	if d := n.Get("delay"); d != nil {
		m := b.minutes(d)
		a.Actions = append(a.Actions, Action{Kind: ActDelay, Minutes: m, Line: n.Line, Text: fmt.Sprintf("waits %d min", m)})
		return
	}
	if n.Get("condition") != nil {
		if c := b.cond(n); c != nil {
			a.Actions = append(a.Actions, Action{Kind: ActCond, Cond: c, Line: n.Line, Text: "checks a condition"})
		}
		return
	}
	svc := scalar(first(n, "action", "service"))
	if svc == "" {
		for _, k := range []string{"choose", "if", "repeat", "wait_for_trigger", "wait_template", "scene", "event", "parallel", "sequence", "stop", "variables"} {
			if n.Get(k) != nil {
				b.fail(n.Line, "%q steps are not supported yet", k)
				return
			}
		}
		b.fail(n.Line, "action needs action: (or service:) or delay:")
		return
	}
	dot := strings.IndexByte(svc, '.')
	if dot <= 0 {
		b.fail(n.Line, "%q is not a service like light.turn_on", svc)
		return
	}
	dom, verb := svc[:dot], svc[dot+1:]
	spec, ok := services[verb]
	if !ok || (dom == "notify") {
		if dom == "notify" || dom == "persistent_notification" || dom == "tts" {
			return // messages change nothing in the house
		}
		b.fail(n.Line, "%s is not supported yet (supported: turn_on, turn_off, toggle, lock, unlock, open_cover, close_cover)", svc)
		return
	}
	var idNode *yamlite.Node
	if t := n.Get("target"); t != nil {
		idNode = t.Get("entity_id")
		if t.Get("area_id") != nil || t.Get("device_id") != nil || t.Get("label_id") != nil || t.Get("floor_id") != nil {
			b.fail(t.Line, "target by area, device, floor or label is not supported; list entity_id instead")
			return
		}
	}
	if idNode == nil {
		idNode = n.Get("entity_id")
	}
	if idNode == nil {
		b.fail(n.Line, "%s needs a target entity_id", svc)
		return
	}
	act := Action{Kind: spec.kind, Line: n.Line}
	var names []string
	for _, id := range b.ids(idNode) {
		e := b.entity(id, idNode.Line)
		if e < 0 {
			continue
		}
		ent := b.m.Entities[e]
		if dom != "homeassistant" && dom != ent.ID[:strings.IndexByte(ent.ID, '.')] {
			b.fail(n.Line, "%s cannot act on %s", svc, id)
			continue
		}
		if !ent.Domain.Actuator() {
			b.fail(n.Line, "%s is a sensor; automations can't set it", id)
			continue
		}
		if spec.kind == ActSet {
			v := ent.Index(spec.value)
			if v < 0 {
				b.fail(n.Line, "%s cannot act on %s", svc, id)
				continue
			}
			act.Value = v
		}
		act.Targets = append(act.Targets, e)
		names = append(names, id)
	}
	verbText := map[string]string{"turn_on": "turns on", "turn_off": "turns off", "toggle": "toggles", "lock": "locks", "unlock": "unlocks", "open_cover": "opens", "close_cover": "closes", "toggle_cover": "toggles"}[verb]
	act.Text = verbText + " " + strings.Join(names, ", ")
	if len(act.Targets) > 0 {
		a.Actions = append(a.Actions, act)
	}
}

// finishTimes resolves time slots and numeric bands once every threshold
// and time of day in the file is known.
func (b *builder) finishTimes() {
	m := b.m
	for t := range b.times {
		m.Times = append(m.Times, t)
	}
	sort.Ints(m.Times)
	slotOf := func(t int) int {
		for i, x := range m.Times {
			if x == t {
				return i
			}
		}
		return 0
	}
	for _, a := range m.Automations {
		for i := range a.Triggers {
			if a.Triggers[i].Kind == TrigTime {
				a.Triggers[i].Slot = slotOf(a.Triggers[i].Slot)
			}
		}
	}
	for _, tf := range b.timeFix {
		n := len(m.Times)
		var set uint64
		for s := 0; s < n; s++ {
			start := m.Times[s]
			ok := true
			// Slots are half-open [start, next). HA's after is inclusive, before exclusive.
			if tf.after >= 0 && tf.before >= 0 {
				if tf.after <= tf.before {
					ok = start >= tf.after && start < tf.before
				} else {
					ok = start >= tf.after || start < tf.before
				}
			} else if tf.after >= 0 {
				ok = start >= tf.after
			} else {
				ok = start < tf.before
			}
			if ok {
				set |= 1 << uint(s)
			}
		}
		tf.c.Set = set
	}
	// Numeric sensors: band i is between thresholds i-1 and i.
	for _, e := range m.Entities {
		if e.Domain != Sensor {
			continue
		}
		th := e.Thresholds
		e.Values = e.Values[:0]
		for i := 0; i <= len(th); i++ {
			switch {
			case len(th) == 0:
				e.Values = append(e.Values, "any")
			case i == 0:
				e.Values = append(e.Values, "below "+fnum(th[0]))
			case i == len(th):
				e.Values = append(e.Values, "above "+fnum(th[i-1]))
			default:
				e.Values = append(e.Values, fnum(th[i-1])+"–"+fnum(th[i]))
			}
		}
	}
	resolve := func(f bandFix) (int, int) {
		th := m.Entities[f.e].Thresholds
		lo, hi := 0, len(th)
		for i, x := range th {
			if x == f.lo {
				lo = i + 1
			}
			if x == f.hi {
				hi = i
			}
		}
		return lo, hi
	}
	for _, a := range m.Automations {
		for i := range a.Triggers {
			t := &a.Triggers[i]
			if t.Kind == TrigBand && t.Hi == -1 {
				t.Lo, t.Hi = resolve(b.bandFix[t.Lo])
			}
		}
		walkCond(a.Cond, func(c *Cond) { b.resolveCond(c, resolve) })
		for _, act := range a.Actions {
			walkCond(act.Cond, func(c *Cond) { b.resolveCond(c, resolve) })
		}
	}
}

func (b *builder) resolveCond(c *Cond, resolve func(bandFix) (int, int)) {
	if c.Kind == CondState && c.Set&(1<<63) != 0 {
		lo, hi := resolve(b.bandFix[int(c.Set&^(1<<63))])
		c.Set = 0
		for v := lo; v <= hi; v++ {
			c.Set |= 1 << uint(v)
		}
	}
}

func walkCond(c *Cond, f func(*Cond)) {
	if c == nil {
		return
	}
	f(c)
	for _, k := range c.Kids {
		walkCond(k, f)
	}
}

func fnum(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// unusedSun drops the sun if nothing uses it, keeping the state space small.
func (b *builder) unusedSun() {
	m := b.m
	used := false
	for _, a := range m.Automations {
		for _, t := range a.Triggers {
			if t.Ent == 0 && (t.Kind == TrigSun || t.Kind == TrigState) {
				used = true
			}
		}
		walkCond(a.Cond, func(c *Cond) {
			if c.Kind == CondState && c.Ent == 0 {
				used = true
			}
		})
		for _, act := range a.Actions {
			walkCond(act.Cond, func(c *Cond) {
				if c.Kind == CondState && c.Ent == 0 {
					used = true
				}
			})
		}
	}
	for _, nv := range m.Never {
		for _, e := range nv.Ent {
			if e == 0 {
				used = true
			}
		}
	}
	if !used {
		m.Entities[0].Env = false // frozen: never changes
	}
}
