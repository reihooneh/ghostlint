// Package ghostlint checks Home Assistant automations for ghosts.
package ghostlint

import (
	"time"

	"github.com/reihooneh/ghostlint/explore"
	"github.com/reihooneh/ghostlint/model"
)

type EntityInfo struct {
	ID      string   `json:"id"`
	Domain  string   `json:"domain"`
	Values  []string `json:"values"`
	Outside bool     `json:"outside"`
	Manual  bool     `json:"manual"`
}

type AutomationInfo struct {
	Alias string `json:"alias"`
	Line  int    `json:"line"`
	Mode  string `json:"mode"`
}

// Result is everything the page needs, ready to turn into JSON.
type Result struct {
	OK          bool             `json:"ok"`
	Errors      []model.Error    `json:"errors,omitempty"`
	Entities    []EntityInfo     `json:"entities,omitempty"`
	Automations []AutomationInfo `json:"automations,omitempty"`
	Times       []string         `json:"times,omitempty"`
	Report      *explore.Report  `json:"report,omitempty"`
	Millis      int64            `json:"ms"`
}

// Check parses and explores. It never panics on bad input.
func Check(src string) (res Result) {
	t0 := time.Now()
	defer func() {
		if r := recover(); r != nil {
			res = Result{Errors: []model.Error{{Msg: "internal error while checking; please report it"}}}
		}
		res.Millis = time.Since(t0).Milliseconds()
	}()
	m, errs := model.Build(src)
	if len(errs) > 0 {
		return Result{Errors: errs}
	}
	res.OK = true
	for _, e := range m.Entities {
		if e.Domain == model.Sun && !e.Env {
			continue
		}
		res.Entities = append(res.Entities, EntityInfo{ID: e.ID, Domain: e.Domain.String(), Values: e.Values, Outside: e.Env, Manual: e.Manual})
	}
	for _, a := range m.Automations {
		res.Automations = append(res.Automations, AutomationInfo{Alias: a.Alias, Line: a.Line, Mode: []string{"single", "restart", "queued"}[a.Mode]})
	}
	for i := range m.Times {
		res.Times = append(res.Times, m.SlotLabel(i))
	}
	rep := explore.Run(m)
	res.Report = &rep
	return res
}
