// The Workflow tab's panel and its verbs: what is typed, what is pressed, and
// what each of them asks flow.go to do.

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdfkit/ops/workflow"
	"github.com/go-widgets/mvvm"
	"github.com/go-widgets/mvvm/tkbind"
	"github.com/go-widgets/toolkit"
)

// flowSurface is the canvas, toolkit's node graph over the flow's model, made the
// first time it is asked for and kept. Everything it does to the graph arrives
// through flowChanged and flowPicked.
func (s *state) flowSurface() *toolkit.NodeGraph {
	f := s.flow
	if f.canvas == nil {
		g := toolkit.NewNodeGraph(f.graph)
		g.OnReject = func(err error) { s.fail(f.reason(err).Error()) }
		f.graph.Subscribe(s.flowChanged)
		f.graph.Selected.Subscribe(s.flowPicked)
		f.canvas = g
	}
	return f.canvas
}

// flowChanged carries what was done on the canvas into the workflow. The canvas
// only lets an edit through that flow.compatible has agreed to, so the workflow
// takes it as it comes.
func (s *state) flowChanged(ch toolkit.NodeGraphChange) {
	f := s.flow
	if f.syncing {
		return
	}
	switch ch.Kind {
	case toolkit.NodeMoved:
		n, _ := f.graph.Node(ch.ID)
		f.wf.Nodes[f.index(ch.ID)].Position = workflow.Position{X: n.X, Y: n.Y}
	case toolkit.EdgeAdded:
		e, _ := f.graph.Edge(ch.ID)
		_, out := splitPort(e.FromPort)
		_, in := splitPort(e.ToPort)
		f.wf.Connections = append(f.wf.Connections, workflow.Connection{ID: e.ID,
			Source: e.FromNode, SourceOutput: out, Target: e.ToNode, TargetInput: in})
	case toolkit.EdgeRemoved:
		f.disconnect(ch.ID)
	case toolkit.NodeRemoved:
		f.drop(ch.ID)
	}
	s.refresh()
}

// flowPicked is the canvas selecting a node, or an edge, or nothing.
func (s *state) flowPicked(v string) {
	if s.flow.syncing {
		return
	}
	id, _ := strings.CutPrefix(v, "node:")
	if strings.HasPrefix(v, "edge:") {
		id = ""
	}
	s.flowSelect(id)
}

// flowSay is the line beside a node's name: how it ended the last run, or what it
// holds.
func flowSay(id string, f *flow) string {
	switch f.status[id] {
	case workflow.Completed:
		return "done"
	case workflow.Failed:
		return "failed"
	}
	if n := len(f.inputs[id]); n > 0 {
		return flowCount(n, "file")
	}
	return ""
}

func flowCount(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// toolboxRows is how many rows of the toolbox the panel shows at once.
const toolboxRows = 6

// flowCellW and flowCellH are the grid, in graph units, that new nodes are put on.
const (
	flowCellW = 160
	flowCellH = 90
)

// flowEntry is a named box to type in, kept in the flow's own list of boxes so
// that the tab being left takes the focus out of them.
func (s *state) flowEntry(label, hint string, to *mvvm.Observable[string], mask bool) toolkit.Widget {
	e := toolkit.NewEntry(to.Get())
	e.Placeholder = hint
	if mask {
		e.Mask = '•'
	}
	tkbind.BindEntry(to, e, s.repaint)
	s.flow.typing = append(s.flow.typing, e)
	return toolkit.NewFormField(label, e)
}

// flowGroup is the panel: find a node type and add it, name and keep a graph,
// and set the node that is selected.
func (s *state) flowGroup() *column {
	f := s.flow
	f.typing = nil
	if f.toolbox == nil {
		f.toolbox = toolkit.NewListBox(nil)
		f.toolbox.OnActivate = func(i int) { s.flowAdd(f.rows[i].Type) }
		f.refilter()
	}
	box := newColumn()
	box.add(s.flowEntry("Find a step", "split, rotate, encrypt…", f.search, false), labelledH())
	box.add(f.toolbox, toolboxRows*bareH())

	box.add(s.flowEntry("Name this workflow", "to keep it here", f.name, false), labelledH())
	names := f.templateNames(s.host)
	if len(names) == 0 {
		names = []string{"(none saved)"}
	}
	d := toolkit.NewDropDown(names, min(f.saved.Get(), len(names)-1))
	tkbind.BindChoice(f.saved, d, s.repaint)
	box.add(toolkit.NewFormField("Kept workflows", d), labelledH())

	if i := f.index(f.sel); i >= 0 {
		s.flowSettings(box, f.wf.Nodes[i])
	} else {
		box.add(toolkit.NewLabel("Click a step to set it."), bareH())
	}
	return box
}

// flowSettings adds the rows of the selected node, one for each of its controls.
func (s *state) flowSettings(box *column, n workflow.Node) {
	f := s.flow
	t := typeOf(n.Type)
	box.add(toolkit.NewLabel(t.Label), bareH())
	if len(t.Ignored) > 0 {
		box.add(toolkit.NewLabel("not used here: "+strings.Join(t.Ignored, ", ")), bareH())
	}
	for _, c := range flowControls[n.Type] {
		switch c.Kind {
		case flowText, flowNumber:
			obs := mvvm.NewObservable(flowShow(n.Controls[c.Key]))
			obs.Subscribe(func(v string) { s.flowType(n.ID, c, v) })
			box.add(s.flowEntry(c.Label, c.Hint, obs, false), labelledH())
		case flowSecret:
			obs := mvvm.NewObservable(f.secrets[n.ID][c.Key])
			obs.Subscribe(func(v string) { f.setSecret(n.ID, c.Key, v) })
			box.add(s.flowEntry(c.Label, "kept in this page only", obs, true), labelledH())
		case flowChoice:
			at := max(0, indexOf(c.Options, flowShow(n.Controls[c.Key])))
			obs := mvvm.NewObservable(at)
			obs.Subscribe(func(i int) { f.setControl(n.ID, c.Key, c.Options[i]) })
			d := toolkit.NewDropDown(c.Options, at)
			tkbind.BindChoice(obs, d, s.repaint)
			box.add(toolkit.NewFormField(c.Label, d), labelledH())
		case flowTick:
			obs := mvvm.NewObservable(flowTrue(n.Controls[c.Key]))
			obs.Subscribe(func(on bool) { f.setControl(n.ID, c.Key, on) })
			box.add(s.tickRow(c.Label, obs), bareH())
		}
	}
}

func indexOf(options []string, v string) int {
	for i, o := range options {
		if o == v {
			return i
		}
	}
	return -1
}

// flowShow is a control's value as it is typed: a string as it is, a number
// without a trailing ".0", nothing as empty.
func flowShow(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// flowTrue reads a flag the way ops does: a bool, or the word. Anything else,
// and a flag nobody set, is on, which is every flag's default here.
func flowTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != "false"
	}
	return true
}

// flowType is a box being typed in. A number that is not one is left as it was:
// the box shows what was typed, the graph keeps the last good value.
func (s *state) flowType(id string, c flowControl, v string) {
	if c.Kind == flowNumber {
		x, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return
		}
		s.flow.setControl(id, c.Key, x)
		return
	}
	s.flow.setControl(id, c.Key, v)
}

// flowSelect selects a node, or none, and redraws the panel only if it changed.
func (s *state) flowSelect(id string) {
	if s.flow.sel != id {
		s.flow.sel = id
		s.refresh()
	}
}

// flowAdd puts a node of a type on the canvas, or says why not.
func (s *state) flowAdd(typ string) {
	x, y := s.flow.freeSpot(flowCellW, flowCellH)
	if err := s.flow.add(typ, x, y); err != nil {
		s.fail(err.Error())
		return
	}
	s.note = "added " + typeOf(typ).Label
	s.refresh()
}

// flowDelete is the Delete and Backspace keys: they remove the selected node,
// and are anybody else's when there is none or the tab is not this one.
func (s *state) flowDelete() bool {
	if s.tools.open != groupWorkflow || s.flow.sel == "" {
		return false
	}
	s.flowRemove()
	return true
}

// The verbs of the tab.

func (s *state) flowAnytime() bool { return true }
func (s *state) flowHasNode() bool { return s.flow.index(s.flow.sel) >= 0 }
func (s *state) flowTakesFiles() bool {
	i := s.flow.index(s.flow.sel)
	return i >= 0 && typeOf(s.flow.wf.Nodes[i].Type).Category == workflow.Input
}

// flowRun runs the graph and downloads what comes out of it.
func (s *state) flowRun() {
	name, data, err := s.flow.run()
	if err != nil {
		s.fail(err.Error())
		return
	}
	s.host.Save(name, data)
	s.note = "ran the workflow: " + name
	s.refresh()
}

// flowFiles chooses the PDFs the selected input node starts from.
func (s *state) flowFiles() {
	id := s.flow.sel
	s.host.OpenMany(func(files []chosen) {
		if len(files) == 0 || s.flow.index(id) < 0 {
			return
		}
		in := make([]workflow.File, len(files))
		for i, c := range files {
			in[i] = workflow.File{Name: c.name, Data: c.data}
		}
		s.flow.inputs[id] = in
		s.flow.mirror()
		s.note = flowCount(len(in), "file") + " for this step"
		s.refresh()
	})
}

// flowKeep saves the graph under the name typed.
func (s *state) flowKeep() {
	if err := s.flow.store(s.host, s.flow.name.Get()); err != nil {
		s.fail(err.Error())
		return
	}
	s.note = "kept " + strings.TrimSpace(s.flow.name.Get())
	s.refresh()
}

// kept is the saved workflow the list is on.
func (s *state) kept() (string, bool) {
	names := s.flow.templateNames(s.host)
	i := s.flow.saved.Get()
	if i < 0 || i >= len(names) {
		return "", false
	}
	return names[i], true
}

// flowLoad opens the saved workflow the list is on.
func (s *state) flowLoad() {
	name, ok := s.kept()
	if !ok {
		s.fail("nothing is kept yet — name this workflow and keep it first")
		return
	}
	if err := s.flow.fetch(s.host, name); err != nil {
		s.fail(err.Error())
		return
	}
	s.flow.name.Set(name)
	s.note = "opened " + name + blankedNote(&s.flow.wf)
	s.refresh()
}

// flowForget deletes the saved workflow the list is on.
func (s *state) flowForget() {
	name, ok := s.kept()
	if !ok {
		s.fail("nothing is kept yet")
		return
	}
	s.flow.forget(s.host, name)
	s.note = "forgot " + name
	s.refresh()
}

// blankedNote says that passwords were left out, which they always are.
func blankedNote(w *workflow.Workflow) string {
	if len(w.Blanked) == 0 {
		return ""
	}
	return " — passwords are never kept; type them again"
}

// flowExport downloads the graph as BentoPDF's own .json.
func (s *state) flowExport() {
	b, _ := s.flow.wf.Marshal() // plain values only, which cannot fail
	s.host.Save("workflow.json", b)
	s.note = "exported workflow.json — passwords are not in it"
	s.refresh()
}

// flowImport reads a .json from BentoPDF or from here.
func (s *state) flowImport() {
	s.host.Open(func(name string, data []byte) {
		if err := s.flow.load(data); err != nil {
			s.fail(name + " is not a workflow: " + err.Error())
			return
		}
		s.note = "imported " + name + blankedNote(&s.flow.wf)
		s.refresh()
	})
}

// flowRemove takes the selected node off the canvas.
func (s *state) flowRemove() {
	s.flow.remove(s.flow.sel)
	s.refresh()
}

// flowClear empties the canvas.
func (s *state) flowClear() {
	s.flow.reset()
	s.note = "cleared"
	s.refresh()
}
