package main

// MineImageViewer(사진) 도구: 폴더 보기·사진 보기(Claude가 그림으로 봄)·정보·화면에 띄우기·간단한 편집(새 파일)·형식 바꾸기·
// 손실 없는 회전·정보 빼기. 원본 덮어쓰기·휴지통·바탕화면 지정은 사용자 확인 뒤에만.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const pathHint = "전체 경로 또는 '사진\\…'·'바탕 화면\\…'·'다운로드\\…'·'문서\\…'·'동영상\\…'·'음악\\…'·'~\\…' 로 시작해도 됨 (사용자의 그 폴더로 바뀜)."

func absPath(p string) (string, error) {
	p = expandPath(p)
	if p == "" {
		return "", errors.New("경로가 필요합니다")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("전체 경로(예: C:\\Users\\…\\사진.jpg) 또는 '사진\\…'·'바탕 화면\\…'·'다운로드\\…' 처럼 알려진 폴더로 시작하는 경로가 필요합니다: %s", p)
	}
	return filepath.Clean(p), nil
}

func fmtSize(n float64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fGB", n/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", n/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0fKB", n/(1<<10))
	}
	return fmt.Sprintf("%.0fB", n)
}

// 같은 폴더에 "이름_붙임말.확장자" (겹치면 번호)
func siblingPath(p, suffix string) string {
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext) + "_" + suffix
	out := base + ext
	for i := 2; fileExists(out) && i < 10000; i++ {
		out = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
	return out
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if fileExists(dst) {
		return errors.New("같은 이름의 파일이 이미 있습니다: " + dst)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if st, err := os.Stat(src); err == nil {
		defer os.Chtimes(dst, st.ModTime(), st.ModTime())
	}
	return out.Close()
}

func init() {
	pPath := prop{Name: "path", Type: "string", Desc: "사진 파일 경로. " + pathHint}

	reg(&tool{Name: "photo_list", Title: "사진 폴더 보기 (MineImageViewer)", ReadOnly: true,
		Desc:     "폴더 안 사진 목록 (이름·경로·크기·고친 날). deep=true 면 하위 폴더까지 (최대 5000장). " + pathHint,
		Props:    []prop{{Name: "folder", Type: "string", Desc: "폴더 전체 경로"}, {Name: "deep", Type: "boolean"}, {Name: "sort", Type: "string", Enum: []string{"name", "date", "size"}}, {Name: "desc", Type: "boolean", Desc: "거꾸로"}, {Name: "limit", Type: "integer", Desc: "기본 200"}},
		Required: []string{"folder"},
		run: func(a argMap) ([]any, error) {
			dir, err := absPath(a.str("folder"))
			if err != nil {
				return nil, err
			}
			srt := map[string]string{"name": "name", "date": "mtime", "size": "size"}[a.str("sort")]
			desc := ""
			if a.bool("desc") {
				desc = "1"
			}
			deep := ""
			if a.bool("deep") {
				deep = "1"
			}
			var r struct {
				Dir   string
				Items []map[string]any
			}
			if err := appIV.getJSON("/api/folder"+q("path", dir, "deep", deep, "sort", srt, "desc", desc), &r); err != nil {
				return nil, err
			}
			limit := max(1, min(a.int("limit", 200), 5000))
			var out []map[string]any
			var total float64
			for _, it := range r.Items {
				sz, _ := it["size"].(float64)
				total += sz
				if len(out) >= limit {
					continue
				}
				x := map[string]any{"name": mstr(it, "name"), "size": fmtSize(sz)}
				if a.bool("deep") {
					x["path"] = mstr(it, "path")
				}
				if mt, okf := it["mtime"].(float64); okf {
					x["date"] = time.UnixMilli(int64(mt)).Format("2006-01-02 15:04")
				}
				out = append(out, x)
			}
			res := map[string]any{"folder": r.Dir, "count": len(r.Items), "totalSize": fmtSize(total), "items": out}
			if !a.bool("deep") {
				res["note"] = "각 사진의 전체 경로 = folder + '\\' + name"
			}
			return ok(res)
		}})

	reg(&tool{Name: "photo_view", Title: "사진 보기 (MineImageViewer)", ReadOnly: true,
		Desc: "사진을 줄인 그림으로 직접 보고(내용 설명·편집 위치 잡기), 원본 크기·촬영 정보(EXIF: 날짜·카메라·위치 등)도 받음. " +
			"편집 좌표는 원본 픽셀 기준이므로 size(원본 크기)를 보고 계산하거나 unit='pct' 를 쓸 것.",
		Props:    []prop{pPath, {Name: "max", Type: "integer", Desc: "긴 쪽 최대 픽셀 (기본 1024, 최대 2048)"}, {Name: "info_only", Type: "boolean", Desc: "그림 없이 정보만"}},
		Required: []string{"path"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			var info map[string]any
			if err := appIV.getJSON("/api/info"+q("path", p), &info); err != nil {
				return nil, err
			}
			meta := pick(info, "name", "ext", "dpi", "exif")
			if sz, okf := info["size"].(float64); okf {
				meta["fileSize"] = fmtSize(sz)
			}
			if a.bool("info_only") {
				return ok(meta)
			}
			b, hdr, err := appIV.do("GET", "/api/mcp/preview"+q("path", p, "max", fmt.Sprint(a.int("max", 1024))), nil, 90*time.Second)
			if err != nil {
				return nil, err
			}
			meta["size"] = hdr.Get("X-Image-Size")
			return []any{imageC(b, "image/jpeg"), textC(jsonText(meta))}, nil
		}})

	reg(&tool{Name: "photo_show", Title: "사진 화면에 띄우기 (MineImageViewer)",
		Desc:  "MineImageViewer 창에 사진(들)을 띄움. 여러 장이면 그 사진들끼리 넘겨 봄. slideshow=true 면 슬라이드쇼. 폴더 경로도 됨.",
		Props: []prop{{Name: "paths", Type: "array", Desc: "사진 또는 폴더 전체 경로들"}, {Name: "slideshow", Type: "boolean"}}, Required: []string{"paths"},
		run: func(a argMap) ([]any, error) {
			ps := a.strs("paths")
			if len(ps) == 0 {
				return nil, errors.New("paths 가 필요합니다")
			}
			for i, p := range ps {
				ap, err := absPath(p)
				if err != nil {
					return nil, err
				}
				ps[i] = ap
			}
			act := "open"
			if a.bool("slideshow") {
				act = "slideshow"
			}
			if err := appIV.postJSON("/api/cmd", map[string]any{"action": act, "paths": ps}, nil); err != nil {
				return nil, err
			}
			return ok(fmt.Sprintf("MineImageViewer 에 %d개를 띄웠습니다", len(ps)))
		}})

	opItems := map[string]any{"type": "object", "properties": map[string]any{
		"op": map[string]any{"type": "string", "enum": []string{"crop", "resize", "rotate", "flip", "adjust", "gray", "mosaic", "blur", "rect", "ellipse", "line", "arrow", "text"}},
		"x":  map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}, "w": map[string]any{"type": "number"}, "h": map[string]any{"type": "number"},
		"x1": map[string]any{"type": "number"}, "y1": map[string]any{"type": "number"}, "x2": map[string]any{"type": "number"}, "y2": map[string]any{"type": "number"},
		"long": map[string]any{"type": "number"}, "deg": map[string]any{"type": "integer"}, "dir": map[string]any{"type": "string"},
		"b": map[string]any{"type": "number"}, "c": map[string]any{"type": "number"}, "s": map[string]any{"type": "number"}, "warm": map[string]any{"type": "number"}, "sharp": map[string]any{"type": "number"},
		"gray": map[string]any{"type": "boolean"}, "sepia": map[string]any{"type": "boolean"},
		"color": map[string]any{"type": "string"}, "width": map[string]any{"type": "number"}, "fill": map[string]any{"type": "boolean"},
		"block": map[string]any{"type": "number"}, "radius": map[string]any{"type": "number"},
		"text": map[string]any{"type": "string"}, "size": map[string]any{"type": "number"}, "outline": map[string]any{"type": "boolean"},
	}, "required": []string{"op"}}

	reg(&tool{Name: "photo_edit", Title: "사진 간단 편집 (MineImageViewer)",
		Desc: "사진을 편집해 **새 파일**로 저장 (기본: 같은 폴더 '이름_편집.확장자', 원본은 그대로). ops 를 차례대로 적용:\n" +
			"- crop{x,y,w,h} 자르기 · resize{w 또는 h 또는 long} 크기 · rotate{deg:90|180|270} · flip{dir:h|v}\n" +
			"- adjust{b 밝기, c 대비, s 채도, warm 색온도(+따뜻/-차갑), sharp 선명하게 0~100, gray, sepia} (-100~100, 편집 화면과 같은 값) · gray(흑백)\n" +
			"- mosaic{x,y,w,h,block} · blur{x,y,w,h,radius} (얼굴·번호판 가리기)\n" +
			"- rect·ellipse{x,y,w,h,color,width,fill} · line·arrow{x1,y1,x2,y2,color,width} · text{x,y(글자 왼쪽 위),text,size,color,outline}\n" +
			"좌표는 unit='px'(원본 픽셀, 기본) 또는 'pct'(그 단계의 그림 가로·세로 %; width·size·block·radius 는 세로 %). 색은 #rrggbb 또는 red·white·yellow 등. " +
			"편집 뒤 photo_view 로 결과를 확인할 것. 원본을 덮어쓰려면(overwrite) 사용자 확인 필요.",
		Props: []prop{pPath, {Name: "ops", Type: "array", Items: opItems}, {Name: "unit", Type: "string", Enum: []string{"px", "pct"}},
			{Name: "out", Type: "string", Desc: "저장할 경로 또는 파일 이름 (비우면 '이름_편집')"}, {Name: "format", Type: "string", Enum: []string{"jpg", "png", "webp", "avif", "bmp", "gif", "tiff"}},
			{Name: "quality", Type: "integer", Desc: "1~100 (jpg 기본 90)"}, {Name: "exif", Type: "string", Enum: []string{"keep", "nogps", "none"}, Desc: "촬영 정보: 그대로(기본)·위치만 빼기·모두 빼기"},
			{Name: "overwrite", Type: "boolean", Desc: "원본(또는 out)을 덮어씀 — 사용자 확인 필요"}, pConfirmed},
		Required: []string{"path", "ops"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			out := a.str("out")
			if out != "" && !filepath.IsAbs(out) {
				out = filepath.Join(filepath.Dir(p), out)
			}
			if a.bool("overwrite") {
				target := out
				if target == "" {
					target = p
				}
				if err := needConfirm(a, fmt.Sprintf("'%s'을(를) 편집 결과로 덮어씁니다. 원래 사진은 되돌릴 수 없습니다.", target)); err != nil {
					return nil, err
				}
				out = target
			}
			ops := a.objs("ops")
			if len(ops) == 0 {
				return nil, errors.New("ops(편집 목록)가 필요합니다")
			}
			body := map[string]any{"src": p, "out": out, "format": a.str("format"), "quality": a.int("quality", 0), "exif": a.str("exif"),
				"unit": a.str("unit"), "overwrite": a.bool("overwrite"), "ops": ops}
			var r map[string]any
			if err := appIV.postJSON("/api/mcp/edit", body, &r); err != nil {
				return nil, err
			}
			if sz, okf := r["size"].(float64); okf {
				r["size"] = fmtSize(sz)
			}
			return ok(r)
		}})

	reg(&tool{Name: "photo_convert", Title: "사진 형식·크기 바꾸기 (여러 장)",
		Desc: "여러 사진을 한꺼번에 다른 형식(jpg·png·webp·avif…)·크기로 저장 (새 파일). 기본은 같은 폴더 안 '변환됨' 하위 폴더. " +
			"같은 이름이 있으면 번호를 붙임(conflict=rename). 덮어쓰기(conflict=overwrite)는 사용자 확인 필요.",
		Props: []prop{{Name: "files", Type: "array", Desc: "사진 전체 경로들"}, {Name: "format", Type: "string", Enum: []string{"jpg", "png", "webp", "avif", "bmp", "gif", "tiff", "same"}},
			{Name: "quality", Type: "integer"}, {Name: "resize", Type: "string", Enum: []string{"none", "long", "width", "height", "percent"}}, {Name: "value", Type: "integer", Desc: "크기 값 (픽셀 또는 %)"},
			{Name: "exif", Type: "string", Enum: []string{"keep", "nogps", "none"}}, {Name: "out_mode", Type: "string", Enum: []string{"sub", "same", "folder"}, Desc: "sub: '변환됨' 하위 폴더(기본) · same: 같은 폴더 · folder: out_dir"},
			{Name: "out_dir", Type: "string"}, {Name: "suffix", Type: "string", Desc: "이름 뒤에 붙일 말"}, {Name: "conflict", Type: "string", Enum: []string{"rename", "skip", "overwrite"}}, pConfirmed},
		Required: []string{"files", "format"},
		run:      photoConvert})

	reg(&tool{Name: "photo_rotate", Title: "사진 회전 (화질 손실 없이)",
		Desc:     "JPG 를 다시 압축하지 않고 돌리거나 뒤집음 (방향 정보만 바꿈). 기본은 새 파일 '이름_회전.jpg'. JPG 가 아니면 photo_edit 의 rotate 를 쓸 것. 원본 바로 바꾸기(overwrite)는 확인 필요.",
		Props:    []prop{pPath, {Name: "deg", Type: "integer", Enum: nil, Desc: "시계 방향 90·180·270"}, {Name: "flip", Type: "string", Enum: []string{"h", "v"}}, {Name: "overwrite", Type: "boolean"}, pConfirmed},
		Required: []string{"path"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".jpg" && ext != ".jpeg" && ext != ".jpe" && ext != ".jfif" {
				return nil, errors.New("손실 없는 회전은 JPG만 됩니다. photo_edit 의 rotate 를 쓰세요 (새 파일로 저장)")
			}
			deg := a.int("deg", 0)
			if deg%90 != 0 || (deg == 0 && a.str("flip") == "") {
				return nil, errors.New("deg(90·180·270) 또는 flip(h·v)이 필요합니다")
			}
			target := p
			if a.bool("overwrite") {
				if err := needConfirm(a, fmt.Sprintf("'%s'의 방향을 바로 바꿉니다 (화질 손실은 없고 다시 돌릴 수 있음).", p)); err != nil {
					return nil, err
				}
			} else {
				target = siblingPath(p, "회전")
				if err := copyFile(p, target); err != nil {
					return nil, err
				}
			}
			if err := appIV.postJSON("/api/rotate-lossless", map[string]any{"Path": target, "Rot": deg, "Flip": a.str("flip")}, nil); err != nil {
				if target != p {
					os.Remove(target)
				}
				return nil, err
			}
			return ok(map[string]any{"path": target})
		}})

	reg(&tool{Name: "photo_strip", Title: "사진 정보(위치 등) 빼기",
		Desc:     "다시 압축하지 않고 촬영 정보를 뺌: mode=nogps(위치만) 또는 none(모두). 공유 전 처리용. 기본은 새 파일 '이름_공유용'. JPG·PNG·WEBP 만. 원본 바로 바꾸기는 확인 필요.",
		Props:    []prop{pPath, {Name: "mode", Type: "string", Enum: []string{"nogps", "none"}}, {Name: "overwrite", Type: "boolean"}, pConfirmed},
		Required: []string{"path"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			mode := a.str("mode")
			if mode == "" {
				mode = "nogps"
			}
			target := p
			if a.bool("overwrite") {
				if err := needConfirm(a, fmt.Sprintf("'%s'에서 촬영 정보(%s)를 바로 지웁니다. 되돌릴 수 없습니다.", p, map[string]string{"nogps": "위치", "none": "모두"}[mode])); err != nil {
					return nil, err
				}
			} else {
				target = siblingPath(p, "공유용")
				if err := copyFile(p, target); err != nil {
					return nil, err
				}
			}
			var r map[string]any
			if err := appIV.postJSON("/api/strip", map[string]any{"Path": target, "Mode": mode}, &r); err != nil {
				if target != p {
					os.Remove(target)
				}
				return nil, err
			}
			r["path"] = target
			return ok(r)
		}})

	reg(&tool{Name: "photo_trash", Title: "사진 휴지통으로", Destructive: true,
		Desc:  "사진을 Windows 휴지통으로 보냄 (휴지통에서 되살릴 수 있음). 반드시 사용자 확인 뒤에.",
		Props: []prop{{Name: "paths", Type: "array"}, pConfirmed}, Required: []string{"paths"},
		run: func(a argMap) ([]any, error) {
			ps := a.strs("paths")
			if len(ps) == 0 {
				return nil, errors.New("paths 가 필요합니다")
			}
			var names []string
			for i, p := range ps {
				ap, err := absPath(p)
				if err != nil {
					return nil, err
				}
				ps[i] = ap
				if len(names) < 10 {
					names = append(names, filepath.Base(ap))
				}
			}
			more := ""
			if len(ps) > 10 {
				more = fmt.Sprintf(" 외 %d개", len(ps)-10)
			}
			if err := needConfirm(a, fmt.Sprintf("사진 %d장을 휴지통으로 보냅니다: %s%s", len(ps), strings.Join(names, ", "), more)); err != nil {
				return nil, err
			}
			var failed []string
			for _, p := range ps {
				if err := appIV.postJSON("/api/file/op", map[string]any{"Op": "trash", "Path": p}, nil); err != nil {
					failed = append(failed, filepath.Base(p)+": "+err.Error())
				}
			}
			return ok(map[string]any{"trashed": len(ps) - len(failed), "failed": failed})
		}})

	reg(&tool{Name: "photo_wallpaper", Title: "바탕 화면 배경으로",
		Desc:     "사진을 Windows 바탕 화면 배경으로 (여러 장이면 슬라이드쇼). 사용자 확인 필요.",
		Props:    []prop{{Name: "paths", Type: "array"}, {Name: "style", Type: "string", Enum: []string{"fill", "fit", "stretch", "center", "tile", "span"}}, pConfirmed},
		Required: []string{"paths"},
		run: func(a argMap) ([]any, error) {
			ps := a.strs("paths")
			if len(ps) == 0 {
				return nil, errors.New("paths 가 필요합니다")
			}
			for i, p := range ps {
				ap, err := absPath(p)
				if err != nil {
					return nil, err
				}
				ps[i] = ap
			}
			if err := needConfirm(a, fmt.Sprintf("바탕 화면 배경을 사진 %d장(%s…)으로 바꿉니다.", len(ps), filepath.Base(ps[0]))); err != nil {
				return nil, err
			}
			if err := appIV.postJSON("/api/wallpaper", map[string]any{"Paths": ps, "Style": a.str("style")}, nil); err != nil {
				return nil, err
			}
			return ok("바탕 화면 배경을 바꿨습니다")
		}})
}

func photoConvert(a argMap) ([]any, error) {
	files := a.strs("files")
	if len(files) == 0 {
		return nil, errors.New("files 가 필요합니다")
	}
	for i, f := range files {
		ap, err := absPath(f)
		if err != nil {
			return nil, err
		}
		files[i] = ap
	}
	conflict := a.str("conflict")
	if conflict == "" {
		conflict = "rename"
	}
	outMode := a.str("out_mode")
	if outMode == "" {
		outMode = "sub"
	}
	if conflict == "overwrite" {
		if err := needConfirm(a, fmt.Sprintf("사진 %d장을 변환하면서 같은 이름의 파일이 있으면 덮어씁니다.", len(files))); err != nil {
			return nil, err
		}
	}
	resize := a.str("resize")
	if resize == "" {
		resize = "none"
	}
	exif := a.str("exif")
	if exif == "" {
		exif = "keep"
	}
	body := map[string]any{"files": files, "format": a.str("format"), "quality": a.int("quality", 0), "resize": resize, "value": a.int("value", 0), "noEnlarge": true,
		"exif": exif, "outMode": outMode, "outDir": a.str("out_dir"), "suffix": a.str("suffix"), "conflict": conflict}
	var r struct{ ID string }
	if err := appIV.postJSON("/api/batch", body, &r); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(100 * time.Second)
	var st map[string]any
	for time.Now().Before(deadline) {
		time.Sleep(700 * time.Millisecond)
		if err := appIV.getJSON("/api/batch"+q("id", r.ID), &st); err != nil {
			return nil, err
		}
		if run, _ := st["running"].(bool); !run {
			break
		}
	}
	out := pick(st, "total", "done", "failed", "skipped", "running")
	if outs := st["outputs"]; outs != nil {
		if arr, okA := outs.([]any); okA {
			if len(arr) > 20 {
				out["outputs"] = append(arr[:20], fmt.Sprintf("… 외 %d개", len(arr)-20))
			} else {
				out["outputs"] = arr
			}
		}
	}
	if run, _ := st["running"].(bool); run {
		out["note"] = "아직 변환 중입니다. 잠시 뒤 photo_list 로 결과 폴더를 확인하세요"
	}
	out["job"] = r.ID
	return ok(out)
}
