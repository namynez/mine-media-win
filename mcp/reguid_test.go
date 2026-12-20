package main

import "testing"

func TestPowerPlanList(t *testing.T) {
	out := "기존 전원 구성표\r\n-----------------------------------\r\n전원 구성표 GUID: 381b4222-f694-41f0-9685-ff5bb260df2e  (균형 조정)\r\n전원 구성표 GUID: a99875bb-caa1-480e-9e09-d39d77abef23  (GameTurbo (High Performance)) *\r\n"
	m := reGUID.FindAllStringSubmatch(out, -1)
	if len(m) != 2 || m[1][2] != "GameTurbo (High Performance)" || m[1][3] == "" || m[0][3] != "" {
		t.Fatalf("%q", m)
	}
}
