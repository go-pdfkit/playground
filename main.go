// Command app is the workbench: a PDF opened, rearranged, stamped and saved
// entirely inside a browser tab. Nothing is uploaded, because there is nowhere
// to upload it to — the whole of it is this one wasm binary.
//
//go:build js && wasm

package main

import (
	"strings"
	"syscall/js"

	"github.com/go-widgets/webcanvas"
)

func main() {
	a := newWorkbench(browser{})
	publishControls(a.s)
	webcanvas.Run("screen", a)
}

// publishControls puts the workbench's own answer to "where is the control
// called X" on the page, as window.pdfkitControls().
//
// ⛔ It is the seam a canvas does not otherwise have. Everything the workbench
// draws goes into one framebuffer, so a harness driving it has nothing to find
// by name and can only press at coordinates it guessed -- which is what the
// browser check in this repo did, and why it could never say which verb it had
// run. Reading it from the ribbon's own layout is the only answer that cannot
// drift from what is painted.
func publishControls(s *state) {
	js.Global().Set("pdfkitControls", js.FuncOf(func(js.Value, []js.Value) any {
		return s.controlsJSON()
	}))
	// ⛔ AND WHAT THE CONTENTS PANE SAYS, which is the one part of the
	// workbench whose correctness is in its WORDS rather than its geometry. A
	// row of the contents is named by the document — a bookmark's title, or the
	// text a link sits on — so a harness that can only see where things are
	// cannot tell a pane listing the right rows from one listing the wrong
	// ones, and the browser check spent a release unable to see this feature at
	// all because the sample it opened carried nothing to list.
	js.Global().Set("pdfkitContents", js.FuncOf(func(js.Value, []js.Value) any {
		return s.contentsJSON()
	}))
}

// ⛔ pixelRatio USED TO BE HERE, reading window.devicePixelRatio once at
// startup and handing it to newWorkbench. webcanvas reads it instead, tells
// the workbench through SetPixelRatio, and tells it AGAIN when a browser zoom
// or another display changes it — which a number read once could not do.

// browser is the page this runs in: it opens the file picker and hands a
// finished document back through a download.
type browser struct{}

// Open shows the file picker and calls back with what was chosen. The picker
// is an <input type=file> the page already carries, so the click that reaches
// it is the one the person made — which is what browsers require.
func (browser) Open(done func(name string, data []byte)) {
	input := js.Global().Get("document").Call("getElementById", "file")
	if input.IsNull() || input.IsUndefined() {
		return
	}
	var onChange js.Func
	onChange = js.FuncOf(func(this js.Value, _ []js.Value) any {
		delete(pending, "file")
		defer onChange.Release()
		files := input.Get("files")
		if files.Length() == 0 {
			return nil
		}
		file := files.Index(0)
		name := file.Get("name").String()
		if overOpenCap(file.Get("size").Float()) {
			// Never read: the callback gets no bytes and says it cannot open.
			input.Set("value", "")
			done(name, nil)
			return nil
		}
		read(file, func(data []byte) {
			// The same file may be chosen twice running; clearing the value
			// makes the second choice raise an event of its own.
			input.Set("value", "")
			done(name, data)
		})
		return nil
	})
	arm(input, "file", onChange)
	input.Call("click")
}

// OpenMany shows the picker that takes several files and calls back with all of
// them, in the order the picker reports.
//
// ⛔ A SECOND INPUT, carrying `multiple`. The one above stays single because
// every other verb that asks for a file wants exactly one, and a picker that
// allowed several would hand back a list the code took the first of in silence.
//
// ⛔ THE BYTES ARRIVE OUT OF ORDER AND LEAVE IN ORDER. Each file is read through
// a promise of its own, so a small one chosen second can arrive first; each
// result is written to its own slot and the callback waits for the count rather
// than for the last promise. Appending as they arrived would merge five scans
// in the order of their SIZES.
func (browser) OpenMany(done func([]chosen)) {
	input := js.Global().Get("document").Call("getElementById", "files")
	if input.IsNull() || input.IsUndefined() {
		return
	}
	var onChange js.Func
	onChange = js.FuncOf(func(this js.Value, _ []js.Value) any {
		delete(pending, "files")
		defer onChange.Release()
		files := input.Get("files")
		n := files.Length()
		if n == 0 {
			return nil
		}
		out := make([]chosen, n)
		left := n
		for i := range n {
			file := files.Index(i)
			out[i].name = file.Get("name").String()
			if overOpenCap(file.Get("size").Float()) {
				// Never read; it arrives as a file of no bytes.
				left--
				if left == 0 {
					input.Set("value", "")
					done(out)
				}
				continue
			}
			read(file, func(data []byte) {
				out[i].data = data
				left--
				if left > 0 {
					return
				}
				// The same files may be chosen twice running; clearing the
				// value makes the second choice raise an event of its own.
				input.Set("value", "")
				done(out)
			})
		}
		return nil
	})
	arm(input, "files", onChange)
	input.Call("click")
}

// OpenCapped shows the certificate picker and calls back with the file, unless
// it is larger than max: its SIZE is read first, from the File object, and a
// larger one is never read at all — the callback gets tooLarge and no bytes.
func (browser) OpenCapped(max int, done func(name string, data []byte, tooLarge bool)) {
	input := js.Global().Get("document").Call("getElementById", "p12")
	if input.IsNull() || input.IsUndefined() {
		return
	}
	var onChange js.Func
	onChange = js.FuncOf(func(this js.Value, _ []js.Value) any {
		delete(pending, "p12")
		defer onChange.Release()
		files := input.Get("files")
		if files.Length() == 0 {
			return nil
		}
		file := files.Index(0)
		name := file.Get("name").String()
		if file.Get("size").Float() > float64(max) {
			input.Set("value", "")
			done(name, nil, true)
			return nil
		}
		read(file, func(data []byte) {
			input.Set("value", "")
			done(name, data, false)
		})
		return nil
	})
	arm(input, "p12", onChange)
	input.Call("click")
}

// read pulls the bytes out of a File, which the browser only hands over
// through a promise.
//
// ⛔ The JS copy is zeroed once the Go copy is made — a certificate must not
// linger in a buffer the garbage collector frees without clearing — and both
// callbacks are released, whichever way the promise went.
func read(file js.Value, done func([]byte)) {
	var then, fail js.Func
	release := func() {
		then.Release()
		fail.Release()
	}
	then = js.FuncOf(func(this js.Value, args []js.Value) any {
		defer release()
		buf := js.Global().Get("Uint8Array").New(args[0])
		data := make([]byte, buf.Length())
		js.CopyBytesToGo(data, buf)
		buf.Call("fill", 0)
		done(data)
		return nil
	})
	fail = js.FuncOf(func(this js.Value, _ []js.Value) any {
		defer release()
		return nil
	})
	file.Call("arrayBuffer").Call("then", then, fail)
}

// pending holds the change listener each picker has armed and not yet seen
// fire, by input id. A picker that is cancelled never fires its listener, so
// without this each cancel left one behind and the next choice read the file
// once per cancel.
var pending = map[string]js.Func{}

// arm makes f the one listener of input's next change, taking down any a
// cancelled picker left.
func arm(input js.Value, id string, f js.Func) {
	if old, ok := pending[id]; ok {
		input.Call("removeEventListener", "change", old)
		old.Release()
	}
	pending[id] = f
	input.Call("addEventListener", "change", f, map[string]any{"once": true})
}

// Save hands a file to the person as a download. The blob is made from a copy
// of the bytes, since the Go side may write over its own buffer.
func (browser) Save(name string, data []byte) {
	buf := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(buf, data)
	parts := js.Global().Get("Array").New(1)
	parts.SetIndex(0, buf)
	blob := js.Global().Get("Blob").New(parts, map[string]any{"type": mimeOf(name)})
	url := js.Global().Get("URL").Call("createObjectURL", blob)
	link := js.Global().Get("document").Call("createElement", "a")
	link.Set("href", url)
	link.Set("download", name)
	link.Call("click")
	js.Global().Get("URL").Call("revokeObjectURL", url)
}

// Browse opens an address in another tab, which gets no handle back on this one.
func (browser) Browse(url string) {
	js.Global().Call("open", url, "_blank", "noopener,noreferrer")
}

// mimeOf is what a file handed back is, taken from what it is called.
//
// Not everything the workbench hands over is a document: a picture pulled off
// a page is a picture, and a browser told it is a PDF opens it in a PDF viewer
// that cannot read it.
func mimeOf(name string) string {
	switch {
	case strings.HasSuffix(name, ".jpg"):
		return "image/jpeg"
	case strings.HasSuffix(name, ".jp2"):
		return "image/jp2"
	case strings.HasSuffix(name, ".jbig2"):
		return "image/x-jbig2"
	case strings.HasSuffix(name, ".zip"):
		return "application/zip"
	case strings.HasSuffix(name, ".json"):
		return "application/json"
	case strings.HasSuffix(name, ".samples"):
		return "application/octet-stream"
	}
	return "application/pdf"
}
