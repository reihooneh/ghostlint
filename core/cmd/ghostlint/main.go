// Command ghostlint checks an automations file from the command line.
//
//	go run ./cmd/ghostlint automations.yaml        (summary)
//	go run ./cmd/ghostlint -json automations.yaml  (full report)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	ghostlint "github.com/reihooneh/ghostlint"
)

func main() {
	asJSON := flag.Bool("json", false, "print the full report as JSON")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: ghostlint [-json] automations.yaml")
		os.Exit(2)
	}
	src, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	res := ghostlint.Check(string(src))
	if *asJSON {
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))
		return
	}
	if !res.OK {
		for _, e := range res.Errors {
			fmt.Printf("error: line %d: %s\n", e.Line, e.Msg)
		}
		os.Exit(1)
	}
	st := res.Report.Stats
	fmt.Printf("explored %d situations, %d moves, deepest %d steps (%d ms)\n", st.States, st.Moves, st.Depth, res.Millis)
	for _, f := range res.Report.Findings {
		fmt.Printf("[%s] %s: %s\n", f.Severity, f.Kind, f.Title)
		for _, s := range f.Trace {
			fmt.Printf("    · %s\n", s.Event)
			for _, r := range s.Runs {
				for _, d := range r.Did {
					fmt.Printf("        %s: %s\n", r.Automation, d)
				}
			}
		}
	}
	if len(res.Report.Findings) == 0 {
		fmt.Println("no ghosts found")
	}
	if len(res.Report.Findings) > 0 {
		os.Exit(1)
	}
}
