package main

// PC 설정 도구 (12-20 사용자: "관리자 권한 필요한 거 외에 대부분 기능을 모두 넣었으면" → "한꺼번에 하자", 프린터도)
//   4단계 구분 (HANDOFF): 1 바로 해도 되는 것(내 계정·되돌리기 쉬움) · 2 확인 후(confirmed) · 3 관리자 권한 = 사용자가(UAC) · 4 하지 않음(보안 끄기·계정·결제)
//   PowerShell 쪽(pc.ps1, 상주): Core Audio·밝기(DDC/WMI)·해상도·바탕 화면 정렬·무선(WinRT)·블루투스·핫스팟·프린터·시작 프로그램·정보
//   Go 쪽(pc_windows.go): 키(가상 화면)·창·잠금·전원·화면 배치·작업 표시줄·아이콘·마우스·키보드·고대비·레지스트리·netsh·tzutil·powercfg·rasdial
//   바꾸기 전 값은 pc-undo.json 에 (pc_undo 로 "아까대로")

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed pc.ps1
var pcScript string

const pcTimeout = 45 * time.Second

// ---------------- 되돌리기 기록 ----------------

type pcUndoEntry struct {
	Key  string    `json:"key"`
	Prev any       `json:"prev"`
	At   time.Time `json:"at"`
	What string    `json:"what"`
}

var pcUndo struct {
	sync.Mutex
	list []pcUndoEntry
}

func pcUndoPath() string { return filepath.Join(dataDir(), "pc-undo.json") }

func pcRecord(key, what string, prev any) {
	if prev == nil {
		return
	}
	pcUndo.Lock()
	defer pcUndo.Unlock()
	if pcUndo.list == nil {
		if b, err := os.ReadFile(pcUndoPath()); err == nil {
			json.Unmarshal(b, &pcUndo.list)
		}
	}
	pcUndo.list = append(pcUndo.list, pcUndoEntry{Key: key, Prev: prev, At: time.Now(), What: what})
	if len(pcUndo.list) > 40 {
		pcUndo.list = pcUndo.list[len(pcUndo.list)-40:]
	}
	b, _ := json.MarshalIndent(pcUndo.list, "", " ")
	os.WriteFile(pcUndoPath(), b, 0644)
}

// ---------------- 도움 함수 ----------------

func pcOK(v any) ([]any, error) { return ok(v) }

func psArgs(a argMap, extra map[string]any) map[string]any {
	m := map[string]any{}
	for k, v := range a.m {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asInt(v any, def int) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return def
}

func asBool(v any) bool { b, _ := v.(bool); return b }

// ---------------- 폴더 정리 (바탕 화면 등): 계획 → 확인 → 옮기기 → 되돌리기 ----------------

var orgKinds = []struct {
	Name string
	Exts []string
}{
	{"문서", []string{"pdf", "doc", "docx", "hwp", "hwpx", "xls", "xlsx", "xlsm", "ppt", "pptx", "txt", "md", "csv", "rtf", "odt", "ods", "odp", "pages", "key", "numbers"}},
	{"사진", []string{"jpg", "jpeg", "png", "gif", "bmp", "webp", "heic", "heif", "tif", "tiff", "raw", "cr2", "cr3", "nef", "arw", "dng", "svg", "psd", "ico"}},
	{"동영상", []string{"mp4", "mkv", "avi", "mov", "wmv", "webm", "m4v", "ts", "flv", "3gp"}},
	{"음악", []string{"mp3", "wav", "flac", "m4a", "aac", "ogg", "opus", "wma"}},
	{"압축 파일", []string{"zip", "rar", "7z", "tar", "gz", "bz2", "xz", "iso", "alz", "egg"}},
	{"설치 파일", []string{"exe", "msi", "msix", "appx", "msixbundle"}},
	{"코드", []string{"py", "js", "ts", "go", "java", "c", "cpp", "h", "cs", "html", "css", "json", "xml", "yml", "yaml", "sh", "bat", "ps1", "ipynb", "sql"}},
}

func orgKindOf(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "lnk" || ext == "url" {
		return "바로 가기"
	}
	for _, k := range orgKinds {
		for _, e := range k.Exts {
			if e == ext {
				return k.Name
			}
		}
	}
	return "기타"
}

type orgMove struct{ From, To string }

type orgPlan struct {
	ID      string    `json:"id"`
	Folder  string    `json:"folder"`
	By      string    `json:"by"`
	Moves   []orgMove `json:"moves"`
	Applied bool      `json:"applied"`
	Done    []orgMove `json:"done,omitempty"`
}

func orgDir() string { return filepath.Join(dataDir(), "pc-organize") }

func orgSave(p *orgPlan) error {
	os.MkdirAll(orgDir(), 0755)
	b, _ := json.MarshalIndent(p, "", " ")
	return os.WriteFile(filepath.Join(orgDir(), p.ID+".json"), b, 0644)
}

func orgLoad(id string) (*orgPlan, error) {
	if id == "" { // 마지막 것
		es, _ := os.ReadDir(orgDir())
		for i := len(es) - 1; i >= 0; i-- {
			if strings.HasSuffix(es[i].Name(), ".json") {
				id = strings.TrimSuffix(es[i].Name(), ".json")
				break
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(orgDir(), filepath.Base(id)+".json"))
	if err != nil {
		return nil, errors.New("정리 계획을 찾지 못했어요 (organize_plan 을 먼저)")
	}
	var p orgPlan
	return &p, json.Unmarshal(b, &p)
}

// by: type(종류별) · month(달별) · ext(확장자별). 폴더·숨김 파일·desktop.ini 는 그대로, 바로 가기는 keepLinks 면 그대로
func orgMakePlan(folder, by string, keepLinks bool) (*orgPlan, map[string]int, error) {
	es, err := os.ReadDir(folder)
	if err != nil {
		return nil, nil, fmt.Errorf("폴더를 읽지 못했어요: %v", err)
	}
	p := &orgPlan{ID: time.Now().Format("20060102-150405"), Folder: folder, By: by}
	count := map[string]int{}
	for _, e := range es {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") || strings.EqualFold(n, "desktop.ini") || strings.HasPrefix(n, "~$") {
			continue
		}
		if info, err := e.Info(); err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		var sub string
		switch by {
		case "month":
			info, _ := e.Info()
			sub = info.ModTime().Format("2006-01")
		case "ext":
			sub = strings.ToUpper(strings.TrimPrefix(filepath.Ext(n), "."))
			if sub == "" {
				sub = "확장자 없음"
			}
		default:
			sub = orgKindOf(n)
		}
		if sub == "바로 가기" && keepLinks {
			continue
		}
		p.Moves = append(p.Moves, orgMove{From: filepath.Join(folder, n), To: filepath.Join(folder, sub, n)})
		count[sub]++
	}
	return p, count, nil
}

func orgUnique(p string) string {
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; i < 1000; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(q); os.IsNotExist(err) {
			return q
		}
	}
	return p
}

func orgApply(p *orgPlan) (int, []string) {
	var fails []string
	for _, m := range p.Moves {
		if _, err := os.Stat(m.From); err != nil {
			continue // 그사이 옮기거나 지운 것
		}
		os.MkdirAll(filepath.Dir(m.To), 0755)
		to := orgUnique(m.To)
		if err := os.Rename(m.From, to); err != nil {
			fails = append(fails, filepath.Base(m.From)+": "+err.Error())
			continue
		}
		p.Done = append(p.Done, orgMove{From: m.From, To: to})
	}
	p.Applied = true
	orgSave(p)
	return len(p.Done), fails
}

func orgUndo(p *orgPlan) (int, []string) {
	n := 0
	var fails []string
	for i := len(p.Done) - 1; i >= 0; i-- {
		m := p.Done[i]
		if _, err := os.Stat(m.To); err != nil {
			continue
		}
		if _, err := os.Stat(m.From); err == nil {
			fails = append(fails, filepath.Base(m.From)+": 원래 자리에 같은 이름이 있음")
			continue
		}
		if err := os.Rename(m.To, m.From); err != nil {
			fails = append(fails, filepath.Base(m.From)+": "+err.Error())
			continue
		}
		n++
		if d := filepath.Dir(m.To); d != p.Folder { // 비게 된 분류 폴더는 치움 (비어 있을 때만 지워짐)
			os.Remove(d)
		}
	}
	p.Done, p.Applied = nil, false
	orgSave(p)
	return n, fails
}

// ---------------- 도구 ----------------

var reGUID = regexp.MustCompile(`(?m)([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})[ \t]+\((.*)\)[ \t]*(\*)?[ \t\r]*$`)

func init() { pcInit(); pcAdminInit(); pluginInit(); pluginSyncInit() }

func pcInit() {
	pAct := func(enum []string, desc string) prop {
		return prop{Name: "action", Type: "string", Enum: enum, Desc: desc}
	}

	reg(&tool{Name: "pc_sound", Title: "PC 소리",
		Desc: "이 PC 전체 소리(MineMusic 음악 소리는 mm_control). action: get · set(value 0~100) · up/down(value 기본 10) · mute/unmute · devices(소리 장치 목록) · use(device=이름 일부, kind speaker|mic: 기본 장치 바꾸기) · " +
			"apps(앱별 소리) · app(app=앱 이름, value 또는 mute) · mic_get/mic_set/mic_mute/mic_unmute. 바꾸기 전 값은 pc_undo 로 되돌릴 수 있음.",
		Props: []prop{pAct([]string{"get", "set", "up", "down", "mute", "unmute", "devices", "use", "apps", "app", "mic_get", "mic_set", "mic_mute", "mic_unmute"}, ""),
			{Name: "value", Type: "integer"}, {Name: "device", Type: "string"}, {Name: "kind", Type: "string", Enum: []string{"speaker", "mic"}}, {Name: "app", Type: "string"}, {Name: "mute", Type: "boolean"}},
		run: func(a argMap) ([]any, error) {
			act := a.str("action")
			if act == "" {
				act = "get"
			}
			mic := strings.HasPrefix(act, "mic_")
			if act != "get" && act != "devices" && act != "apps" && act != "mic_get" && act != "app" {
				if cur, err := psCall("Sound", map[string]any{"action": map[bool]string{true: "mic_get", false: "get"}[mic]}, pcTimeout); err == nil {
					m := asMap(cur)
					if act == "use" {
						pcRecord("speaker", "소리 장치", m["device"])
					} else if !mic {
						pcRecord("volume", "PC 소리 크기", m["volume"])
						pcRecord("mute", "PC 음소거", m["muted"])
					}
				}
			}
			r, err := psCall("Sound", psArgs(a, map[string]any{"action": act}), pcTimeout)
			if err != nil {
				return nil, err
			}
			return pcOK(r)
		}})

	reg(&tool{Name: "pc_display", Title: "PC 화면",
		Desc: "action: status · off(모니터 끄기) · lock(잠금 화면) · dark/light(Windows 어두운·밝은 모드) · brightness(value 0~100, 노트북 화면과 DDC/CI 를 지원하는 외부 모니터) · " +
			"topology(mode extend|clone|internal|external: 모니터 여러 대) · resolution_modes · resolution_try(width,height,hz: 20초 동안만 바꿈 → 사용자가 괜찮다고 하면 resolution_keep, 아니면 저절로 원래대로) · " +
			"resolution_keep · resolution_restore · screensaver(minutes, 0 이면 끔). 야간 모드는 없음.",
		Props: []prop{pAct([]string{"status", "off", "lock", "dark", "light", "brightness", "topology", "resolution_modes", "resolution_try", "resolution_keep", "resolution_restore", "screensaver"}, ""),
			{Name: "value", Type: "integer"}, {Name: "mode", Type: "string", Enum: []string{"extend", "clone", "internal", "external"}},
			{Name: "width", Type: "integer"}, {Name: "height", Type: "integer"}, {Name: "hz", Type: "integer"}, {Name: "minutes", Type: "integer"}},
		run: pcDisplay})

	reg(&tool{Name: "pc_power", Title: "PC 전원", Destructive: true,
		Desc: "action: status(전원 계획·배터리) · plans · plan(name=이름 일부: 전원 계획 바꾸기) · sleep_after(value 분, 0 이면 안 함) · screen_off_after(value 분) · " +
			"sleep · hibernate · restart · shutdown · logoff · shutdown_in(value 분 뒤 끄기) · cancel(예약 취소). sleep~shutdown_in 은 사용자가 바로 그 일을 하라고 했을 때만 confirmed=true (저장 안 된 작업이 사라질 수 있음).",
		Props: []prop{pAct([]string{"status", "plans", "plan", "sleep_after", "screen_off_after", "sleep", "hibernate", "restart", "shutdown", "logoff", "shutdown_in", "cancel"}, ""),
			{Name: "value", Type: "integer"}, {Name: "name", Type: "string"}, pConfirmed},
		Required: []string{"action"}, run: pcPower})

	reg(&tool{Name: "pc_network", Title: "와이파이·네트워크",
		Desc: "action: status(연결된 와이파이·신호) · wifi_on/wifi_off · wifi_list(주변 와이파이, Windows 위치 허용이 필요할 수 있음) · wifi_saved(저장된 와이파이) · wifi_connect(name: 저장된 와이파이만, 새 네트워크는 비밀번호가 필요하니 Windows 설정에서 사용자가) · " +
			"wifi_disconnect · airplane_on/airplane_off · hotspot_status/hotspot_on/hotspot_off(모바일 핫스팟, 비밀번호는 알려 주지 않음) · vpn_list · vpn_connect(name: 저장된 VPN) · vpn_disconnect(name). IP·DNS·네트워크 장치 설정은 관리자 일이라 하지 않음.",
		Props: []prop{pAct([]string{"status", "wifi_on", "wifi_off", "wifi_list", "wifi_saved", "wifi_connect", "wifi_disconnect", "airplane_on", "airplane_off", "hotspot_status", "hotspot_on", "hotspot_off", "vpn_list", "vpn_connect", "vpn_disconnect"}, ""),
			{Name: "name", Type: "string"}},
		Required: []string{"action"}, run: pcNetwork})

	reg(&tool{Name: "pc_bluetooth", Title: "블루투스",
		Desc:     "action: devices(페어링된 기기·연결 여부·배터리) · on/off · connect/disconnect(name: 페어링된 이어폰·헤드셋·스피커 같은 소리 기기만, 비공식 방법이라 기기에 따라 안 될 수 있음). 새 기기 페어링은 Windows 설정에서 사용자가.",
		Props:    []prop{pAct([]string{"devices", "on", "off", "connect", "disconnect"}, ""), {Name: "name", Type: "string"}},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			act := a.str("action")
			if act == "on" || act == "off" {
				if cur, err := psCall("Radio", map[string]any{"action": "get"}, pcTimeout); err == nil {
					for _, x := range asList(cur) {
						if m := asMap(x); m["kind"] == "Bluetooth" {
							pcRecord("bluetooth", "블루투스", m["on"])
						}
					}
				}
			}
			if act == "devices" {
				// 이 PC 에서 목록이 오래 걸릴 때가 있어 20초가 넘으면 Windows 블루투스 설정 창을 대신 보여 줌 (사용자 결정 12-21)
				r, err := psCall("Bluetooth", psArgs(a, nil), 20*time.Second)
				if err != nil {
					if e := startVisibleX("explorer.exe", "ms-settings:bluetooth"); e == nil {
						return pcOK(map[string]any{"opened": "Windows 블루투스 설정 창", "note": "기기 목록을 가져오지 못해(" + err.Error() + ") 설정 창을 열었어요. 화면에서 확인해 주세요."})
					}
					return nil, err
				}
				return pcOK(r)
			}
			r, err := psCall("Bluetooth", psArgs(a, nil), pcTimeout)
			if err != nil {
				return nil, err
			}
			return pcOK(r)
		}})

	reg(&tool{Name: "pc_window", Title: "창·가상 화면",
		Desc: "action: list(열린 창) · focus/minimize/maximize/restore/left/right/top/bottom(화면 반쪽)/next_monitor(다른 모니터로) (target=창 제목이나 앱 이름 일부, 비우면 지금 앞 창) · " +
			"close(창 닫기: 저장할지는 그 앱이 물음) · kill(응답 없는 앱 강제 끝내기, 저장 안 된 것이 사라짐) — close·kill 은 confirmed · show_desktop · task_view · " +
			"desktop_next/desktop_prev/desktop_new/desktop_close(가상 화면) · desktop_goto(n: 몇 번째 가상 화면). 창을 다른 가상 화면으로 옮기기는 없음.",
		Props: []prop{pAct([]string{"list", "focus", "minimize", "maximize", "restore", "left", "right", "top", "bottom", "next_monitor", "close", "kill", "show_desktop", "task_view", "desktop_next", "desktop_prev", "desktop_new", "desktop_close", "desktop_goto"}, ""),
			{Name: "target", Type: "string"}, {Name: "n", Type: "integer"}, pConfirmed},
		Required: []string{"action"}, run: pcWindow})

	reg(&tool{Name: "pc_settings", Title: "Windows 사용 환경",
		Desc: "action: status · notifications_on/off(알림·방해 금지) · taskbar_autohide_on/off · desktop_icons_show/hide · desktop_arrange_on/off(자동 정렬) · desktop_sort(by name|type|date|size, desc) · " +
			"hidden_files_show/hide · extensions_show/hide(파일 확장자) · mouse_speed(value 1~20) · mouse_swap_on/off(왼손잡이) · key_repeat(speed 0~31, delay 0~3) · high_contrast_on/off · magnifier_on/off · narrator(켜고 끄기) · " +
			"timezone(name: Windows 시간대 ID 또는 이름 일부, 비우면 지금 것) · timezone_list(name 으로 찾기) · culture(value 예 ko-KR: 날짜·숫자 형식). 바꾸기 전 값은 pc_undo.",
		Props: []prop{pAct([]string{"status", "notifications_on", "notifications_off", "taskbar_autohide_on", "taskbar_autohide_off", "desktop_icons_show", "desktop_icons_hide", "desktop_arrange_on", "desktop_arrange_off", "desktop_sort",
			"hidden_files_show", "hidden_files_hide", "extensions_show", "extensions_hide", "mouse_speed", "mouse_swap_on", "mouse_swap_off", "key_repeat", "high_contrast_on", "high_contrast_off", "magnifier_on", "magnifier_off", "narrator",
			"timezone", "timezone_list", "culture"}, ""),
			{Name: "value", Type: "string"}, {Name: "by", Type: "string", Enum: []string{"name", "type", "date", "size"}}, {Name: "desc", Type: "boolean"},
			{Name: "speed", Type: "integer"}, {Name: "delay", Type: "integer"}, {Name: "name", Type: "string"}},
		Required: []string{"action"}, run: pcSettings})

	reg(&tool{Name: "pc_printer", Title: "프린터·인쇄", Destructive: true,
		Desc: "action: list · default(name: 기본 프린터 바꾸기) · connect(path=\\\\PC이름\\프린터: 공유된 네트워크 프린터 연결, 드라이버가 필요하면 Windows 권한 창은 사용자가) · " +
			"print(path=파일, name=프린터(비우면 기본), copies: 그 파일을 여는 프로그램으로 인쇄, 종이를 쓰므로 confirmed) · queue(인쇄 대기열) · cancel(name 비우면 모든 내 인쇄 취소). 새 프린터 찾기·드라이버 설치는 Windows 설정에서 사용자가.",
		Props:    []prop{pAct([]string{"list", "default", "connect", "print", "queue", "cancel"}, ""), {Name: "name", Type: "string"}, {Name: "path", Type: "string", Desc: "print: 파일. " + pathHint}, {Name: "copies", Type: "integer"}, pConfirmed},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			args := psArgs(a, nil)
			if a.str("action") == "print" {
				p, err := absPath(a.str("path"))
				if err != nil {
					return nil, err
				}
				if err := needConfirm(a, fmt.Sprintf("'%s' 을(를) %d장 인쇄", filepath.Base(p), max(1, a.int("copies", 1)))); err != nil {
					return nil, err
				}
				args["path"] = p
			}
			r, err := psCall("Printer", args, 90*time.Second)
			if err != nil {
				return nil, err
			}
			return pcOK(r)
		}})

	reg(&tool{Name: "pc_apps", Title: "프로그램", Destructive: true,
		Desc: "action: running(열린 앱) · search(name: winget 에서 찾기) · install(id: search 가 준 ID, 새 콘솔 창에서 winget 이 설치하고 약관 동의도 함께 — 사용자 확인 뒤 confirmed, 권한 창의 '예'는 사용자가) · " +
			"uninstall(id, confirmed) · startup_list · startup_enable/startup_disable(name: 내 계정 시작 프로그램만, confirmed).",
		Props:    []prop{pAct([]string{"running", "search", "install", "uninstall", "startup_list", "startup_enable", "startup_disable"}, ""), {Name: "name", Type: "string"}, {Name: "id", Type: "string"}, pConfirmed},
		Required: []string{"action"}, run: pcApps})

	reg(&tool{Name: "pc_files", Title: "파일 정리·휴지통·디스크", Destructive: true,
		Desc: "action: organize_plan(folder 기본 바탕 화면, by type|month|ext, keep_shortcuts 기본 true: 옮길 계획만 만들고 개수를 보여 줌 — 사용자에게 보여 주고 확인) · organize_apply(id, confirmed: 계획대로 하위 폴더로 옮김, 지우지 않음) · " +
			"organize_undo(id 비우면 마지막: 원래 자리로) · recycle(paths: 휴지통으로, confirmed) · recycle_info · empty_recycle(되살릴 수 없음, confirmed) · temp_clean(내 임시 폴더의 하루 지난 파일 지우기, confirmed) · disks.",
		Props: []prop{pAct([]string{"organize_plan", "organize_apply", "organize_undo", "recycle", "recycle_info", "empty_recycle", "temp_clean", "disks"}, ""),
			{Name: "folder", Type: "string", Desc: pathHint}, {Name: "by", Type: "string", Enum: []string{"type", "month", "ext"}}, {Name: "keep_shortcuts", Type: "boolean"},
			{Name: "id", Type: "string"}, {Name: "paths", Type: "array"}, pConfirmed},
		Required: []string{"action"}, run: pcFiles})

	reg(&tool{Name: "pc_info", Title: "PC 상태", ReadOnly: true,
		Desc:  "CPU·메모리·그래픽카드(사용량·온도)·배터리·인터넷 속도·켜진 시간·디스크·휴지통·소리·와이파이 요약. CPU 온도는 관리자 권한이 필요해 없음.",
		Props: []prop{},
		run: func(a argMap) ([]any, error) {
			r, err := psCall("Info", map[string]any{}, pcTimeout)
			if err != nil {
				return nil, err
			}
			m := asMap(r)
			if m == nil {
				m = map[string]any{}
			}
			m["disks"] = disks()
			items, bytes := recycleInfo()
			m["recycle_bin"] = map[string]any{"items": items, "mb": bytes >> 20}
			if s, err := psCall("Sound", map[string]any{"action": "get"}, pcTimeout); err == nil {
				m["sound"] = s
			}
			if w, err := psCall("Wifi", map[string]any{"action": "status"}, pcTimeout); err == nil {
				m["network"] = w
			}
			return pcOK(m)
		}})

	reg(&tool{Name: "pc_undo", Title: "PC 설정 되돌리기",
		Desc:  "pc_* 로 바꾼 설정을 바꾸기 전 값으로. action: list(최근 바꾼 것) · undo(n 기본 1: 최근 n 개를 차례로 되돌림, key 를 주면 그 설정만). 파일 정리는 pc_files organize_undo.",
		Props: []prop{pAct([]string{"list", "undo"}, ""), {Name: "n", Type: "integer"}, {Name: "key", Type: "string"}},
		run:   pcUndoTool})
}

func asList(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case nil:
		return nil
	}
	return []any{v}
}

func pcUndoTool(a argMap) ([]any, error) {
	pcUndo.Lock()
	if pcUndo.list == nil {
		if b, err := os.ReadFile(pcUndoPath()); err == nil {
			json.Unmarshal(b, &pcUndo.list)
		}
	}
	list := append([]pcUndoEntry(nil), pcUndo.list...)
	pcUndo.Unlock()
	if a.str("action") != "undo" {
		var out []map[string]any
		for i := len(list) - 1; i >= 0 && len(out) < 15; i-- {
			out = append(out, map[string]any{"key": list[i].Key, "what": list[i].What, "before": list[i].Prev, "at": list[i].At.Format("01-02 15:04")})
		}
		return pcOK(out)
	}
	n := max(1, a.int("n", 1))
	key := a.str("key")
	var done []string
	used := map[int]bool{}
	for i := len(list) - 1; i >= 0 && len(done) < n; i-- {
		e := list[i]
		if key != "" && e.Key != key {
			continue
		}
		if err := pcRestore(e); err != nil {
			done = append(done, e.What+": 못 되돌림 ("+err.Error()+")")
		} else {
			done = append(done, fmt.Sprintf("%s → %v", e.What, e.Prev))
		}
		used[i] = true
	}
	pcUndo.Lock()
	var keep []pcUndoEntry
	for i, e := range list {
		if !used[i] {
			keep = append(keep, e)
		}
	}
	pcUndo.list = keep
	b, _ := json.MarshalIndent(keep, "", " ")
	os.WriteFile(pcUndoPath(), b, 0644)
	pcUndo.Unlock()
	if len(done) == 0 {
		return nil, errors.New("되돌릴 것이 없어요")
	}
	return pcOK(map[string]any{"undone": done})
}

// 기록해 둔 값으로 (되돌리는 동안은 기록하지 않음)
func pcRestore(e pcUndoEntry) error {
	var err error
	switch e.Key {
	case "volume":
		_, err = psCall("Sound", map[string]any{"action": "set", "value": asInt(e.Prev, 50)}, pcTimeout)
	case "mute":
		_, err = psCall("Sound", map[string]any{"action": map[bool]string{true: "mute", false: "unmute"}[asBool(e.Prev)]}, pcTimeout)
	case "speaker":
		_, err = psCall("Sound", map[string]any{"action": "use", "device": fmt.Sprint(e.Prev)}, pcTimeout)
	case "brightness":
		_, err = psCall("Brightness", map[string]any{"value": asInt(e.Prev, 50)}, pcTimeout)
	case "wifi", "bluetooth":
		k := map[string]string{"wifi": "WiFi", "bluetooth": "Bluetooth"}[e.Key]
		_, err = psCall("Radio", map[string]any{"kind": k, "action": map[bool]string{true: "on", false: "off"}[asBool(e.Prev)]}, pcTimeout)
	default:
		err = pcRestoreNative(e)
	}
	return err
}

func pcDisplay(a argMap) ([]any, error) {
	switch act := a.str("action"); act {
	case "", "status":
		st := map[string]any{"dark": pcIsDark()}
		if r, err := psCall("Resolution", map[string]any{"action": "get"}, pcTimeout); err == nil {
			st["resolution"] = asMap(r)["current"]
		}
		if r, err := psCall("Brightness", map[string]any{}, pcTimeout); err == nil {
			st["brightness"] = r
		}
		return pcOK(st)
	case "off":
		pcMonitorOffX()
		return pcOK("화면을 껐어요 (마우스·키보드를 움직이면 켜짐)")
	case "lock":
		if err := pcLockX(); err != nil {
			return nil, err
		}
		return pcOK("잠갔어요")
	case "dark", "light":
		pcRecord("dark", "다크 모드", pcIsDark())
		if err := pcSetDark(act == "dark"); err != nil {
			return nil, err
		}
		return pcOK(map[string]any{"dark": act == "dark"})
	case "brightness":
		if !a.has("value") {
			r, err := psCall("Brightness", map[string]any{}, pcTimeout)
			if err != nil {
				return nil, err
			}
			return pcOK(r)
		}
		if cur, err := psCall("Brightness", map[string]any{}, pcTimeout); err == nil {
			if l := asList(cur); len(l) > 0 {
				pcRecord("brightness", "밝기", asMap(l[0])["brightness"])
			}
		}
		r, err := psCall("Brightness", map[string]any{"value": a.int("value", 50)}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "topology":
		if err := pcTopologyX(a.str("mode")); err != nil {
			return nil, err
		}
		return pcOK("화면 배치를 바꿨어요: " + a.str("mode"))
	case "resolution_modes":
		r, err := psCall("Resolution", map[string]any{"action": "modes"}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "resolution_try":
		r, err := psCall("Resolution", map[string]any{"action": "try", "width": a.int("width", 0), "height": a.int("height", 0), "hz": a.int("hz", 0)}, pcTimeout)
		if err != nil {
			return nil, err
		}
		resRevert.Lock()
		if resRevert.t != nil {
			resRevert.t.Stop()
		}
		resRevert.t = time.AfterFunc(20*time.Second, func() {
			psCall("Resolution", map[string]any{"action": "restore"}, pcTimeout)
			logf("해상도: 20초 안에 확인이 없어 되돌림")
		})
		resRevert.Unlock()
		return pcOK(map[string]any{"now": asMap(r)["current"], "note": "20초 안에 사용자에게 화면이 괜찮은지 묻고 괜찮으면 resolution_keep, 아니면 그대로 두면 저절로 원래대로"})
	case "resolution_keep":
		resRevert.Lock()
		if resRevert.t != nil {
			resRevert.t.Stop()
			resRevert.t = nil
		}
		resRevert.Unlock()
		r, err := psCall("Resolution", map[string]any{"action": "keep"}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "resolution_restore":
		r, err := psCall("Resolution", map[string]any{"action": "restore"}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "screensaver":
		m, err := pcScreenSaverX(a.int("minutes", -1))
		if err != nil {
			return nil, err
		}
		return pcOK(map[string]any{"screensaver_minutes": m})
	}
	return nil, errors.New("모르는 action")
}

var resRevert struct {
	sync.Mutex
	t *time.Timer
}

func pcPower(a argMap) ([]any, error) {
	act := a.str("action")
	confirmWhat := map[string]string{"sleep": "PC 를 절전", "hibernate": "PC 를 최대 절전", "restart": "PC 를 다시 시작", "shutdown": "PC 를 끔", "logoff": "로그아웃",
		"shutdown_in": fmt.Sprintf("%d분 뒤 PC 를 끔", a.int("value", 0))}
	if w, need := confirmWhat[act]; need {
		if err := needConfirm(a, w+" (저장하지 않은 작업이 사라질 수 있음)"); err != nil {
			return nil, err
		}
	}
	switch act {
	case "status", "plans":
		out, err := pcRunX("powercfg", "/list")
		if err != nil {
			return nil, err
		}
		var plans []map[string]any
		for _, m := range reGUID.FindAllStringSubmatch(out, -1) {
			plans = append(plans, map[string]any{"name": m[2], "id": m[1], "active": m[3] != ""})
		}
		if act == "plans" {
			return pcOK(plans)
		}
		st := map[string]any{"plans": plans}
		if r, err := psCall("Info", map[string]any{}, pcTimeout); err == nil {
			if m := asMap(r); m["battery_percent"] != nil {
				st["battery_percent"], st["charging"] = m["battery_percent"], m["charging"]
			}
		}
		return pcOK(st)
	case "plan":
		out, err := pcRunX("powercfg", "/list")
		if err != nil {
			return nil, err
		}
		want := strings.ToLower(strings.ReplaceAll(a.str("name"), " ", ""))
		var prev string
		for _, m := range reGUID.FindAllStringSubmatch(out, -1) {
			if m[3] != "" {
				prev = m[1]
			}
		}
		for _, m := range reGUID.FindAllStringSubmatch(out, -1) {
			n := strings.ToLower(strings.ReplaceAll(m[2], " ", ""))
			if want != "" && (strings.Contains(n, want) || strings.EqualFold(m[1], want) ||
				(want == "고성능" && strings.Contains(n, "high")) || (want == "절전" && strings.Contains(n, "saver")) || (want == "균형" && strings.Contains(n, "balanced"))) {
				pcRecord("power_plan", "전원 계획", prev)
				if _, err := pcRunX("powercfg", "/setactive", m[1]); err != nil {
					return nil, err
				}
				return pcOK("전원 계획: " + m[2])
			}
		}
		return nil, fmt.Errorf("'%s' 전원 계획이 없어요", a.str("name"))
	case "sleep_after", "screen_off_after":
		k := map[string]string{"sleep_after": "standby-timeout", "screen_off_after": "monitor-timeout"}[act]
		v := fmt.Sprint(max(0, a.int("value", 0)))
		for _, s := range []string{"-ac", "-dc"} {
			if out, err := pcRunX("powercfg", "/change", k+s, v); err != nil && s == "-ac" {
				return nil, fmt.Errorf("바꾸지 못했어요: %s", strings.TrimSpace(out))
			}
		}
		return pcOK(fmt.Sprintf("%s: %s분 (0 = 안 함)", map[string]string{"sleep_after": "절전까지", "screen_off_after": "화면 끄기까지"}[act], v))
	case "sleep", "hibernate":
		go func() { time.Sleep(1500 * time.Millisecond); pcSuspendX(act == "hibernate") }() // 대답을 보낸 뒤
		return pcOK("곧 " + map[string]string{"sleep": "절전", "hibernate": "최대 절전"}[act] + "에 들어가요")
	case "restart", "shutdown", "logoff", "shutdown_in":
		args := map[string][]string{"restart": {"/r", "/t", "5"}, "shutdown": {"/s", "/t", "5"}, "logoff": {"/l"},
			"shutdown_in": {"/s", "/t", fmt.Sprint(max(1, a.int("value", 1)) * 60)}}[act]
		if out, err := pcRunX("shutdown", args...); err != nil {
			return nil, fmt.Errorf("못 했어요: %s", strings.TrimSpace(out))
		}
		return pcOK(map[string]string{"restart": "5초 뒤 다시 시작해요 (cancel 로 취소)", "shutdown": "5초 뒤 꺼져요 (cancel 로 취소)", "logoff": "로그아웃해요",
			"shutdown_in": fmt.Sprintf("%d분 뒤 꺼져요 (cancel 로 취소)", max(1, a.int("value", 1)))}[act])
	case "cancel":
		pcRunX("shutdown", "/a")
		return pcOK("예약된 끄기·다시 시작을 취소했어요")
	}
	return nil, errors.New("모르는 action")
}

func pcNetwork(a argMap) ([]any, error) {
	act := a.str("action")
	switch act {
	case "status":
		r, err := psCall("Wifi", map[string]any{"action": "status"}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "wifi_on", "wifi_off":
		if cur, err := psCall("Radio", map[string]any{"action": "get"}, pcTimeout); err == nil {
			for _, x := range asList(cur) {
				if m := asMap(x); m["kind"] == "WiFi" {
					pcRecord("wifi", "와이파이", m["on"])
				}
			}
		}
		r, err := psCall("Radio", map[string]any{"kind": "WiFi", "action": strings.TrimPrefix(act, "wifi_")}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "airplane_on", "airplane_off":
		r, err := psCall("Radio", map[string]any{"action": act}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "wifi_list":
		r, err := psCall("Wifi", map[string]any{"action": "list"}, 60*time.Second)
		if err != nil {
			return nil, err
		}
		saved := map[string]bool{}
		for _, s := range wifiProfiles() {
			saved[s] = true
		}
		for _, x := range asList(r) {
			if m := asMap(x); m != nil {
				m["saved"] = saved[fmt.Sprint(m["ssid"])]
			}
		}
		return pcOK(r)
	case "wifi_saved":
		return pcOK(wifiProfiles())
	case "wifi_connect":
		want := strings.ToLower(strings.ReplaceAll(a.str("name"), " ", ""))
		if want == "" {
			return nil, errors.New("name 이 필요해요")
		}
		prof := ""
		for _, s := range wifiProfiles() {
			if strings.Contains(strings.ToLower(strings.ReplaceAll(s, " ", "")), want) {
				prof = s
				break
			}
		}
		if prof == "" {
			return nil, fmt.Errorf("'%s' 은(는) 저장된 와이파이가 아니에요 — 처음 연결은 비밀번호가 필요해서 Windows 와이파이 설정에서 해 주세요", a.str("name"))
		}
		if out, err := wifiConnectX(prof); err != nil {
			return nil, fmt.Errorf("연결하지 못했어요: %s", strings.TrimSpace(out))
		}
		for i := 0; i < 16; i++ {
			time.Sleep(500 * time.Millisecond)
			if r, err := psCall("Wifi", map[string]any{"action": "status"}, pcTimeout); err == nil && asMap(r)["wifi"] == prof {
				return pcOK(r)
			}
		}
		return pcOK(map[string]any{"requested": prof, "note": "연결을 요청했어요 (아직 연결 중일 수 있어요)"})
	case "wifi_disconnect":
		if out, err := pcRunX("netsh", "wlan", "disconnect"); err != nil {
			return nil, errors.New(strings.TrimSpace(out))
		}
		return pcOK("와이파이 연결을 끊었어요")
	case "hotspot_status", "hotspot_on", "hotspot_off":
		r, err := psCall("Hotspot", map[string]any{"action": strings.TrimPrefix(act, "hotspot_")}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "vpn_list":
		r, err := psCall("Vpn", map[string]any{}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "vpn_connect", "vpn_disconnect":
		n := a.str("name")
		if n == "" {
			return nil, errors.New("name 이 필요해요 (vpn_list)")
		}
		args := []string{n}
		if act == "vpn_disconnect" {
			args = append(args, "/disconnect")
		}
		out, err := pcRunX("rasdial", args...)
		if err != nil {
			return nil, fmt.Errorf("못 했어요: %s (저장된 계정 정보가 없으면 Windows 설정에서 한 번 연결해 주세요)", strings.TrimSpace(out))
		}
		return pcOK(strings.TrimSpace(out))
	}
	return nil, errors.New("모르는 action")
}

// netsh 의 저장된 프로필 이름 (한국어·영어 Windows: ' : ' 뒤)
func wifiProfiles() []string {
	out, _ := pcRunX("netsh", "wlan", "show", "profiles")
	var r []string
	for _, l := range strings.Split(out, "\n") {
		if !(strings.Contains(l, "Profile") || strings.Contains(l, "프로필")) {
			continue
		}
		if i := strings.Index(l, " : "); i > 0 {
			if n := strings.TrimSpace(l[i+3:]); n != "" {
				r = append(r, n)
			}
		}
	}
	sort.Strings(r)
	return r
}

func pcWindow(a argMap) ([]any, error) {
	act := a.str("action")
	keys := map[string]string{"show_desktop": "win+d", "task_view": "win+tab", "desktop_next": "ctrl+win+right", "desktop_prev": "ctrl+win+left",
		"desktop_new": "ctrl+win+d", "desktop_close": "ctrl+win+f4"}
	if k, ok := keys[act]; ok {
		if err := pcKeysX(k); err != nil {
			return nil, err
		}
		return pcOK("했어요: " + act)
	}
	if act == "desktop_goto" {
		n := max(1, a.int("n", 1))
		spec := strings.Repeat("ctrl+win+left, ", 9)
		if n > 1 {
			spec += strings.Repeat("ctrl+win+right, ", n-1)
		}
		if err := pcKeysX(strings.TrimSuffix(spec, ", ")); err != nil {
			return nil, err
		}
		return pcOK(fmt.Sprintf("%d번째 가상 화면으로 (없으면 마지막 화면)", n))
	}
	if act == "list" {
		return pcOK(pcWindowsX())
	}
	w, err := pcFindWindowX(a.str("target"))
	if err != nil {
		return nil, err
	}
	if act == "close" || act == "kill" {
		what := map[string]string{"close": "'%s' 창을 닫음 (저장할지는 그 앱이 물음)", "kill": "'%s' 을(를) 강제로 끝냄 (저장 안 된 내용이 사라짐)"}[act]
		if err := needConfirm(a, fmt.Sprintf(what, w.Title)); err != nil {
			return nil, err
		}
	}
	if err := pcWindowActX(w, act); err != nil {
		return nil, err
	}
	return pcOK(map[string]any{"done": act, "window": w.Title, "app": w.App})
}

func pcApps(a argMap) ([]any, error) {
	act := a.str("action")
	switch act {
	case "running":
		seen := map[string][]string{}
		for _, w := range pcWindowsX() {
			seen[w.App] = append(seen[w.App], w.Title)
		}
		return pcOK(seen)
	case "search":
		if a.str("name") == "" {
			return nil, errors.New("name 이 필요해요")
		}
		out, err := pcRunX("winget", "search", "--query", a.str("name"), "--source", "winget", "--count", "12", "--disable-interactivity")
		if err != nil && strings.TrimSpace(out) == "" {
			return nil, fmt.Errorf("winget 을 쓸 수 없어요: %v", err)
		}
		var lines []string
		for _, l := range strings.Split(out, "\n") {
			l = strings.TrimRight(l, "\r ")
			if l = strings.TrimSpace(strings.TrimLeft(l, "-\\|/ ")); l != "" && !strings.HasPrefix(l, "---") {
				lines = append(lines, l)
			}
		}
		return pcOK(strings.Join(lines, "\n"))
	case "install", "uninstall":
		id := a.str("id")
		if id == "" {
			return nil, errors.New("id 가 필요해요 (search 로 찾기)")
		}
		if err := needConfirm(a, map[string]string{"install": "'%s' 설치 (winget 이 약관에 동의하고 받음)", "uninstall": "'%s' 제거"}[act]); err != nil {
			return nil, errors.New(strings.ReplaceAll(err.Error(), "%s", id))
		}
		args := []string{act, "--id", id, "-e", "--source", "winget"}
		if act == "install" {
			args = append(args, "--accept-package-agreements", "--accept-source-agreements")
		}
		if err := startVisibleX("winget", args...); err != nil {
			return nil, err
		}
		return pcOK("새 창에서 winget 이 " + map[string]string{"install": "설치", "uninstall": "제거"}[act] + "를 시작했어요. 권한 창이 뜨면 '예'는 사용자가 눌러야 해요.")
	case "startup_list":
		r, err := psCall("Startup", map[string]any{"action": "list"}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "startup_enable", "startup_disable":
		if err := needConfirm(a, fmt.Sprintf("시작 프로그램 '%s' %s", a.str("name"), map[string]string{"startup_enable": "켜기", "startup_disable": "끄기"}[act])); err != nil {
			return nil, err
		}
		r, err := psCall("Startup", map[string]any{"action": strings.TrimPrefix(act, "startup_"), "name": a.str("name")}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	}
	return nil, errors.New("모르는 action")
}

func pcFiles(a argMap) ([]any, error) {
	act := a.str("action")
	switch act {
	case "organize_plan":
		f := a.str("folder")
		if f == "" {
			f = "바탕 화면"
		}
		folder, err := absPath(f)
		if err != nil {
			return nil, err
		}
		by := a.str("by")
		if by == "" {
			by = "type"
		}
		keep := true
		if a.has("keep_shortcuts") {
			keep = a.bool("keep_shortcuts")
		}
		p, count, err := orgMakePlan(folder, by, keep)
		if err != nil {
			return nil, err
		}
		if len(p.Moves) == 0 {
			return pcOK("옮길 파일이 없어요")
		}
		orgSave(p)
		var ex []string
		for i, m := range p.Moves {
			if i >= 12 {
				break
			}
			ex = append(ex, filepath.Base(m.From)+" → "+filepath.Base(filepath.Dir(m.To)))
		}
		return pcOK(map[string]any{"id": p.ID, "folder": folder, "files": len(p.Moves), "into": count, "examples": ex,
			"note": "사용자에게 이대로 정리할지 묻고 좋다고 하면 organize_apply(id, confirmed=true). 지우지 않고 하위 폴더로 옮기기만 하며 organize_undo 로 되돌릴 수 있음. 공용 바탕 화면 아이콘은 그대로."})
	case "organize_apply":
		p, err := orgLoad(a.str("id"))
		if err != nil {
			return nil, err
		}
		if p.Applied {
			return nil, errors.New("이미 정리했어요 (되돌리려면 organize_undo)")
		}
		if err := needConfirm(a, fmt.Sprintf("'%s' 의 파일 %d개를 하위 폴더로 옮김", p.Folder, len(p.Moves))); err != nil {
			return nil, err
		}
		n, fails := orgApply(p)
		return pcOK(map[string]any{"moved": n, "failed": fails, "undo": "pc_files organize_undo id=" + p.ID})
	case "organize_undo":
		p, err := orgLoad(a.str("id"))
		if err != nil {
			return nil, err
		}
		n, fails := orgUndo(p)
		return pcOK(map[string]any{"restored": n, "failed": fails})
	case "recycle":
		ps := a.strs("paths")
		if len(ps) == 0 {
			return nil, errors.New("paths 가 필요해요")
		}
		for i, p := range ps {
			ap, err := absPath(p)
			if err != nil {
				return nil, err
			}
			ps[i] = ap
		}
		if err := needConfirm(a, fmt.Sprintf("%d개를 휴지통으로 (휴지통에서 되살릴 수 있음)", len(ps))); err != nil {
			return nil, err
		}
		r, err := psCall("Recycle", map[string]any{"paths": ps}, 2*time.Minute)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "recycle_info":
		n, b := recycleInfo()
		return pcOK(map[string]any{"items": n, "mb": b >> 20})
	case "empty_recycle":
		n, b := recycleInfo()
		if err := needConfirm(a, fmt.Sprintf("휴지통 비우기: %d개, %dMB (되살릴 수 없음)", n, b>>20)); err != nil {
			return nil, err
		}
		if err := emptyRecycleX(); err != nil {
			return nil, err
		}
		return pcOK("휴지통을 비웠어요")
	case "temp_clean":
		tmp := os.TempDir()
		var files []string
		var size int64
		filepath.Walk(tmp, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && time.Since(info.ModTime()) > 24*time.Hour {
				files = append(files, p)
				size += info.Size()
			}
			return nil
		})
		if err := needConfirm(a, fmt.Sprintf("임시 폴더(%s)의 하루 지난 파일 %d개·%dMB 지우기 (되살릴 수 없음, 쓰는 중인 파일은 건너뜀)", tmp, len(files), size>>20)); err != nil {
			return nil, err
		}
		n := 0
		for _, f := range files {
			if os.Remove(f) == nil {
				n++
			}
		}
		return pcOK(fmt.Sprintf("%d개를 지웠어요 (나머지는 쓰는 중)", n))
	case "disks":
		return pcOK(disks())
	}
	return nil, errors.New("모르는 action")
}
