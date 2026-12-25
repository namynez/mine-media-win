package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 받아 둔 실제 목록(TD_AB_DIR: adg_specific.txt·adg_general_extensions.txt·scriptlets.corelibs.json)이 있을 때만
func TestAbConvertReal(t *testing.T) {
	dir := os.Getenv("TD_AB_DIR")
	if dir == "" {
		t.Skip("TD_AB_DIR 없음")
	}
	a, _ := os.ReadFile(dir + "/adg_specific.txt")
	b, _ := os.ReadFile(dir + "/adg_general_extensions.txt")
	c, _ := os.ReadFile(dir + "/scriptlets.corelibs.json")
	r, err := abConvert([]string{string(a), string(b)}, string(c))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats %v, script %dKB, block %d", r.Stats, len(r.Script)/1024, len(r.Block))
	if r.Stats["scriptlet"] < 5 || len(r.Script) < 1000 {
		t.Fatal("너무 적음")
	}
	os.WriteFile(dir+"/go_out.js", []byte(r.Script), 0644)
	if p, err := exec.LookPath("node"); err == nil {
		out, err := exec.Command(p, "-e", `new Function(require("fs").readFileSync(process.argv[1],"utf8")); console.log("ok")`, dir+"/go_out.js").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "ok") {
			t.Fatalf("스크립트 문법: %s %v", out, err)
		}
	}
}

func TestAbParseArgs(t *testing.T) {
	got := abParseArgs(`'json-prune', 'a.b c', '', 'x\'y'`)
	if strings.Join(got, "|") != "json-prune|a.b c||x'y" {
		t.Fatalf("%q", got)
	}
	got = abParseArgs(`set, ytInitialPlayerResponse.playerAds, undefined`)
	if strings.Join(got, "|") != "set|ytInitialPlayerResponse.playerAds|undefined" {
		t.Fatalf("%q", got)
	}
}
