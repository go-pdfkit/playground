package main

import (
	"strings"
	"testing"

	"github.com/go-images/ocr/lstm"
	"github.com/go-pdfkit/ops/workflow"
	"github.com/go-pdfkit/reader"
)

// bigPagePDF is one blank page of side x side points.
func bigPagePDF(t *testing.T, side int) []byte {
	t.Helper()
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	page := w.Add(reader.Dict{"Type": reader.Name("Page"), "Parent": pagesRef})
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"), "Kids": reader.Array{page},
		"Count":    reader.Integer(1),
		"MediaBox": reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(side), reader.Integer(side)}})
	root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
	out, err := w.Finish(reader.Dict{"Root": root})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// ⛔ The Workflow tab draws an OCRNode's pages in the tab's one thread, so it
// carries the OCR tab's page cap: a page that cannot fit it even at 36 DPI is
// refused, not drawn at ops' sixteen million pixels.
func TestTheWorkflowTabCapsTheOCRNodePage(t *testing.T) {
	f, ids := graphOf(t, "OCRNode", 1)
	f.recognizer = &lstm.Recognizer{}
	// 7000 x 7000 points is 3500 x 3500 = 12.25 million pixels at 36 DPI: under
	// ops' own sixteen million, over the tab's twelve.
	f.inputs[ids[0]] = []workflow.File{{Name: "big.pdf", Data: bigPagePDF(t, 7000)}}
	_, _, err := f.run()
	if err == nil || !strings.Contains(err.Error(), "even at 36 DPI") {
		t.Fatalf("a page over the tab's cap: %v", err)
	}
}
