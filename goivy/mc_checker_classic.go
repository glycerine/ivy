//go:build classic_z3

package goivy

import "github.com/glycerine/ivy/goivy/fileops"

const abcUsesExternalTools = true

func (c *ABCModelChecker) run(aigerStr string) (*fileops.AigerModelCheckResult, error) {
	return fileops.RunAigerModelChecker(aigerStr, c.Cmd, c.Scrape)
}
