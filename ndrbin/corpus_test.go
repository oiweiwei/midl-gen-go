package ndrbin

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// corpusFixture is the format strings MIDL (midl.exe 8.01.0628 under wine) compiled from testdata/corpus.idl.
type corpusFixture struct {
	Type, Proc string
	Offsets    []int
	X64        bool
	Robust     bool
}

func loadCorpus(t *testing.T, name string) *Interface {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "corpus."+name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var f corpusFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	ty, _ := hex.DecodeString(f.Type)
	pr, _ := hex.DecodeString(f.Proc)
	// the offset table lives in a synthetic image-less interface: keep it in a slice.
	i := &Interface{TypeFmt: ty, ProcFmt: pr, Robust: f.Robust, offsets: f.Offsets, X64: f.X64}
	return i
}

var _ = binary.LittleEndian
var _ = strings.ToLower

func TestCorpusDump(t *testing.T) {
	for _, cfg := range []string{"x64-robust", "win32-robust", "win32-no_robust"} {
		i := loadCorpus(t, cfg)
		t.Logf("== %s", cfg)
		for op := range i.offsets {
			p, err := i.Proc(op)
			if err != nil {
				t.Errorf("%s op %d: %v", cfg, op, err)
				continue
			}
			var sb strings.Builder
			for _, prm := range p.Params {
				dir := ""
				if prm.In() {
					dir += "in"
				}
				if prm.Out() {
					dir += "out"
				}
				if prm.Return() {
					dir = "ret"
				}
				sb.WriteString("\n      [" + dir + "] " + prm.Type.Text())
			}
			t.Logf("op %d err=%v newcorr=%v%s", op, p.Err, p.NewCorr, sb.String())
		}
	}
}
