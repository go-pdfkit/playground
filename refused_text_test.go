package main

import (
	"strings"
	"testing"

	"github.com/go-pdfkit/extract"
	"github.com/go-pdfkit/reader"
)

// ⛔ A page whose text the delivery ceiling refused is not a page with no
// words. The error of extract.Runs was dropped in both readers of it, so the
// selection, the search and the link titles all read the refusal as "nothing
// here" and said nothing.
func refuseRuns(t *testing.T) {
	t.Helper()
	was := extractRuns
	extractRuns = func(*reader.Document, int) ([]extract.Run, error) {
		return nil, extract.ErrTooLarge
	}
	t.Cleanup(func() { extractRuns = was })
}

func TestARefusedPageTextIsSaidOnTheStatusLineBySelection(t *testing.T) {
	s := shown(t, linkedPDF(t))
	refuseRuns(t)
	s.note = ""
	s.runsFor(s.src, 1, [2]uint64{91, 91})
	if !strings.Contains(s.note, "could not be read") || !strings.Contains(s.note, extract.ErrTooLarge.Error()) {
		t.Errorf("a refused page's text was dropped silently: note = %q", s.note)
	}
}

func TestARefusedPageTextIsSaidOnTheStatusLineByLinks(t *testing.T) {
	s := shown(t, linkedPDF(t))
	refuseRuns(t)
	s.note = ""
	s.linkList(s.src)
	if !strings.Contains(s.note, "could not be read") {
		t.Errorf("a refused page's link text was dropped silently: note = %q", s.note)
	}
}

func TestAReadablePageLeavesTheStatusLineAlone(t *testing.T) {
	s := shown(t, linkedPDF(t))
	s.note = "kept"
	s.runsFor(s.src, 1, [2]uint64{92, 92})
	if s.note != "kept" {
		t.Errorf("reading a page changed the note to %q", s.note)
	}
}
