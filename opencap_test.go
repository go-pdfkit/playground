package main

import "testing"

func TestOpenCapRefusesOnlyWhatIsOverIt(t *testing.T) {
	if overOpenCap(maxOpenBytes) {
		t.Error("a file of exactly the cap was refused")
	}
	if !overOpenCap(maxOpenBytes + 1) {
		t.Error("a file one byte over the cap was read")
	}
	if overOpenCap(0) {
		t.Error("an empty file was refused for its size")
	}
}
