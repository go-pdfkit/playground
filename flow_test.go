package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/go-pdfkit/ops/workflow"
)

// graphOf is a flow with a chain Input -> typ -> Download, and the node ids of
// the three, with a sample document of n pages given to the input.
func graphOf(t *testing.T, typ string, pages int) (*flow, [3]string) {
	t.Helper()
	f := newFlow()
	var ids [3]string
	for i, ty := range []string{"PDFInputNode", typ, "DownloadNode"} {
		if err := f.add(ty, float64(i*50), 0); err != nil {
			t.Fatalf("add %s: %v", ty, err)
		}
		ids[i] = f.sel
	}
	for i := 0; i < 2; i++ {
		if err := f.connect(ids[i], "pdf", ids[i+1], "pdf"); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
	}
	f.inputs[ids[0]] = []workflow.File{{Name: "in.pdf", Data: samplePDF(t, pages)}}
	return f, ids
}

func TestEveryNodeTypeOpsRunsHasItsSettingsAndNoStrays(t *testing.T) {
	supported := map[string]bool{}
	for _, m := range workflow.Mapping() {
		if m.Verb != "" {
			supported[m.Type] = true
			if _, ok := flowControls[m.Type]; !ok {
				t.Errorf("%s runs in ops and has no entry in flowControls, not even an empty one", m.Type)
			}
		}
	}
	for typ := range flowControls {
		if !supported[typ] {
			t.Errorf("flowControls has %s, which ops does not run", typ)
		}
	}
}

func TestTheToolboxListsWhatOpsCannotRunWithOpsOwnReason(t *testing.T) {
	var unsupported, legacy int
	for _, ty := range flowTypes {
		if ty.Legacy {
			legacy++
		}
		if ty.Reason == "" {
			continue
		}
		unsupported++
		if ty.Label == "" || ty.Label != humanise(ty.Type) {
			t.Errorf("%s is labelled %q", ty.Type, ty.Label)
		}
		if err := newFlow().add(ty.Type, 0, 0); err == nil || !strings.Contains(err.Error(), ty.Reason) {
			t.Errorf("adding %s said %v, not its reason %q", ty.Type, err, ty.Reason)
		}
	}
	if unsupported == 0 || legacy == 0 {
		t.Fatalf("expected both unsupported and legacy types in the catalogue, got %d and %d", unsupported, legacy)
	}
	if flowByType["OCRNode"] == nil || flowByType["OCRNode"].Reason != "" {
		t.Error("OCRNode should be listed, and offered")
	}
}

func TestACategoryOrdersTheToolboxAndAnInputHasNoInputSocket(t *testing.T) {
	last := -1
	for _, ty := range flowTypes {
		if r := flowRank[ty.Category]; r < last {
			t.Fatalf("%s comes after a later category", ty.Type)
		} else {
			last = r
		}
	}
	if len(flowByType["PDFInputNode"].In) != 0 || len(flowByType["DownloadNode"].Out) != 0 {
		t.Error("an input takes nothing and an output gives nothing")
	}
	if !reflect.DeepEqual(flowByType["OverlayNode"].In, []string{"pdf", "overlay"}) {
		t.Errorf("overlay takes %v", flowByType["OverlayNode"].In)
	}
}

func TestHumaniseSplitsAtEachWord(t *testing.T) {
	for in, want := range map[string]string{
		"PdfToDocxNode": "Pdf To Docx",
		"OCRNode":       "OCR",
		"PDFInputNode":  "PDF Input",
		"Plain":         "Plain",
		"":              "",
	} {
		if got := humanise(in); got != want {
			t.Errorf("humanise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestATypeThisBuildNeverHeardOfStandsInForItself(t *testing.T) {
	ty := typeOf("MysteryNode")
	if ty.Reason == "" || ty.Label != "MysteryNode" || !reflect.DeepEqual(ty.In, []string{"pdf"}) {
		t.Errorf("stand-in = %+v", ty)
	}
	if typeOf("SplitNode") != flowByType["SplitNode"] {
		t.Error("a known type is the catalogue's own")
	}
	if err := newFlow().add("MysteryNode", 0, 0); err == nil {
		t.Error("an unknown type was added")
	}
}

func TestEverySupportedTypeJoinsBetweenAnInputAndADownloadAndRuns(t *testing.T) {
	for _, ty := range flowTypes {
		if ty.Reason != "" || ty.Legacy || ty.Category == workflow.Input || ty.Category == workflow.Output {
			continue
		}
		f, ids := graphOf(t, ty.Type, 3)
		if ty.Type == "OverlayNode" {
			if err := f.add("PDFInputNode", 0, 90); err != nil {
				t.Fatal(err)
			}
			second := f.sel
			f.inputs[second] = []workflow.File{{Name: "over.pdf", Data: samplePDF(t, 1)}}
			if err := f.connect(second, "pdf", ids[1], "overlay"); err != nil {
				t.Fatal(err)
			}
		}
		if ty.Type == "EncryptNode" {
			f.setSecret(ids[1], "userPassword", "open-sesame")
		}
		if issues := workflow.Check(&f.wf); workflow.HasError(issues) {
			t.Errorf("%s: %v", ty.Type, issues)
			continue
		}
		if ty.Type == "OCRNode" {
			// ⛔ THE MODEL IS THE PERSON'S, so a run without one says where to get
			// it, in the page's words and not the command line's; the run with one
			// is ocr_test.go's, which has no 4 MB model to load here.
			if _, _, err := f.run(); err == nil || !strings.Contains(err.Error(), "Load OCR model") {
				t.Errorf("OCRNode without a model said %v", err)
			}
			continue
		}
		name, data, err := f.run()
		if err != nil {
			t.Errorf("%s: %v", ty.Type, err)
			continue
		}
		if !strings.HasPrefix(name, "workflow.") || len(data) == 0 {
			t.Errorf("%s ran to %q with %d bytes", ty.Type, name, len(data))
		}
	}
}

func TestAnAddedNodeStartsWithItsDefaultsAndNoPassword(t *testing.T) {
	f := newFlow()
	if err := f.add("EncryptNode", 5, 6); err != nil {
		t.Fatal(err)
	}
	n := f.wf.Nodes[0]
	if len(n.Controls) != 0 || n.Position.X != 5 || n.Position.Y != 6 || f.sel != n.ID {
		t.Errorf("encrypt node = %+v", n)
	}
	if err := f.add("SplitNode", 0, 0); err != nil {
		t.Fatal(err)
	}
	if got := f.wf.Nodes[1].Controls["pages"]; got != "1-3" {
		t.Errorf("split starts with %v", got)
	}
}

func TestAWorkflowHoldsAtMostWhatOpsAllows(t *testing.T) {
	f := newFlow()
	for i := 0; i < workflow.MaxNodes; i++ {
		if err := f.add("MergeNode", 0, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.add("MergeNode", 0, 0); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("one past the cap said %v", err)
	}

	g := newFlow()
	_ = g.add("PDFInputNode", 0, 0)
	_ = g.add("MergeNode", 0, 0)
	g.wf.Connections = make([]workflow.Connection, workflow.MaxConnections)
	if err := g.connect(g.wf.Nodes[0].ID, "pdf", g.wf.Nodes[1].ID, "pdf"); err == nil || !strings.Contains(err.Error(), "connections") {
		t.Errorf("one past the connection cap said %v", err)
	}
}

func TestFreshIdsAvoidWhatIsThereAlready(t *testing.T) {
	f := newFlow()
	f.wf.Nodes = []workflow.Node{{ID: "n1", Type: "MergeNode"}, {ID: "n2", Type: "MergeNode"}}
	if err := f.add("MergeNode", 0, 0); err != nil {
		t.Fatal(err)
	}
	if f.sel != "n3" {
		t.Errorf("the new node is %q, not n3", f.sel)
	}
}

func TestFreeSpotWalksTheGridPastTakenCells(t *testing.T) {
	f := newFlow()
	seen := map[[2]float64]bool{}
	for i := 0; i < 7; i++ {
		x, y := f.freeSpot(100, 40)
		if seen[[2]float64{x, y}] {
			t.Fatalf("spot %d (%v,%v) was already taken", i, x, y)
		}
		seen[[2]float64{x, y}] = true
		f.wf.Nodes = append(f.wf.Nodes, workflow.Node{ID: fmt.Sprint(i), Position: workflow.Position{X: x, Y: y}})
	}
}

func TestRemovingANodeTakesItsWiresFilesAndPasswordsWithIt(t *testing.T) {
	f, ids := graphOf(t, "MergeNode", 1)
	f.setSecret(ids[0], "password", "hunter2")
	f.status[ids[0]] = workflow.Completed
	f.failed = ids[0]
	f.sel = ids[0]
	f.remove(ids[0])
	if f.index(ids[0]) >= 0 || len(f.wf.Connections) != 1 || f.inputs[ids[0]] != nil ||
		f.secrets[ids[0]] != nil || f.status[ids[0]] != "" || f.sel != "" || f.failed != "" {
		t.Errorf("a trace of the node is left: %+v", f)
	}
	// A node that is not the selected one leaves the selection alone.
	f.sel = ids[2]
	f.failed = ids[2]
	f.remove(ids[1])
	if f.sel != ids[2] || f.failed != ids[2] {
		t.Error("removing another node moved the selection")
	}
}

func TestAJoinThatOpsRefusesIsRefusedWithOpsSentence(t *testing.T) {
	f := newFlow()
	add := func(ty string) string {
		if err := f.add(ty, 0, 0); err != nil {
			t.Fatal(err)
		}
		return f.sel
	}
	in, in2 := add("PDFInputNode"), add("PDFInputNode")
	split, merge := add("SplitNode"), add("MergeNode")
	enc, dl := add("EncryptNode"), add("DownloadNode")

	if err := f.connect(in, "pdf", split, "pdf"); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]func() error{
		"the same join twice":        func() error { return f.connect(in, "pdf", split, "pdf") },
		"a second into a single":     func() error { return f.connect(in2, "pdf", split, "pdf") },
		"a node into itself":         func() error { return f.connect(split, "pdf", split, "pdf") },
		"a socket that is not there": func() error { return f.connect(in, "nope", split, "pdf") },
		"an input as a target":       func() error { return f.connect(split, "pdf", in, "pdf") },
	} {
		if err := try(); err == nil {
			t.Errorf("%s was allowed", name)
		}
	}
	if len(f.wf.Connections) != 1 {
		t.Fatalf("a refused join left %d connections", len(f.wf.Connections))
	}

	// Encrypt must be the last step.
	if err := f.connect(split, "pdf", enc, "pdf"); err != nil {
		t.Fatal(err)
	}
	if err := f.connect(enc, "pdf", merge, "pdf"); err == nil {
		t.Error("something was joined after Encrypt")
	}
	if err := f.connect(enc, "pdf", dl, "pdf"); err != nil {
		t.Errorf("Encrypt into a download was refused: %v", err)
	}

	// A cycle.
	g := newFlow()
	_ = g.add("MergeNode", 0, 0)
	a := g.sel
	_ = g.add("RotateNode", 0, 0)
	b := g.sel
	if err := g.connect(a, "pdf", b, "pdf"); err != nil {
		t.Fatal(err)
	}
	if err := g.connect(b, "pdf", a, "pdf"); err == nil {
		t.Error("a cycle was allowed")
	}
}

func TestAnOutputFeedsNoMoreThanOpsAllows(t *testing.T) {
	f := newFlow()
	_ = f.add("PDFInputNode", 0, 0)
	src := f.sel
	var last error
	for i := 0; i <= workflow.MaxFanOut; i++ {
		_ = f.add("RotateNode", 0, 0)
		last = f.connect(src, "pdf", f.sel, "pdf")
		if last != nil && i < workflow.MaxFanOut {
			t.Fatalf("join %d was refused: %v", i, last)
		}
	}
	if last == nil {
		t.Errorf("an output fed %d inputs", workflow.MaxFanOut+1)
	}
}

func TestAFileThatIsAlreadyBadDoesNotBlockAnotherJoin(t *testing.T) {
	// A graph with an error in it already may still be joined elsewhere: only
	// the error a join BRINGS refuses it.
	f := newFlow()
	_ = f.add("PDFInputNode", 0, 0)
	a := f.sel
	_ = f.add("RotateNode", 0, 0)
	b := f.sel
	_ = f.add("MergeNode", 0, 0)
	c := f.sel
	f.wf.Nodes = append(f.wf.Nodes, workflow.Node{ID: "weird", Type: "MysteryNode", Controls: map[string]any{}})
	if err := f.connect(a, "pdf", b, "pdf"); err != nil {
		t.Fatal(err)
	}
	if err := f.connect(b, "pdf", c, "pdf"); err != nil {
		t.Fatalf("an existing error blocked an unrelated join: %v", err)
	}
}

func TestDisconnectingAndSetting(t *testing.T) {
	f, ids := graphOf(t, "SplitNode", 3)
	id := f.wf.Connections[0].ID
	f.disconnect(id)
	if len(f.wf.Connections) != 1 {
		t.Error("the wire is still there")
	}
	f.setControl(ids[1], "pages", "2")
	if f.wf.Nodes[1].Controls["pages"] != "2" {
		t.Error("the setting was not kept")
	}
	f.setSecret(ids[0], "password", "a")
	f.setSecret(ids[0], "other", "b")
	if f.secrets[ids[0]]["password"] != "a" || f.secrets[ids[0]]["other"] != "b" {
		t.Errorf("secrets = %v", f.secrets)
	}
	f.wipe()
	if len(f.secrets) != 0 {
		t.Error("wipe left a password")
	}
}

// bentoFile is a file as BentoPDF's editor writes it: uuid ids, decimal
// positions, an empty password, a node type this build cannot run, and a
// control this build has never heard of.
const bentoFile = `{
  "version": 1,
  "nodes": [
    {"id": "7f3c9a52-1b8e-4d0a-9c11-0e5a4b6d7f20", "type": "PDFInputNode",
     "position": {"x": 112.5, "y": 48.25}, "controls": {"password": ""}},
    {"id": "a1b2c3d4-0000-4000-8000-000000000001", "type": "SplitNode",
     "position": {"x": 400, "y": 48.25}, "controls": {"pages": "1-2", "extra": true, "n": 3.5}},
    {"id": "a1b2c3d4-0000-4000-8000-000000000002", "type": "OCRNode",
     "position": {"x": 700, "y": 300}, "controls": {}},
    {"id": "a1b2c3d4-0000-4000-8000-000000000003", "type": "DownloadNode",
     "position": {"x": 700, "y": 48.25}, "controls": {}}
  ],
  "connections": [
    {"id": "c1", "source": "7f3c9a52-1b8e-4d0a-9c11-0e5a4b6d7f20", "sourceOutput": "pdf",
     "target": "a1b2c3d4-0000-4000-8000-000000000001", "targetInput": "pdf"},
    {"id": "c2", "source": "a1b2c3d4-0000-4000-8000-000000000001", "sourceOutput": "pdf",
     "target": "a1b2c3d4-0000-4000-8000-000000000003", "targetInput": "pdf"}
  ]
}`

func TestABentoPDFFileLoadsAndExportsBackEquivalently(t *testing.T) {
	f := newFlow()
	if err := f.load([]byte(bentoFile)); err != nil {
		t.Fatal(err)
	}
	if len(f.wf.Nodes) != 4 || len(f.wf.Connections) != 2 {
		t.Fatalf("loaded %d nodes and %d connections", len(f.wf.Nodes), len(f.wf.Connections))
	}
	out, err := f.wf.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal([]byte(bentoFile), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("the export is not the file:\n%s", out)
	}
	// And the export loads again, to the same graph.
	g := newFlow()
	if err := g.load(out); err != nil || !reflect.DeepEqual(g.wf, f.wf) {
		t.Errorf("reloading gave %v, %+v", err, g.wf)
	}
	// An unsupported node loads, and is the reason the run is refused.
	if _, _, err := f.run(); err == nil {
		t.Error("a workflow with an OCR node ran")
	}
}

func TestAControlWithoutValuesLoadsAsAnEmptyMap(t *testing.T) {
	f := newFlow()
	err := f.load([]byte(`{"version":1,"nodes":[{"id":"a","type":"MergeNode","position":{"x":0,"y":0}}],"connections":[]}`))
	if err != nil || f.wf.Nodes[0].Controls == nil {
		t.Fatalf("err %v, controls %v", err, f.wf.Nodes[0].Controls)
	}
	f.setControl("a", "k", "v") // would panic on a nil map
}

func TestAFileOpsRefusesChangesNothing(t *testing.T) {
	f, ids := graphOf(t, "SplitNode", 3)
	before, _ := f.wf.Marshal()
	var many strings.Builder
	many.WriteString(`{"version":1,"connections":[],"nodes":[`)
	for i := 0; i <= workflow.MaxNodes; i++ {
		if i > 0 {
			many.WriteByte(',')
		}
		fmt.Fprintf(&many, `{"id":"n%d","type":"MergeNode","position":{"x":0,"y":0},"controls":{}}`, i)
	}
	many.WriteString(`]}`)
	for name, data := range map[string][]byte{
		"not json":       []byte("not json"),
		"empty":          nil,
		"no connections": []byte(`{"version":1,"nodes":[]}`),
		"too many nodes": []byte(many.String()),
		"too big":        bytes.Repeat([]byte(" "), workflow.MaxFileBytes+1),
		"repeated key":   []byte(`{"version":1,"version":2,"nodes":[],"connections":[]}`),
		"a list control": []byte(`{"version":1,"nodes":[{"id":"a","type":"MergeNode","position":{"x":0,"y":0},"controls":{"k":[1]}}],"connections":[]}`),
	} {
		if err := f.load(data); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	after, _ := f.wf.Marshal()
	if !bytes.Equal(before, after) || f.inputs[ids[0]] == nil {
		t.Error("a refused file changed the graph or dropped the files")
	}
}

func TestAPasswordInAFileIsBlankedAndSaidSo(t *testing.T) {
	f := newFlow()
	const file = `{"version":1,"nodes":[{"id":"a","type":"PDFInputNode","position":{"x":0,"y":0},"controls":{"password":"hunter2","userPassword":"x"}}],"connections":[]}`
	if err := f.load([]byte(file)); err != nil {
		t.Fatal(err)
	}
	if f.wf.Nodes[0].Controls["password"] != "" || len(f.wf.Blanked) != 1 {
		t.Errorf("controls %v blanked %v", f.wf.Nodes[0].Controls, f.wf.Blanked)
	}
	if note := blankedNote(&f.wf); !strings.Contains(note, "passwords") {
		t.Errorf("note %q", note)
	}
	if blankedNote(&workflow.Workflow{}) != "" {
		t.Error("a note about nothing")
	}
}

func TestAPasswordTypedIsUsedToRunAndIsInNothingElse(t *testing.T) {
	const word = "s3cr3t-word"
	f, ids := graphOf(t, "MergeNode", 1)
	f.inputs[ids[0]] = []workflow.File{{Name: "locked.pdf", Data: lockedPDF(t, word)}}

	// Without the password the run fails at the input and says which node.
	_, _, err := f.run()
	if err == nil || f.failed != ids[0] || f.status[ids[0]] != workflow.Failed {
		t.Fatalf("locked run: err %v failed %q status %v", err, f.failed, f.status)
	}
	f.setSecret(ids[0], "password", "wrong-"+word)
	_, _, err = f.run()
	if err == nil || strings.Contains(err.Error(), word) {
		t.Fatalf("wrong password: %v", err)
	}
	f.setSecret(ids[0], "password", word)
	name, data, err := f.run()
	if err != nil || name != "workflow.pdf" || !bytes.HasPrefix(data, []byte("%PDF")) || f.failed != "" {
		t.Fatalf("right password: %q %d %v", name, len(data), err)
	}
	if f.status[ids[0]] != workflow.Completed {
		t.Errorf("status %v", f.status)
	}

	// It is in no export and no template.
	out, _ := f.wf.Marshal()
	h := &fakeHost{}
	if err := f.store(h, "mine"); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(word)) || strings.Contains(h.kept, word) {
		t.Error("the password reached a file or a template")
	}
}

func TestTwoOutputsMakeAZipAndOneMakesAPDF(t *testing.T) {
	f, ids := graphOf(t, "RotateNode", 2)
	if err := f.add("DownloadNode", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := f.connect(ids[1], "pdf", f.sel, "pdf"); err != nil {
		t.Fatal(err)
	}
	name, data, err := f.run()
	if err != nil || name != "workflow.zip" {
		t.Fatalf("%q %v", name, err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 2 {
		t.Fatalf("zip %v with %d files", err, len(z.File))
	}
}

func TestARunThatFailsMarksTheNodeThatStoppedIt(t *testing.T) {
	f, ids := graphOf(t, "SplitNode", 3)
	f.setControl(ids[1], "pages", "99")
	_, _, err := f.run()
	var ne *workflow.NodeError
	if !errors.As(err, &ne) || f.failed != ids[1] || f.status[ids[1]] != workflow.Failed {
		t.Fatalf("err %v failed %q status %v", err, f.failed, f.status)
	}
	// A graph with nothing in it is refused, and marks nothing.
	e := newFlow()
	if _, _, err := e.run(); err == nil || e.failed != "" || len(e.status) != 0 {
		t.Errorf("empty run: %v %q %v", err, e.failed, e.status)
	}
	// A refusal before any node runs is not a node's.
	g := newFlow()
	_ = g.add("MergeNode", 0, 0)
	if _, _, err := g.run(); err == nil || g.failed != "" {
		t.Errorf("run of a graph with no input: %v %q", err, g.failed)
	}
}

func TestATemplateIsKeptLoadedAndForgottenByName(t *testing.T) {
	h := &fakeHost{}
	f, _ := graphOf(t, "RotateNode", 1)
	for _, bad := range []string{"", "   ", strings.Repeat("x", workflow.MaxIDLength+1)} {
		if err := f.store(h, bad); err == nil {
			t.Errorf("name %q was accepted", bad)
		}
	}
	if err := f.store(h, "  Alpha  "); err != nil {
		t.Fatal(err)
	}
	if err := f.store(h, "Beta"); err != nil {
		t.Fatal(err)
	}
	if got := f.templateNames(h); !reflect.DeepEqual(got, []string{"Alpha", "Beta"}) {
		t.Fatalf("names %v", got)
	}
	g := newFlow()
	if err := g.fetch(h, "Alpha"); err != nil || len(g.wf.Nodes) != 3 {
		t.Fatalf("fetch: %v, %d nodes", err, len(g.wf.Nodes))
	}
	if err := g.fetch(h, "Gamma"); err == nil {
		t.Error("a name that is not kept was fetched")
	}
	g.forget(h, "Alpha")
	g.forget(h, "Alpha")
	if got := g.templateNames(h); !reflect.DeepEqual(got, []string{"Beta"}) {
		t.Errorf("names after forgetting %v", got)
	}
}

func TestWhatTheBrowserStoresIsInputLikeAnyOther(t *testing.T) {
	f := newFlow()
	for _, stored := range []string{"", "not json", "[]", "null", "42", `"x"`} {
		h := &fakeHost{kept: stored}
		if n := f.templateNames(h); len(n) != 0 {
			t.Errorf("%q read as %v", stored, n)
		}
		if err := f.store(h, "ok"); err != nil {
			t.Errorf("storing over %q: %v", stored, err)
		}
	}
	// A stored template that is not a workflow is refused on opening, and a
	// password somebody put in storage by hand is blanked.
	h := &fakeHost{kept: `{"bad":{"x":1},"hand":{"version":1,"nodes":[{"id":"a","type":"PDFInputNode","position":{"x":0,"y":0},"controls":{"password":"leaked"}}],"connections":[]}}`}
	if err := f.fetch(h, "bad"); err == nil {
		t.Error("a stored object that is no workflow was opened")
	}
	if err := f.fetch(h, "hand"); err != nil || f.wf.Nodes[0].Controls["password"] != "" || len(f.wf.Blanked) != 1 {
		t.Errorf("hand-written template: %v %v", err, f.wf.Nodes[0].Controls)
	}
}

func TestEveryControlOfEveryNodeHasAKnownKindAndADefaultFit(t *testing.T) {
	for typ, cs := range flowControls {
		seen := map[string]bool{}
		for _, c := range cs {
			if c.Key == "" || c.Label == "" || seen[c.Key] {
				t.Errorf("%s: control %+v is unnamed or repeated", typ, c)
			}
			seen[c.Key] = true
			switch c.Kind {
			case flowChoice:
				if indexOf(c.Options, flowShow(c.Def)) < 0 {
					t.Errorf("%s.%s: default %v is not among %v", typ, c.Key, c.Def, c.Options)
				}
			case flowSecret:
				if c.Def != nil || !workflowSecretWord(c.Key) {
					t.Errorf("%s.%s: a secret that ops would not blank, or has a default", typ, c.Key)
				}
			}
		}
	}
}

// workflowSecretWord is whether ops would blank a control of this name.
func workflowSecretWord(key string) bool {
	w := workflow.Workflow{Nodes: []workflow.Node{{ID: "a", Type: "X", Controls: map[string]any{key: "v"}}}}
	b, _ := w.Marshal()
	return !bytes.Contains(b, []byte(`"v"`))
}

func TestFlowShowAndFlowTrueReadWhatOpsWrites(t *testing.T) {
	for in, want := range map[any]string{nil: "", "a": "a", 90.0: "90", 0.5: "0.5", true: "true"} {
		if got := flowShow(in); got != want {
			t.Errorf("flowShow(%v) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[any]bool{true: true, false: false, "false": false, "true": true, nil: true, 3.0: true} {
		if got := flowTrue(in); got != want {
			t.Errorf("flowTrue(%v) = %v, want %v", in, got, want)
		}
	}
}
