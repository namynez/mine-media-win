package main

import (
	"encoding/json"
	"net/http"
)

// 설정 화면: Windows 11 오른쪽 클릭 전체 메뉴 켜기·끄기, 탐색기 다시 시작으로 바로 적용
func registerWinMenu(mux *http.ServeMux) {
	mux.HandleFunc("/api/winmenu", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				On    *bool
				Apply bool
			}
			json.NewDecoder(r.Body).Decode(&b)
			if b.On != nil && winMenuSupported() {
				if err := winMenuSetClassic(*b.On); err != nil {
					logf("오른쪽 클릭 메뉴 설정 실패: %v", err)
				}
			}
			if b.Apply && winMenuSupported() {
				go winMenuRestartExplorer()
			}
		}
		writeJSON(w, map[string]any{"supported": winMenuSupported(), "on": winMenuClassic()})
	})
}
