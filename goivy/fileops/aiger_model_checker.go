package fileops

// AigerModelCheckResult contains the checker output and an ABC-format witness
// when the checker finds a counterexample.
type AigerModelCheckResult struct {
	Proved  bool
	Output  string
	Witness []byte
	Error   error
}
