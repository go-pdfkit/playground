package main

import (
	"strings"
	"testing"
	"time"
)

// Reading a page's text runs within a budget: a budget already gone is a page
// that cannot be read, said so, not a text of half a page and not a hang.
func TestReadingTextRunsWithinABudget(t *testing.T) {
	s, _ := opened(t, 1)
	old := textBudget
	t.Cleanup(func() { textBudget = old })

	src, msg := s.reopen()
	if msg != "" {
		t.Fatal(msg)
	}
	if _, err := pageText(src, 1); err != nil {
		t.Fatalf("a page read within its budget: %v", err)
	}

	textBudget = -time.Second
	if _, err := pageText(src, 1); err == nil {
		t.Fatal("a page read with no budget left came back without an error")
	}
	s.textAsFile()
	if !strings.Contains(s.note, "cannot be read") {
		t.Errorf("the status line says %q", s.note)
	}
	if s.textView(src) == nil {
		t.Error("the text view gave nothing to show")
	}
}
