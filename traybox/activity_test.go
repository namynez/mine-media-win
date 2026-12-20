package main

import (
	"testing"
	"time"
)

func TestActivity(t *testing.T) {
	actEvent("begin", "1", "소리 · set")
	v := actGet()
	if !v.On || v.Done || v.Label != "소리 · set" || v.N != 1 {
		t.Fatalf("%+v", v)
	}
	actEvent("begin", "2", "창 · list")
	if v := actGet(); v.N != 2 || v.Label != "창 · list" {
		t.Fatalf("%+v", v)
	}
	actEvent("end", "2", "")
	actEvent("end", "1", "")
	if v := actGet(); !v.On || !v.Done {
		t.Fatalf("끝 표시 %+v", v)
	}
	time.Sleep(actLinger + 600*time.Millisecond)
	if v := actGet(); v.On {
		t.Fatalf("숨김 %+v", v)
	}
}
