package main

import (
	"os"
	"strings"
	"testing"

	"github.com/go-widgets/toolkit"
)

// The known defect (go-pdfkit/ops#133) is said beside the Redact verb, before
// anything is redacted or saved, with the way to the issue.
func TestTheRedactionWarningIsBesideTheVerb(t *testing.T) {
	s, h := opened(t, 1)
	openGroup(t, s, groupMarkUp)

	column := newColumn()
	s.redactNotice(column)
	rows := column.box.Children()
	if len(rows) != 2 {
		t.Fatalf("the notice has %d rows", len(rows))
	}
	warning, ok := rows[0].(*toolkit.Label)
	if !ok || warning.Text().Get() != redactWarning || !warning.Wrap {
		t.Fatalf("the first row is not the wrapped warning: %#v", rows[0])
	}
	read, ok := rows[1].(*toolkit.Button)
	if !ok {
		t.Fatalf("the second row is not a button: %#v", rows[1])
	}
	read.OnClick()
	if len(h.browsed) != 1 || h.browsed[0] != redactIssueURL {
		t.Errorf("the button opened %q", h.browsed)
	}
}

// The panel that is actually built carries the warning at its top, under one
// blank row.
func TestTheMarkUpPanelStartsWithTheRedactionWarning(t *testing.T) {
	s, _ := opened(t, 1)
	first := s.markUpGroup().box.Children()[1]
	if l, ok := first.(*toolkit.Label); !ok || l.Text().Get() != redactWarning {
		t.Errorf("the Mark up panel does not start with the warning: %#v", first)
	}
}

// The loading page says it too, with a link that can be followed.
func TestThePageSaysTheRedactionWarning(t *testing.T) {
	page, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(string(page)), " ")
	for _, want := range []string{
		"rotated text can stay in the file even when this tool reports success",
		`href="` + redactIssueURL + `"`,
	} {
		if !strings.Contains(said, want) {
			t.Errorf("web/index.html does not hold %q", want)
		}
	}
}
