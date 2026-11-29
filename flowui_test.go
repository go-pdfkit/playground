package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/go-pdfkit/ops/workflow"
	"github.com/go-widgets/toolkit"
)

// flowOpen is a workbench with NO document, on the Workflow tab: the tab has to
// work without one, because a workflow's files are chosen inside it.
func flowOpen(t *testing.T) (*state, *fakeHost) {
	t.Helper()
	h := &fakeHost{}
	s := newState(surfaceW, surfaceH, h)
	openGroup(t, s, groupWorkflow)
	return s, h
}

// fieldFor is the labelled row of the panel now open.
func fieldFor(t *testing.T, s *state, label string) *toolkit.FormField {
	t.Helper()
	var found *toolkit.FormField
	var walk func(toolkit.Widget)
	walk = func(w toolkit.Widget) {
		if w == nil || found != nil {
			return
		}
		if f, ok := w.(*toolkit.FormField); ok && f.Label == label {
			found = f
			return
		}
		if c, ok := w.(kids); ok {
			for _, k := range c.Children() {
				walk(k)
			}
		}
	}
	walk(s.tools.built[s.tools.open])
	if found == nil {
		t.Fatalf("the panel has no row labelled %q", label)
	}
	return found
}

// entryFor is the text box in a labelled row.
func entryFor(t *testing.T, s *state, label string) *toolkit.Entry {
	t.Helper()
	for _, k := range fieldFor(t, s, label).Children() {
		if e, ok := k.(*toolkit.Entry); ok {
			return e
		}
	}
	t.Fatalf("the row %q holds no text box", label)
	return nil
}

// dropFor is the list in a labelled row.
func dropFor(t *testing.T, s *state, label string) *toolkit.DropDown {
	t.Helper()
	ds := dropsIn(fieldFor(t, s, label))
	if len(ds) != 1 {
		t.Fatalf("the row %q holds %d lists", label, len(ds))
	}
	return ds[0]
}

// ticks are the check buttons of the panel now open, by label.
func ticks(s *state) map[string]*toolkit.CheckButton {
	out := map[string]*toolkit.CheckButton{}
	var walk func(toolkit.Widget)
	walk = func(w toolkit.Widget) {
		if w == nil {
			return
		}
		if c, ok := w.(*toolkit.CheckButton); ok {
			out[c.Label] = c
		}
		if c, ok := w.(kids); ok {
			for _, k := range c.Children() {
				walk(k)
			}
		}
	}
	walk(s.tools.built[s.tools.open])
	return out
}

// add puts a node on the canvas through the panel's own door and redraws.
func add(t *testing.T, s *state, typ string) string {
	t.Helper()
	s.flowAdd(typ)
	s.draw(buffer())
	return s.flow.sel
}

func TestTheWorkflowTabOpensWithNoDocumentAndDrawsItsCanvas(t *testing.T) {
	s, _ := flowOpen(t)
	if s.doc != nil {
		t.Fatal("a document appeared from nowhere")
	}
	cv := s.flowSurface()
	if b := cv.Bounds(); b.W < 200 || b.H < 200 {
		t.Fatalf("the canvas is %v", b)
	}
	if s.flowSurface() != cv {
		t.Error("the canvas is not kept")
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing is drawn")
	}
	// Every verb of the tab that needs nothing is on; the two that need a node
	// are off until one is selected.
	if !verbs["wfRun"].when(s) || verbs["wfRemove"].when(s) || verbs["wfFiles"].when(s) {
		t.Error("the verbs' rules are wrong on an empty canvas")
	}
	add(t, s, "SplitNode")
	if !verbs["wfRemove"].when(s) || verbs["wfFiles"].when(s) {
		t.Error("a selected step that is not an input takes no files")
	}
	add(t, s, "PDFInputNode")
	if !verbs["wfFiles"].when(s) {
		t.Error("a selected input takes files")
	}
}

func TestTheToolboxFindsBySearchAndAddsByClick(t *testing.T) {
	s, _ := flowOpen(t)
	tb := s.flow.toolbox
	all := len(s.flow.rows)
	if len(tb.Items) != all {
		t.Fatalf("%d items for %d rows", len(tb.Items), all)
	}
	for _, r := range s.flow.rows {
		if r.Legacy {
			t.Errorf("the old spelling %s is listed", r.Type)
		}
	}
	s.flow.search.Set("  SPLIT ")
	s.draw(buffer())
	rows := s.flow.rows
	if len(rows) == 0 || len(rows) >= all || len(tb.Items) != len(rows) {
		t.Fatalf("a search for split kept %d of %d (%d items)", len(rows), all, len(tb.Items))
	}
	for _, r := range rows {
		if !strings.Contains(strings.ToLower(r.Label+r.Type+string(r.Category)), "split") {
			t.Errorf("%s does not match", r.Type)
		}
	}
	// By category too.
	s.flow.search.Set("secure")
	if got := s.flow.rows; len(got) == 0 || got[0].Category != workflow.Secure {
		t.Errorf("a category search found %v", got)
	}
	s.flow.search.Set("zzzz-nothing")
	if len(s.flow.rows) != 0 || len(tb.Items) != 0 {
		t.Error("nonsense matched")
	}

	s.flow.search.Set("split")
	s.draw(buffer())
	b := tb.Bounds()
	press(s, b.X+20, b.Y+2)
	s.handleRelease(b.X+20, b.Y+2)
	if len(s.flow.wf.Nodes) != 1 || !strings.HasPrefix(s.note, "added ") {
		t.Fatalf("a click on a row gave %d nodes, note %q", len(s.flow.wf.Nodes), s.note)
	}
}

func TestAnUnsupportedRowIsMarkedSaysWhyAndAddsNothing(t *testing.T) {
	s, _ := flowOpen(t)
	s.flow.search.Set("docx")
	s.draw(buffer())
	tb := s.flow.toolbox
	if len(tb.Items) == 0 || !strings.HasSuffix(tb.Items[0], "(not available)") {
		t.Fatalf("the row reads %q", tb.Items)
	}
	b := tb.Bounds()
	press(s, b.X+20, b.Y+2)
	why := flowByType[s.flow.rows[0].Type].Reason
	if len(s.flow.wf.Nodes) != 0 || why == "" || !strings.Contains(s.note, why) {
		t.Errorf("%d nodes, note %q, reason %q", len(s.flow.wf.Nodes), s.note, why)
	}
}

func TestDeleteAndBackspaceRemoveTheSelectedStepAndNothingElse(t *testing.T) {
	for _, key := range []string{"Delete", "Backspace"} {
		s, _ := flowOpen(t)
		if s.handleKeyDown(key) {
			t.Errorf("%s with nothing selected was taken", key)
		}
		add(t, s, "SplitNode")
		if !s.handleKeyDown(key) || len(s.flow.wf.Nodes) != 0 || s.flow.sel != "" {
			t.Errorf("%s did not remove the selected step", key)
		}
		add(t, s, "SplitNode")
		s.ribbon.ActiveTab().Set(0)
		s.draw(buffer())
		if s.tools.open == groupWorkflow {
			t.Fatal("the tab did not close")
		}
		if s.handleKeyDown(key) || len(s.flow.wf.Nodes) != 1 {
			t.Errorf("%s on another tab removed a step", key)
		}
	}
}

func TestTypingInTheSearchBoxTakesTheKeysAndFiltersTheToolbox(t *testing.T) {
	s, _ := flowOpen(t)
	e := entryFor(t, s, "Find a step")
	b := e.Bounds()
	press(s, b.X+b.W/2, b.Y+b.H/2)
	if !s.editing() {
		t.Fatal("the press did not put the caret in the search box")
	}
	// A key that is typed belongs to the box, so Delete is not a delete of a step.
	add(t, s, "SplitNode")
	press(s, b.X+b.W/2, b.Y+b.H/2)
	s.handleKeyDown("Delete")
	if len(s.flow.wf.Nodes) != 1 {
		t.Error("a key typed in a box removed a step")
	}
	for _, c := range "rot" {
		if !s.handleChar(string(c)) {
			t.Fatal("a character was refused")
		}
	}
	if got := s.flow.search.Get(); got != "rot" {
		t.Fatalf("search is %q", got)
	}
	for _, r := range s.flow.rows {
		if !strings.Contains(strings.ToLower(r.Label+r.Type+string(r.Category)), "rot") {
			t.Errorf("%s is listed for rot", r.Type)
		}
	}
	// Leaving the tab lets go of the box.
	s.ribbon.ActiveTab().Set(0)
	s.draw(buffer())
	if s.editing() {
		t.Error("the caret stayed in a box of a tab that is gone")
	}
}

func TestEverySupportedTypeShowsItsSettingsAndTheyWriteToTheGraph(t *testing.T) {
	s, _ := flowOpen(t)
	for _, ty := range flowTypes {
		if ty.Reason != "" || ty.Legacy {
			continue
		}
		id := add(t, s, ty.Type)
		if id == "" || s.flow.index(id) < 0 {
			t.Fatalf("%s was not added", ty.Type)
		}
		if len(s.flow.typing) == 0 {
			t.Fatalf("%s: no boxes at all", ty.Type)
		}
		for _, c := range flowControls[ty.Type] {
			fieldOrTick := false
			switch c.Kind {
			case flowText, flowNumber, flowSecret:
				fieldOrTick = entryFor(t, s, c.Label) != nil
			case flowChoice:
				fieldOrTick = dropFor(t, s, c.Label) != nil
			case flowTick:
				fieldOrTick = ticks(s)[c.Label] != nil
			}
			if !fieldOrTick {
				t.Errorf("%s: no row for %s", ty.Type, c.Label)
			}
		}
	}
}

func TestATextAndANumberAreTypedAndANumberThatIsNotOneIsIgnored(t *testing.T) {
	s, _ := flowOpen(t)
	split := add(t, s, "SplitNode")
	entryFor(t, s, "Pages to keep").SetText("2-3")
	if got := s.flow.wf.Nodes[s.flow.index(split)].Controls["pages"]; got != "2-3" {
		t.Errorf("pages = %v", got)
	}
	rot := add(t, s, "RotateNode")
	e := entryFor(t, s, "Angle")
	e.SetText(" 180 ")
	n := s.flow.wf.Nodes[s.flow.index(rot)]
	if n.Controls["angle"] != 180.0 {
		t.Errorf("angle = %#v", n.Controls["angle"])
	}
	e.SetText("ninety")
	if s.flow.wf.Nodes[s.flow.index(rot)].Controls["angle"] != 180.0 {
		t.Error("a word replaced a number")
	}
	// The box shows what was last good when the panel is built again.
	s.flow.sel = split
	s.refresh()
	s.draw(buffer())
	if entryFor(t, s, "Pages to keep").Value() != "2-3" {
		t.Error("the setting was not shown again")
	}
}

func TestAChoiceAndATickAreSetFromTheirWidgets(t *testing.T) {
	s, _ := flowOpen(t)
	blank := add(t, s, "AddBlankPageNode")
	dropFor(t, s, "Where").Select(1)
	if got := s.flow.wf.Nodes[s.flow.index(blank)].Controls["blankPosition"]; got != "start" {
		t.Errorf("position = %v", got)
	}
	// A value the list does not know shows as the first.
	s.flow.setControl(blank, "blankPosition", "elsewhere")
	s.refresh()
	s.draw(buffer())
	if dropFor(t, s, "Where").Selected().Get() != 0 {
		t.Error("an unknown value did not fall back to the first")
	}

	san := add(t, s, "SanitizeNode")
	c := ticks(s)["Remove metadata"]
	if !c.Checked().Get() {
		t.Error("a flag starts on")
	}
	c.Checked().Set(false)
	if got := s.flow.wf.Nodes[s.flow.index(san)].Controls["removeMetadata"]; got != false {
		t.Errorf("flag = %v", got)
	}
}

func TestAPasswordBoxIsMaskedKeptInMemoryAndLetGoOfWithTheTab(t *testing.T) {
	s, h := flowOpen(t)
	in := add(t, s, "PDFInputNode")
	e := entryFor(t, s, "Password, if the file is locked")
	if e.Mask == 0 {
		t.Error("the password box shows what is typed")
	}
	e.SetText("hunter2")
	if s.flow.secrets[in]["password"] != "hunter2" {
		t.Fatal("the password was not kept for the run")
	}
	if got := s.flow.wf.Nodes[0].Controls; got["password"] != nil {
		t.Errorf("the password reached the graph: %v", got)
	}
	// It shows again, masked, when the panel is rebuilt.
	s.refresh()
	s.draw(buffer())
	if entryFor(t, s, "Password, if the file is locked").Value() != "hunter2" {
		t.Error("the typed password was forgotten by a redraw")
	}
	s.flow.name.Set("mine")
	pressVerb(t, s, "wfKeep")
	pressVerb(t, s, "wfExport")
	if strings.Contains(h.kept, "hunter2") || bytes.Contains(h.saved, []byte("hunter2")) || strings.Contains(s.note, "hunter2") {
		t.Error("the password is in a template, a file or a note")
	}
	// Leaving the tab lets go of it.
	s.ribbon.ActiveTab().Set(0)
	s.draw(buffer())
	if len(s.flow.secrets) != 0 {
		t.Error("the passwords outlived the tab")
	}
}

func TestRunItDownloadsOnePDFAndMarksEveryStep(t *testing.T) {
	s, h := flowOpen(t)
	pressVerb(t, s, "wfRun")
	if h.savedAll != 0 || s.note == "" {
		t.Errorf("an empty workflow saved %d files, note %q", h.savedAll, s.note)
	}
	in := add(t, s, "PDFInputNode")
	rot := add(t, s, "RotateNode")
	dl := add(t, s, "DownloadNode")
	if err := s.flow.connect(in, "pdf", rot, "pdf"); err != nil {
		t.Fatal(err)
	}
	if err := s.flow.connect(rot, "pdf", dl, "pdf"); err != nil {
		t.Fatal(err)
	}
	// Choose the file, through the verb, on the input step.
	s.flow.sel = in
	s.refresh()
	h.name, h.file = "a.pdf", samplePDF(t, 2)
	pressVerb(t, s, "wfFiles")
	if len(s.flow.inputs[in]) != 1 || !strings.Contains(s.note, "1 file") {
		t.Fatalf("inputs %v note %q", s.flow.inputs, s.note)
	}
	pressVerb(t, s, "wfRun")
	if h.as != "workflow.pdf" || !bytes.HasPrefix(h.saved, []byte("%PDF")) || !strings.Contains(s.note, "workflow.pdf") {
		t.Errorf("saved %q (%d bytes), note %q", h.as, len(h.saved), s.note)
	}
	if s.flow.status[rot] != workflow.Completed || flowSay(rot, s.flow) != "done" {
		t.Errorf("status %v", s.flow.status)
	}
	// Two files for one input.
	h.many = []chosen{{name: "a.pdf", data: samplePDF(t, 1)}, {name: "b.pdf", data: samplePDF(t, 1)}}
	s.flow.sel = in
	s.refresh()
	pressVerb(t, s, "wfFiles")
	if !strings.Contains(s.note, "2 files") || flowSay(in, s.flow) != "done" {
		t.Errorf("note %q", s.note)
	}
	s.flow.status = nil
	if flowSay(in, s.flow) != "2 files" || flowSay(rot, s.flow) != "" {
		t.Errorf("says %q and %q", flowSay(in, s.flow), flowSay(rot, s.flow))
	}
}

func TestAFailedRunShowsTheMessageAndMarksTheNode(t *testing.T) {
	s, h := flowOpen(t)
	in := add(t, s, "PDFInputNode")
	split := add(t, s, "SplitNode")
	dl := add(t, s, "DownloadNode")
	_ = s.flow.connect(in, "pdf", split, "pdf")
	_ = s.flow.connect(split, "pdf", dl, "pdf")
	s.flow.setControl(split, "pages", "99")
	s.flow.inputs[in] = []workflow.File{{Name: "a.pdf", Data: samplePDF(t, 2)}}
	pressVerb(t, s, "wfRun")
	if h.savedAll != 0 || s.flow.failed != split || s.note == "" || flowSay(split, s.flow) != "failed" {
		t.Errorf("saved %d, failed %q, note %q", h.savedAll, s.flow.failed, s.note)
	}
	// The canvas names the node that stopped the run, and the ones before it.
	if n, _ := s.flow.graph.Node(split); !strings.HasSuffix(n.Label, "failed") {
		t.Errorf("the failed node reads %q", n.Label)
	}
	if n, _ := s.flow.graph.Node(in); !strings.HasSuffix(n.Label, "done") {
		t.Errorf("the node before it reads %q", n.Label)
	}
	s.draw(buffer())
}

// lateHost answers the file picker when it is told to, as the browser does:
// after the person has been somewhere else.
type lateHost struct {
	*fakeHost
	done func([]chosen)
}

func (l *lateHost) OpenMany(done func([]chosen)) { l.done = done }

func TestFilesChosenAfterTheStepIsGoneOrNothingChosenAreIgnored(t *testing.T) {
	l := &lateHost{fakeHost: &fakeHost{}}
	s := newState(surfaceW, surfaceH, l)
	openGroup(t, s, groupWorkflow)
	in := add(t, s, "PDFInputNode")
	pressVerb(t, s, "wfFiles")
	l.done(nil)
	if len(s.flow.inputs) != 0 {
		t.Error("an empty choice set files")
	}
	pressVerb(t, s, "wfFiles")
	s.flow.remove(in)
	l.done([]chosen{{name: "a.pdf", data: samplePDF(t, 1)}})
	if len(s.flow.inputs) != 0 {
		t.Error("files were given to a step that is gone")
	}
}

func TestKeepLoadAndForgetOnTheTab(t *testing.T) {
	s, h := flowOpen(t)
	pressVerb(t, s, "wfLoad")
	if !strings.Contains(s.note, "nothing is kept") {
		t.Errorf("load with none: %q", s.note)
	}
	pressVerb(t, s, "wfForget")
	if !strings.Contains(s.note, "nothing is kept") {
		t.Errorf("forget with none: %q", s.note)
	}
	pressVerb(t, s, "wfKeep")
	if !strings.Contains(s.note, "name") || h.kept != "" {
		t.Errorf("keep without a name: %q, stored %q", s.note, h.kept)
	}

	add(t, s, "SplitNode")
	s.flow.name.Set(" first ")
	pressVerb(t, s, "wfKeep")
	if !strings.Contains(s.note, "kept first") {
		t.Fatalf("note %q", s.note)
	}
	s.draw(buffer())
	if got := dropFor(t, s, "Kept workflows").Current(); got != "first" {
		t.Errorf("the list shows %q", got)
	}

	pressVerb(t, s, "wfClear")
	if len(s.flow.wf.Nodes) != 0 || s.note != "cleared" {
		t.Errorf("clear left %d nodes", len(s.flow.wf.Nodes))
	}
	s.flow.name.Set("")
	pressVerb(t, s, "wfLoad")
	if len(s.flow.wf.Nodes) != 1 || s.flow.name.Get() != "first" || !strings.HasPrefix(s.note, "opened first") {
		t.Errorf("load gave %d nodes, name %q, note %q", len(s.flow.wf.Nodes), s.flow.name.Get(), s.note)
	}

	// A stored workflow that is damaged is refused with its reason.
	h.kept = `{"first":{"nodes":1}}`
	pressVerb(t, s, "wfLoad")
	if strings.HasPrefix(s.note, "opened") {
		t.Errorf("a damaged template was opened: %q", s.note)
	}
	h.kept = `{"first":{}}`
	pressVerb(t, s, "wfForget")
	if !strings.HasPrefix(s.note, "forgot first") || s.flow.templateNames(h) != nil && len(s.flow.templateNames(h)) != 0 {
		t.Errorf("forget: %q, kept %q", s.note, h.kept)
	}
}

func TestAStaleListPositionIsNotATemplate(t *testing.T) {
	s, h := flowOpen(t)
	h.kept = `{"a":{}}`
	s.flow.saved.Set(5)
	if _, ok := s.kept(); ok {
		t.Error("a position past the list was a template")
	}
	s.flow.saved.Set(-1)
	if _, ok := s.kept(); ok {
		t.Error("a negative position was a template")
	}
	// Names are shown even when the saved position is stale.
	s.flow.saved.Set(5)
	s.refresh()
	s.draw(buffer())
	if got := dropFor(t, s, "Kept workflows").Current(); got != "a" {
		t.Errorf("the list shows %q", got)
	}
	s.flow.saved.Set(0)
	// forget of a name that vanished between the list and the press.
	s.flow.forget(h, "a")
	s.flow.forget(h, "a") // already forgotten: nothing to do
	if len(s.flow.templateNames(h)) != 0 {
		t.Error("the template is still kept")
	}
}

func TestExportWritesBentoPDFsFormatAndImportReadsIt(t *testing.T) {
	s, h := flowOpen(t)
	h.name, h.file = "bento.json", []byte(bentoFile)
	pressVerb(t, s, "wfImport")
	if len(s.flow.wf.Nodes) != 4 || !strings.HasPrefix(s.note, "imported bento.json") {
		t.Fatalf("%d nodes, note %q", len(s.flow.wf.Nodes), s.note)
	}
	pressVerb(t, s, "wfExport")
	if h.as != "workflow.json" || !strings.Contains(s.note, "passwords are not in it") {
		t.Fatalf("saved %q, note %q", h.as, s.note)
	}
	g := newFlow()
	if err := g.load(h.saved); err != nil || !reflect.DeepEqual(g.wf, s.flow.wf) {
		t.Errorf("the export is not what was imported: %v", err)
	}
	// A file that is not a workflow is refused, naming the file, and the graph stays.
	h.name, h.file = "photo.json", []byte(`{"nodes":[]}`)
	pressVerb(t, s, "wfImport")
	if !strings.Contains(s.note, "photo.json is not a workflow") || len(s.flow.wf.Nodes) != 4 {
		t.Errorf("note %q, %d nodes", s.note, len(s.flow.wf.Nodes))
	}
	// A password in the file is blanked and the page says so.
	h.name, h.file = "p.json", []byte(`{"version":1,"nodes":[{"id":"a","type":"PDFInputNode","position":{"x":0,"y":0},"controls":{"password":"x"}}],"connections":[]}`)
	pressVerb(t, s, "wfImport")
	if !strings.Contains(s.note, "passwords are never kept") {
		t.Errorf("note %q", s.note)
	}
	// Choosing nothing changes nothing.
	h.file = nil
	pressVerb(t, s, "wfImport")
}

func TestRemoveAndClearOnTheTab(t *testing.T) {
	s, _ := flowOpen(t)
	add(t, s, "SplitNode")
	add(t, s, "MergeNode")
	pressVerb(t, s, "wfRemove")
	if len(s.flow.wf.Nodes) != 1 || s.flow.sel != "" {
		t.Errorf("remove left %d", len(s.flow.wf.Nodes))
	}
	s.flow.graph.View.Set(toolkit.NodeGraphViewport{Zoom: 2, PanX: 5})
	pressVerb(t, s, "wfClear")
	if len(s.flow.wf.Nodes) != 0 || len(s.flow.graph.Nodes()) != 0 || s.flow.graph.View.Get().Zoom != 1 {
		t.Error("clear did not reset the canvas")
	}
}

// find scans the canvas for the first point the widget itself calls what is
// asked: the test has no idea where the widget puts anything.
func find(t *testing.T, s *state, want func(toolkit.NodeGraphHit) bool) (int, int) {
	t.Helper()
	g := s.flowSurface()
	b := g.Bounds()
	for y := b.Y; y < b.Y+b.H; y += 2 {
		for x := b.X; x < b.X+b.W; x += 2 {
			if want(g.Hit(x, y)) {
				return x, y
			}
		}
	}
	t.Fatal("the canvas has no such point")
	return 0, 0
}

func onNode(id string) func(toolkit.NodeGraphHit) bool {
	return func(h toolkit.NodeGraphHit) bool { return h.Kind == toolkit.NodeGraphHitNode && h.Node == id }
}

func onPort(id, port string, out bool) func(toolkit.NodeGraphHit) bool {
	return func(h toolkit.NodeGraphHit) bool {
		return h.Kind == toolkit.NodeGraphHitPort && h.Node == id && h.Port == portID(id, port) && h.Output == out
	}
}

func onNothing(h toolkit.NodeGraphHit) bool { return h.Kind == toolkit.NodeGraphHitNone }
func onAnEdge(h toolkit.NodeGraphHit) bool  { return h.Kind == toolkit.NodeGraphHitEdge }

// drag presses at one place, moves to another and lets go.
func drag(s *state, ax, ay, bx, by int) {
	s.handleClick(ax, ay)
	s.handleMove((ax+bx)/2, (ay+by)/2)
	s.handleMove(bx, by)
	s.handleRelease(bx, by)
	s.draw(buffer())
}

// key is a key pressed while the canvas has the focus.
func key(s *state, code string) {
	s.flowSurface().OnEvent(toolkit.Event{Kind: toolkit.EventKeyDown, Code: code})
}

func TestANodeIsSelectedByAPressAndMovedByADrag(t *testing.T) {
	s, _ := flowOpen(t)
	a := add(t, s, "SplitNode")
	b := add(t, s, "MergeNode")
	s.flow.sel = ""
	s.flow.mirror()
	s.draw(buffer())

	x, y := find(t, s, onNode(b))
	drag(s, x, y, x, y) // a press and a release
	if s.flow.sel != b {
		t.Errorf("selected %q, pressed %q", s.flow.sel, b)
	}
	was := s.flow.wf.Nodes[s.flow.index(b)].Position
	other := s.flow.wf.Nodes[s.flow.index(a)].Position
	drag(s, x, y, x+60, y+30)
	n := s.flow.wf.Nodes[s.flow.index(b)]
	if n.Position.X != was.X+60 || n.Position.Y != was.Y+30 {
		t.Errorf("the node is at %v after a drag of 60,30 from %v", n.Position, was)
	}
	if s.flow.wf.Nodes[s.flow.index(a)].Position != other {
		t.Error("the other node moved")
	}
	if got, _ := s.flow.graph.Node(b); got.X != n.Position.X || got.Y != n.Position.Y {
		t.Error("the canvas and the workflow disagree about where the node is")
	}
	if s.flow.sel != b {
		t.Error("the selection did not survive the drag")
	}
}

func TestTheEmptyPageIsDraggedToPanAndAPressOnItDeselects(t *testing.T) {
	s, _ := flowOpen(t)
	add(t, s, "SplitNode")
	if s.flow.sel == "" {
		t.Fatal("not selected")
	}
	x, y := find(t, s, onNothing)
	drag(s, x, y, x+40, y+30)
	if v := s.flow.graph.View.Get(); v.PanX != 40 || v.PanY != 30 || s.flow.sel != "" {
		t.Errorf("view %+v selected %q", v, s.flow.sel)
	}
}

func TestTheWheelPansAndControlWheelZoomsTheCanvas(t *testing.T) {
	s, _ := flowOpen(t)
	cv := s.flowSurface()
	cv.OnEvent(toolkit.Event{Kind: toolkit.EventScroll, DeltaX: 2, Delta: 3})
	if v := s.flow.graph.View.Get(); v.PanX >= 0 || v.PanY >= 0 {
		t.Errorf("the wheel gave %+v", v)
	}
	cv.OnEvent(toolkit.Event{Kind: toolkit.EventScroll, Delta: -2, Ctrl: true})
	if v := s.flow.graph.View.Get(); v.Zoom <= 1 {
		t.Errorf("control and the wheel gave %+v", v)
	}
	key(s, "0")
	if v := s.flow.graph.View.Get(); v.Zoom != 1 || v.PanX != 0 {
		t.Errorf("reset gave %+v", v)
	}
}

// ready is a graph of an input and a split on the canvas, side by side and
// clear of each other, with the canvas drawn.
func ready(t *testing.T) (*state, string, string) {
	t.Helper()
	return readyOn(t, &fakeHost{})
}

func readyOn(t *testing.T, h *fakeHost) (*state, string, string) {
	t.Helper()
	s := newState(surfaceW, surfaceH, h)
	openGroup(t, s, groupWorkflow)
	in := add(t, s, "PDFInputNode")
	split := add(t, s, "SplitNode")
	s.flow.wf.Nodes[0].Position = workflow.Position{X: 20, Y: 20}
	s.flow.wf.Nodes[1].Position = workflow.Position{X: 300, Y: 20}
	s.flow.sel = ""
	s.flow.mirror()
	s.draw(buffer())
	return s, in, split
}

// wire drags from one node's output to another's input.
func wire(t *testing.T, s *state, from, to string) {
	t.Helper()
	ox, oy := find(t, s, onPort(from, "pdf", true))
	ix, iy := find(t, s, onPort(to, "pdf", false))
	drag(s, ox, oy, ix, iy)
}

func TestAWireIsDrawnFromAnOutputSocketToAnInputSocket(t *testing.T) {
	s, in, split := ready(t)
	wire(t, s, in, split)
	if len(s.flow.wf.Connections) != 1 || len(s.flow.graph.Edges()) != 1 {
		t.Fatalf("%d connections after the drag; note %q", len(s.flow.wf.Connections), s.note)
	}
	c := s.flow.wf.Connections[0]
	if c.Source != in || c.Target != split || c.SourceOutput != "pdf" || c.TargetInput != "pdf" || c.ID == "" {
		t.Errorf("joined %+v", c)
	}
	// What the canvas made is what a run and an export see.
	if issues := workflow.Check(&s.flow.wf); len(issues) == 0 {
		t.Log("the graph checks clean")
	}
}

func TestAWireThatOpsRefusesIsRefusedAtTheSocketWithItsReason(t *testing.T) {
	s, in, split := ready(t)
	other := add(t, s, "PDFInputNode")
	s.flow.wf.Nodes[s.flow.index(other)].Position = workflow.Position{X: 20, Y: 200}
	s.flow.sel = ""
	s.flow.mirror()
	s.draw(buffer())
	wire(t, s, in, split)
	// An output into a node that already has its one input is what ops refuses,
	// with its own sentence.
	wire(t, s, other, split)
	if len(s.flow.wf.Connections) != 1 {
		t.Fatalf("a second wire into a single socket was made: %v", s.flow.wf.Connections)
	}
	if s.note == "" || strings.HasPrefix(s.note, "added") || s.flow.why == nil || !strings.Contains(s.note, s.flow.why.Error()) {
		t.Errorf("no reason was given: %q", s.note)
	}
	// The same two again, and a step into itself.
	wire(t, s, in, split)
	if !strings.Contains(s.note, "already joined") {
		t.Errorf("a repeat said %q", s.note)
	}
	wire(t, s, split, split)
	if !strings.Contains(s.note, "cannot feed itself") {
		t.Errorf("a loop said %q", s.note)
	}
	if got := s.flow.reason(toolkit.ErrNodeGraphUnknown); got != toolkit.ErrNodeGraphUnknown {
		t.Errorf("an error the canvas gave for another reason was changed to %v", got)
	}
}

func TestAWireIsSelectedByAPressAndCutByDelete(t *testing.T) {
	s, in, split := ready(t)
	wire(t, s, in, split)
	x, y := find(t, s, onAnEdge)
	drag(s, x, y, x, y)
	if got := s.flow.graph.Selected.Get(); !strings.HasPrefix(got, "edge:") || s.flow.sel != "" {
		t.Fatalf("selected %q (step %q)", got, s.flow.sel)
	}
	key(s, "Delete")
	if len(s.flow.wf.Connections) != 0 || len(s.flow.graph.Edges()) != 0 {
		t.Errorf("the wire was not cut: %v", s.flow.wf.Connections)
	}
}

func TestAStepSelectedOnTheCanvasIsRemovedWithItsWiresByDelete(t *testing.T) {
	s, in, split := ready(t)
	wire(t, s, in, split)
	x, y := find(t, s, onNode(split))
	drag(s, x, y, x, y)
	if s.flow.sel != split {
		t.Fatalf("selected %q", s.flow.sel)
	}
	key(s, "Delete")
	if len(s.flow.wf.Nodes) != 1 || len(s.flow.wf.Connections) != 0 || s.flow.sel != "" || len(s.flow.graph.Nodes()) != 1 {
		t.Errorf("%d nodes, %d wires, selected %q", len(s.flow.wf.Nodes), len(s.flow.wf.Connections), s.flow.sel)
	}
}

func TestACanvasDrawsInBothThemesAndNamesWhatHappenedToEachStep(t *testing.T) {
	for _, dark := range []bool{false, true} {
		s, in, split := readyOn(t, &fakeHost{sysDark: dark})
		wire(t, s, in, split)
		s.flow.status = map[string]workflow.Status{in: workflow.Completed, split: workflow.Failed}
		s.flow.failed = split
		s.flow.sel = in
		s.flow.mirror()
		// A wire being drawn follows the pointer.
		ax, ay := find(t, s, onPort(in, "pdf", true))
		s.handleClick(ax, ay)
		s.handleMove(ax+30, ay+50)
		buf := buffer()
		s.draw(buf)
		if inked(buf, s.theme.Background) == 0 {
			t.Error("nothing drawn")
		}
		s.handleRelease(ax, ay)
		if n, _ := s.flow.graph.Node(split); !strings.HasSuffix(n.Label, "failed") {
			t.Errorf("the failed step reads %q", n.Label)
		}
	}
	if flowCount(1, "file") != "1 file" || flowCount(0, "file") != "0 files" {
		t.Error("flowCount")
	}
}

func TestAWorkflowWithAWireTheCanvasCannotHoldStillLoads(t *testing.T) {
	s, _ := flowOpen(t)
	// A socket the type does not have: the canvas leaves the wire out, the
	// workflow keeps it, and ops says what is wrong when it runs.
	b := []byte(`{"version":1,"nodes":[{"id":"a","type":"PDFInputNode","position":{"x":0,"y":0},"controls":{}},` +
		`{"id":"b","type":"SplitNode","position":{"x":300,"y":0},"controls":{}}],` +
		`"connections":[{"id":"c","source":"a","sourceOutput":"nope","target":"b","targetInput":"pdf"}]}`)
	if err := s.flow.load(b); err != nil {
		t.Fatal(err)
	}
	if len(s.flow.wf.Connections) != 1 || len(s.flow.graph.Edges()) != 0 {
		t.Errorf("%d wires in the workflow, %d on the canvas", len(s.flow.wf.Connections), len(s.flow.graph.Edges()))
	}
}

func TestANodeIsNamedAsUnavailableWhenItsTypeCannotRunHere(t *testing.T) {
	s, _ := flowOpen(t)
	s.flow.wf.Nodes = append(s.flow.wf.Nodes,
		workflow.Node{ID: "o", Type: "PdfToDocxNode", Position: workflow.Position{X: 30, Y: 30}, Controls: map[string]any{}},
		workflow.Node{ID: "m", Type: "MysteryNode", Position: workflow.Position{X: 30, Y: 130}, Controls: map[string]any{}})
	s.flow.sel = "o"
	s.flow.mirror()
	s.refresh()
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing drawn")
	}
	if n, _ := s.flow.graph.Node("o"); !strings.HasSuffix(n.Label, "not available") {
		t.Errorf("the node reads %q", n.Label)
	}
	// The settings of a type with a note of what is not used, and of one unknown.
	for _, id := range []string{"o", "m"} {
		s.flow.sel = id
		s.refresh()
		s.draw(buffer())
	}
	for _, ty := range flowTypes {
		if len(ty.Ignored) > 0 && ty.Reason == "" {
			s.flow.wf.Nodes = append(s.flow.wf.Nodes, workflow.Node{ID: "ig", Type: ty.Type, Controls: map[string]any{}})
			s.flow.sel = "ig"
			s.refresh()
			s.draw(buffer())
			break
		}
	}
}
