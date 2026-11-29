package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The page carries a Content-Security-Policy that lets the wasm run and nothing
// leave: no network but its own origin, no plugins, no <base>, no form posts.
func TestThePageCarriesAContentSecurityPolicy(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	i := strings.Index(s, `http-equiv="Content-Security-Policy"`)
	if i < 0 {
		t.Fatal("web/index.html has no Content-Security-Policy")
	}
	if strings.Index(s, "<script") < i {
		t.Fatal("the policy comes after a script, so it does not cover it")
	}
	for _, want := range []string{
		"default-src 'none'", "'wasm-unsafe-eval'", "connect-src 'self'",
		"object-src 'none'", "base-uri 'none'", "form-action 'none'",
	} {
		if !strings.Contains(s[i:], want) {
			t.Errorf("the policy lacks %s", want)
		}
	}
}
