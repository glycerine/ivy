//go:build !wasm && !classic_z3

package fileops

import (
	"os"

	"github.com/glycerine/abcgo/aig/ioa"
)

func convertAiger(input, output string) error {
	data, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	model, err := ioa.Read(data)
	if err != nil {
		return err
	}
	data, err = ioa.Marshal(model, ioa.WriteOptions{Symbols: true})
	if err != nil {
		return err
	}
	return os.WriteFile(output, data, 0600)
}
