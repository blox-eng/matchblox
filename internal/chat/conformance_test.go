package chat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// decoders makes each agent's decoder for one recorded CLI version.
var decoders = map[string]func(version string, counts *Counts) Decoder{
	"claude": func(_ string, counts *Counts) Decoder { return NewClaude(counts) },
	"codex":  NewCodex,
}

// TestConformance decodes every recorded fixture and compares the entries
// with the golden file beside it. A recorded fixture gives no unknown row.
func TestConformance(t *testing.T) {
	for agent, newDecoder := range decoders {
		paths, err := filepath.Glob(filepath.Join("testdata", "transcripts", agent, "*", "*.jsonl"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no %s fixtures: %v", agent, err)
		}
		for _, path := range paths {
			t.Run(strings.TrimPrefix(path, "testdata/transcripts/"), func(t *testing.T) {
				dec := newDecoder(filepath.Base(filepath.Dir(path)), &Counts{})
				got := decodeFile(t, path, dec)
				for _, e := range got {
					if e.Kind == KindUnknown {
						t.Errorf("an unknown row at %s", e.At)
					}
				}
				b, err := json.MarshalIndent(got, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				b = append(b, '\n')
				golden := strings.TrimSuffix(path, ".jsonl") + ".golden.json"
				if *update {
					if err := os.WriteFile(golden, b, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(b, want) {
					t.Errorf("entries differ from %s; run with -update and read the diff", golden)
				}
			})
		}
	}
}

func decodeFile(t *testing.T, path string, dec Decoder) []Entry {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var out []Entry
	var off int64
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			out = append(out, dec.Decode(bytes.TrimSuffix(line, []byte("\n")), "0:"+strconv.FormatInt(off, 10))...)
			off += int64(len(line))
		}
		if err != nil {
			return out
		}
	}
}
