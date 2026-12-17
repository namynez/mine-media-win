package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestHLSToM4A(t *testing.T) {
	root := os.Getenv("HLST")
	if root == "" {
		t.Skip("HLST not set")
	}
	for _, c := range []struct{ dir string; fm bool }{{"ts", false}, {"fm", true}, {"vts", false}} {
		var parts [][]byte
		if c.fm {
			b, _ := os.ReadFile(filepath.Join(root, c.dir, "init.mp4"))
			parts = append(parts, b)
		}
		ms, _ := filepath.Glob(filepath.Join(root, c.dir, "s*"))
		sort.Strings(ms)
		for _, m := range ms {
			if strings.HasSuffix(m, ".m3u8") { continue }
			b, _ := os.ReadFile(m)
			parts = append(parts, b)
		}
		out, err := hlsToM4A(parts, c.fm)
		if err != nil {
			t.Fatalf("%s: %v", c.dir, err)
		}
		os.WriteFile(filepath.Join(root, c.dir+".out.m4a"), out, 0644)
	}
}
