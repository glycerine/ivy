//go:build !classic_z3

package fileops

import "testing"

func TestRunABCModelChecker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	tests := []struct {
		name    string
		circuit string
		proved  bool
		witness string
	}{
		{
			name:    "invariant",
			circuit: "aag 3 1 1 1 1\n2\n4 0\n6\n6 4 2\n",
			proved:  true,
		},
		{
			name:    "two frame counterexample",
			circuit: "aag 3 1 1 1 1\n2\n4 2\n6\n6 4 2\n",
			witness: "1\n0 1 0 1\n1 1 1 1\n",
		},
		{
			name:    "combinational counterexample",
			circuit: "aag 1 1 0 2 0\n2\n0\n2\n",
			witness: "1\n 1 01 \n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := RunABCModelChecker(tt.circuit)
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			if result.Proved != tt.proved || string(result.Witness) != tt.witness {
				t.Fatalf("proved = %v, witness = %q, want %v and %q", result.Proved, result.Witness, tt.proved, tt.witness)
			}
		})
	}
}
