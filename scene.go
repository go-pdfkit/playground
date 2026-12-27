// The workbench itself: what is on the screen, and what each control does to
// the document. Kept free of any build tag so a native test can drive the
// whole thing against a plain byte buffer, which is how the behaviour here is
// checked without a browser.

package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/go-pdfkit/extract"
	"github.com/go-pdfkit/ops"
	"github.com/go-pdfkit/reader"
	"github.com/go-pdfkit/render"
	"github.com/go-widgets/mvvm"
	"github.com/go-widgets/painter"
	"github.com/go-widgets/toolkit"
)

// A host is what the workbench needs from the page it is running in: a way to
// ask for a file and a way to hand one back. The browser supplies one; a test
// supplies another, which is what keeps the rest of this file testable.
// A chosen file: what the person called it and what is in it.
type chosen struct {
	name string
	data []byte
}

type host interface {
	// Open asks the person for a file and calls back with what they chose.
	Open(func(name string, data []byte))
	// OpenMany asks for ONE OR MORE files and calls back with all of them, in
	// the order the picker reports — which is the order a merge needs.
	//
	// ⛔ A SECOND METHOD AND A SECOND INPUT, rather than `multiple` on the one
	// every verb shares. Everything else that asks for a file wants exactly one,
	// and a picker that allowed several would hand back a list the code then
	// took the first of, in silence.
	OpenMany(func([]chosen))
	// OpenCapped asks for one file of at most max bytes. A larger one is
	// refused BEFORE it is read: done is called with tooLarge set and no data.
	OpenCapped(max int, done func(name string, data []byte, tooLarge bool))
	// Save hands a file to the person under the given name.
	Save(name string, data []byte)
	// Browse opens an address in another tab, when the person asks for it.
	Browse(url string)
	// SystemDark says whether the page is being shown in a dark colour scheme,
	// and OnSystemDarkChange calls back when that changes — it can change while
	// the tab is open, which is the whole reason the second one exists.
	SystemDark() bool
	OnSystemDarkChange(func(dark bool))
	// ThemeMode and StoreThemeMode remember the reader's own choice between
	// visits. An unreadable or absent value reads as "system" (parseThemeMode).
	ThemeMode() string
	StoreThemeMode(mode string)
	// Templates and StoreTemplates keep the Workflow tab's named graphs between
	// visits: one JSON object, name to workflow. What is read back is input like
	// any other and is parsed as such; a password is never in it.
	Templates() string
	StoreTemplates(all string)
}

// The size of the surface the workbench is laid out on. The canvas keeps its
// aspect in the page, so this is a design size rather than a pixel count.
//
// ⛔ 1100 and not 1000, because the Workflow tab was the thirteenth: the tab
// strip shares its row with the quick access bar, which starts 155 pixels from
// the right edge, and thirteen tabs ran 54 pixels into it — so a press on the
// last tab landed on the bar's Open button. Everything is laid out from this
// number, which is why a tab costs a constant and not a rename of the others.
const (
	surfaceW = 1100
	surfaceH = 720
)

// The smallest surface the bands still fit on. Below this the page band would
// be zero or negative, so a resize to it is refused and the last good layout
// stands. In DEVICE pixels, so it follows the display: a fixed floor would
// refuse a window a Retina screen draws perfectly well.
func minSurfaceW() int { return 2*margin + 1 }

// minSurfaceH is the smallest height the three bands still fit in. It follows
// the installed face, because every one of those bands is sized by its text.
func (s *state) minSurfaceH() int { return s.viewTop() + statusH() + margin + 1 }

// Geometry of the three bands: the ribbon, the page, a status line.
//
// ⛔ The band heights are FUNCTIONS, not constants, and that is the point of
// this block. Every band holds text, so every band's height is the text it
// holds plus the chrome around it. When these were written there was only one
// face -- the toolkit's compiled-in 5x7 bitmap -- so the text contributed 7
// pixels to each of them and nobody had to say which 7. Installing a vector
// face made the glyph taller and the bands did not follow: labels clipped, and
// the tests that press at literal offsets pressed past their target.
//
// The chrome figure is the padding a line of type wants around it, not the
// padding a 5x7 bitmap happened to be given. TestNoPanelOverflowsTheRoomItIsGiven
// is the control -- it measures the laid-out panels against their own box, so
// it fails for any face that does not fit rather than for a number that changed.
// ⛔ EVERY LENGTH HERE IS LOGICAL AND GOES THROUGH toolkit.Scaled. On a
// display that puts two device pixels in a CSS pixel the toolkit's metric
// scale is 2, so every widget draws twice as large; a margin or a panel width
// that stayed a raw number would then be half the room its contents need.
// This workbench had the complementary half of that defect — it sized its
// FRAMEBUFFER by the ratio and scaled nothing else — so the whole interface
// came out sharp and half the size it should be.
//
// ⛔ They are VARIABLES, and rescaleLayout is the ONE place that writes them.
// They are not constants because the scale arrives when the page says what
// display it is on, and not functions because that would put a call at forty
// use sites for a number that changes once a session. Every one of them is
// derived from a single input, so there is one assignment each and nothing to
// keep in step by hand. A test that moves the scale restores it, the way one
// that installs a face does: the scale is process-wide.
var (
	margin       = 8
	statusChrome = 10 // padding around the status line's text
)

// rescaleLayout re-derives every logical length for a display of the given
// ratio. It is called from SetPixelRatio and from nowhere else.
func rescaleLayout() {
	margin = toolkit.Scaled(8)
	statusChrome = toolkit.Scaled(10)
	panelW = toolkit.Scaled(300)
	gap = toolkit.Scaled(toolkit.DefaultBoxSpacing)
	rowGap = toolkit.Scaled(6)
	rowsW = panelW - toolkit.Scaled(34)
	bareChrome = toolkit.Scaled(15)
	labelGap = toolkit.Scaled(10)
	thumbGap = toolkit.Scaled(6)
	scrollbarW = toolkit.Scaled(14)
	lineH = toolkit.Scaled(16)
}

// ⛔ viewW and viewH are NOT constants any more: they were surfaceW/surfaceH
// minus the bands, computed once at compile time, which is what kept the
// workbench at its design size however big the window was. They are methods on
// state now, over s.w and s.h.

// textH is the height of one line of text in the face currently installed.
func textH() int { return toolkit.CurrentFont().Height() }

func statusH() int { return textH() + statusChrome }

// toolbarH is the ribbon's own height, which it works out from its metrics:
// the tab strip alone when it is collapsed, else the tabs, the body and the
// group labels. It is ASKED OF THE RIBBON rather than computed here, for the
// same reason a control's width is asked of the control -- a second copy of a
// layout the widget already knows is a copy that can disagree with what is
// painted.
func (s *state) toolbarH() int { return s.ribbon.Height() }

// viewTop is where the page band begins. The ribbon is flush with the top and
// the sides, as a ribbon is: it is the window's own command surface, not a
// widget floating in it.
func (s *state) viewTop() int { return s.toolbarH() + margin }

// A state is the whole workbench.
type state struct {
	w, h  int
	theme *toolkit.Theme
	host  host

	// flow is the Workflow tab's graph: its own, not the open document's.
	flow *flow

	ribbon *toolkit.Ribbon
	// acts is one Action per verb, by id: what the ribbon's controls run and
	// what reconsider greys. rules is each one's answer to whether it may run
	// at all, kept beside it rather than read back out of the verbs table.
	acts   map[string]*toolkit.Action
	rules  map[string]func(*state) bool
	status *toolkit.Statusbar
	// view is the band under the strip: the page, or the form, with the tool
	// panel beside it when a group of verbs is open — so it is a widget of
	// whatever kind that arrangement needs rather than always a frame.
	view  toolkit.Widget
	empty *toolkit.Label
	// pv is the page band's viewer. ⛔ It OUTLIVES every refresh: its zoom, its
	// layout mode and where it is scrolled to belong to the reader, not to the
	// document, so it is built once in newState and only its contents are
	// replaced. See viewer.go.
	pv *toolkit.PagedView
	// pvDoc is the document whose pages the viewer currently holds, and drawn
	// is the width each held page was last drawn at — a page shown wider than
	// it was drawn has to be drawn again, or zooming in enlarges a rendering
	// instead of making one.
	pvDoc [2]uint64
	drawn map[int]int
	// pageMore says some page the reader can see is still waiting to be drawn,
	// so the frame loop should come back for it — the same contract railMore
	// has, because it is the same problem: a budget per frame is only half an
	// answer without a way to say "and there is more".
	pageMore bool

	// doc is what every operation acts on, and src is the same document
	// parsed, which is what gets drawn. They are rebuilt together after every
	// change, so what is shown is always what would be saved.
	doc  *ops.Doc
	src  *reader.Document
	name string
	// raw is the file as it arrived. A form is filled in on the file itself
	// rather than on a document rebuilt around it, so the bytes are kept.
	raw []byte
	// reopenPw is the password the document will need to be read back with,
	// which is empty until somebody asks for it to be protected. Reading it
	// back is how the workbench draws it, so protecting a file would
	// otherwise put a message where the page was.
	reopenPw string
	// p12 and p12Name are the certificate file chosen for a digital signature.
	// ⛔ Held only until the next attempt to sign ends (wipeSecrets); never
	// written anywhere, never read by any other verb.
	p12     []byte
	p12Name string
	// p12Gen counts the wipes of the certificate. A read of the file that is
	// still in flight when a wipe happens finds the count changed and drops what
	// it was given instead of holding the certificate again.
	p12Gen uint64
	// ocrName is the OCR model file chosen; the model itself is in flow.recognizer,
	// which the Workflow tab's OCR node reads too.
	ocrName string
	// form is what the document asks to be filled in, when it asks anything,
	// and showingForm says the panel is up instead of the page.
	form        *filling
	showingForm bool
	// tools is the panel of verbs beside the page, and typing every box on
	// the screen that takes characters — which is what says whether an arrow
	// key belongs to a word somebody is writing or to the pages.
	tools *tools
	// thumbs is the rail of minipages: what has been drawn of the document
	// now open, and of which bytes. railView is the rail as a widget, nil when
	// there is no reason for one, and railMore says some of it is still being
	// drawn.
	thumbs   *thumbs
	railView toolkit.Widget
	railMore bool
	// railPane says the splitter on the screen has the rail as its first pane,
	// so its first divider is the one that widens the minipages. It outlives
	// railView, which is nil for the whole of a resize.
	railPane bool
	// shown is what the view band is holding: the page, a form, a reading, or
	// a sentence saying why there is none of those.
	shown  toolkit.Widget
	typing []*toolkit.Entry
	at     int // the page being shown, counting from one
	// held is the page picked up in the arranging grid, or zero for none. It is
	// state of the GESTURE rather than of the document: a press picks a page up
	// and the press after it says where that page goes.
	held int
	// grid is the arranging grid's tiles with the page each stands for, kept so
	// that a press can be answered after the layout has given them rectangles.
	grid []gridTile
	// comparison is the last report of what changed between this document and
	// another version of it, or nil. It is dropped by any change to the
	// document: see the note on the type.
	comparison *comparison
	note       string

	// dirty says something has changed since the canvas last showed it. A
	// file arrives from the browser long after the press that asked for it,
	// so there is no event left to repaint on; the harness asks here instead.
	dirty bool
	// pressing says a button is down, which is what turns a pointer move into
	// a DRAG. The browser reports a move without saying which buttons are
	// held, so it has to be remembered between the press and the release.
	pressing bool
	// overRibbon says the pointer is on the command band, which is what runs
	// the ribbon's own clock: it lights a control under the pointer and counts
	// out the delay before that control's tooltip.
	overRibbon bool

	// themeMode is the reader's choice of light, dark, or whatever the system
	// says; systemDark is what the system currently says. theme is what the two
	// of them resolve to (see theme.go).
	// menu is the page menu a secondary press opened, or nil. It is built for
	// the page it was opened over and thrown away when it closes, because its
	// rows are that page's verbs and whether each may run.
	menu *toolkit.ContextMenu

	// railWidth is how wide the reader has made the minipage rail, in LOGICAL
	// pixels — the unit toolkit.SplitPane.Size is in, so the splitter owns this
	// observable and writes to it as the divider moves. Everything that needs
	// device pixels goes through railPx().
	railWidth *mvvm.Observable[int]
	// railContents switches the rail between the minipages and the document's
	// own table of contents. They answer the same question — where am I, and
	// how do I get where I want — so they share one column rather than taking
	// the page's width twice to say it once.
	railContents bool
	// contentsH is how tall the reader has made the contents pane, in LOGICAL
	// pixels — the splitter above the minipages owns it, as the one beside the
	// page owns railWidth. marks is the document's contents, remembered
	// between repaints, and marksDoc says which document they came from.
	contentsH *mvvm.Observable[int]
	marks     []bookmark
	marksDoc  [2]uint64
	// links is the same for the LINKS fallback, and it was missing: the outline
	// walk was memoised with a comment explaining that a repaint must not pay
	// for it, and the fallback added beside it — which reads the TEXT of every
	// page carrying a link, and so costs more, not less — was read on every
	// frame. See linksFor.
	links    []bookmark
	linksDoc [2]uint64
	// sel is the text the reader has selected on the page and selecting says
	// whether a drag is building it. runs is each page's glyphs, remembered
	// per document the way marks and links are — see runsFor.
	sel       toolkit.TextSelection
	selecting bool
	runs      map[int][]extract.Run
	runsDoc   [2]uint64
	// hits is where the last search found what it was looking for, hitAt which
	// of them is being shown, and found the needle those hits belong to.
	//
	// ⛔ `found` is NOT the box's contents. The box is a live binding, so what is
	// typed and what was searched for can differ by the time `Find next` is
	// pressed — and stepping through the matches of a word nobody is looking for
	// any more is the bug that makes a search feel broken.
	hits  []textMatch
	hitAt int
	found string
	// stamp identifies the document on screen — the length of its bytes and a
	// CRC over them, as thumbs.stamp is.
	//
	// ⛔⛔ IT LIVES HERE BECAUSE A ONE-PAGE DOCUMENT HAS NO RAIL. thumbs is
	// created inside rail(), which returns before creating it for a document
	// of fewer than two pages — so everything that reached the document's
	// identity through s.thumbs.stamp read a NIL POINTER on exactly the
	// documents that have no rail. contentsJSON, the seam the browser check
	// reads, crashed the tab on a single sheet.
	docStamp [2]uint64
	// contentsCtl is the switch, kept because its tooltip is the one part of
	// it that says which view is on in words.
	contentsCtl *toolkit.RibbonControl

	themeMode  themeMode
	systemDark bool
	// themeCtl is the switch itself, kept because its tooltip is the one part
	// of it that says the mode in words and so has to be rewritten when the
	// mode changes. Tip is a plain field on the control, not an Observable.
	themeCtl *toolkit.RibbonControl
}

// newState builds the workbench.
func newState(w, h int, h2 host) *state {
	s := &state{w: w, h: h, theme: toolkit.DefaultLight(), host: h2, at: 1, tools: newTools(), flow: newFlow()}
	s.tools.pad = newSignPad(s.fail)
	// Undo and Clear follow whether the pad holds ink: the pad says when that
	// changes, and the verbs are asked again.
	s.tools.pad.Empty().Subscribe(func(bool) { s.reconsider() })
	s.pv = newViewer()
	s.drawn = map[int]int{}
	s.railWidth = mvvm.NewObservable(railLogicalW)
	s.contentsH = mvvm.NewObservable(contentsLogicalH)
	// ⛔ ON by default, for EVERY document. A table of contents a reader has to
	// go and find is one most readers never learn is there — and the first
	// version of this went further and showed nothing at all unless the file
	// carried an /Outlines tree, which most do not, so the view was reported
	// as missing by somebody running the build that added it. A document
	// without an outline gets its pages listed instead.
	s.railContents = true
	// ⛔ THIS ONE DOES NOT THROW THE RAIL AWAY, and the one below does. The
	// difference is what is built from the number: the minipages are laid out
	// from the rail's WIDTH, so a width that changes has to rebuild them — the
	// contents pane is not laid out from its HEIGHT at all, and the splitter
	// re-lays itself out anyway.
	//
	// Throwing it away here was a defect with no symptom in the drawing: the
	// splitter WRITES this observable while it lays itself out, clamping the
	// starting height into a rail too short to hold it, so the subscription
	// fired during the very layout that built the rail and set railView back to
	// nil. Nothing rebuilds it after that, and railView is also what says a rail
	// EXISTS — so the tiles went on being painted from the view already built
	// while every press on one landed on nothing, and the next arrange dropped
	// the rail outright. It cost a right-click that stopped working the moment
	// the contents were up.
	s.contentsH.Subscribe(func(int) { s.dirty = true })
	// The tiles are laid out from this width, so a drag has to rebuild the rail
	// — not merely redraw it at the old shape inside a narrower pane.
	s.railWidth.Subscribe(func(int) { s.railView, s.railMore = nil, false; s.dirty = true })
	// ⛔ The viewer's page and the workbench's are ONE datum seen twice, and
	// this is the direction a field could not have: scrolling, a nav key or the
	// viewer's own prev/next move the reader without going through any verb, so
	// the rail would light the wrong tile and every verb would act on the page
	// somebody had scrolled away from.
	s.pv.CurrentPage().Subscribe(s.followViewer)
	// The colour scheme is settled BEFORE the ribbon and the view are built,
	// because both are drawn with s.theme and a workbench that opened light and
	// turned dark on its first frame would flash.
	s.systemDark = h2.SystemDark()
	s.themeMode = parseThemeMode(h2.ThemeMode())
	s.theme = themeFor(s.themeMode, s.systemDark)
	h2.OnSystemDarkChange(s.setSystemDark)
	s.empty = toolkit.NewLabel("Open a PDF to begin — nothing leaves this tab.")
	s.view = toolkit.NewFrame(s.empty)
	s.status = toolkit.NewStatusbar([]string{"no document", "", ""})
	s.ribbon = s.buildRibbon()
	// The panel follows the tab, through the ribbon's own Observable rather
	// than through a copy of the index kept here: the tab and the panel are one
	// datum seen twice, and a Subscribe is the direction a plain field does not
	// have.
	s.ribbon.ActiveTab().Subscribe(s.followTab)
	s.refresh()
	return s
}

// open asks for a file and takes it as the document.
func (s *state) open() {
	s.host.Open(func(name string, data []byte) {
		converted := ""
		d, err := ops.OpenWithPassword(data, s.tools.openPw.Get())
		if err != nil {
			// Somebody who hands a file to a PDF workbench wants a PDF of it.
			// Telling them it is not a PDF is true and useless: they knew. See
			// documentFrom for what else is accepted, and why in that order.
			from, tried := s.documentFrom(data)
			if !tried {
				s.fail("cannot open " + name + ": " + err.Error())
				return
			}
			if from.doc == nil {
				// An arm that recognised the file and could not convert it has
				// already said why, in its own words.
				return
			}
			d, data, name, converted = from.doc, from.pdf, pdfNamed(name), from.said
		}
		if data == nil {
			// A document begun from a picture has no file behind it yet, so it
			// is written once here to be the file the rest of the workbench
			// reads back. An arm that went through convert already holds one
			// and carries it, so this is not a second conversion.
			out, msg := docBytes(d)
			if msg != nil {
				s.fail("this picture cannot be made into a document: " + msg.Error())
				return
			}
			data = out
		}
		s.doc, s.name, s.at, s.raw = d, name, 1, data
		// ⛔ A certificate chosen for the last document does not wait for the next.
		s.wipeSecrets()
		s.note = ""
		if converted != "" {
			s.note = converted
		}
		s.showingForm = false
		s.reopenPw = ""
		s.tools.reading.Set("")
		s.readInfo()
		s.readForm(data)
		if s.form != nil {
			s.note = fmt.Sprintf("this document has a form: %d fields",
				len(s.form.what.Form().Fields()))
		}
		s.refresh()
	})
}

// pictureDocument makes a one-page document of an image, and says whether the
// bytes were one.
//
// A picture at 72 pixels to the inch is a page the size of the picture, which
// is what somebody scanning a receipt or photographing a page expects to get
// back. It is also the only guess available: nothing in a PNG says how large
// it is meant to be on paper.
func (*state) pictureDocument(data []byte) (*ops.Doc, bool) {
	d := ops.New()
	if err := d.Picture(data, 0); err != nil {
		return nil, false
	}
	return d, true
}

// save hands the document back, as it now stands.
func (s *state) save() {
	if s.doc == nil {
		s.fail("there is nothing to save")
		return
	}
	out, msg := s.saveBytes()
	if msg != "" {
		s.fail(msg)
		return
	}
	s.host.Save(saveName(s.name), out)
	s.note = fmt.Sprintf("saved %d bytes", len(out))
	s.refresh()
}

// saveName is what a changed document is offered under.
func saveName(name string) string {
	if name == "" {
		return "document.pdf"
	}
	if len(name) > 4 && name[len(name)-4:] == ".pdf" {
		return name[:len(name)-4] + "-edited.pdf"
	}
	return name + "-edited.pdf"
}

// step moves to another page.
func (s *state) step(by int) {
	if s.doc == nil {
		return
	}
	next := s.at + by
	if next < 1 || next > s.doc.PageCount() {
		return
	}
	s.at = next
	s.refresh()
}

// rotate turns the page being shown a quarter clockwise.
func (s *state) rotate() { s.change(func(d *ops.Doc) error { return d.Rotate(pageSpec(s.at), 90) }) }

// deletePage drops the page being shown.
func (s *state) deletePage() {
	if s.doc != nil && s.doc.PageCount() == 1 {
		s.fail("a document needs a page")
		return
	}
	// Deleting the page at the end leaves the number pointing past the end;
	// nothing is done about it here because redrawing clamps it, which is the
	// one place that has to be right whatever shrank the document.
	at := s.at
	s.change(func(d *ops.Doc) error { return d.Delete(pageSpec(at)) })
}

// sanitize strips whatever in the file runs rather than shows.
func (s *state) sanitize() {
	s.changeSaying("stripped what runs rather than shows", func(d *ops.Doc) error {
		d.Sanitize()
		return nil
	})
}

// pageSpec names one page the way a range is written.
func pageSpec(at int) string { return fmt.Sprintf("%d", at) }

// change applies an operation and shows the result, or says why it could not.
func (s *state) change(apply func(*ops.Doc) error) bool { return s.changeSaying("", apply) }

// changeSaying is change with something to say for itself when it worked. The
// note is set before the redraw rather than after it, because the redraw is
// what builds the line it appears on — and because a page that ran out of time
// being drawn has more to say than the verb that changed it did.
func (s *state) changeSaying(said string, apply func(*ops.Doc) error) bool {
	if s.doc == nil {
		s.fail("open a document first")
		return false
	}
	if err := apply(s.doc); err != nil {
		s.fail(err.Error())
		return false
	}
	// ⛔ WHATEVER THE ARRANGING GRID WAS HOLDING IS PUT DOWN HERE, because a
	// change to the document can mean the page that number named is not that
	// page any anymore: delete page 3 while holding page 5 and the next press
	// would move what is now a different page. One line, in the one place every
	// verb goes through, rather than a line in each of them.
	s.held = 0
	// ⛔ AND THE COMPARISON GOES WITH IT, for the same reason and in the same
	// place: a report of what changed against another file stops being true the
	// moment this document changes, and it would go on naming pages and
	// differences as confidently as it did a second before.
	s.comparison = nil
	s.note = said
	s.refresh()
	return true
}

// fail puts a message on the status line.
func (s *state) fail(msg string) {
	s.note = msg
	s.refresh()
}

// refresh redraws the page being shown and the status line. Everything is
// rebuilt from the document as it now stands, so what is on the screen is
// always what would come out of Save.
func (s *state) refresh() {
	s.reconsider()
	s.keepPageNumbersInTheDocument()
	s.invalidatePages()
	s.renderPage()
	// ⛔ AFTER renderPage, and that is the point of it being here twice. The
	// contents switch is offered only for a document that has contents, and
	// whether this one does is learnt while the rail is built — inside
	// renderPage. Asking before it would answer about the document BEFORE
	// this one, so the switch would be right one frame late, which for a
	// document opened and acted on in the same breath means wrong.
	s.settleContentsSwitch()
	s.status = toolkit.NewStatusbar(s.statusLine())
	s.dirty = true
}

// keepPageNumbersInTheDocument holds the panel's page numbers inside the
// document they refer to, so that dropping pages 3 to 9 does not leave "Put a
// blank page before 7" offering a page that is no longer there.
//
// ⛔ This is the direction the panel did not have. Its numbers used to be
// plain fields filled in by a Subscribe on each control, so a value could
// travel from the control to the model and NEVER the other way: the only way
// back in was to rebuild the widget, and a panel is built once and kept. The
// scene therefore could not correct them, and did not try -- which is
// invisible until the document shrinks under a number somebody set before it
// did.
//
// Now the control and the model are the same Observable, so a Set here is what
// the panel shows.
func (s *state) keepPageNumbersInTheDocument() {
	if s.doc == nil {
		return
	}
	n := s.doc.PageCount()
	for _, v := range []*mvvm.Observable[int]{s.tools.moveTo, s.tools.before} {
		if v.Get() > n {
			v.Set(n)
		}
		if v.Get() < 1 {
			v.Set(1)
		}
	}
}

// takeDirty reports whether anything has changed since it was last asked, and
// forgets it.
func (s *state) takeDirty() bool {
	was := s.dirty
	s.dirty = false
	return was
}

// statusLine is what the bottom of the window says.
func (s *state) statusLine() []string {
	// ⛔ The version is in BOTH, and it is the cell that never empties. A reader
	// asking "why can I not see the thing you said you shipped" is asking which
	// build they have, and the empty workbench is the screen they are looking at
	// when they ask it.
	if s.doc == nil {
		return []string{"no document", s.note, "nothing leaves this tab", appVersion()}
	}
	where := fmt.Sprintf("page %d of %d", s.at, s.doc.PageCount())
	if s.showingForm && s.form != nil {
		where = fmt.Sprintf("%d fields", len(s.form.what.Form().Fields()))
	}
	return []string{s.name, where, s.note, appVersion()}
}

// reopenBytes is the document as it would be saved, or the reason it cannot
// be written. It reports that reason rather than an error, because the only
// thing to do with it is show it.
// saveBytes is what a press of Save writes. A form that has been filled in is
// saved as the file it came from with the answers appended, because that is
// the only way of saving one that keeps it a form; anything else here rebuilds
// the document, and the form does not survive that.
func (s *state) saveBytes() ([]byte, string) {
	if s.form != nil && s.form.changed > 0 {
		return s.form.bytes()
	}
	return s.reopenBytes()
}

func (s *state) reopenBytes() ([]byte, string) {
	out, err := docBytes(s.doc)
	if err != nil {
		return nil, "this document cannot be written: " + err.Error()
	}
	return out, ""
}

// reopen writes the document and reads it back, which is how what is on the
// screen is kept the same as what would come out of Save.
func (s *state) reopen() (*reader.Document, string) {
	src, _, msg := s.reopenWithBytes()
	return src, msg
}

// reopenWithBytes is the same and hands back what it was read from, which the
// rail keys its minipages on: the bytes are the one thing that says whether
// the document is still the document those pictures were drawn from.
func (s *state) reopenWithBytes() (*reader.Document, []byte, string) {
	out, msg := s.reopenBytes()
	if msg != "" {
		return nil, nil, msg
	}
	src, err := openBytes(out, s.reopenPw)
	if err != nil {
		return nil, nil, "this document cannot be read back: " + err.Error()
	}
	return src, out, ""
}

// These three are variables so a test can watch what the workbench does when
// writing, re-reading or drawing a document it is already holding goes wrong.
// None of the three should ever fail on a document that opened, which is
// exactly why it is worth being able to see what happens when one does.
var (
	docBytes  = (*ops.Doc).Bytes
	openBytes = reader.OpenWithPassword
	drawPage  = render.Page
)

// renderPage draws the current page into the view, or leaves the invitation
// there when there is nothing to draw.
func (s *state) renderPage() {
	s.railView, s.railMore = nil, false
	// ⛔ The Workflow tab is not about the open document: it has a graph of its
	// own, which is worked on with no document at all.
	if s.tools.open == groupWorkflow {
		s.show(s.flowSurface())
		return
	}
	if s.doc == nil {
		s.show(s.empty)
		return
	}
	if s.showingForm && s.form != nil {
		s.show(s.form.panel(s))
		return
	}
	src, raw, msg := s.reopenWithBytes()
	if msg != "" {
		s.show(toolkit.NewLabel(msg))
		return
	}
	s.src = src
	if s.at > src.PageCount() {
		s.at = src.PageCount()
	}
	if s.at < 1 {
		s.at = 1
	}
	// A reading of the page is read out of the document written and read back,
	// like the picture of it, so what is listed is what would come out of Save.
	if s.tools.reading.Get() != "" {
		s.show(s.readingView(src))
		return
	}
	// The rail is settled BEFORE the pages are drawn, because the viewer is
	// given the room the rail leaves it and draws each page to fill it.
	stamp := stampOf(raw)
	s.docStamp = stamp
	s.railView, s.railMore = s.rail(src, stamp)
	// The viewer is put in the band first and given its bounds, because the
	// size it draws each page at comes from PageRect — which is geometry, and
	// geometry a widget has not been laid out into is zero.
	s.show(s.pv)
	s.pageMore = s.showPages(src, stamp)
}

// show puts a widget in the view band, with the tool panel beside it when a
// group is open.
//
// Beside, and not over it: every verb in the panel changes the document, and
// the document is drawn from what would come out of Save — so setting a crop
// box and watching the page come back cropped is the whole of what the control
// is for, and a panel that covered the page would hide it.
func (s *state) show(w toolkit.Widget) {
	// Kept, because the rail fills in over several frames and each of those
	// frames has to put the band back together around whatever it is holding.
	s.shown = w
	// Wrapped in the toolkit's own popover host, which is what draws a list a
	// drop-down has opened on top of everything and offers it the next press
	// before anything under it sees one. Without it a list opens onto nothing:
	// the chevron works and no option can be chosen.
	s.view = toolkit.NewPopoverHost(s.arrange(w))
	// Laid out here rather than only when it is painted, because a press can
	// arrive before the next frame does: the view is built afresh by every
	// change, and a widget nobody has given bounds to is under no point at
	// all, so the press after a change would land on nothing.
	s.view.SetBounds(painter.Rect{X: margin, Y: s.viewTop(), W: s.viewW(), H: s.viewH()})
}

// arrange is the view band's contents: the page, and the tool panel beside it
// when a group is open.
func (s *state) arrange(w toolkit.Widget) toolkit.Widget {
	page := toolkit.NewFrame(w)
	if s.railView == nil && s.tools.open == "" {
		return page
	}
	// ⛔ A Splitter and not an HBox, which is the difference between a rail the
	// reader can widen and one they cannot. The rail goes on the left, where a
	// reader looks first and where every document viewer has put it; the page
	// takes whatever the rail and the panel leave.
	//
	// The width lives in s.railWidth, which the splitter WRITES as the divider
	// moves — so the band is rebuilt on every refresh without the reader's
	// choice being rebuilt with it.
	// ⛔ Remembered, because the workbench publishes WHICH divider is the rail's
	// and railView is nil for the whole of a resize: moving the divider throws
	// the minipages away so they can be drawn again at the new width, while the
	// splitter on the screen still has its rail pane. A harness reading railView
	// would be told the rail had gone at exactly the moment it is asking whether
	// the drag worked.
	s.railPane = s.railView != nil
	var panes []*toolkit.SplitPane
	if s.railView != nil {
		panes = append(panes, &toolkit.SplitPane{
			Widget: toolkit.NewFrame(s.railView),
			Name:   "the minipages",
			Size:   s.railWidth,
			Min:    railMinW,
			Max:    railMaxW,
			// Collapsible, so a double-click puts the rail away and another
			// brings it back at the width it had. A reader who wants the whole
			// window for the page should not have to drag it to nothing.
			Collapsible: true,
		})
	}
	panes = append(panes, &toolkit.SplitPane{Widget: page, Name: "the page", Weight: mvvm.NewObservable(1)})
	if s.tools.open != "" {
		panes = append(panes, &toolkit.SplitPane{
			Widget: toolkit.NewFrame(s.body()),
			Name:   "the settings",
			Size:   mvvm.NewObservable(panelLogicalW),
			Min:    panelLogicalW,
			Max:    panelLogicalW,
		})
	}
	sp := toolkit.NewSplitter(false, panes...)
	// ⛔ The pictures are re-made when the GESTURE ends, not while it runs. Each
	// minipage is a page rendered at the rail's width, so re-rendering them on
	// every frame of a drag would render the whole window's worth of pages
	// dozens of times on the way to a width the reader has not chosen yet.
	// Until then the tiles are the old pictures scaled into the new boxes,
	// which is what a Thumbnail does anyway.
	sp.OnResized = func([]int) { s.remakeRail() }
	return sp
}

// remakeRail throws away the minipages so they are drawn again at the rail's
// new width. The tiles themselves were already rebuilt when the width changed
// (the Subscribe in newState); this is the half that costs rendering.
func (s *state) remakeRail() {
	if s.thumbs != nil {
		s.thumbs.pix, s.thumbs.size = map[int][]byte{}, map[int][2]int{}
	}
	s.railView, s.railMore = nil, false
	s.dirty = true
}

// pageW is how much width the page has: the whole band, less the panel when
// one is open. The page is scaled to fit what is left, so opening a group
// shrinks the page rather than pushing it off the edge.
// viewW and viewH are the band under the strip, in the surface's own pixels.
// They follow s.w and s.h so the workbench fills whatever it is given.
func (s *state) viewW() int { return s.w - 2*margin }
func (s *state) viewH() int { return s.h - s.viewTop() - statusH() - margin }

// resize lays the workbench out on a new surface. The size arrives in DEVICE
// pixels -- the caller has already multiplied by the screen's pixel ratio --
// because everything here is drawn by us into a framebuffer, and a framebuffer
// smaller than the screen is a framebuffer the browser has to stretch. That
// stretch is what made the text look soft.
//
// A surface too small to hold the bands is refused rather than laid out
// negative: a window dragged to nothing should leave the last good layout
// standing, not a frame of arithmetic errors.
func (s *state) resize(w, h int) bool {
	if w < minSurfaceW() || h < s.minSurfaceH() {
		return false
	}
	if w == s.w && h == s.h {
		return false
	}
	s.w, s.h = w, h
	s.refresh()
	return true
}

// pageW is how much width the page has: the whole band, less the rail and the
// panel beside it and the divider between each.
//
// ⛔ It reads the rail's LIVE width, not a constant. This is the number the
// published band rect is cut from and the one blankPages and the
// page-as-a-picture verb scale by, so a rail the reader has widened and a
// pageW that still describes the old one is a page measured against a band it
// is no longer in.
func (s *state) pageW() int {
	w := s.viewW()
	if s.railView != nil {
		w -= s.railPx() + toolkit.Scaled(toolkit.SplitterHandleW)
	}
	if s.tools.open != "" {
		w -= panelW + toolkit.Scaled(toolkit.SplitterHandleW)
	}
	return w
}

// pageBudget is how long one page may be drawn for before what has been drawn
// so far is shown instead. A handful of pages take minutes — of the 59 432
// pages the renderer was measured against, 1 131 were still going after twenty
// seconds and one took two hundred and seventy-three — and a window that stops
// answering for that long reads as broken rather than as busy.
const pageBudget = 5 * time.Second

// fitScale is how much to magnify the page so that it fills the view without
// spilling out of it.
func (s *state) fitScale(src *reader.Document) float64 {
	// The page number is clamped before this is called, and pageSize always
	// falls back on a real paper size, so neither can go wrong here.
	page, _ := src.Page(s.at)
	w, h := pageSize(src, page)
	byWidth := float64(s.pageW()-2*margin) / w
	byHeight := float64(s.viewH()-2*margin) / h
	if byWidth < byHeight {
		return byWidth
	}
	return byHeight
}

// pageSize is how large a page is, in points, the way it will be shown.
func pageSize(src *reader.Document, page reader.Dict) (w, h float64) {
	box := [4]float64{0, 0, 612, 792}
	for _, key := range []reader.Name{"CropBox", "MediaBox"} {
		o, _ := src.Resolve(page.Get(key))
		arr, ok := reader.ToArray(o)
		if !ok || len(arr) < 4 {
			continue
		}
		good := true
		for i := 0; i < 4; i++ {
			e, _ := src.Resolve(arr[i])
			v, ok := reader.ToFloat(e)
			if !ok {
				good = false
				break
			}
			box[i] = v
		}
		if good {
			break
		}
	}
	w, h = box[2]-box[0], box[3]-box[1]
	if w < 0 {
		w = -w
	}
	if h < 0 {
		h = -h
	}
	rot, _ := reader.ToInt(mustResolve(src, page.Get("Rotate")))
	if (rot/90)%2 != 0 {
		w, h = h, w
	}
	return w, h
}

// mustResolve follows a reference; a document that opened cannot fail to.
func mustResolve(src *reader.Document, o reader.Object) reader.Object {
	out, _ := src.Resolve(o)
	return out
}

// draw paints the whole workbench.
func (s *state) draw(buf []byte) {
	fillBG(buf, s.theme.Background)
	p := painter.NewPixelPainter(buf, s.w, s.h)
	s.layOutRibbon()
	s.ribbon.Draw(p, s.theme)
	s.status.SetBounds(painter.Rect{X: 0, Y: s.h - statusH(), W: s.w, H: statusH()})
	s.status.Draw(p, s.theme)
	// The view before the ribbon's pop-overs, because a list opened near the
	// foot of the panel is drawn over whatever is below it — and below it is
	// the status line.
	s.view.SetBounds(painter.Rect{X: margin, Y: s.viewTop(), W: s.viewW(), H: s.viewH()})
	s.view.Draw(p, s.theme)
	// ⛔ Over the page and UNDER everything the reader opened. A highlight is
	// part of the page as far as a reader is concerned, so a pop-over, a menu
	// or a tooltip still comes forward over it.
	s.drawSelection(p)
	// ⛔ LAST, AND OUTSIDE THE RIBBON'S OWN RECTANGLE. A folded group's pop-up,
	// a tooltip and the keytips are drawn over everything else, so they belong
	// after the page. The view is wrapped in a PopoverHost of its own, but the
	// ribbon is not under it: a host without one has to call this itself, and
	// without the call the group that folded into a button opens onto nothing.
	s.ribbon.DrawPopover(p, s.theme)
	// ⛔ After the ribbon's own pop-overs, because this is the one thing on the
	// canvas that a reader opened deliberately and that stands over everything
	// until they choose from it or press elsewhere.
	if s.menu != nil {
		// Re-stated each frame: the window can be resized while a menu is up,
		// and the menu keeps itself inside the surface it is given.
		s.menu.SetBounds(painter.Rect{W: s.w, H: s.h})
		s.menu.Draw(p, s.theme)
	}
}

// layOutRibbon puts the ribbon across the top. Flush with the edges: it is the
// window's command surface rather than a widget floating in the margin, and its
// own bounds at the origin are what make a surface point and a ribbon point the
// same number.
func (s *state) layOutRibbon() {
	s.ribbon.SetBounds(painter.Rect{X: 0, Y: 0, W: s.w, H: s.toolbarH()})
}

// pointer sends a press, a move or a release to the strip and to the view.
//
// Both, because the view is where every control that is not on the strip now
// lives — a panel that got no events would be a picture of controls rather
// than controls — and because a widget that is not under the point ignores
// what it is handed anyway.
func (s *state) pointer(kind toolkit.EventKind, x, y int) bool {
	// The ribbon is laid out here as well as in draw, because a press can
	// arrive before the first frame does and a widget with no bounds is under
	// no point at all.
	s.layOutRibbon()
	if kind == toolkit.EventClick && s.menu != nil {
		// ⛔ AN OPEN MENU TAKES THE PRESS BEFORE ANYTHING ELSE, and the press
		// closes it either way. It is drawn over the page and the rail, so a
		// press in it is a press they would otherwise take — the row would do
		// nothing and the page under it would turn, which is the defect the
		// ribbon's own pop-overs already carry this note about. Kept apart from
		// the ribbon's, because this menu is drawn after even those.
		menu := s.menu
		s.closeContextMenu()
		if menu.MenuBounds().Contains(x, y) {
			hit(menu, kind, x, y)
			return true
		}
	}
	if kind == toolkit.EventClick {
		// ⛔ THE RIBBON'S POP-OVERS ARE OFFERED THE PRESS FIRST. What a folded
		// group opened is drawn outside the ribbon's own rectangle and over
		// the page, so a press in it is a press the page would otherwise take:
		// the option would do nothing and the page under it would turn.
		if s.ribbon.PopoverClick(x, y) {
			s.dirty = true
			return true
		}
		// Nothing under the pointer takes the caret away from the box that
		// has it. The toolkit moves focus on a click by walking the container
		// for its focusable descendants, and that walk cannot see into a
		// scroll view or through a form field — so a press on a second box
		// leaves the first one focused too, and every letter typed after it
		// goes into the first. Clearing them all first leaves exactly the one
		// this press lands in.
		s.settle()
	}
	if kind == toolkit.EventMouseMove {
		s.overRibbon = y < s.toolbarH()
	}
	view := s.view // a control may put another view in its place
	hit(s.ribbon, kind, x, y)
	hit(view, kind, x, y)
	return true
}

// hit sends a pointer event to a widget in that widget's own coordinates.
//
// A container reads the point it is given as local to itself and adds its own
// origin back on before hit-testing its children, so what has to arrive is the
// press with that origin taken off. Handing over the surface point instead
// moves every press down the screen by the widget's own top edge: on a strip
// eight pixels from the top that is a near miss, and on a panel that starts
// forty-six pixels down it is a press on the wrong row.
func hit(w toolkit.Widget, kind toolkit.EventKind, x, y int) {
	b := w.Bounds()
	w.OnEvent(toolkit.Event{Kind: kind, X: x - b.X, Y: y - b.Y})
}

// handleClick routes a press to whatever is under it.
func (s *state) handleClick(x, y int) bool {
	s.pressing = true
	// ⛔ A press that lands ON A PAGE begins a selection and goes no further:
	// dragging across words is what that gesture means in every reader, and
	// the page itself has nothing else it does with a press. Anywhere else —
	// the scrollbar, the rail, the ribbon, a form being filled in — the widget
	// under the pointer gets it exactly as before.
	if s.beginSelect(x, y) {
		return true
	}
	return s.pointer(toolkit.EventClick, x, y)
}

// handleMove routes a pointer move — as a DRAG while a button is down.
//
// ⛔⛔ THE WORKBENCH SENT NO DRAG AT ALL, and so nothing in it could be
// dragged. The toolkit has two events for a moving pointer and they mean
// different things: EventMouseMove is a pointer passing over, and
// EventMouseDrag is "the mouse moved while a button is still pressed... the
// initial button press was already dispatched as EventClick" (widget.go:69).
// A Splitter grabs its divider on the press and then moves it on the DRAG, so
// a workbench that only ever sent moves grabbed the divider, was told nothing,
// and let go — the bar looked alive and could not be shifted a pixel.
//
// The browser hands over a move without saying which buttons are down, so the
// press is remembered here. It is cleared on release and whenever the pointer
// comes back over the window having been let go elsewhere, which is the case a
// flag alone gets wrong.
func (s *state) handleMove(x, y int) bool {
	if s.dragSelect(x, y) {
		return true
	}
	if s.pressing {
		return s.pointer(toolkit.EventMouseDrag, x, y)
	}
	return s.pointer(toolkit.EventMouseMove, x, y)
}

// handleRelease routes a release.
func (s *state) handleRelease(x, y int) bool {
	if s.endSelect(x, y) {
		s.pressing = false
		return true
	}
	ok := s.pointer(toolkit.EventMouseUp, x, y)
	s.pressing = false
	return ok
}

// handleChar puts a printable character into the box being typed into; with
// nothing being typed into, the workbench has nowhere to put it.
func (s *state) handleChar(text string) bool {
	return s.toCaret(toolkit.Event{Kind: toolkit.EventChar, Code: text})
}

// toCaret hands a keystroke to the box that has the caret, and reports whether
// there was one to hand it to.
//
// The box is addressed directly rather than through the toolkit's own focus
// walk, because that walk cannot reach it: it descends through a widget only
// when the widget can enumerate its focusable children, and neither ScrollView
// nor FormField does — so a control inside a scrolling panel, which is where
// every control here lives, is invisible to it. The workbench knows which
// boxes it built and which one was last pressed, so it says so.
func (s *state) toCaret(ev toolkit.Event) bool {
	e := s.caret()
	if e == nil {
		return false
	}
	e.OnEvent(ev)
	s.dirty = true
	return true
}

// caret is the box being typed into, or nil when nothing is. It is what
// decides who an arrow key belongs to: a word somebody is in the middle of
// writing, or the pages.
func (s *state) caret() *toolkit.Entry {
	for _, e := range slices.Concat(s.typing, s.flow.typing) {
		if e.Focused() {
			return e
		}
	}
	return nil
}

// editing reports whether anything is being typed into.
func (s *state) editing() bool { return s.caret() != nil }

// handleKeyDown moves between pages with the arrow keys, unless something is
// being typed into, in which case the key belongs to that.
func (s *state) handleKeyDown(key string) bool {
	if s.toCaret(toolkit.Event{Kind: toolkit.EventKeyDown, Code: key}) {
		return true
	}
	switch key {
	case "Delete", "Backspace":
		return s.flowDelete()
	case "ArrowLeft", "PageUp":
		s.step(-1)
		return true
	case "ArrowRight", "PageDown":
		s.step(1)
		return true
	case "Escape":
		// Letting go of a selection is the one thing a reader expects Escape
		// to do while text is lit, and it reports whether there was any — so
		// Escape with nothing selected still reaches whatever else wants it.
		return s.clearSelection()
	}
	return false
}

// fillBG paints the whole buffer one colour, which is what a scene starts
// from: the widgets draw over it.
func fillBG(buf []byte, c toolkit.RGBA) {
	for i := 0; i+3 < len(buf); i += 4 {
		buf[i], buf[i+1], buf[i+2], buf[i+3] = c.R, c.G, c.B, c.A
	}
}
