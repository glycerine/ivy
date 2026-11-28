//go:build !classic_z3

package fileops

import (
	"fmt"
	"strings"

	"github.com/glycerine/abcgo/aig/aig"
	"github.com/glycerine/abcgo/base/abc"
	abcio "github.com/glycerine/abcgo/base/io"
	"github.com/glycerine/abcgo/misc/util"
	"github.com/glycerine/abcgo/proof/pdr"
)

// RunABCModelChecker reads ASCII or binary AIGER and runs abcgo's PDR engine.
func RunABCModelChecker(aigerStr string) *AigerModelCheckResult {
	network, err := abcio.ReadAigerFromMemory([]byte(aigerStr), true)
	if err != nil {
		return &AigerModelCheckResult{Error: fmt.Errorf("failed to read AIGER: %w", err)}
	}
	registers := abc.Abc_NtkLatchNum(network)
	if registers == 0 {
		// ABC's pdr command adds a dummy latch to combinational networks.
		abc.Abc_NtkAddLatch(network, abc.Abc_AigConst1(network).Object, abc.ABC_INIT_ONE)
	}
	graph := abc.Abc_NtkToDar(network, 0, 1)
	var params pdr.Pdr_Par_t
	pdr.Pdr_ManSetDefaultParams(&params)
	params.FSilent, params.FNotVerbose = 1, 1
	switch pdr.Pdr_ManSolve(graph, &params) {
	case 1:
		return &AigerModelCheckResult{Proved: true, Output: "Property proved.\n"}
	case 0:
		cex := graph.SequentialCounterexample()
		if cex == nil {
			return &AigerModelCheckResult{Error: fmt.Errorf("ABC returned no counterexample")}
		}
		witness, err := replayABCWitness(graph, cex, int(registers))
		return &AigerModelCheckResult{
			Output:  fmt.Sprintf("Output %d was asserted in frame %d.\n", cex.IPo, cex.IFrame),
			Witness: witness,
			Error:   err,
		}
	default:
		return &AigerModelCheckResult{Output: "Property UNDECIDED.\n", Error: fmt.Errorf("ABC could not decide the property")}
	}
}

// Replay the witness on the same normalized graph PDR checked, matching the
// four columns from ABC's write_aiger_cex. Omit any dummy latch from the trace.
func replayABCWitness(graph *aig.Graph, cex *util.Abc_Cex_t, registers int) ([]byte, error) {
	var witness strings.Builder
	witness.WriteString("1\n")
	writeBits := func(bits []bool) {
		for _, bit := range bits {
			if bit {
				witness.WriteByte('1')
			} else {
				witness.WriteByte('0')
			}
		}
	}
	order := graph.TopologicalObjects()
	values := make([]bool, graph.NodeSlots())
	outputEdges := graph.Outputs()
	outputs := make([]bool, len(outputEdges))
	out, nextState := outputs[:graph.TruePoCount()], outputs[graph.TruePoCount():]
	inputs := make([]bool, graph.InputCount())
	primaryInputs, state := inputs[:cex.NPis], inputs[cex.NPis:]
	bitIndex := cex.NRegs
	for frame := int32(0); frame <= cex.IFrame; frame++ {
		for i := range primaryInputs {
			primaryInputs[i] = util.Abc_InfoHasBit(cex.PData, bitIndex)
			bitIndex++
		}
		graph.SimulateFrame(order, inputs, values)
		for i, edge := range outputEdges {
			outputs[i] = values[edge.NodeID()]
		}
		if frame == cex.IFrame && !out[cex.IPo] {
			return nil, fmt.Errorf("ABC counterexample did not assert output %d in frame %d", cex.IPo, frame)
		}
		writeBits(state[:registers])
		witness.WriteByte(' ')
		writeBits(primaryInputs)
		witness.WriteByte(' ')
		writeBits(out)
		witness.WriteByte(' ')
		writeBits(nextState[:registers])
		witness.WriteByte('\n')
		copy(state, nextState)
	}
	return []byte(witness.String()), nil
}
