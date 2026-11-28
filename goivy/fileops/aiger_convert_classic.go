//go:build !wasm && classic_z3

package fileops

import "os/exec"

func convertAiger(input, output string) error {
	return exec.Command("aigtoaig", input, output).Run()
}
