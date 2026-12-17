package main

// 사진 복원(photo_upscale·photo_restore)과 사진 정리(photo_organize) — AI 도우미의 photo.py

import (
	"errors"
	"fmt"
	"os"
	"time"
)

func init() {
	reg(&tool{Name: "photo_upscale", Title: "사진 또렷하게 키우기 (Real-ESRGAN)",
		Desc:  "작거나 흐린 사진을 2~4배로 또렷하게 키워 새 파일로 저장 (원본 그대로). 있는 내용을 또렷하게 할 뿐 얼굴·글자를 지어내지 않음. 큰 사진은 오래 걸림.",
		Props: []prop{{Name: "path", Type: "string", Desc: "사진. " + pathHint}, {Name: "scale", Type: "integer", Desc: "2·3·4 (기본 4)"}},
		Required: []string{"path"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			return aiRun("upscale", map[string]any{"path": p, "scale": a.int("scale", 4)}, 100*time.Second)
		}})

	reg(&tool{Name: "photo_restore", Title: "낡은 사진 복원·흑백 사진 컬러",
		Desc: "낡은 사진의 긁힘·얼룩·접힌 자국·잡티를 없애고 흐린 얼굴을 살림(mode restore), 흑백 사진에 자연스러운 색(colorize), 둘 다(both). 새 파일로 저장. " +
			"생성 모델(Qwen-Image-Edit)이라 얼굴·글자가 조금 달라질 수 있으니 결과를 photo_view 로 원본과 비교해서 알려 줄 것. upscale 을 주면 끝난 뒤 그 배율로 또렷하게 키움. 1~3분.",
		Props: []prop{{Name: "path", Type: "string", Desc: "사진. " + pathHint}, {Name: "mode", Type: "string", Enum: []string{"restore", "colorize", "both"}},
			{Name: "extra", Type: "string", Desc: "더할 영어 지시 (예: 'the dress is red')"}, {Name: "upscale", Type: "integer", Desc: "끝난 뒤 2·4배로 키우기"}},
		Required: []string{"path"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			args := map[string]any{"path": p, "mode": a.str("mode"), "extra": a.str("extra")}
			if a.has("upscale") {
				args["upscale"] = a.int("upscale", 0)
			}
			return aiRun("restore", args, 100*time.Second)
		}})

	reg(&tool{Name: "photo_organize", Title: "사진 정리 (중복·흐림·인물·날짜)",
		Desc: "사진 폴더를 이 PC의 AI 로 살펴봄 (토큰 거의 안 듦). action: scan(살펴보기: 중복·거의 같은 사진, 흐린 사진, 같은 사람끼리 묶음, 날짜·장소 → 보고서와 사람 얼굴 묶음 그림) · " +
			"name(사람 묶음에 이름 붙이기 names:{\"1\":\"엄마\"} — 다음부터 알아봄) · apply(plan 대로 폴더 안 '_MineMedia 정리' 에 옮기거나 복사: " +
			"plan {duplicates: move|copy, blurry: move|copy, people: copy, months: copy}) · undo(마지막 옮기기 되돌리기). 지우기는 없음. " +
			"apply 에서 move 가 있으면 먼저 사용자에게 무엇을 몇 장 옮길지 말하고 확인받은 뒤 confirmed=true.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"scan", "name", "apply", "undo"}}, {Name: "folder", Type: "string", Desc: "scan: 사진 폴더. " + pathHint},
			{Name: "deep", Type: "boolean", Desc: "하위 폴더까지"}, {Name: "faces", Type: "boolean", Desc: "사람 묶기 (기본 켬)"},
			{Name: "id", Type: "string", Desc: "scan 이 준 번호 (name·apply·undo)"}, {Name: "names", Type: "object"}, {Name: "plan", Type: "object"}, pConfirmed},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			switch a.str("action") {
			case "scan":
				f, err := absPath(a.str("folder"))
				if err != nil {
					return nil, err
				}
				if st, err := os.Stat(f); err != nil || !st.IsDir() {
					return nil, fmt.Errorf("폴더가 없습니다: %s", f)
				}
				args := map[string]any{"folder": f, "deep": a.bool("deep")}
				if a.has("faces") {
					args["faces"] = a.bool("faces")
				}
				return aiRun("organize", args, 100*time.Second)
			case "name":
				return aiRun("organize_name", map[string]any{"id": a.str("id"), "names": a.m["names"]}, 30*time.Second)
			case "apply":
				plan, _ := a.m["plan"].(map[string]any)
				if len(plan) == 0 {
					return nil, errors.New("plan 이 필요합니다")
				}
				for _, v := range plan {
					if v == "move" {
						if err := needConfirm(a, "사진을 '_MineMedia 정리' 하위 폴더로 옮김 (지우지 않음, undo 로 되돌릴 수 있음)"); err != nil {
							return nil, err
						}
						break
					}
				}
				return aiRun("organize_apply", map[string]any{"id": a.str("id"), "plan": plan}, 100*time.Second)
			case "undo":
				return aiRun("organize_undo", map[string]any{"id": a.str("id")}, 100*time.Second)
			}
			return nil, errors.New("action: scan·name·apply·undo")
		}})
}
