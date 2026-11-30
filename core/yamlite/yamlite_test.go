package yamlite

import (
	"strings"
	"testing"
)

func TestHomeAssistantShapes(t *testing.T) {
	src := `# automations.yaml
- id: hall_on
  alias: "Hall: light on with motion"
  mode: restart
  trigger:
    - platform: state
      entity_id: binary_sensor.hall_motion   # the PIR
      to: "on"
  condition: []
  action:
    - service: light.turn_on
      target: {entity_id: [light.hall, light.stairs]}
    - delay: "00:05:00"
    - service: light.turn_off
      target:
        entity_id: light.hall
- id: 'it''s quoted'
  alias: second
  trigger: {platform: sun, event: sunset}
  action:
  - service: lock.lock
    entity_id: lock.front_door
`
	n, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != Seq || len(n.Items) != 2 {
		t.Fatalf("want a list of 2 automations, got kind %v len %d", n.Kind, len(n.Items))
	}
	a := n.Items[0]
	if a.Get("alias").Value != "Hall: light on with motion" || !a.Get("alias").Quoted {
		t.Fatalf("alias: %+v", a.Get("alias"))
	}
	trig := a.Get("trigger").Items[0]
	if trig.Get("entity_id").Value != "binary_sensor.hall_motion" || trig.Get("to").Value != "on" || !trig.Get("to").Quoted {
		t.Fatalf("trigger: %+v", trig)
	}
	if a.Get("condition").Kind != Seq || len(a.Get("condition").Items) != 0 {
		t.Fatal("empty flow list")
	}
	target := a.Get("action").Items[0].Get("target").Get("entity_id")
	if target.Kind != Seq || target.Items[1].Value != "light.stairs" {
		t.Fatalf("flow map with list: %+v", target)
	}
	if a.Get("action").Items[2].Get("target").Get("entity_id").Value != "light.hall" {
		t.Fatal("nested block map")
	}
	b := n.Items[1]
	if b.Get("id").Value != "it's quoted" {
		t.Fatalf("single-quote escape: %q", b.Get("id").Value)
	}
	if b.Get("trigger").Get("event").Value != "sunset" {
		t.Fatal("flow map")
	}
	if b.Get("action").Items[0].Get("entity_id").Line != 22 {
		t.Fatalf("line numbers: %d", b.Get("action").Items[0].Get("entity_id").Line)
	}
}

func TestMapWithListAtSameIndent(t *testing.T) {
	n, err := Parse("automation:\n- id: a\n  trigger: []\nghostlint:\n  never:\n  - lock.front: unlocked\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Get("automation").Items) != 1 || n.Get("ghostlint").Get("never").Items[0].Get("lock.front").Value != "unlocked" {
		t.Fatalf("%+v", n)
	}
}

func TestRefusesUnsafeOrUnsupported(t *testing.T) {
	bad := map[string]string{
		"anchor":       "a: &x [1]\nb: *x\n",
		"alias":        "- *x\n",
		"tag":          "a: !include other.yaml\n",
		"block scalar": "a: |\n  text\n",
		"tabs":         "a:\n\tb: 1\n",
		"duplicate":    "a: 1\na: 2\n",
		"two docs":     "---\na: 1\n---\nb: 2\n",
		"unterminated": "a: \"open\n",
		"bad indent":   "a: 1\n   b: 2\n",
		"stray quote":  "a: 'it's'\n",
		"open list":    "a: [1, 2\n",
		"nul":          "a: 1\x00\n",
	}
	for name, src := range bad {
		if _, err := Parse(src); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestBoundsAreEnforced(t *testing.T) {
	if _, err := Parse(strings.Repeat("a", MaxBytes+1)); err == nil {
		t.Error("size")
	}
	deep := ""
	for i := 0; i < MaxDepth+5; i++ {
		deep += strings.Repeat("  ", i) + "k:\n"
	}
	deep += strings.Repeat("  ", MaxDepth+5) + "v: 1\n"
	if _, err := Parse(deep); err == nil {
		t.Error("depth")
	}
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString("- [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]\n")
	}
	if _, err := Parse(b.String()); err == nil {
		t.Error("node count")
	}
	if _, err := Parse("a: " + strings.Repeat("x", MaxScalar+1)); err == nil {
		t.Error("scalar length")
	}
}

func TestCommentsAndHashesInText(t *testing.T) {
	n, err := Parse("a: \"#not a comment\"  # comment\nb: c#d\n")
	if err != nil {
		t.Fatal(err)
	}
	if n.Get("a").Value != "#not a comment" || n.Get("b").Value != "c#d" {
		t.Fatalf("%q %q", n.Get("a").Value, n.Get("b").Value)
	}
}

func FuzzParseNeverPanics(f *testing.F) {
	for _, s := range []string{"a: 1", "- a: [1, {b: c}]", "x:\n  - - y\n", "'k': \"v\\n\"", "{a: b}", ": :", "- - - -"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = Parse(s)
	})
}
