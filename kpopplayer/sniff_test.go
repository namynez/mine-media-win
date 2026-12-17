package main

import (
	"os"
	"testing"
)

func TestSniffFormats(t *testing.T) {
	rd := func(p string) []byte { b, err := os.ReadFile(p); if err != nil { t.Skip(err) }; return b }
	cases := map[string][][]byte{
		"frag": {rd("/tmp/hlst2/frag.m4a")},
		"dash": {rd("/tmp/hlst2/dash/out-stream0.mp4")},
		"id3":  {rd("/tmp/hlst2/p1.aac"), rd("/tmp/hlst2/p2.aac")},
	}
	for k, parts := range cases {
		out, err := hlsToM4A(parts, false)
		if err != nil { t.Fatalf("%s: %v", k, err) }
		os.WriteFile("/tmp/hlst2/"+k+".out.m4a", out, 0644)
	}
}
