//go:build wasm

package fileops

import "fmt"

// RunAigerModelChecker is unavailable in browser wasm builds because it relies
// on temporary files and native subprocesses.
func RunAigerModelChecker(aigerStr string, cmd func(aigfilename, outfilename string) []string, scrape func(string) bool) (*AigerModelCheckResult, error) {
	return nil, fmt.Errorf("filesystem is not available in browser")
}
