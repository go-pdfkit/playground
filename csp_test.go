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

// The policy lets the wasm compile ('wasm-unsafe-eval') but never lets script
// text run as code: no 'unsafe-eval' of its own.
func TestThePolicyNamesNoUnsafeEval(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	if !strings.Contains(s, "'wasm-unsafe-eval'") {
		t.Fatal("the control is blind: the policy no longer names 'wasm-unsafe-eval'")
	}
	if strings.Contains(s, "'unsafe-eval'") {
		t.Error("the policy allows 'unsafe-eval'")
	}
}

// The service worker's cache is bounded and keeps the shell.
func TestTheServiceWorkerBoundsItsCache(t *testing.T) {
	sw, err := os.ReadFile(filepath.Join("web", "sw.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"MAX_ENTRIES", "function trim(", "then(() => trim(c))", "c.delete(r)",
		"MAX_ENTRY_BYTES", "function keepable(", "keepable(e.request, res)", "content-length"} {
		if !strings.Contains(string(sw), want) {
			t.Errorf("the service worker's cache is unbounded: %q is gone", want)
		}
	}
}

// The policy does not allow inline script, so the page holds none: every
// <script> names a file, and the policy names no 'unsafe-inline' for scripts.
// The bootstrap lives in web/boot.js, and the offline shell lists it.
func TestThePageRunsNoInlineScript(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	i := strings.Index(s, "script-src")
	if i < 0 {
		t.Fatal("the policy has no script-src")
	}
	if directive := s[i : i+strings.Index(s[i:], ";")]; strings.Contains(directive, "unsafe-inline") {
		t.Errorf("script-src allows inline script: %s", directive)
	}
	for rest := s; ; {
		j := strings.Index(rest, "<script")
		if j < 0 {
			break
		}
		tag := rest[j : j+strings.Index(rest[j:], ">")+1]
		if !strings.Contains(tag, " src=") {
			t.Errorf("an inline script: %s", tag)
		}
		rest = rest[j+len(tag):]
	}
	boot, err := os.ReadFile(filepath.Join("web", "boot.js"))
	if err != nil || len(boot) == 0 {
		t.Fatalf("web/boot.js: %v", err)
	}
	if !strings.Contains(s, `src="boot.js"`) {
		t.Error("the page does not load boot.js")
	}
	sw, err := os.ReadFile(filepath.Join("web", "sw.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sw), "'./boot.js'") {
		t.Error("the service worker's offline shell lacks boot.js")
	}
}
