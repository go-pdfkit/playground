package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-gfx/gfx/raster"
	"github.com/go-pdfkit/ops"
	"github.com/go-pdfkit/reader"
	"github.com/go-pdfkit/render"
	"github.com/go-widgets/toolkit"
	"github.com/go-widgets/toolkit/iconoir"
)

// fakeHost stands in for the browser: it hands over a document that was made
// here, and keeps whatever the workbench saves.
type fakeHost struct {
	name string
	file []byte
	// p12 and p12Name are what the certificate picker hands back.
	p12     []byte
	p12Name string
	// many is what the multiple picker hands back, for the one verb that takes
	// several files; nil means "the single file, once", so the tests written
	// before it existed are unchanged.
	many  []chosen
	saved []byte
	as    string
	asked int
	// savedAll counts everything handed back, which is what says a verb that
	// produces several files produced them all.
	savedAll int

	// The colour scheme the page is being shown in, the mode remembered from a
	// previous visit, and what the workbench asked to have remembered. sysDark
	// is a field rather than a constant so a test can flip it under a running
	// workbench through flipSystem, which is what the browser does at sunset.
	sysDark   bool
	mode      string
	storedAs  []string
	onSysDark func(bool)

	// kept is what the Workflow tab has asked to have remembered.
	kept string

	// browsed is every address the workbench asked to have opened.
	browsed []string
}

func (h *fakeHost) Browse(url string)         { h.browsed = append(h.browsed, url) }
func (h *fakeHost) Templates() string         { return h.kept }
func (h *fakeHost) StoreTemplates(all string) { h.kept = all }

func (h *fakeHost) SystemDark() bool                { return h.sysDark }
func (h *fakeHost) OnSystemDarkChange(f func(bool)) { h.onSysDark = f }
func (h *fakeHost) ThemeMode() string               { return h.mode }
func (h *fakeHost) StoreThemeMode(mode string)      { h.storedAs = append(h.storedAs, mode) }

// flipSystem is the page changing colour scheme under a workbench that is
// already open, which is the case a value read once at startup cannot serve.
func (h *fakeHost) flipSystem(dark bool) {
	h.sysDark = dark
	if h.onSysDark != nil {
		h.onSysDark(dark)
	}
}

func (h *fakeHost) Open(done func(string, []byte)) {
	h.asked++
	if h.file == nil {
		return // the person changed their mind, which is not an error
	}
	done(h.name, h.file)
}

// OpenMany hands back `many` when a test has set it, and otherwise the single
// file — so every test written before the multiple picker existed keeps saying
// what it said.
func (h *fakeHost) OpenMany(done func([]chosen)) {
	h.asked++
	if h.many != nil {
		done(h.many)
		return
	}
	if h.file == nil {
		return // the person changed their mind, which is not an error
	}
	done([]chosen{{name: h.name, data: h.file}})
}

// OpenCapped is the certificate picker: p12 is what is chosen, and a file over
// the cap is refused as the browser refuses it, before any bytes are handed over.
func (h *fakeHost) OpenCapped(max int, done func(string, []byte, bool)) {
	h.asked++
	if h.p12 == nil {
		return
	}
	if len(h.p12) > max {
		done(h.p12Name, nil, true)
		return
	}
	done(h.p12Name, h.p12, false)
}

func (h *fakeHost) Save(name string, data []byte) {
	h.as, h.saved = name, data
	h.savedAll++
}

// samplePDF builds a document of n pages, each carrying a black square and its
// own number, so a rendered page can be told from a blank one.
func samplePDF(t *testing.T, n int) []byte {
	t.Helper()
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	kids := make(reader.Array, 0, n)
	for i := 1; i <= n; i++ {
		content := w.Add(&reader.Stream{Dict: reader.Dict{},
			Raw: []byte("0 g 20 20 200 200 re f")})
		kids = append(kids, w.Add(reader.Dict{
			"Type": reader.Name("Page"), "Parent": pagesRef, "Contents": content,
		}))
	}
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"), "Kids": kids,
		"Count":    reader.Integer(n),
		"MediaBox": reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(300), reader.Integer(400)}})
	root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
	out, err := w.Finish(reader.Dict{"Root": root})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// buffer is a canvas of the workbench's size.
func buffer() []byte { return make([]byte, surfaceW*surfaceH*4) }

// inked counts the pixels of a drawn buffer that are not the background.
func inked(buf []byte, bg toolkit.RGBA) int {
	n := 0
	for i := 0; i+3 < len(buf); i += 4 {
		if buf[i] != bg.R || buf[i+1] != bg.G || buf[i+2] != bg.B {
			n++
		}
	}
	return n
}

// opened builds a workbench with a document already in it.
func opened(t *testing.T, pages int) (*state, *fakeHost) {
	t.Helper()
	h := &fakeHost{name: "sample.pdf", file: samplePDF(t, pages)}
	s := newState(surfaceW, surfaceH, h)
	s.open()
	if s.doc == nil {
		t.Fatalf("the document did not open: %q", s.note)
	}
	return s, h
}

func TestAnEmptyWorkbenchInvitesAFile(t *testing.T) {
	h := &fakeHost{}
	s := newState(surfaceW, surfaceH, h)
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing was drawn at all")
	}
	if s.statusLine()[0] != "no document" {
		t.Errorf("the status line says %q", s.statusLine()[0])
	}
	// Asking for a file the person does not give leaves the workbench as it
	// was, rather than in some half-open state.
	s.open()
	if h.asked != 1 || s.doc != nil {
		t.Errorf("asked %d times, document %v", h.asked, s.doc != nil)
	}
}

func TestOpeningADocumentDrawsItsFirstPage(t *testing.T) {
	empty := newState(surfaceW, surfaceH, &fakeHost{})
	before := buffer()
	empty.draw(before)

	s, _ := opened(t, 3)
	after := buffer()
	s.draw(after)
	if inked(after, s.theme.Background) <= inked(before, s.theme.Background) {
		t.Error("opening a document did not put more on the screen")
	}
	if s.statusLine()[1] != "page 1 of 3" {
		t.Errorf("the status line says %q", s.statusLine()[1])
	}
}

func TestOpeningSomethingThatIsNotAPDF(t *testing.T) {
	h := &fakeHost{name: "notes.txt", file: []byte("this is not a PDF")}
	s := newState(surfaceW, surfaceH, h)
	s.open()
	if s.doc != nil {
		t.Error("a document was opened from bytes that are not one")
	}
	if s.note == "" {
		t.Error("nothing was said about why")
	}
	// And the workbench still draws.
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing was drawn")
	}
}

func TestTurningPages(t *testing.T) {
	s, _ := opened(t, 3)
	s.step(1)
	if s.at != 2 {
		t.Errorf("at page %d", s.at)
	}
	s.step(-1)
	if s.at != 1 {
		t.Errorf("at page %d", s.at)
	}
	// Neither end moves past itself.
	s.step(-1)
	if s.at != 1 {
		t.Errorf("stepped before the first page, to %d", s.at)
	}
	s.at = 3
	s.step(1)
	if s.at != 3 {
		t.Errorf("stepped past the last page, to %d", s.at)
	}
	// The arrow keys do the same.
	if !s.handleKeyDown("ArrowRight") || s.at != 3 {
		t.Errorf("the right arrow took it to %d", s.at)
	}
	s.at = 1
	if !s.handleKeyDown("ArrowRight") || s.at != 2 {
		t.Errorf("the right arrow took it to %d", s.at)
	}
	if !s.handleKeyDown("ArrowLeft") || s.at != 1 {
		t.Errorf("the left arrow took it to %d", s.at)
	}
	if !s.handleKeyDown("PageDown") || s.at != 2 {
		t.Errorf("page down took it to %d", s.at)
	}
	if !s.handleKeyDown("PageUp") || s.at != 1 {
		t.Errorf("page up took it to %d", s.at)
	}
	if s.handleKeyDown("KeyQ") {
		t.Error("a key with nothing to do claimed the event")
	}
	// And turning pages with nothing open does nothing.
	empty := newState(surfaceW, surfaceH, &fakeHost{})
	empty.step(1)
	if empty.at != 1 {
		t.Errorf("an empty workbench stepped to %d", empty.at)
	}
}

func TestRotatingThePageOnTheScreen(t *testing.T) {
	s, _ := opened(t, 2)
	s.rotate()
	if s.note != "" {
		t.Fatalf("rotating said %q", s.note)
	}
	got, err := s.doc.Rotation(1)
	if err != nil || got != 90 {
		t.Errorf("page one is turned %d degrees, %v", got, err)
	}
	if turned, _ := s.doc.Rotation(2); turned != 0 {
		t.Errorf("page two was turned too, to %d", turned)
	}
	// A turned page comes out the other way round on the screen.
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing was drawn after turning the page")
	}
}

func TestDeletingThePageOnTheScreen(t *testing.T) {
	s, _ := opened(t, 3)
	s.at = 2
	s.deletePage()
	if s.doc.PageCount() != 2 {
		t.Errorf("%d pages are left", s.doc.PageCount())
	}
	// Deleting the last page steps back rather than pointing past the end.
	s.at = 2
	s.deletePage()
	if s.doc.PageCount() != 1 || s.at != 1 {
		t.Errorf("%d pages left, showing page %d", s.doc.PageCount(), s.at)
	}
	// The last page of all is kept: a document needs one.
	s.deletePage()
	if s.doc.PageCount() != 1 {
		t.Errorf("the last page was deleted")
	}
	if s.note == "" {
		t.Error("nothing was said about why")
	}
}

func TestLayingPagesOutTwoUp(t *testing.T) {
	s, _ := opened(t, 4)
	s.tools.up.Set(2)
	s.nUp()
	if s.doc.PageCount() != 2 {
		t.Errorf("%d sheets", s.doc.PageCount())
	}
	if s.at != 1 {
		t.Errorf("showing sheet %d", s.at)
	}
}

func TestWatermarkingAndSanitising(t *testing.T) {
	s, _ := opened(t, 2)
	s.watermark()
	if !strings.Contains(s.note, "DRAFT") {
		t.Errorf("watermarking said %q", s.note)
	}
	s.sanitize()
	if s.note == "" {
		t.Error("sanitising said nothing for itself")
	}
	out, err := s.doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	// The mark is in a compressed stream, so the file is read back rather
	// than searched.
	back, err := reader.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	content, err := back.PageContent(1)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(content, "(DRAFT) Tj") {
		t.Error("the watermark is not on the page")
	}
}

// contains reports whether a file holds a piece of text.
func contains(data []byte, s string) bool {
	for i := 0; i+len(s) <= len(data); i++ {
		if string(data[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}

func TestSavingHandsBackAReadableDocument(t *testing.T) {
	s, h := opened(t, 3)
	s.at = 2
	s.deletePage()
	s.save()
	if h.as != "sample-edited.pdf" {
		t.Errorf("saved as %q", h.as)
	}
	back, err := reader.Open(h.saved)
	if err != nil {
		t.Fatalf("what was saved does not open: %v", err)
	}
	if back.PageCount() != 2 {
		t.Errorf("the saved document has %d pages", back.PageCount())
	}
	if s.note == "" {
		t.Error("nothing was said about the save")
	}
}

func TestSavingWithNothingOpen(t *testing.T) {
	h := &fakeHost{}
	s := newState(surfaceW, surfaceH, h)
	s.save()
	if h.saved != nil {
		t.Error("something was saved")
	}
	if s.note == "" {
		t.Error("nothing was said about why")
	}
}

func TestTheNameADocumentIsSavedUnder(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf": "report-edited.pdf",
		"report":     "report-edited.pdf",
		"":           "document.pdf",
		"a.PDF":      "a.PDF-edited.pdf",
	} {
		if got := saveName(in); got != want {
			t.Errorf("saveName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEveryControlIsReachableByClicking(t *testing.T) {
	// The workbench is driven by pressing the ribbon at the top; a press on a
	// control has to reach it rather than fall through to the page.
	s, _ := opened(t, 3)
	buf := buffer()
	s.draw(buf) // lays the ribbon out, which is what gives it bounds
	reached := 0
	for _, id := range ribbonTabs[0].groups[0].ids { // the Page group of Home
		before := s.doc.PageCount()
		at := s.at
		r, ok := s.ribbon.ControlRect(verbs[id].label)
		if !ok {
			t.Fatalf("%q is not shown on the Home tab", id)
		}
		s.handleClick(r.X+r.W/2, r.Y+r.H/2)
		s.draw(buf)
		if s.doc.PageCount() != before || s.at != at || s.note != "" {
			reached++
		}
		s.note = ""
	}
	if reached == 0 {
		t.Error("no press on a ribbon control reached a verb")
	}
	// A press well below the ribbon reaches nothing, and does not break.
	s.handleClick(surfaceW/2, surfaceH-30)
	if !s.handleMove(10, 10) || !s.handleRelease(10, 10) {
		t.Error("a move or a release was not taken")
	}
}

func TestAControlWithNothingOpenSaysSo(t *testing.T) {
	s := newState(surfaceW, surfaceH, &fakeHost{})
	for _, act := range []func(){s.rotate, s.deletePage, s.nUp, s.watermark, s.sanitize} {
		s.note = ""
		act()
		if s.note == "" {
			t.Error("a control with no document said nothing")
		}
	}
}

func TestADocumentThatCannotBeDrawn(t *testing.T) {
	// A page whose content is filtered as an image cannot be drawn; the
	// workbench says so rather than showing nothing and no reason.
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	page := w.Add(reader.Dict{
		"Type": reader.Name("Page"), "Parent": pagesRef,
		"MediaBox": reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(100), reader.Integer(100)},
		"Contents": w.Add(&reader.Stream{
			Dict: reader.Dict{"Filter": reader.Name("DCTDecode")}, Raw: []byte("not a jpeg")}),
	})
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"),
		"Kids": reader.Array{page}, "Count": reader.Integer(1)})
	root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
	out, err := w.Finish(reader.Dict{"Root": root})
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{name: "odd.pdf", file: out}
	s := newState(surfaceW, surfaceH, h)
	s.open()
	if s.doc == nil {
		t.Fatal("the document did not open")
	}
	if s.pageShown() {
		t.Error("a page was drawn from content that cannot be read")
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing at all was drawn")
	}
}

func TestPagesOfEveryShape(t *testing.T) {
	// The view has to fit a page whatever shape it is, and a page that says
	// nothing about its own size is still shown.
	cases := []struct {
		name string
		box  reader.Object
		rot  reader.Object
	}{
		{"tall", reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(200), reader.Integer(800)}, nil},
		{"wide", reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(800), reader.Integer(200)}, nil},
		{"turned", reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(200), reader.Integer(800)}, reader.Integer(90)},
		{"turned twice", reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(200), reader.Integer(800)}, reader.Integer(180)},
		{"a box that is not one", reader.Array{reader.Name("x")}, nil},
		{"no box at all", nil, nil},
		{"corners the wrong way round", reader.Array{reader.Integer(300), reader.Integer(400), reader.Integer(0), reader.Integer(0)}, nil},
	}
	for _, c := range cases {
		w := reader.NewWriter("1.7")
		pagesRef := w.Reserve()
		page := reader.Dict{
			"Type": reader.Name("Page"), "Parent": pagesRef,
			"Contents": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("0 g 0 0 50 50 re f")}),
		}
		if c.box != nil {
			page["MediaBox"] = c.box
		}
		if c.rot != nil {
			page["Rotate"] = c.rot
		}
		w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"),
			"Kids": reader.Array{w.Add(page)}, "Count": reader.Integer(1)})
		root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
		out, err := w.Finish(reader.Dict{"Root": root})
		if err != nil {
			t.Fatal(err)
		}
		s := newState(surfaceW, surfaceH, &fakeHost{name: "p.pdf", file: out})
		s.open()
		if s.doc == nil {
			t.Fatalf("%s: the document did not open", c.name)
		}
		buf := buffer()
		s.draw(buf)
		if inked(buf, s.theme.Background) == 0 {
			t.Errorf("%s: nothing was drawn", c.name)
		}
	}
}

func TestShowingAPageThatIsNoLongerThere(t *testing.T) {
	// Nothing outside can set the page number, but a document that shrinks
	// under one must still draw: the workbench clamps rather than reaching
	// past the end.
	s, _ := opened(t, 3)
	s.at = 9
	s.refresh()
	if s.at != 3 {
		t.Errorf("showing page %d of three", s.at)
	}
	s.at = 0
	s.refresh()
	if s.at != 1 {
		t.Errorf("showing page %d", s.at)
	}
}

func TestWhenTheDocumentInHandCannotBeWritten(t *testing.T) {
	// Nothing a person can do on the strip should leave a document that will
	// not write, but if one ever did, the workbench has to say so on the
	// status line and in the view rather than show a stale page or nothing.
	s, h := opened(t, 2)
	was := docBytes
	t.Cleanup(func() { docBytes = was })
	docBytes = func(*ops.Doc) ([]byte, error) { return nil, errors.New("the ink ran out") }

	s.save()
	if !strings.Contains(s.note, "the ink ran out") {
		t.Errorf("saving said %q", s.note)
	}
	if h.saved != nil {
		t.Error("a document that cannot be written was handed back anyway")
	}
	s.refresh()
	if s.pageShown() {
		t.Error("a page was drawn from a document that cannot be written")
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("the reason was not drawn")
	}
}

func TestWhenTheDocumentJustWrittenCannotBeReadBack(t *testing.T) {
	// The workbench draws what it would save, so it reads its own output
	// back. A file it has just written should always open again; if one did
	// not, the view says which of the two steps went wrong.
	s, _ := opened(t, 2)
	was := openBytes
	t.Cleanup(func() { openBytes = was })
	openBytes = func([]byte, string) (*reader.Document, error) {
		return nil, errors.New("not a PDF after all")
	}

	s.refresh()
	if s.pageShown() {
		t.Error("a page was drawn from a document that cannot be read back")
	}
	src, msg := s.reopen()
	if src != nil || !strings.Contains(msg, "read back") {
		t.Errorf("reopening said %q", msg)
	}
}

func TestDeletingTheLastPageWhileItIsTheOneShown(t *testing.T) {
	// Deleting the page at the end leaves the number pointing past the end,
	// so the workbench steps back to the new last page rather than to
	// nothing.
	s, _ := opened(t, 3)
	s.at = 3
	s.refresh()
	s.deletePage()
	if s.doc.PageCount() != 2 {
		t.Fatalf("%d pages left", s.doc.PageCount())
	}
	if s.at != 2 {
		t.Errorf("showing page %d of two", s.at)
	}
	if !s.pageShown() {
		t.Error("nothing is being shown")
	}
}

func TestAnOperationThatWillNotGoThrough(t *testing.T) {
	// Every control on the strip hands its work to change, and change is
	// what puts the reason on the status line. No verb on the strip can fail
	// on a document that opened, so the failure is handed in here directly.
	s, _ := opened(t, 2)
	s.change(func(*ops.Doc) error { return errors.New("that page is not there") })
	if !strings.Contains(s.note, "that page is not there") {
		t.Errorf("the status line said %q", s.note)
	}
}

func TestAPageBoxWithSomethingThatIsNotANumberInIt(t *testing.T) {
	// A box of the right length whose corners are not all numbers is not a
	// box: the page falls back on the paper size rather than on nonsense.
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	page := w.Add(reader.Dict{
		"Type": reader.Name("Page"), "Parent": pagesRef,
		"MediaBox": reader.Array{reader.Integer(0), reader.Integer(0),
			reader.Integer(100), reader.Name("tall")},
		"Contents": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("0 g 0 0 50 50 re f")}),
	})
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"),
		"Kids": reader.Array{page}, "Count": reader.Integer(1)})
	root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
	out, err := w.Finish(reader.Dict{"Root": root})
	if err != nil {
		t.Fatal(err)
	}
	s := newState(surfaceW, surfaceH, &fakeHost{name: "odd-box.pdf", file: out})
	s.open()
	if s.doc == nil {
		t.Fatalf("the document did not open: %q", s.note)
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing was drawn")
	}
}

func TestEveryVerbOnEveryTabIsReachable(t *testing.T) {
	// ⛔ Measured on the RIBBON THE WORKBENCH BUILDS, not on a list of labels
	// written out here. The list this replaced held "Two up", "Watermark" and
	// "Sanitize" -- three controls that were not on the strip and had not been
	// for some time -- while the six that were went unmeasured. A copy of the
	// command surface kept in the test is a copy that drifts, and it drifts
	// silently, because it goes on passing.
	//
	// A ribbon answers a surface too narrow for a tab by shrinking its groups
	// and finally folding one into a button that opens it, so "it fits" is
	// true by construction. What is worth asserting is that every verb is
	// still REACHABLE -- shown as itself, or inside a group that is shown --
	// and that nothing is laid out past the edges it was given.
	// ⛔⛔ AND THE `folded` ESCAPE HATCH IS GONE, because it let a real
	// regression through twice over.
	//
	// It excused a group whenever `ControlRect(g.label)` answered, on the
	// reasoning that the ribbon folds a group into one button bearing its name
	// when the surface is too narrow. But that lookup cannot tell a fold button
	// from ANY other control or tab of the same name — and the Read tab's first
	// group was itself called "Read", like its tab. The tab's own button
	// answered, so the group was excused permanently; when one group too many
	// pushed that tab past the surface, the ribbon compacted from the left and
	// dropped all four readings while this gate passed. What failed was an
	// unrelated test pressing `What this page says`, a verb nobody had touched.
	//
	// Narrowing it to "a label the tab does not share" was not enough either:
	// the next arrangement had a GROUP called "Hand over" on the Read tab and a
	// TAB called "Hand over" beside it, and that tab's button answered for the
	// group just as happily.
	//
	// So the rule is now the plain one, with nothing to satisfy it by accident:
	// at the surface this suite draws at, EVERY verb on every tab is shown. A
	// tab too full for that is a tab to split — which is what the hand-over
	// verbs got — and not a condition for a test to make allowances for.
	s, _ := opened(t, 2)
	for i, tab := range ribbonTabs {
		s.ribbon.ActiveTab().Set(i)
		s.draw(buffer())
		band := s.ribbon.Bounds()
		for _, g := range tab.groups {
			// ⛔ The cause of the disappearance above, asserted directly: a
			// group named like its own tab cannot be told from the tab's button,
			// and when the ribbon folds it, its controls answer nothing. It is
			// one line here and it is the thing that actually broke.
			if g.label == tab.label {
				t.Errorf("the %s tab has a group called %q: a group named like "+
					"its own tab is ambiguous to the ribbon, and its controls "+
					"report no rectangle once the strip compacts",
					tab.label, g.label)
			}
			for _, id := range g.ids {
				label := verbs[id].label
				r, shown := s.ribbon.ControlRect(label)
				if !shown {
					t.Errorf("%q is not drawn on the %s tab, in its %q group: "+
						"the tab is too full for the surface and the ribbon has "+
						"dropped it",
						label, tab.label, g.label)
					continue
				}
				if r.X < band.X || r.X+r.W > band.X+band.W {
					t.Errorf("%q is laid out from %d to %d, and the ribbon is %d wide",
						label, r.X, r.X+r.W, band.W)
				}
				if r.Y < band.Y || r.Y+r.H > band.Y+band.H {
					t.Errorf("%q is laid out from %d to %d, and the ribbon is %d tall",
						label, r.Y, r.Y+r.H, band.H)
				}
				// ⛔⛔ AND IT IS WIDE ENOUGH TO READ, which is a different
				// question from "is it drawn" and the one that got through
				// TWICE. The ribbon's answer to a crowded strip is to shrink a
				// group to icon-sized buttons with no words on them: every
				// control still has a rectangle, so everything above passes,
				// and the tab is unusable. It cost the Hand over split and then
				// the Mark up split, both found by a throwaway probe rather
				// than by the suite.
				//
				// 40 pixels is the threshold because a shrunken control
				// measures 28 and the narrowest labelled one here is well past
				// 40. A tab that trips this is a tab to SPLIT — the ribbon is
				// doing the right thing with the room it was given.
				if r.W < 40 {
					t.Errorf("%q on the %s tab is %dx%d — the strip is too "+
						"crowded and the ribbon has shrunk it to a wordless "+
						"icon; split the tab", label, tab.label, r.W, r.H)
				}
			}
		}
	}
}

func TestAPageThatRanOutOfTimeIsShownAsFarAsItGot(t *testing.T) {
	// The renderer is given a budget, and a page that overruns it comes back
	// half drawn together with render.ErrTimedOut. Half a page is worth more
	// to somebody scrolling than a sentence saying there was one, so the
	// workbench shows it rather than the error.
	s, _ := opened(t, 1)
	was := drawPage
	t.Cleanup(func() { drawPage = was })
	var budget time.Duration
	drawPage = func(_ *reader.Document, _ int, opt render.Options) (*raster.Image, error) {
		budget = opt.MaxDuration
		return raster.New(4, 4), render.ErrTimedOut
	}

	s.refresh()
	if budget <= 0 {
		t.Error("the renderer was given no budget at all")
	}
	if !s.pageShown() {
		t.Fatal("the part of the page that was drawn was thrown away")
	}
	if !strings.Contains(s.note, "as far as it got") {
		t.Errorf("half a page was shown without saying so; the status line said %q", s.note)
	}
	if got := s.statusLine(); !strings.Contains(strings.Join(got, "|"), "as far as it got") {
		t.Errorf("the status line does not carry it: %q", got)
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("nothing reached the screen")
	}
}

func TestAPageThatRanOutOfTimeWithNothingDrawnSaysSo(t *testing.T) {
	// Coming back timed out and empty is not something the renderer does,
	// but if it did there is no picture to show, so the view has to fall
	// back on saying why rather than dereferencing nothing.
	s, _ := opened(t, 1)
	was := drawPage
	t.Cleanup(func() { drawPage = was })
	drawPage = func(*reader.Document, int, render.Options) (*raster.Image, error) {
		return nil, render.ErrTimedOut
	}

	s.refresh()
	if s.pageShown() {
		t.Error("a page was drawn from nothing")
	}
	buf := buffer()
	s.draw(buf)
	if inked(buf, s.theme.Background) == 0 {
		t.Error("the reason was not drawn")
	}
}

func TestEveryMarkOnTheRibbonIsOneThePackHas(t *testing.T) {
	// ⛔ A name the pack does not have draws NOTHING. DrawIconoir has no way to
	// complain -- it is handed a box and an ink and asked to paint -- so a
	// typo is a control that quietly loses its mark and keeps its label, which
	// looks like a design decision. The pack lists what it holds; this asks.
	//
	// It matters more on a ribbon than it did on a strip: the large form of a
	// control is an icon ABOVE its text, so a verb whose mark is missing is a
	// verb with a hole where a third of it should be.
	have := map[string]bool{}
	for _, n := range iconoir.Names() {
		have[n] = true
	}
	if len(have) < 100 {
		t.Fatalf("the pack lists %d icons, which is too few to be the pack", len(have))
	}
	for id, v := range verbs {
		if v.icon == "" {
			t.Errorf("the verb %q carries no mark", id)
			continue
		}
		if !have[v.icon] {
			t.Errorf("the verb %q asks for %q, which the pack does not have", id, v.icon)
		}
	}
	// And every group leads with one large control: the group's primary
	// command, which is what makes a ribbon readable at a glance rather than a
	// wall of equal buttons.
	for _, tab := range ribbonTabs {
		for _, g := range tab.groups {
			large := 0
			for _, id := range g.ids {
				if verbs[id].large {
					large++
				}
			}
			if large != 1 {
				t.Errorf("the %q group of the %s tab has %d large controls, want exactly one",
					g.label, tab.label, large)
			}
			if !verbs[g.ids[0]].large {
				t.Errorf("the %q group of the %s tab does not lead with its large control",
					g.label, tab.label)
			}
		}
	}
}
