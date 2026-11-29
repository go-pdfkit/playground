package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-images/ocr/lstm"
	"github.com/go-pdfkit/ops"
	"github.com/go-pdfkit/ops/ocrmodel"
)

// withOCR replaces the three seams for the length of a test.
func withOCR(t *testing.T,
	run func(*ops.Doc, context.Context, *lstm.Recognizer, ops.OCROptions) (*ops.OCRResult, error),
	load func([]byte) (*lstm.Recognizer, error),
	verify func(ocrmodel.Quality, []byte) error) {
	t.Helper()
	r, l, v := ocrRun, ocrLoad, ocrVerify
	t.Cleanup(func() { ocrRun, ocrLoad, ocrVerify = r, l, v })
	if run != nil {
		ocrRun = run
	}
	if load != nil {
		ocrLoad = load
	}
	if verify != nil {
		ocrVerify = verify
	}
}

func TestOCRNeedsAModelTheNoteSaysWhere(t *testing.T) {
	s, _ := opened(t, 1)
	s.ocr()
	if !strings.Contains(s.note, "Load OCR model") {
		t.Errorf("the note reads %q", s.note)
	}
}

func TestChoosingAModelHoldsItAndSaysWhatItIs(t *testing.T) {
	rec := &lstm.Recognizer{}
	for _, tc := range []struct {
		verify func(ocrmodel.Quality, []byte) error
		want   string
	}{
		{func(q ocrmodel.Quality, _ []byte) error {
			if q == ocrmodel.Best {
				return nil
			}
			return ocrmodel.ErrDigest
		}, "pinned English best model"},
		{func(ocrmodel.Quality, []byte) error { return ocrmodel.ErrDigest }, "an unpinned model"},
	} {
		s, h := opened(t, 1)
		h.p12, h.p12Name = []byte("model"), "eng.traineddata"
		withOCR(t, nil, func([]byte) (*lstm.Recognizer, error) { return rec, nil }, tc.verify)
		s.ocrChoose()
		if s.flow.recognizer != rec || s.ocrName != "eng.traineddata" || !strings.Contains(s.note, tc.want) {
			t.Errorf("held %v as %q, note %q, want %q", s.flow.recognizer, s.ocrName, s.note, tc.want)
		}
	}
}

func TestAFileThatIsNotAModelIsRefusedWithoutQuotingIt(t *testing.T) {
	s, h := opened(t, 1)
	h.p12, h.p12Name = []byte("secret-looking"), "x.traineddata"
	withOCR(t, nil, func([]byte) (*lstm.Recognizer, error) { return nil, errors.New("boom: secret-looking") }, nil)
	s.ocrChoose()
	if s.flow.recognizer != nil || strings.Contains(s.note, "secret-looking") || !strings.Contains(s.note, "not a usable") {
		t.Errorf("held %v, note %q", s.flow.recognizer, s.note)
	}
}

func TestAModelOverTheCapIsRefusedBeforeItIsRead(t *testing.T) {
	s, h := opened(t, 1)
	h.p12 = make([]byte, ocrmodel.MaxBytes+1)
	s.ocrChoose()
	if s.flow.recognizer != nil || !strings.Contains(s.note, "too large") {
		t.Errorf("held %v, note %q", s.flow.recognizer, s.note)
	}
	// And a host that hands over more than the cap it was given.
	over := &careless{fakeHost: h}
	s.host = over
	s.ocrChoose()
	if s.flow.recognizer != nil || !strings.Contains(s.note, "too large") {
		t.Errorf("a careless host: held %v, note %q", s.flow.recognizer, s.note)
	}
}

func TestOCRSaysWhatItReadAndWhatWentWrong(t *testing.T) {
	for _, tc := range []struct {
		res  *ops.OCRResult
		want string
	}{
		{&ops.OCRResult{Pages: []ops.OCRPage{{Page: 1, Words: 5}}}, "read 1 page, 5 words made searchable"},
		{&ops.OCRResult{Pages: []ops.OCRPage{{Page: 1, Words: 5}, {Page: 2, Words: 2}, {Page: 3, Skipped: "has text"}}}, "read 2 pages, 7 words"},
		{&ops.OCRResult{Pages: []ops.OCRPage{{Page: 1, Words: 1}},
			Warnings: []ops.OCRWarning{{Page: 1, Kind: "dpi-reduced"}}}, "1 warning: dpi-reduced"},
		{&ops.OCRResult{Warnings: []ops.OCRWarning{{Kind: "page-error"}, {Kind: "page-error"}}}, "2 warnings: page-error"},
	} {
		s, _ := opened(t, 1)
		s.flow.recognizer = &lstm.Recognizer{}
		var got ops.OCROptions
		withOCR(t, func(_ *ops.Doc, _ context.Context, _ *lstm.Recognizer, o ops.OCROptions) (*ops.OCRResult, error) {
			got = o
			return tc.res, nil
		}, nil, nil)
		s.ocr()
		if !strings.Contains(s.note, tc.want) {
			t.Errorf("the note reads %q, want %q", s.note, tc.want)
		}
		if got.MaxPixels != ocrMaxPixels || got.MaxPixels >= 16_000_000 {
			t.Errorf("the page cap is %d", got.MaxPixels)
		}
	}
}

func TestOCRThatFailsSaysSoAndNeedsADocument(t *testing.T) {
	s, _ := opened(t, 1)
	s.flow.recognizer = &lstm.Recognizer{}
	withOCR(t, func(*ops.Doc, context.Context, *lstm.Recognizer, ops.OCROptions) (*ops.OCRResult, error) {
		return nil, errors.New("no page could be read")
	}, nil, nil)
	s.ocr()
	if !strings.Contains(s.note, "no page could be read") {
		t.Errorf("the note reads %q", s.note)
	}
	empty := newState(surfaceW, surfaceH, &fakeHost{})
	empty.flow.recognizer = &lstm.Recognizer{}
	empty.ocr()
	if !strings.Contains(empty.note, "open a document") {
		t.Errorf("without a document: %q", empty.note)
	}
}

func TestOCRVerbsAreTheRibbonsAndRun(t *testing.T) {
	for _, id := range []string{"ocr", "ocrModel"} {
		if verbs[id].run == nil {
			t.Errorf("the verb %q runs nothing", id)
		}
	}
}
