package main

// maxOpenBytes is the largest file the Open pickers read. A tab holds the JS
// copy of a file and the Go copy of it at once, and then the decoded document
// on top, so a file the person did not size up front can take the tab down.
// The size is read from the File object, before a byte of it is read.
const maxOpenBytes = 256 << 20

// overOpenCap reports whether a file of this many bytes is too large to read.
func overOpenCap(size float64) bool { return size > maxOpenBytes }
