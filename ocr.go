// The Marks tab's scan group: "Load OCR model" and "Make it searchable".
//
// ⛔ THE MODEL IS NEVER BUNDLED AND NEVER FETCHED. It is a 4 MB tesseract
// .traineddata file the person chooses, so the page ships without it and makes
// no request they did not ask for. What they chose is compared with the two
// digests ocrmodel pins and the status line says which it is (a "fast" or "best"
// English model, or a file ocrmodel cannot vouch for); either way it is run, as
// ocrmodel.Load documents: whoever picked the file chose to trust it.
//
// ⛔ THE PAGE CAP. A page is drawn at most ocrMaxPixels big before it is read,
// below the 16 Mpx the wasm build can hold, and ops lowers the resolution to
// fit and says so (a "dpi-reduced" warning) rather than failing.

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/go-pdfkit/ops"
	"github.com/go-pdfkit/ops/ocrmodel"
)

// ocrMaxPixels bounds one page's raster in the browser.
const ocrMaxPixels = 12_000_000

// ocrTimeout bounds one run: the page is blocked while it reads.
const ocrTimeout = 10 * time.Minute

// ocrRun is Doc.OCR, replaceable so a test can watch it fail.
var ocrRun = (*ops.Doc).OCR

// ocrLoad and ocrVerify are ocrmodel's, replaceable because a test has no 4 MB
// model to hand them.
var (
	ocrLoad   = ocrmodel.Load
	ocrVerify = ocrmodel.Verify
)

// ocrChoose asks for the model file.
func (s *state) ocrChoose() {
	s.host.OpenCapped(ocrmodel.MaxBytes, func(name string, data []byte, tooLarge bool) {
		if tooLarge || len(data) > ocrmodel.MaxBytes {
			s.fail("that file is too large to be an OCR model — the limit is 32 MiB")
			return
		}
		rec, err := ocrLoad(data)
		if err != nil {
			s.fail("this is not a usable .traineddata file")
			return
		}
		s.flow.recognizer = rec
		kind := "an unpinned model"
		for _, q := range []ocrmodel.Quality{ocrmodel.Fast, ocrmodel.Best} {
			if ocrVerify(q, data) == nil {
				kind = "the pinned English " + string(q) + " model"
			}
		}
		s.ocrName = name
		s.note = "OCR model " + name + " loaded (" + kind + ")"
		s.refresh()
	})
}

// ocr reads every page and draws the words over it, invisibly.
func (s *state) ocr() {
	if s.flow.recognizer == nil {
		s.fail("choose \"Load OCR model\" first — the model is not bundled")
		return
	}
	var res *ops.OCRResult
	ctx, cancel := context.WithTimeout(context.Background(), ocrTimeout)
	defer cancel()
	if !s.changeSaying("", func(d *ops.Doc) error {
		r, err := ocrRun(d, ctx, s.flow.recognizer, ops.OCROptions{MaxPixels: ocrMaxPixels})
		res = r
		return err
	}) {
		return
	}
	read, words := 0, 0
	for _, p := range res.Pages {
		if p.Skipped == "" {
			read++
			words += p.Words
		}
	}
	note := fmt.Sprintf("read %d page", read)
	if read != 1 {
		note += "s"
	}
	note += fmt.Sprintf(", %d words made searchable", words)
	if n := len(res.Warnings); n > 0 {
		note += fmt.Sprintf("; %d warning", n)
		if n != 1 {
			note += "s"
		}
		note += ": " + res.Warnings[0].Kind
	}
	s.note = note
	s.refresh()
}
