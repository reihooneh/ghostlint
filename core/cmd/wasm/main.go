//go:build js && wasm

// The WebAssembly entry point. It registers one function on the worker's
// global scope, ghostlintCheck(text) -> JSON string, and then waits.
package main

import (
	"encoding/json"
	"syscall/js"

	ghostlint "github.com/reihooneh/ghostlint"
)

func main() {
	js.Global().Set("ghostlintCheck", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return `{"ok":false,"errors":[{"line":0,"msg":"expected the automation text"}]}`
		}
		out, err := json.Marshal(ghostlint.Check(args[0].String()))
		if err != nil {
			return `{"ok":false,"errors":[{"line":0,"msg":"could not encode the result"}]}`
		}
		return string(out)
	}))
	js.Global().Set("ghostlintReady", true)
	select {}
}
