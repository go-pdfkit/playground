package main

import (
	"strconv"
	"strings"
	"testing"

	"github.com/go-pdfkit/ops/workflow"
)

func TestACaptionIsTheLabelAloneOrWithWhatHappenedToTheStep(t *testing.T) {
	s, _, split := ready(t)
	f := s.flow
	node := f.wf.Nodes[f.index(split)]
	if got := f.caption(node); got != typeOf("SplitNode").Label {
		t.Errorf("a plain step reads %q", got)
	}
	f.status = map[string]workflow.Status{split: workflow.Completed}
	if got := f.caption(node); got != typeOf("SplitNode").Label+" · done" {
		t.Errorf("a finished step reads %q", got)
	}
}

func TestTheCanvasKeepsEveryWireTheWorkflowHoldsWhenItIsMirrored(t *testing.T) {
	s, in, split := ready(t)
	wire(t, s, in, split)
	s.flow.mirror()
	if len(s.flow.graph.Edges()) != 1 {
		t.Errorf("%d wires on the canvas after a mirror", len(s.flow.graph.Edges()))
	}
}

func TestJoiningTwoStepsTwiceIsRefusedAsAlreadyJoined(t *testing.T) {
	s, in, split := ready(t)
	f := s.flow
	if err := f.connect(in, "pdf", split, "pdf"); err != nil {
		t.Fatal(err)
	}
	if err := f.connect(in, "pdf", split, "pdf"); err != errAlreadyJoined {
		t.Errorf("the second join gave %v", err)
	}
	if _, err := f.canJoin(in, "pdf", split, "pdf"); err != errAlreadyJoined {
		t.Errorf("canJoin gave %v", err)
	}
	if len(f.wf.Connections) != 1 {
		t.Errorf("%d connections", len(f.wf.Connections))
	}
}

func TestAnIdIsSkippedWhileItIsInUseAndAFreeSpotIsNeverTheTakenOne(t *testing.T) {
	s, _ := flowOpen(t)
	f := s.flow
	f.wf.Nodes = append(f.wf.Nodes, workflow.Node{ID: "x" + strconv.Itoa(f.seq+1), Type: "SplitNode"})
	want := "x" + strconv.Itoa(f.seq+2)
	if got := f.fresh("x", func(id string) bool { return f.index(id) >= 0 }); got != want {
		t.Errorf("fresh gave %q, want %q", got, want)
	}
	// A free first candidate is the one given, even when there are nodes.
	want = "x" + strconv.Itoa(f.seq+1)
	if got := f.fresh("x", func(id string) bool { return false }); got != want {
		t.Errorf("fresh gave %q, want the first %q", got, want)
	}
	if x, y := f.freeSpot(flowCellW, flowCellH); x != 24 || y != 24 {
		t.Errorf("the first cell is free but %v,%v was given", x, y)
	}
	x, y := f.freeSpot(flowCellW, flowCellH)
	f.wf.Nodes = append(f.wf.Nodes, workflow.Node{ID: "z", Type: "SplitNode", Position: workflow.Position{X: x, Y: y}})
	if x2, y2 := f.freeSpot(flowCellW, flowCellH); x2 == x && y2 == y {
		t.Error("the same spot was given twice")
	}
}

func TestAKeptNameThatIsNotThereIsRefused(t *testing.T) {
	s, _ := flowOpen(t)
	err := s.flow.fetch(s.host, "nope")
	if err == nil || !strings.Contains(err.Error(), "no template is named") {
		t.Errorf("fetch gave %v", err)
	}
}

func TestTheListOfKeptWorkflowsIsOnNothingWhenItsIndexIsOutOfRange(t *testing.T) {
	s, _ := flowOpen(t)
	s.flow.name.Set("one")
	s.flowKeep()
	for _, i := range []int{-1, 1, 7} {
		s.flow.saved.Set(i)
		if n, ok := s.kept(); ok {
			t.Errorf("index %d gave %q", i, n)
		}
	}
	s.flow.saved.Set(0)
	if n, ok := s.kept(); !ok || n != "one" {
		t.Errorf("index 0 gave %q %v", n, ok)
	}
}

func TestTheWorkflowPanelIsBuiltAfreshEachTimeAndTheOthersAreKept(t *testing.T) {
	s, _ := flowOpen(t)
	if a, b := s.body(), s.body(); a == b {
		t.Error("the Workflow panel was reused")
	}
	openGroup(t, s, groupPages)
	if a, b := s.body(), s.body(); a != b {
		t.Error("another panel was rebuilt")
	}
}
