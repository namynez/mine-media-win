package main

// pc_settings 와 되돌리기(레지스트리·SPI 쪽), 관리자 작업(pc_admin)

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	regPersonalize = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	regPush        = `Software\Microsoft\Windows\CurrentVersion\PushNotifications`
	regNoc         = `Software\Microsoft\Windows\CurrentVersion\Notifications\Settings`
	regAdvanced    = `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`
)

func pcIsDark() bool {
	v, ok := regDwordX(regPersonalize, "AppsUseLightTheme")
	return ok && v == 0
}

func pcSetDark(dark bool) error {
	v := uint32(1)
	if dark {
		v = 0
	}
	if err := regSetDwordX(regPersonalize, "AppsUseLightTheme", v); err != nil {
		return err
	}
	regSetDwordX(regPersonalize, "SystemUsesLightTheme", v)
	broadcastSettingX("ImmersiveColorSet")
	return nil
}

func notificationsOn() bool {
	v, ok := regDwordX(regPush, "ToastEnabled")
	return !ok || v != 0
}

func setNotifications(on bool) error {
	v := uint32(0)
	if on {
		v = 1
	}
	if err := regSetDwordX(regPush, "ToastEnabled", v); err != nil {
		return err
	}
	regSetDwordX(regNoc, "NOC_GLOBAL_SETTING_TOASTS_ENABLED", v)
	broadcastSettingX("")
	return nil
}

func explorerOpt(name string) bool { // hidden: Hidden==1, ext: HideFileExt==0
	if name == "hidden" {
		v, _ := regDwordX(regAdvanced, "Hidden")
		return v == 1
	}
	v, ok := regDwordX(regAdvanced, "HideFileExt")
	return ok && v == 0
}

func setExplorerOpt(name string, show bool) error {
	var err error
	if name == "hidden" {
		v := uint32(2)
		if show {
			v = 1
		}
		err = regSetDwordX(regAdvanced, "Hidden", v)
	} else {
		v := uint32(1)
		if show {
			v = 0
		}
		err = regSetDwordX(regAdvanced, "HideFileExt", v)
	}
	shellRefreshX()
	broadcastSettingX("")
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func pcRestoreNative(e pcUndoEntry) error {
	switch e.Key {
	case "dark":
		return pcSetDark(asBool(e.Prev))
	case "notifications":
		return setNotifications(asBool(e.Prev))
	case "taskbar_autohide":
		taskbarAutohideX(b2i(asBool(e.Prev)))
	case "desktop_icons":
		_, err := desktopIconsX(b2i(asBool(e.Prev)))
		return err
	case "hidden_files":
		return setExplorerOpt("hidden", asBool(e.Prev))
	case "extensions":
		return setExplorerOpt("ext", asBool(e.Prev))
	case "mouse_speed":
		_, err := mouseSpeedX(asInt(e.Prev, 10))
		return err
	case "mouse_swap":
		mouseSwapX(b2i(asBool(e.Prev)))
	case "high_contrast":
		_, err := highContrastX(b2i(asBool(e.Prev)))
		return err
	case "power_plan":
		_, err := pcRunX("powercfg", "/setactive", fmt.Sprint(e.Prev))
		return err
	case "timezone":
		_, err := pcRunX("tzutil", "/s", fmt.Sprint(e.Prev))
		return err
	case "culture":
		_, err := psCall("Culture", map[string]any{"value": fmt.Sprint(e.Prev)}, pcTimeout)
		return err
	default:
		return errors.New("되돌리는 방법이 없어요")
	}
	return nil
}

func pcSettings(a argMap) ([]any, error) {
	act := a.str("action")
	tog := func(key, what string, cur bool, set func(bool) error, on bool) ([]any, error) {
		pcRecord(key, what, cur)
		if err := set(on); err != nil {
			return nil, err
		}
		return pcOK(map[string]any{key: on})
	}
	switch act {
	case "status":
		st := map[string]any{"notifications": notificationsOn(), "taskbar_autohide": taskbarAutohideX(-1), "hidden_files": explorerOpt("hidden"),
			"extensions": explorerOpt("ext"), "dark": pcIsDark()}
		if on, err := desktopIconsX(-1); err == nil {
			st["desktop_icons"] = on
		}
		if s, err := mouseSpeedX(0); err == nil {
			st["mouse_speed"] = s
		}
		st["mouse_swap"] = mouseSwapX(-1)
		if hc, err := highContrastX(-1); err == nil {
			st["high_contrast"] = hc
		}
		if tz, err := pcRunX("tzutil", "/g"); err == nil {
			st["timezone"] = strings.TrimSpace(tz)
		}
		return pcOK(st)
	case "notifications_on", "notifications_off":
		return tog("notifications", "알림", notificationsOn(), setNotifications, act == "notifications_on")
	case "taskbar_autohide_on", "taskbar_autohide_off":
		return tog("taskbar_autohide", "작업 표시줄 자동 숨기기", taskbarAutohideX(-1), func(b bool) error { taskbarAutohideX(b2i(b)); return nil }, act == "taskbar_autohide_on")
	case "desktop_icons_show", "desktop_icons_hide":
		cur, err := desktopIconsX(-1)
		if err != nil {
			return nil, err
		}
		return tog("desktop_icons", "바탕 화면 아이콘", cur, func(b bool) error { _, err := desktopIconsX(b2i(b)); return err }, act == "desktop_icons_show")
	case "desktop_arrange_on", "desktop_arrange_off", "desktop_sort":
		args := map[string]any{"action": map[string]string{"desktop_arrange_on": "arrange_on", "desktop_arrange_off": "arrange_off", "desktop_sort": "sort"}[act],
			"by": a.str("by"), "desc": a.bool("desc")}
		r, err := psCall("DesktopIcons", args, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	case "hidden_files_show", "hidden_files_hide":
		return tog("hidden_files", "숨김 파일 보기", explorerOpt("hidden"), func(b bool) error { return setExplorerOpt("hidden", b) }, act == "hidden_files_show")
	case "extensions_show", "extensions_hide":
		return tog("extensions", "확장자 보기", explorerOpt("ext"), func(b bool) error { return setExplorerOpt("ext", b) }, act == "extensions_show")
	case "mouse_speed":
		cur, _ := mouseSpeedX(0)
		if a.has("value") {
			pcRecord("mouse_speed", "마우스 속도", cur)
			s, err := mouseSpeedX(a.int("value", 10))
			if err != nil {
				return nil, err
			}
			return pcOK(map[string]any{"mouse_speed": s})
		}
		return pcOK(map[string]any{"mouse_speed": cur})
	case "mouse_swap_on", "mouse_swap_off":
		pcRecord("mouse_swap", "왼손잡이 마우스", mouseSwapX(-1))
		return pcOK(map[string]any{"mouse_swap": mouseSwapX(b2i(act == "mouse_swap_on"))})
	case "key_repeat":
		sp, dl, err := keyboardRepeatX(a.int("speed", -1), a.int("delay", -1))
		if err != nil {
			return nil, err
		}
		return pcOK(map[string]any{"speed": sp, "delay": dl})
	case "high_contrast_on", "high_contrast_off":
		cur, _ := highContrastX(-1)
		pcRecord("high_contrast", "고대비", cur)
		on, err := highContrastX(b2i(act == "high_contrast_on"))
		if err != nil {
			return nil, err
		}
		return pcOK(map[string]any{"high_contrast": on})
	case "magnifier_on":
		if err := startVisibleX("magnify.exe"); err != nil {
			return nil, err
		}
		return pcOK("돋보기를 켰어요 (끄기: Win+Esc)")
	case "magnifier_off":
		pcRunX("taskkill", "/im", "magnify.exe")
		return pcOK("돋보기를 껐어요")
	case "narrator":
		if err := pcKeysX("ctrl+win+enter"); err != nil {
			return nil, err
		}
		return pcOK("내레이터를 켜거나 껐어요")
	case "timezone":
		cur, _ := pcRunX("tzutil", "/g")
		cur = strings.TrimSpace(cur)
		want := a.str("name")
		if want == "" {
			return pcOK(map[string]any{"timezone": cur})
		}
		id, err := tzFind(want)
		if err != nil {
			return nil, err
		}
		pcRecord("timezone", "시간대", cur)
		if out, err := pcRunX("tzutil", "/s", id); err != nil {
			return nil, fmt.Errorf("시간대를 바꾸지 못했어요: %s", strings.TrimSpace(out))
		}
		return pcOK(map[string]any{"timezone": id})
	case "timezone_list":
		return pcOK(tzList(a.str("name")))
	case "culture":
		if v := a.str("value"); v != "" {
			if cur, err := psCall("Culture", map[string]any{}, pcTimeout); err == nil {
				pcRecord("culture", "날짜·숫자 형식", asMap(cur)["culture"])
			}
		}
		r, err := psCall("Culture", map[string]any{"value": a.str("value")}, pcTimeout)
		if err != nil {
			return nil, err
		}
		return pcOK(r)
	}
	return nil, errors.New("모르는 action")
}

// tzutil /l: "(UTC+09:00) 서울" 줄 다음에 ID 줄
func tzList(q string) []map[string]string {
	out, _ := pcRunX("tzutil", "/l")
	ls := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	q = strings.ToLower(strings.ReplaceAll(q, " ", ""))
	var r []map[string]string
	for i := 0; i+1 < len(ls); i++ {
		d := strings.TrimSpace(ls[i])
		if !strings.HasPrefix(d, "(UTC") {
			continue
		}
		id := strings.TrimSpace(ls[i+1])
		if q == "" || strings.Contains(strings.ToLower(strings.ReplaceAll(d+id, " ", "")), q) {
			r = append(r, map[string]string{"id": id, "name": d})
		}
		if len(r) >= 20 {
			break
		}
	}
	return r
}

func tzFind(q string) (string, error) {
	l := tzList(q)
	if len(l) == 0 {
		return "", fmt.Errorf("'%s' 시간대를 찾지 못했어요 (timezone_list)", q)
	}
	for _, x := range l {
		if strings.EqualFold(x["id"], q) {
			return x["id"], nil
		}
	}
	if len(l) > 1 {
		var ns []string
		for _, x := range l[:min(5, len(l))] {
			ns = append(ns, x["name"]+" ["+x["id"]+"]")
		}
		return "", fmt.Errorf("여러 개가 맞아요: %s — id 로 다시", strings.Join(ns, ", "))
	}
	return l[0]["id"], nil
}

// ---------------- 관리자 작업 (12-20 사용자: "관리자 권한이 필요하면 물어보시고") ----------------
// 사용자 확인(confirmed) → 보이는 PowerShell 창을 관리자로 (Windows 권한 창의 '예'는 사용자가) → 결과를 받아 옴.
// 보안을 끄거나 계정·비밀번호를 바꾸는 일은 하지 않음 (아래 목록은 이중 안전장치, 판단은 Claude 가).

var reAdminDeny = regexp.MustCompile(`(?i)(Set-MpPreference\s[^\n]*-Disable|Add-MpPreference\s[^\n]*-Exclusion|DisableAntiSpyware|DisableRealtimeMonitoring|` +
	`advfirewall\s+set\s+\S+\s+state\s+off|Set-NetFirewallProfile\s[^\n]*-Enabled\s+(\$false|false|0)|EnableLUA|ConsentPromptBehavior|PromptOnSecureDesktop|` +
	`\bnet\s+user\b|New-LocalUser|Set-LocalUser|Add-LocalGroupMember|Remove-LocalUser|\bnet\s+localgroup\b|bcdedit|testsigning|SmartScreen|` +
	`Uninstall-WindowsFeature\s+Windows-Defender|Disable-WindowsOptionalFeature[^\n]*Defender|Set-ExecutionPolicy\s+(Unrestricted|Bypass)\s+-Scope\s+LocalMachine|` +
	`\bcipher\s+/w|\bformat\s+[a-z]:|Clear-Disk|Remove-Partition|Initialize-Disk|vssadmin\s+delete|wbadmin\s+delete|reagentc\s+/disable)`)

func pcAdminInit() {
	reg(&tool{Name: "pc_admin", Title: "관리자 권한 작업", Destructive: true,
		Desc: "관리자 권한이 필요한 PC 일 (드라이버·서비스·Windows 업데이트·네트워크 장치·IP·DNS·hosts·방화벽 규칙 추가·모든 사용자 설정 등)을 PowerShell 스크립트로. " +
			"반드시 먼저 사용자에게 무엇을 왜 하는지 말하고 좋다고 하면 confirmed=true. 보이는 창으로 실행되고 Windows 권한 창(UAC)이 뜨면 '예'는 사용자가 누름(대신 누르지 않음). " +
			"되돌리는 방법이 있으면 함께 말할 것. 하지 않는 일: 백신·방화벽·UAC·SmartScreen 끄기, 계정·비밀번호·관리자 그룹 바꾸기, 디스크 지우기·포맷, 복원 지점·백업 지우기. 관리자 없이 되는 일은 다른 pc_* 도구로.",
		Props: []prop{{Name: "script", Type: "string", Desc: "Windows PowerShell 5.1 스크립트 (출력이 결과로 돌아옴)"}, {Name: "reason", Type: "string", Desc: "창 제목에 보일 한 줄 설명 (사용자가 봄)"},
			{Name: "timeout", Type: "integer", Desc: "기다릴 초 (기본 300, 최대 1800)"}, pConfirmed},
		Required: []string{"script", "reason"},
		run: func(a argMap) ([]any, error) {
			script, reason := a.str("script"), a.str("reason")
			if m := reAdminDeny.FindString(script); m != "" {
				return nil, fmt.Errorf("이 일은 하지 않아요 (보안을 끄거나 계정·디스크를 지우는 일: %q). 꼭 필요하면 사용자가 직접 해야 해요", m)
			}
			if err := needConfirm(a, "관리자 권한으로: "+reason+" (Windows 권한 창이 뜨면 '예'를 눌러 주셔야 해요)"); err != nil {
				return nil, err
			}
			dir := filepath.Join(dataDir(), "admin", time.Now().Format("20060102-150405"))
			os.MkdirAll(dir, 0755)
			user := filepath.Join(dir, "task.ps1")
			res := filepath.Join(dir, "result.txt")
			bom := "\ufeff"
			if err := os.WriteFile(user, []byte(bom+script), 0644); err != nil {
				return nil, err
			}
			wrap := bom + "$host.UI.RawUI.WindowTitle = 'MineMedia 관리자 작업'\n" +
				"Write-Host ('MineMedia 관리자 작업: ' + " + psQuote(reason) + ") -ForegroundColor Cyan\n" +
				"$o = try { & " + psQuote(user) + " 2>&1 | Out-String -Width 220 } catch { 'ERROR: ' + $_.Exception.Message }\n" +
				"[IO.File]::WriteAllText(" + psQuote(res) + ", [string]$o, (New-Object Text.UTF8Encoding($false)))\n" +
				"Write-Host $o\nWrite-Host '끝났어요. 이 창은 5초 뒤 닫혀요.' -ForegroundColor Green\nStart-Sleep -Seconds 5\n"
			wf := filepath.Join(dir, "run.ps1")
			os.WriteFile(wf, []byte(wrap), 0644)
			to := time.Duration(min(1800, max(10, a.int("timeout", 300)))) * time.Second
			logf("관리자 작업: %s (%s)", reason, dir)
			if err := runElevatedX(wf, to); err != nil {
				return nil, err
			}
			b, err := os.ReadFile(res)
			if err != nil {
				return nil, errors.New("결과를 받지 못했어요 (창을 일찍 닫았거나 아직 하는 중)")
			}
			return pcOK(map[string]any{"output": clip(strings.TrimSpace(string(b)), 6000), "log": dir})
		}})
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
