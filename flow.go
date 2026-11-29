// The Workflow tab's model: BentoPDF's PDF Workflow Builder, as a graph of
// nodes the workbench draws and ops runs.
//
// ⛔ THERE IS ONE ENGINE, and it is ops/workflow. This file holds a
// workflow.Workflow and asks that package every question that is a question
// about workflows: whether two sockets may be joined (workflow.Check), whether
// a file is acceptable (workflow.Parse, with its caps), what a node does
// (workflow.Run), how it is written out (Workflow.Marshal) and what BentoPDF
// node types exist (workflow.Mapping). What is left here is what ops cannot
// know: where a box is drawn, which control is a text box and which a list, and
// where a reader's templates are kept.
//
// ⛔ A PASSWORD IS NEVER A CONTROL HERE. ops reads secrets from Options, not from
// the file, and Marshal blanks any control that looks like one; this model goes
// one step further and never puts one in Controls at all. It lives in
// flow.secrets, in memory, for the life of the page, and reaches no export, no
// template, no status line and no error.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/go-images/ocr/lstm"
	"github.com/go-pdfkit/ops/workflow"
	"github.com/go-widgets/mvvm"
	"github.com/go-widgets/toolkit"
)

// What a run may use, in the browser's own memory.
const (
	flowMaxPages = 2000
	flowMaxBytes = 128 << 20
)

// flowKind is what sort of box a control is edited in.
type flowKind int

const (
	flowText   flowKind = iota // a line of text, or a page range
	flowNumber                 // a number typed in a box
	flowChoice                 // one of a few words
	flowTick                   // yes or no
	flowSecret                 // a password: masked, kept in memory only
)

// flowControl is one setting of a node: its name in the file, how it is asked
// for, and the value it starts with.
type flowControl struct {
	Key, Label, Hint string
	Kind             flowKind
	Options          []string
	Def              any
}

func txt(key, label, def string) flowControl {
	return flowControl{Key: key, Label: label, Hint: def, Kind: flowText, Def: def}
}
func num(key, label, hint string, def float64) flowControl {
	return flowControl{Key: key, Label: label, Hint: hint, Kind: flowNumber, Def: def}
}
func pick(key, label, def string, options ...string) flowControl {
	return flowControl{Key: key, Label: label, Kind: flowChoice, Options: options, Def: def}
}
func tick(key, label string) flowControl {
	return flowControl{Key: key, Label: label, Kind: flowTick, Def: true}
}
func secret(key, label string) flowControl {
	return flowControl{Key: key, Label: label, Kind: flowSecret}
}

// flowControls are the settings of every node type ops runs, with the keys,
// defaults and ranges its readers use (workflow/nodes.go). A node with nothing
// to set is listed with none, so a test can tell "has no settings" from "was
// forgotten".
var flowControls = map[string][]flowControl{
	"PDFInputNode": {secret("password", "Password, if the file is locked")},

	"MergeNode": nil, "AlternateMergeNode": nil, "ReversePagesNode": nil,
	"CombineSinglePageNode": nil, "BookletNode": nil,
	"SplitNode":        {txt("pages", "Pages to keep", "1-3")},
	"ExtractPagesNode": {txt("pages", "Pages to extract", "1,2,3")},
	"DeletePagesNode":  {txt("pages", "Pages to delete", "1")},
	"RotateNode":       {num("angle", "Angle", "-360 to 360", 90)},
	"AddBlankPageNode": {
		pick("blankPosition", "Where", "end", "end", "start", "after"),
		num("afterPage", "After page", "1 or more", 1),
		num("count", "How many", "1 to 100", 1),
	},
	"DividePagesNode": {pick("direction", "Cut", "vertical", "vertical", "horizontal")},
	"NUpNode":         {num("pagesPerSheet", "Pages to a sheet", "2 to 16", 2)},
	"OverlayNode":     {pick("mode", "Put it", "overlay", "overlay", "underlay")},
	"PosterizeNode": {
		num("rows", "Tiles down", "1 to 8", 2),
		num("cols", "Tiles across", "1 to 8", 2),
	},
	"EditMetadataNode": {
		txt("title", "Title", ""), txt("author", "Author", ""), txt("subject", "Subject", ""),
		txt("keywords", "Keywords", ""), txt("creator", "Creator", ""), txt("producer", "Producer", ""),
	},

	"WatermarkNode": {txt("text", "Text", "DRAFT"), txt("pages", "On pages", "all")},
	"PageNumbersNode": {
		pick("numberFormat", "Written as", "simple", "simple", "page_x_of_y"),
	},
	"RemoveBlankPagesNode":  {num("threshold", "Threshold", "0.1 to 5", 0.1)},
	"RemoveAnnotationsNode": nil,

	"CompressNode": nil, "FontToOutlineNode": nil, "RepairNode": nil,
	"DeskewNode": {
		num("skewThreshold", "Skew threshold", "0 to 45", 0.5),
		num("processingDpi", "Resolution", "36 to 600", 150),
	},
	// ⛔ NEEDS A MODEL THE PERSON LOADED (the Marks tab's "Load OCR model"): a
	// workflow never fetches one, and run says so before ops does.
	"OCRNode": {
		num("resolution", "Resolution", "1 to 4", 3),
		tick("binarize", "Binarize"),
	},

	"EncryptNode": {secret("userPassword", "Password to open"), secret("ownerPassword", "Password to change")},
	"DecryptNode": nil, "FlattenNode": nil,
	"SanitizeNode": {
		tick("flattenForms", "Flatten forms"), tick("removeMetadata", "Remove metadata"),
		tick("removeAnnotations", "Remove annotations"), tick("removeJavascript", "Remove JavaScript"),
		tick("removeEmbeddedFiles", "Remove embedded files"),
	},

	"DownloadNode": nil, "DownloadPDFNode": nil, "DownloadZipNode": nil,
}

// flowType is one BentoPDF node type as the toolbox shows it.
type flowType struct {
	Type, Label string
	Category    workflow.Category
	Ignored     []string
	// Reason is why the node cannot be added, in ops' own words; empty when it can.
	Reason string
	// Legacy marks BentoPDF's older spellings of Download, kept so a file that
	// uses one loads, and left out of the toolbox.
	Legacy  bool
	In, Out []string
}

// flowRank orders the toolbox as BentoPDF's own editor does.
var flowRank = map[workflow.Category]int{
	workflow.Input: 0, workflow.Edit: 1, workflow.Organize: 2,
	workflow.Optimize: 3, workflow.Secure: 4, workflow.Output: 5,
}

// flowTypes is the toolbox, and flowByType the same by name.
var (
	flowTypes  = buildCatalogue()
	flowByType = func() map[string]*flowType {
		m := map[string]*flowType{}
		for _, t := range flowTypes {
			m[t.Type] = t
		}
		return m
	}()
)

// buildCatalogue reads ops' mapping table. A type ops has no verb for is listed
// all the same, with the reason ops gives, so a reader sees what BentoPDF has
// that this does not rather than a shorter list that hides it.
func buildCatalogue() []*flowType {
	var out []*flowType
	for _, m := range workflow.Mapping() {
		t := &flowType{
			Type: m.Type, Label: m.Label, Category: m.Category, Ignored: m.Ignored,
			Legacy: strings.HasPrefix(m.Verb, "legacy"),
			In:     []string{"pdf"}, Out: []string{"pdf"},
		}
		if m.Verb == "" {
			t.Label, t.Reason = humanise(m.Type), reasonOf(m.Type)
		}
		switch {
		case m.Category == workflow.Input:
			t.In = nil
		case m.Category == workflow.Output:
			t.Out = nil
		case m.Type == "OverlayNode":
			t.In = []string{"pdf", "overlay"}
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *flowType) int {
		if r := flowRank[a.Category] - flowRank[b.Category]; r != 0 {
			return r
		}
		return strings.Compare(a.Label+a.Type, b.Label+b.Type)
	})
	return out
}

// reasonOf is what Check says about a node of this type alone, which for a type
// without a verb is ops' own sentence for it.
func reasonOf(typ string) string {
	probe := &workflow.Workflow{Version: workflow.Version,
		Nodes: []workflow.Node{{ID: "probe", Type: typ}}}
	var why string
	for _, i := range workflow.Check(probe) {
		if i.Node == "probe" && i.Level == workflow.Error {
			why = i.Message
			break
		}
	}
	return why
}

// humanise is a label for a node type that has none: "PdfToDocxNode" is
// "Pdf To Docx".
func humanise(typ string) string {
	rs := []rune(strings.TrimSuffix(typ, "Node"))
	var b strings.Builder
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) {
			prev := rs[i-1]
			if !unicode.IsUpper(prev) || (i+1 < len(rs) && unicode.IsLower(rs[i+1])) {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// typeOf is the catalogue entry of a type, or a stand-in for one this build has
// never heard of, which a loaded file may carry.
func typeOf(typ string) *flowType {
	if t, ok := flowByType[typ]; ok {
		return t
	}
	return &flowType{Type: typ, Label: typ, Reason: fmt.Sprintf("unknown node type %q", typ),
		In: []string{"pdf"}, Out: []string{"pdf"}}
}

// flow is the Workflow tab's state.
type flow struct {
	wf  workflow.Workflow
	sel string
	seq int

	// graph is what the canvas shows: a mirror of wf, rebuilt by mirror after
	// every change made here, and the source of the changes made on the canvas
	// (see flowChanged). wf stays the one workflow ops reads and runs.
	graph   *toolkit.NodeGraphModel
	syncing bool
	// why is the sentence ops gave for the last join Compatible refused.
	why error

	// status is how each node ended the last run, failed the one that stopped it.
	status map[string]workflow.Status
	failed string

	// inputs are the PDFs chosen for each input node, and secrets the passwords,
	// both in memory only.
	inputs  map[string][]workflow.File
	secrets map[string]map[string]string

	// recognizer is the OCR model the person loaded, nil until they do. It is
	// never fetched or bundled: see ocr.go.
	recognizer *lstm.Recognizer

	search, name *mvvm.Observable[string]
	saved        *mvvm.Observable[int]

	// rows are the types the toolbox lists now, in the order of its items.
	rows []*flowType

	// canvas and toolbox are kept across rebuilds of the panel, because a press
	// that changes the selection rebuilds the view under the pointer that is
	// still dragging.
	canvas  *toolkit.NodeGraph
	toolbox *toolkit.ListBox
	typing  []*toolkit.Entry
}

func newFlow() *flow {
	f := &flow{
		search: mvvm.NewObservable(""),
		name:   mvvm.NewObservable(""),
		saved:  mvvm.NewObservable(0),
		graph:  toolkit.NewNodeGraphModel(),
	}
	f.graph.Compatible = f.compatible
	f.search.Subscribe(func(string) { f.refilter() })
	f.reset()
	f.refilter()
	return f
}

// reset empties the graph and everything kept beside it.
func (f *flow) reset() {
	f.wf = workflow.Workflow{Version: workflow.Version, Nodes: []workflow.Node{}, Connections: []workflow.Connection{}}
	f.sel, f.failed = "", ""
	f.status = map[string]workflow.Status{}
	f.inputs = map[string][]workflow.File{}
	f.secrets = map[string]map[string]string{}
	f.graph.View.Set(toolkit.NodeGraphViewport{Zoom: 1})
	f.mirror()
}

// refilter keeps the types the search matches. It matches what a reader would
// type: the label, the BentoPDF name, or the category. The old spellings of
// Download are not listed; a file that has one still loads. A type ops cannot run
// is listed all the same, marked, and says why when it is asked for.
func (f *flow) refilter() {
	q := strings.ToLower(strings.TrimSpace(f.search.Get()))
	f.rows = nil
	items := []string{}
	for _, ty := range flowTypes {
		hay := strings.ToLower(ty.Label + " " + ty.Type + " " + string(ty.Category))
		if ty.Legacy || !strings.Contains(hay, q) {
			continue
		}
		f.rows = append(f.rows, ty)
		if ty.Reason != "" {
			items = append(items, ty.Label+" (not available)")
		} else {
			items = append(items, ty.Label)
		}
	}
	if f.toolbox != nil {
		f.toolbox.Items = items
	}
}

// caption is a node's name on the canvas, with how it ended the last run or what
// it holds beside it.
func (f *flow) caption(n workflow.Node) string {
	t := typeOf(n.Type)
	say := flowSay(n.ID, f)
	if say == "" && t.Reason != "" {
		say = "not available"
	}
	if say == "" {
		return t.Label
	}
	return t.Label + " · " + say
}

// portID names a socket on the canvas: ports are unique within a node only, and
// the answer to "may these join" needs the nodes.
func portID(node, port string) string { return node + "|" + port }

func splitPort(id string) (node, port string) {
	i := strings.LastIndex(id, "|")
	return id[:i], id[i+1:]
}

func ports(node string, names []string) []toolkit.NodeGraphPort {
	out := make([]toolkit.NodeGraphPort, len(names))
	for i, p := range names {
		out[i] = toolkit.NodeGraphPort{ID: portID(node, p), Label: p, Type: "pdf"}
	}
	return out
}

// mirror rebuilds the canvas's model from the workflow, and puts the selection
// back. The canvas's own changes arrive through flowChanged; these are not them.
func (f *flow) mirror() {
	f.syncing = true
	defer func() { f.syncing = false }()
	for _, n := range slices.Clone(f.graph.Nodes()) {
		f.graph.RemoveNode(n.ID)
	}
	// The model refuses what it cannot hold -- a port ops does not have on the
	// type, an id too long; ops' Check says so at the run.
	for _, n := range f.wf.Nodes {
		t := typeOf(n.Type)
		_ = f.graph.AddNode(toolkit.NodeGraphNode{ID: n.ID, Label: f.caption(n),
			X: n.Position.X, Y: n.Position.Y, Inputs: ports(n.ID, t.In), Outputs: ports(n.ID, t.Out)})
	}
	for _, c := range f.wf.Connections {
		_ = f.graph.Connect(toolkit.NodeGraphEdge{ID: c.ID, FromNode: c.Source, FromPort: portID(c.Source, c.SourceOutput),
			ToNode: c.Target, ToPort: portID(c.Target, c.TargetInput)})
	}
	pick := ""
	if f.sel != "" {
		pick = "node:" + f.sel
	}
	f.graph.Selected.Set(pick)
}

// compatible is the canvas asking whether an output may feed an input. The
// answer is ops' (see canJoin), kept in why for the sentence.
func (f *flow) compatible(from, to toolkit.NodeGraphPort) bool {
	if f.syncing {
		return true
	}
	src, srcPort := splitPort(from.ID)
	dst, dstPort := splitPort(to.ID)
	_, f.why = f.canJoin(src, srcPort, dst, dstPort)
	return f.why == nil
}

// reason is the sentence for a join the canvas refused.
func (f *flow) reason(err error) error {
	switch {
	case errors.Is(err, toolkit.ErrNodeGraphIncompat):
		return f.why
	case errors.Is(err, toolkit.ErrNodeGraphInvalid):
		return errors.New("a step cannot feed itself")
	case errors.Is(err, toolkit.ErrNodeGraphDuplicate):
		return errAlreadyJoined
	}
	return err
}

// index is where a node is in the list, or -1.
func (f *flow) index(id string) int {
	return slices.IndexFunc(f.wf.Nodes, func(n workflow.Node) bool { return n.ID == id })
}

// fresh is an id nothing else has, so an imported file whose ids look like ours
// cannot collide with a node added after it.
func (f *flow) fresh(prefix string, used func(string) bool) string {
	// At most nodes + connections ids are taken, so one of the next that many
	// and one is free; the bound only keeps a wrong answer from looping.
	next := func() string {
		f.seq++
		return fmt.Sprintf("%s%d", prefix, f.seq)
	}
	for range len(f.wf.Nodes) + len(f.wf.Connections) {
		if id := next(); !used(id) {
			return id
		}
	}
	return next()
}

// freeSpot is the first place on a grid of w by h cells that no node sits on.
func (f *flow) freeSpot(w, h int) (float64, float64) {
	taken := map[workflow.Position]bool{}
	for _, n := range f.wf.Nodes {
		taken[n.Position] = true
	}
	cell := func(i int) workflow.Position {
		return workflow.Position{X: float64(24 + (i%3)*(w+24)), Y: float64(24 + (i/3)*(h+24))}
	}
	for i := range len(f.wf.Nodes) {
		if p := cell(i); !taken[p] {
			return p.X, p.Y
		}
	}
	p := cell(len(f.wf.Nodes)) // len nodes cannot fill len+1 cells
	return p.X, p.Y
}

// add puts a node of the type at a place and selects it. A type ops has no verb
// for is refused with ops' reason.
func (f *flow) add(typ string, x, y float64) error {
	t := typeOf(typ)
	if t.Reason != "" {
		return fmt.Errorf("%s: %s", t.Label, t.Reason)
	}
	if len(f.wf.Nodes) >= workflow.MaxNodes {
		return fmt.Errorf("a workflow holds at most %d nodes", workflow.MaxNodes)
	}
	id := f.fresh("n", func(id string) bool { return f.index(id) >= 0 })
	ctl := map[string]any{}
	for _, c := range flowControls[typ] {
		if c.Kind != flowSecret {
			ctl[c.Key] = c.Def
		}
	}
	f.wf.Nodes = append(f.wf.Nodes, workflow.Node{ID: id, Type: typ, Position: workflow.Position{X: x, Y: y}, Controls: ctl})
	f.sel = id
	f.mirror()
	return nil
}

// wipe lets go of every password.
func (f *flow) wipe() { f.secrets = map[string]map[string]string{} }

// remove drops a node with its connections, its files and its passwords.
func (f *flow) remove(id string) {
	f.drop(id)
	f.mirror()
}

// drop is remove for a node the canvas has already let go of.
func (f *flow) drop(id string) {
	f.wf.Nodes = slices.DeleteFunc(f.wf.Nodes, func(n workflow.Node) bool { return n.ID == id })
	f.wf.Connections = slices.DeleteFunc(f.wf.Connections, func(c workflow.Connection) bool {
		return c.Source == id || c.Target == id
	})
	delete(f.inputs, id)
	delete(f.secrets, id)
	delete(f.status, id)
	if f.sel == id {
		f.sel = ""
	}
	if f.failed == id {
		f.failed = ""
	}
}

// errorsOf are the errors Check finds, by their own text.
func errorsOf(w *workflow.Workflow) map[string]bool {
	out := map[string]bool{}
	for _, i := range workflow.Check(w) {
		if i.Level == workflow.Error {
			out[i.String()] = true
		}
	}
	return out
}

// connect joins an output socket to an input socket, or says why it may not.
//
// ⛔ THE ANSWER IS OPS'. A graph being drawn is never whole -- it has no output
// yet, an input is not connected yet -- so Check finds errors before the join
// and after it. The join is refused when it BRINGS one: a socket that takes one
// connection and has two, a PDF into an image, a cycle, Encrypt before
// something that is not the end, an output feeding more than ops allows. The
// refusal is the sentence ops wrote, so nothing here can disagree with a run.
func (f *flow) connect(src, srcPort, dst, dstPort string) error {
	c, err := f.canJoin(src, srcPort, dst, dstPort)
	if err != nil {
		return err
	}
	f.wf.Connections = append(f.wf.Connections, c)
	f.mirror()
	return nil
}

var errAlreadyJoined = errors.New("those two are already joined")

// canJoin is the question connect and the canvas both ask, answered with the
// connection to add, or the sentence for why not. It changes nothing.
func (f *flow) canJoin(src, srcPort, dst, dstPort string) (workflow.Connection, error) {
	c := workflow.Connection{Source: src, SourceOutput: srcPort, Target: dst, TargetInput: dstPort}
	if slices.ContainsFunc(f.wf.Connections, func(o workflow.Connection) bool {
		o.ID = ""
		return o == c
	}) {
		return c, errAlreadyJoined
	}
	if len(f.wf.Connections) >= workflow.MaxConnections {
		return c, fmt.Errorf("a workflow holds at most %d connections", workflow.MaxConnections)
	}
	c.ID = f.fresh("c", func(id string) bool {
		return slices.ContainsFunc(f.wf.Connections, func(o workflow.Connection) bool { return o.ID == id })
	})
	before := errorsOf(&f.wf)
	trial := f.wf
	trial.Connections = append(slices.Clone(f.wf.Connections), c)
	for _, i := range workflow.Check(&trial) {
		if i.Level == workflow.Error && !before[i.String()] {
			return c, errors.New(i.Message)
		}
	}
	return c, nil
}

// disconnect takes a connection away that the canvas has already let go of.
func (f *flow) disconnect(id string) {
	f.wf.Connections = slices.DeleteFunc(f.wf.Connections, func(c workflow.Connection) bool { return c.ID == id })
}

// setControl changes one setting of a node.
func (f *flow) setControl(id, key string, v any) {
	f.wf.Nodes[f.index(id)].Controls[key] = v
}

// setSecret keeps a password for a node, in memory.
func (f *flow) setSecret(id, key, v string) {
	m := f.secrets[id]
	if m == nil {
		m = map[string]string{}
		f.secrets[id] = m
	}
	m[key] = v
}

// load replaces the graph with a file's, through ops' strict parser and its
// caps. A file that is refused changes nothing.
func (f *flow) load(b []byte) error {
	w, err := workflow.Parse(b)
	if err != nil {
		return err
	}
	f.reset()
	f.wf = *w
	for i := range f.wf.Nodes {
		if f.wf.Nodes[i].Controls == nil {
			f.wf.Nodes[i].Controls = map[string]any{}
		}
	}
	f.mirror()
	return nil
}

// run executes the graph and returns the file to download. The node that
// stopped a run is remembered, and every node's status with it.
//
// ⛔ The error is ops' and is shown as it is: no password is ever put in one, and
// a test with a wrong password holds it to that.
func (f *flow) run() (string, []byte, error) {
	if f.recognizer == nil {
		for _, n := range f.wf.Nodes {
			if n.Type == "OCRNode" {
				return "", nil, errors.New("OCR needs a model: choose \"Load OCR model\" on the Marks tab first")
			}
		}
	}
	// ⛔ An OCRNode draws and reads a page in the one thread of the tab: it gets
	// the page cap and the total time of the OCR tab, not ops' defaults.
	res, err := workflow.Run(context.Background(), &f.wf, f.inputs, workflow.Options{
		Secrets: f.secrets, Recognizer: f.recognizer, MaxPages: flowMaxPages, MaxInputBytes: flowMaxBytes, MaxOutputBytes: flowMaxBytes,
		OCRMaxPixels: ocrMaxPixels, Timeout: ocrTimeout,
	})
	f.status, f.failed = map[string]workflow.Status{}, ""
	if res != nil {
		f.status = res.Status
	}
	var ne *workflow.NodeError
	if errors.As(err, &ne) {
		f.failed = ne.ID
	}
	f.mirror() // the captions say how each step ended
	var buf bytes.Buffer
	zipped := false
	if err == nil {
		zipped, err = res.Encode(&buf)
	}
	if err != nil {
		return "", nil, err
	}
	if zipped {
		return "workflow.zip", buf.Bytes(), nil
	}
	return "workflow.pdf", buf.Bytes(), nil
}

// The templates are one JSON object in the browser's storage: a name, and the
// workflow as Marshal writes it -- so a password is blanked there as in a file.

// templates reads what is stored. Anything that is not an object reads as none:
// the page's own storage is as much input as a file is.
func (f *flow) templates(h host) map[string]json.RawMessage {
	var all map[string]json.RawMessage
	_ = json.Unmarshal([]byte(h.Templates()), &all)
	out := map[string]json.RawMessage{}
	maps.Copy(out, all)
	return out
}

// templateNames are the saved names, in order.
func (f *flow) templateNames(h host) []string {
	return slices.Sorted(maps.Keys(f.templates(h)))
}

func (f *flow) keep(h host, all map[string]json.RawMessage) {
	out, _ := json.Marshal(all) // strings and raw JSON that was parsed
	h.StoreTemplates(string(out))
}

// store saves the graph under a name.
func (f *flow) store(h host, name string) error {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return errors.New("name the template first")
	case len(name) > workflow.MaxIDLength:
		return fmt.Errorf("a template's name is at most %d bytes", workflow.MaxIDLength)
	}
	b, _ := f.wf.Marshal() // plain values only, which cannot fail
	all := f.templates(h)
	all[name] = b
	f.keep(h, all)
	return nil
}

// fetch loads a saved graph.
func (f *flow) fetch(h host, name string) error {
	raw, ok := f.templates(h)[name]
	if !ok {
		return fmt.Errorf("no template is named %q", name)
	}
	return f.load(raw)
}

// forget deletes a saved graph. A name that is not kept is already forgotten.
func (f *flow) forget(h host, name string) {
	all := f.templates(h)
	delete(all, name)
	f.keep(h, all)
}
