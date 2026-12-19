package main

// 벨소리 만들기 (폰 앱 전용, 사용자 규칙의 예외: 폰 벨소리용 짧은 구간만, 그 폰에만 저장·내보내기·공유 없음)
// 엔진은 곡 소리 파일이 폰에 준비되게 하고 그 경로만 알려 줌. 자르기·페이드·저장은 앱이 함
// (안드로이드: MediaCodec 으로 AAC m4a → 벨소리 폴더 · 아이폰: AVFoundation 으로 m4a → GarageBand 로 넘김)
//
// GET /api/ringtone/src?id=유튜브ID | l:폰의 음악 파일 경로  →  {path, ext}
// GET /api/ringtone/heat?id=유튜브ID  →  {markers: [[시작초, 길이초, 0~1], …]}  유튜브 '가장 많이 다시 본 구간' (없으면 빈 목록)
//     → 화면이 하이라이트 추천에 씀 (싱크 가사의 후렴이 먼저, 없으면 이것)

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func registerRingtone(mux *http.ServeMux) {
	mux.HandleFunc("/api/ringtone/src", func(w http.ResponseWriter, r *http.Request) {
		if !onAndroid {
			jsonErr(w, 404, "폰 앱에서만 쓸 수 있어요")
			return
		}
		id := r.URL.Query().Get("id")
		var p string
		switch {
		case strings.HasPrefix(id, "l:"): // 폰에 있는 음악 파일
			p = filepath.Clean(id[2:])
			if st, err := os.Stat(p); err != nil || st.IsDir() {
				jsonErr(w, 404, "음악 파일을 찾지 못했어요")
				return
			}
		case ytIDok(id):
			j := startAudio(id)
			select {
			case <-j.done:
			case <-time.After(3 * time.Minute):
				jsonErr(w, 504, "곡을 받는 데 너무 오래 걸려요. 잠시 뒤 다시 해 주세요")
				return
			case <-r.Context().Done():
				return
			}
			if j.err != nil || !fileExists(j.path) {
				err := j.err
				if err == nil {
					err = errors.New("곡 파일이 없어요")
				}
				jsonErr(w, 502, err.Error())
				return
			}
			p = j.path
		default:
			jsonErr(w, 400, "잘못된 곡")
			return
		}
		logf("벨소리 원본 %s → %s", id, filepath.Base(p))
		writeJSON(w, map[string]any{"path": p, "ext": strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")})
	})
	mux.HandleFunc("/api/ringtone/heat", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !ytIDok(id) {
			writeJSON(w, map[string]any{"markers": [][3]float64{}})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		m := ytxHeatmap(ctx, id)
		if m == nil {
			m = [][3]float64{}
		}
		writeJSON(w, map[string]any{"markers": m})
	})
}

// 유튜브 '가장 많이 다시 본 구간' 그래프 (next 응답의 HEATSEEKER 표시)
func ytxHeatmap(ctx context.Context, id string) [][3]float64 {
	j, err := ytxPost(ctx, false, "next", map[string]any{"videoId": id})
	if err != nil {
		logf("다시 본 구간 %s: %v", id, err)
		return nil
	}
	var lists []any
	xcollect(j, "markers", 0, &lists)
	var out [][3]float64
	for _, l := range lists {
		arr, _ := l.([]any)
		for _, m := range arr {
			mm, _ := m.(map[string]any)
			sc, ok := mm["intensityScoreNormalized"].(float64)
			if !ok {
				continue
			}
			st := clockMillis(mm["startMillis"])
			du := clockMillis(mm["durationMillis"])
			if du <= 0 {
				continue
			}
			out = append(out, [3]float64{st / 1000, du / 1000, sc})
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

func clockMillis(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}

func ytIDok(id string) bool {
	if len(id) != 11 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
