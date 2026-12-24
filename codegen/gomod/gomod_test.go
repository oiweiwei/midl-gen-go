package gomod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":                   "module example.com/r\n\nignore ./test\n\ngo 1.26.0\n\nrequire (\n\tgolang.org/x/text v0.44.0\n)\n",
		"ndr/ndr.go":               "package ndr\n",
		"root.go":                  "package r\nimport _ \"example.com/r/msrpc/epm\"\n",
		"test/t.go":                "package t\nimport _ \"example.com/r/msrpc/samr\"\n",
		"examples/go.mod":          "module example.com/r/examples\n",
		"examples/e.go":            "package main\nimport _ \"example.com/r/msrpc/samr\"\n",
		"msrpc/msrpc.go":           "package msrpc\n",
		"msrpc/dtyp/dtyp.go":       "package dtyp\nimport _ \"example.com/r/ndr\"\n",
		"msrpc/epm/v3/epm.go":      "package epm\nimport _ \"example.com/r/msrpc/dtyp\"\n",
		"msrpc/lsat/lsat.go":       "package lsat\nimport _ \"example.com/r/msrpc/dtyp\"\n",
		"msrpc/samr/v1/samr.go":    "package samr\nimport (\n_ \"example.com/r/msrpc/lsat\"\n_ \"example.com/r/msrpc/dtyp\"\n_ \"golang.org/x/text/encoding\"\n_ \"fmt\"\n)\n",
		"msrpc/samr/testdata/x.go": "package x\nimport _ \"bad.example/x\"\n",
	}
	for p, c := range files {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Write(Options{OutDir: filepath.Join(dir, "msrpc"), ImportsPath: "example.com/r/msrpc/"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Kept, ",") != "dtyp,epm" {
		t.Errorf("kept %v", res.Kept)
	}
	for _, tc := range []struct {
		path string
		want string // "" = must not exist
	}{
		{"msrpc/dtyp/go.mod", ""},
		{"msrpc/epm/go.mod", ""},
		{"msrpc/lsat/go.mod", Header + "\n\nmodule example.com/r/msrpc/lsat\n\ngo 1.26.0\n\nrequire example.com/r " + PlaceholderVersion + "\n"},
		{"msrpc/samr/go.mod", Header + "\n\nmodule example.com/r/msrpc/samr\n\ngo 1.26.0\n\nrequire (\n\texample.com/r " + PlaceholderVersion +
			"\n\texample.com/r/msrpc/lsat " + PlaceholderVersion + "\n\tgolang.org/x/text v0.44.0\n)\n"},
		{"go.work", Header + "\n\ngo 1.26.0\n\nuse (\n\t.\n\t./examples\n\t./msrpc/lsat\n\t./msrpc/samr\n)\n\nreplace (\n\texample.com/r " + PlaceholderVersion + " => .\n\texample.com/r/msrpc/lsat " + PlaceholderVersion +
			" => ./msrpc/lsat\n\texample.com/r/msrpc/samr " + PlaceholderVersion + " => ./msrpc/samr\n)\n"},
	} {
		b, err := os.ReadFile(filepath.Join(dir, tc.path))
		switch {
		case tc.want == "" && err == nil:
			t.Errorf("%s: exists", tc.path)
		case tc.want != "" && string(b) != tc.want:
			t.Errorf("%s:\n%s\nwant:\n%s", tc.path, b, tc.want)
		}
	}
	if len(res.Cycles) != 0 {
		t.Errorf("cycles %v", res.Cycles)
	}
}

func TestParseRootModule(t *testing.T) {
	m, err := ParseRootModule([]byte("module x.com/a // c\n\ngo 1.26.0\nignore ./test\nrequire y.com/b v1.0.0\nrequire (\n\tz.com/c v1.2.0 // indirect\n\tw.com/d v0.1.0\n)\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ got, want string }{
		{m.Path, "x.com/a"}, {m.Go, "1.26.0"}, {strings.Join(m.Ignore, ","), "test"},
		{m.Requires["y.com/b"], "v1.0.0"}, {m.Requires["z.com/c"], "v1.2.0"}, {m.Requires["w.com/d"], "v0.1.0"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q want %q", tc.got, tc.want)
		}
	}
	if !m.Indirect["z.com/c"] || m.Indirect["w.com/d"] || len(m.Indirect) != 1 {
		t.Errorf("indirect %v", m.Indirect)
	}
}

func TestCycles(t *testing.T) {
	for _, tc := range []struct {
		deps map[string][]string
		want int
	}{
		{map[string][]string{"a": {"b"}, "b": {"c"}, "c": nil}, 0},
		{map[string][]string{"a": {"b"}, "b": {"c"}, "c": {"a"}}, 1},
	} {
		var mods []*Module
		for n, d := range tc.deps {
			mods = append(mods, &Module{Dir: n, Deps: d})
		}
		if got := Cycles(mods); len(got) != tc.want {
			t.Errorf("%v: %v", tc.deps, got)
		}
	}
}
