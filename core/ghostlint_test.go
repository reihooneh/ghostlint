package ghostlint

import (
	"os"
	"strings"
	"testing"
	"time"
)

func kinds(r Result) map[string]int {
	out := map[string]int{}
	if r.Report == nil {
		return out
	}
	for _, f := range r.Report.Findings {
		out[f.Kind]++
	}
	return out
}

func mustCheck(t *testing.T, src string) Result {
	t.Helper()
	r := Check(src)
	if !r.OK {
		t.Fatalf("unexpected errors: %+v", r.Errors)
	}
	return r
}

func TestHauntedHouseExample(t *testing.T) {
	src, err := os.ReadFile("../examples/haunted-house.yaml")
	if err != nil {
		t.Fatal(err)
	}
	k := kinds(mustCheck(t, string(src)))
	for _, want := range []string{"never", "fight", "dropped", "stuck", "dead", "static"} {
		if k[want] == 0 {
			t.Errorf("expected a %s finding, got %v", want, k)
		}
	}
}

func TestFixedHouseExample(t *testing.T) {
	src, err := os.ReadFile("../examples/fixed-house.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := mustCheck(t, string(src))
	if len(r.Report.Findings) != 0 {
		for _, f := range r.Report.Findings {
			t.Errorf("unexpected finding: %s: %s", f.Kind, f.Title)
		}
	}
}

const loop = `
- alias: A
  trigger: {platform: state, entity_id: switch.a}
  action:
    - service: switch.toggle
      target: {entity_id: switch.b}
- alias: B
  trigger: {platform: state, entity_id: switch.b}
  action:
    - service: switch.toggle
      target: {entity_id: switch.a}
- alias: Start
  trigger: {platform: state, entity_id: binary_sensor.button, to: "on"}
  action:
    - service: switch.turn_on
      target: {entity_id: switch.a}
`

func TestRunawayLoop(t *testing.T) {
	r := mustCheck(t, loop)
	if kinds(r)["loop"] != 1 {
		t.Fatalf("want one loop finding, got %v", kinds(r))
	}
	for _, f := range r.Report.Findings {
		if f.Kind == "loop" && (len(f.Automations) < 2 || f.Trace[len(f.Trace)-1].Event != "binary_sensor.button → on") {
			t.Errorf("loop finding should name A and B and end at the button press: %+v", f.Automations)
		}
	}
}

func TestNeverTraceIsShortest(t *testing.T) {
	src := `
automation:
  - alias: Unlock on arrival
    trigger: {platform: state, entity_id: person.sam, to: home}
    action:
      - service: lock.unlock
        entity_id: lock.door
ghostlint:
  initial: {person.sam: not_home}
  never:
    - {lock.door: unlocked, person.sam: not_home}
`
	r := mustCheck(t, src)
	for _, f := range r.Report.Findings {
		if f.Kind == "never" {
			// start, arrive (unlocks), leave
			if len(f.Trace) != 3 {
				t.Fatalf("want a 2-event trace, got %d steps", len(f.Trace))
			}
			if f.Trace[2].State.Values["lock.door"] != "unlocked" || f.Trace[2].State.Values["person.sam"] != "not_home" {
				t.Fatalf("last state should break the rule: %+v", f.Trace[2].State.Values)
			}
			return
		}
	}
	t.Fatal("no never finding")
}

func TestModesAndForTimers(t *testing.T) {
	base := `
- alias: Flash
  mode: %s
  trigger: {platform: state, entity_id: binary_sensor.bell, to: "on"}
  action:
    - service: light.turn_on
      entity_id: light.porch
    - delay: {minutes: 2}
    - service: light.turn_off
      entity_id: light.porch
`
	if kinds(mustCheck(t, strings.Replace(base, "%s", "single", 1)))["dropped"] != 1 {
		t.Error("single should drop a retrigger")
	}
	if kinds(mustCheck(t, strings.Replace(base, "%s", "restart", 1)))["dropped"] != 0 {
		t.Error("restart should not drop")
	}
	if kinds(mustCheck(t, strings.Replace(base, "%s", "queued", 1)))["dropped"] != 1 {
		t.Error("queued drops only when the queue is full")
	}
	// A "for" timer is cancelled when the sensor changes back, so with no
	// other way to turn it off, the light never gets stuck.
	forSrc := `
- alias: On
  trigger: {platform: state, entity_id: binary_sensor.m, to: "on"}
  action: [{service: light.turn_on, entity_id: light.x}]
- alias: Off
  trigger: {platform: state, entity_id: binary_sensor.m, to: "off", for: "00:02:00"}
  action: [{service: light.turn_off, entity_id: light.x}]
`
	if k := kinds(mustCheck(t, forSrc)); len(k) != 0 {
		t.Errorf("motion light should be clean, got %v", k)
	}
}

func TestTimeAndSunConditions(t *testing.T) {
	src := `
- alias: Night only
  trigger: {platform: time, at: "23:00:00"}
  condition:
    - condition: time
      after: "22:00:00"
      before: "06:00:00"
  action: [{service: lock.lock, entity_id: lock.door}]
- alias: Day only at 23:00 (impossible)
  trigger: {platform: time, at: "23:00"}
  condition: [{condition: time, after: "08:00", before: "22:00"}]
  action: [{service: switch.turn_on, entity_id: switch.kettle}]
- alias: After sunset
  trigger: {platform: state, entity_id: binary_sensor.door, to: "on"}
  condition: [{condition: sun, after: sunset}]
  action: [{service: light.turn_on, entity_id: light.porch}]
`
	r := mustCheck(t, src)
	dead := 0
	for _, f := range r.Report.Findings {
		if f.Kind == "dead" {
			dead++
			if !strings.Contains(f.Title, "impossible") {
				t.Errorf("wrong automation flagged dead: %s", f.Title)
			}
		}
	}
	if dead != 1 {
		t.Errorf("want exactly one dead automation, got %d (%v)", dead, kinds(r))
	}
}

func TestBooleanTrap(t *testing.T) {
	r := mustCheck(t, `
- alias: Trap
  trigger: {platform: state, entity_id: binary_sensor.x, to: on}
  action: [{service: light.turn_on, entity_id: light.y}]
`)
	k := kinds(r)
	if k["static"] != 1 || k["dead"] != 1 {
		t.Fatalf("unquoted on should be flagged and make the automation dead: %v", k)
	}
}

func TestErrorsPointAtLines(t *testing.T) {
	cases := map[string]int{
		"- alias: x\n  trigger: {platform: template, value_template: '{{ 1 }}'}\n  action: []\n":                  2,
		"- alias: x\n  trigger: {platform: state, entity_id: climate.hall}\n  action: []\n":                       2,
		"- alias: x\n  trigger: {platform: state, entity_id: light.a}\n  action:\n    - service: script.go\n":     4,
		"- alias: x\n  trigger: {platform: state, entity_id: light.a}\n  action:\n    - service: light.turn_on\n": 4,
		"- alias: x\n  trigger: {platform: state, entity_id: light.a, to: purple}\n  action: []\n":                2,
		"- alias: x\n  trigger: {platform: state, entity_id: Light.A}\n  action: []\n":                            2,
		"- alias: x\n  trigger: {platform: time, at: '25:00'}\n  action: []\n":                                    2,
		"automation:\n  - alias: x\n    trigger: {platform: state, entity_id: light.a}\n    action: []\nfoo: 1\n": 5,
	}
	for src, line := range cases {
		r := Check(src)
		if r.OK || len(r.Errors) == 0 || r.Errors[0].Line != line {
			t.Errorf("want an error on line %d for:\n%s\ngot %+v", line, src, r.Errors)
		}
	}
}

func TestStateBudgetIsRespected(t *testing.T) {
	var b strings.Builder
	b.WriteString("automation:\n")
	for i := 0; i < 14; i++ {
		b.WriteString("  - alias: a" + string(rune('a'+i)) + "\n    trigger: {platform: state, entity_id: binary_sensor.s" + string(rune('a'+i)) + "}\n")
		b.WriteString("    action:\n      - service: light.toggle\n        entity_id: light.l" + string(rune('a'+i)) + "\n      - delay: '00:03:00'\n")
	}
	b.WriteString("ghostlint:\n  max_states: 5000\n")
	t0 := time.Now()
	r := mustCheck(t, b.String())
	if !r.Report.Stats.Truncated || r.Report.Stats.States > 5000 {
		t.Fatalf("expected a truncated search within budget: %+v", r.Report.Stats)
	}
	if time.Since(t0) > 20*time.Second {
		t.Fatal("too slow")
	}
}

func TestLargestInputStaysBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("automation:\n")
	for i := 0; i < 40; i++ {
		id := string(rune('a'+i%26)) + string(rune('a'+i/26))
		b.WriteString("  - alias: auto " + id + "\n    mode: queued\n    trigger:\n")
		b.WriteString("      - {platform: state, entity_id: binary_sensor.s" + id + ", to: 'on', for: '03:00:00'}\n")
		b.WriteString("      - {platform: numeric_state, entity_id: sensor.t" + id[:1] + ", above: " + string(rune('1'+i%6)) + "}\n")
		b.WriteString("    action:\n      - service: light.toggle\n        entity_id: light.l" + id[:1] + "\n      - delay: '03:00:00'\n")
	}
	t0 := time.Now()
	r := Check(b.String())
	if !r.OK {
		// Too many entities is a valid refusal too; it must say so quickly.
		if time.Since(t0) > time.Second {
			t.Fatal("refusal was slow")
		}
		return
	}
	if r.Report.Stats.States > 60000 {
		t.Fatalf("state budget exceeded: %d", r.Report.Stats.States)
	}
	if time.Since(t0) > 60*time.Second {
		t.Fatalf("took %v", time.Since(t0))
	}
}

func FuzzCheckNeverPanics(f *testing.F) {
	f.Add(loop)
	f.Add("- alias: x\n  trigger: {platform: state, entity_id: light.a}\n  action: []\n")
	f.Add("automation: []\nghostlint: {never: [{light.a: 'on'}]}\n")
	f.Fuzz(func(t *testing.T, s string) {
		r := Check(s)
		if !r.OK && len(r.Errors) == 0 {
			t.Fatal("refused without saying why")
		}
		for _, e := range r.Errors {
			if e.Msg == "internal error while checking; please report it" {
				t.Fatalf("panic on input %q", s)
			}
		}
	})
}
