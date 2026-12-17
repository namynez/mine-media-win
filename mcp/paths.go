package main

// 경로 별칭: "사진 폴더\여행\a.jpg", "바탕 화면", "다운로드", "~\Pictures", "%USERPROFILE%\…" 같은 말을 실제 경로로.
// Windows 는 알려진 폴더(Known Folder) API 로 찾음: 사진·문서 폴더를 OneDrive 나 다른 드라이브로 옮겨 둔 경우도 맞게.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var folderAliases = map[string]string{
	"사진": "pictures", "사진폴더": "pictures", "그림": "pictures", "pictures": "pictures", "내사진": "pictures",
	"바탕화면": "desktop", "desktop": "desktop",
	"다운로드": "downloads", "downloads": "downloads", "다운로드폴더": "downloads",
	"문서": "documents", "documents": "documents", "내문서": "documents",
	"동영상": "videos", "비디오": "videos", "videos": "videos", "동영상폴더": "videos",
	"음악": "music", "music": "music", "음악폴더": "music",
	"홈": "home", "home": "home", "~": "home",
}

var reEnvVar = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_()]*)%`)

// 별칭·~·%변수% 를 풀어 줌 (못 풀면 그대로)
func expandPath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	p = reEnvVar.ReplaceAllStringFunc(p, func(m string) string {
		if v := os.Getenv(strings.Trim(m, "%")); v != "" {
			return v
		}
		return m
	})
	if filepath.IsAbs(p) || p == "" {
		return p
	}
	norm := strings.ReplaceAll(p, "/", `\`)
	first, rest, _ := strings.Cut(norm, `\`)
	key := strings.ToLower(strings.ReplaceAll(first, " ", ""))
	kind, okA := folderAliases[key]
	if !okA {
		return p
	}
	base := knownFolder(kind)
	if base == "" {
		return p
	}
	if rest == "" {
		return base
	}
	return filepath.Join(append([]string{base}, strings.Split(rest, `\`)...)...)
}

func homeSub(names ...string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, n := range names {
		if n == "" {
			return h
		}
		if st, err := os.Stat(filepath.Join(h, n)); err == nil && st.IsDir() {
			return filepath.Join(h, n)
		}
	}
	return filepath.Join(h, names[0])
}
