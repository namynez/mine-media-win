package main

import (
	"os"
	"strings"
	"testing"
)

func TestClaudeAskFake(t *testing.T) {
	if _, err := os.Stat("/tmp/fakebin/claude"); err != nil {
		t.Skip()
	}
	voiceCfgDirForTest(t)
	t.Setenv("PATH", "/tmp/fakebin:"+os.Getenv("PATH"))
	ans, err := claudeAsk("붉은사막 실행해 줘")
	if err != nil || !strings.Contains(ans, "붉은사막") {
		t.Fatal(ans, err)
	}
	b, _ := os.ReadFile("/tmp/fakebin/args.txt")
	a := string(b)
	for _, w := range []string{"-p 붉은사막 실행해 줘", "--output-format json", "--allowedTools mcp__minemedia,WebSearch,WebFetch,Read,Glob,Grep"} {
		if !strings.Contains(a, w) {
			t.Error("인자에 없음:", w, "\n", a)
		}
	}
	if strings.Contains(a, "Bash") || strings.Contains(a, "--continue") {
		t.Error(a)
	}
	claudeAsk("그럼 내일은?") // 5분 안: 이어서
	b, _ = os.ReadFile("/tmp/fakebin/args.txt")
	if !strings.Contains(string(b), "--continue") {
		t.Error("이어 묻기", string(b))
	}
}
