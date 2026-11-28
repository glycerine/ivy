//go:build !classic_z3

package goivy

import "github.com/glycerine/ivy/goivy/fileops"

const abcUsesExternalTools = false

func (*ABCModelChecker) run(aigerStr string) (*fileops.AigerModelCheckResult, error) {
	return fileops.RunABCModelChecker(aigerStr), nil
}
