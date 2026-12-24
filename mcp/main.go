package main

// MineMedia MCP — TubeDeck·MineMusic·MineImageViewer 를 Claude 에서 쓰게 해 주는 작은 다리.
// Claude 데스크톱 앱이 이 프로그램을 켜고 표준 입출력(stdio)으로 MCP(JSON-RPC 2.0, 한 줄에 메시지 하나)를 주고받는다.
// 이 PC 안에서만 동작: 각 앱이 127.0.0.1 에 열어 둔 기존 API 를 그대로 부르고, 꺼져 있는 앱은 창 없이(--mcp) 켠다.
// 인터넷에 여는 서버는 없음.
//
//   MineMediaMCP.exe              → MCP 서버 (Claude 가 켬)
//   MineMediaMCP.exe --register   → Claude 데스크톱 앱 설정에 등록 (사용자가 시작 메뉴에서 누름)
//   MineMediaMCP.exe --unregister → 등록 지움

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const appVersion = "2.1.152"

var (
	logger *log.Logger
	outMu  sync.Mutex
	out    io.Writer = os.Stdout
)

func logf(format string, a ...any) {
	if logger != nil {
		logger.Printf(format, a...)
	}
}

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		logf("marshal: %v", err)
		return
	}
	outMu.Lock()
	defer outMu.Unlock()
	out.Write(append(b, '\n'))
}

func reply(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func replyErr(id json.RawMessage, code int, msg string) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcErr{code, msg}})
}

var protoVer string // 앱과 맞춘 MCP 판

var supportedVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const serverInstructions = `MineMedia: 이 PC의 TubeDeck(유튜브)·MineMusic(음악)·MineImageViewer(사진) 앱을 다루는 도구.
- 영상 분석은 이 PC 의 AI 에게 통째로 맡기지 말고 Claude 가 계속 지휘할 것: ① media_guide(종류)로 처리법·사용자 규칙·지난 기록을 봄 ② video_survey 로 훑어봄(사용자가 방법을 말했으면 그 뜻대로 설정에 옮김)
  ③ 설정을 정해 먼저 연습(sample: 곳곳 짧은 구간)으로 돌려 quality·모아 보기로 자료가 쓸 만한지 판단 → 고쳐서 다시 연습 → 괜찮으면 예상 시간을 말하고 본 실행 (길면 video_recipe run 으로 단계별) ④ 하는 중에 ai_job(peek)로 지금까지 결과를 보고 이상하면 ai_job(tune)으로 설정을 바꾸거나 취소 후 다시
  ⑤ 결과를 직접 보고 확인 ⑥ 잘 된 설정은 media_log(note)·media_guide(append)·save_as 로 남김. 사용자가 말한 방법·규칙(media_rules)이 기본 처리법보다 우선.
  사용자가 화면을 녹화하겠다고 하면 record_box 로 녹화 조절 상자를 띄움(창 고르기·시작·멈춤은 사용자가).
  유튜브 영상을 여러 번 훑거나 잘라 하이라이트·요약본을 만들 일이면 먼저 video_download 로 TubeDeck 보관함에 받아 둠(분석 도구가 자동으로 그 파일을 씀, video_edit clips 에 video=영상ID).
  사용자가 '앞으로·항상' 이렇게 하라고 정하면 media_rules(add) 로 저장(다른 대화에서도 따름). 1분 넘게 걸릴 AI 일은 시작 전에 예상 시간을 말하고, 그만하라면 ai_cancel.
- 오래 걸리는 AI 도구는 작업(task)으로 부를 수 있음: 바로 작업 번호를 주고 진행·끝을 알림으로 보냄 → 되묻지(ai_job 반복) 말고 끝 알림을 기다릴 것.
- 꺼져 있는 앱은 도구를 부르면 창 없이 켜짐. 화면에 띄우는 도구(td_open·mm_play·photo_show)를 부를 때만 창이 열림.
- 음악·영상은 사용자가 틀어 달라고 할 때만 틀 것. 밤(22시~7시)에는 도구가 확인을 요구하면 사용자에게 물어본 뒤 night_ok=true.
- 원본 덮어쓰기·휴지통으로 보내기·리스트 지우기·바탕화면 지정처럼 되돌리기 어려운 일은 먼저 사용자에게 무엇을 할지 말하고 확인받은 뒤 confirmed=true.
- 사진 편집 결과는 늘 새 파일로 저장됨(원본은 그대로). 유튜브 계정에 쓰는 일(좋아요·구독·댓글)은 하지 않음.
- 영상 내용을 볼 때: td_transcript(자막) + td_scenes(장면 미리보기 한 장) → 더 자세히는 td_frame(그 시점 한 장).
- 이 PC의 AI(그래픽카드): 자막 없는 영상은 media_transcribe, 새소리·차 소리 같은 소리는 media_sounds, 말로 장면 찾기는 media_find, 사진 폴더 말로 찾기는 photo_search,
  배경 분리 photo_cutout, 지우기 photo_erase, 얼굴 가리기 photo_faces, 말로 고치기 photo_genedit. 처음엔 실행 환경·모델을 받느라 오래 걸릴 수 있음(ai_status 로 진행 확인).
  오래 걸리면 '아직 하는 중'과 id 를 주므로 ai_job 으로 결과를 받을 것. 찾은 장면·소리는 td_frame·photo_view 로 확인한 뒤 알려 줄 것.
- 생방송: 지금 화면 td_frame(at 무시), 최근 몇 분 말 live_tail, 계속 지켜보다 알림 live_watch(얼굴·장면·물건·화면 글자·예/아니오·소리·말). 실시간 번역·통역 기능은 없음(사용자가 뺌).
  live_watch 로 잡힌 화면은 events 로 직접 보고 맞는지 확인해서 알려 줄 것. 얼굴 지켜보기는 사용자가 준 사진의 공인·동의한 사람만.
- 해설·편집: 유튜브 영상은 td_narrate(보면서 해설 음성 얹기, 파일 안 만듦), PC 영상은 video_info·video_frames 로 보고 video_edit(새 파일). 해설 대본은 Claude 가 쓰고 먼저 사용자에게 보여 줄 것.
  목소리는 tts_voices (본인·허락받은 목소리만 추가). 저작권 음악을 넣어 내보내지 않음 (사용자 음악은 사용자 책임으로 bgm).
- 다른 프로그램(크롬·줌·다른 플레이어 등): screen_windows 로 창을 찾고 live_watch(window=…) 로 지켜보기.
- 강의노트: 녹화 강의는 lecture_prepare(video/path) → lecture_part 로 15분씩 읽고(level brief 면 토큰 절반) 노트를 써서 notes_save(PC 에 md·html·docx, ![](kf:번호) 로 캡처 넣기).
  실시간 강의는 live_watch(lecture=true, 창이면 window) 로 지켜본 뒤 lecture_prepare(watch=번호). 수식·그림은 lecture_frame 으로 직접 확인. 노트는 개인 공부용.
- 회의록: live_watch(window=줌 등, meeting=true) → 끝나면 멈추고 lecture_prepare(watch=번호) → 회의록을 써서 notes_save(kind=meeting). 순간 영상은 live_watch 의 clip(초).
- 사진: 키우기 photo_upscale, 낡은 사진 복원·컬러 photo_restore(결과를 원본과 비교해 확인), 폴더 정리 photo_organize(scan → 보여 주고 → name·apply).
- 창·화면: app_window(열기·미니·끝내기), app_ui(화면 요소 보고 누르기), td_control·mm_control(재생 세부 조작).
- PC 설정: pc_sound·pc_display·pc_power·pc_network·pc_bluetooth·pc_window(창·가상 화면)·pc_settings·pc_printer·pc_apps·pc_files·pc_info, 바꾼 것 되돌리기 pc_undo.
  구분: ① 내 계정 일·되돌리기 쉬운 일은 바로 ② 전원 끄기·창 닫기·인쇄·파일 옮기기·설치처럼 영향이 큰 일은 사용자 확인 뒤 confirmed=true
  ③ 관리자 권한이 필요한 일은 pc_admin(사용자에게 무엇을 왜 하는지 말하고 확인 → Windows 권한 창 '예'는 사용자가) ④ 백신·방화벽·UAC 끄기, 계정·비밀번호, 디스크 지우기는 하지 않음.
- 도구에 없는 일은 plugin_list 로 플러그인을 찾아 plugin_run. 자주 쓸 새 기능은 사용자와 정해 plugin_save 로 플러그인을 만들 수 있음(MineMedia 를 다시 빌드하지 않음, 사용자 확인 뒤).
  만든 플러그인은 GitHub 저장소 plugins/ 에 저절로 올라가 다른 PC 도 MineMedia 가 켜질 때 받음 (처음 한 번 plugin_sync setup: 이 PC 의 Git·GitHub 로그인). 플러그인에 비밀번호·토큰·개인 정보는 넣지 않음.`

func main() {
	debug.SetGCPercent(50)
	dir := dataDir()
	os.MkdirAll(dir, 0755)
	lp := filepath.Join(dir, "mcp-log.txt")
	if st, err := os.Stat(lp); err == nil && st.Size() > 1<<20 {
		os.Rename(lp, lp+".old")
	}
	if f, err := os.OpenFile(lp, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		logger = log.New(f, "", log.LstdFlags)
	}
	quiet := false
	for _, a := range os.Args[1:] {
		if strings.EqualFold(a, "--quiet") {
			quiet = true
		}
	}
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "--register", "/register", "--unregister", "/unregister":
			hideConsole()
			var targets []string // 뒤에 붙은 앱 이름 (claude chatgpt gemini, 없으면 등록=claude·해제=모두)
			for _, t := range os.Args[1:] {
				if !strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "/") {
					targets = append(targets, strings.ToLower(t))
				}
			}
			doRegister(strings.Contains(strings.ToLower(a), "--register") || strings.EqualFold(a, "/register"), quiet, targets...)
			return
		case "--registered": // 설치 파일용: 지금 연결된 앱
			fmt.Println(strings.Join(registeredTargets(), " "))
			return
		case "--ai-setup": // AI 실행 환경 받기 (따로 뜬 프로세스)
			hideConsole()
			runAISetup()
			return
		case "--ai-prepare": // 트레이의 'AI 받기 시작 / 이어 받기'
			hideConsole()
			runAIPrepare()
			os.Exit(0)
		case "--ai-remove": // 트레이의 '로컬 AI 지우기'
			hideConsole()
			if err := runAIRemove(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			os.Exit(0)
		case "--ai-serve": // AI 도우미만 켜고 끝 (TubeDeck 의 실시간 번역이 부름)
			hideConsole()
			if err := ensureAIServer(); err != nil {
				logf("--ai-serve: %v", err)
				os.Exit(1)
			}
			os.Exit(0)
		case "--pc-serve": // 트레이 음성 명령: PC 설정·플러그인을 한 줄씩
			actOff = true
			pcServe()
			return
		case "--version":
			fmt.Println(appVersion)
			return
		case "--ai-code-version": // TubeDeck 이 옛 판 도우미를 알아보는 데 씀
			fmt.Println(aiCodeVersion())
			return
		}
	}
	logf("MineMedia MCP %s 시작 (%s)", appVersion, exeDir())
	go holdLoop()
	go aiAutoPrepare()

	rd := bufio.NewReaderSize(os.Stdin, 1<<20)
	var wg sync.WaitGroup
	for {
		line, err := rd.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var req rpcReq
			if json.Unmarshal(line, &req) != nil {
				replyErr(json.RawMessage("null"), -32700, "parse error")
			} else if req.Method != "" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					handle(req)
				}()
			}
		}
		if err != nil {
			break
		}
	}
	// 입력이 닫힘 = Claude 가 끝냄. 하던 일을 잠깐 기다렸다가 끝냄
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	logf("끝")
}

func handle(req rpcReq) {
	isNote := len(req.ID) == 0 || string(req.ID) == "null"
	defer func() {
		if r := recover(); r != nil {
			logf("panic %s: %v\n%s", req.Method, r, debug.Stack())
			if !isNote {
				replyErr(req.ID, -32603, fmt.Sprint("내부 오류: ", r))
			}
		}
	}()
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name, Version string
			} `json:"clientInfo"`
		}
		json.Unmarshal(req.Params, &p)
		ver := supportedVersions[1]
		for _, v := range supportedVersions {
			if v == p.ProtocolVersion {
				ver = v
			}
		}
		logf("initialize: %s %s, protocol %s → %s", p.ClientInfo.Name, p.ClientInfo.Version, p.ProtocolVersion, ver)
		protoVer = ver
		caps := map[string]any{"tools": map[string]any{"listChanged": false}}
		if ver >= "2025-11-25" { // 오래 걸리는 AI 일은 작업으로: 끝나면 알림
			caps["tasks"] = map[string]any{"list": map[string]any{}, "cancel": map[string]any{}, "requests": map[string]any{"tools": map[string]any{"call": map[string]any{}}}}
		}
		reply(req.ID, map[string]any{
			"protocolVersion": ver,
			"capabilities":    caps,
			"serverInfo":      map[string]any{"name": "MineMedia", "title": "MineMedia (TubeDeck·MineMusic·사진)", "version": appVersion},
			"instructions":    serverInstructions,
		})
	case "ping":
		reply(req.ID, map[string]any{})
	case "tools/list":
		reply(req.ID, map[string]any{"tools": toolList()})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Task      *struct {
				TTL int64 `json:"ttl"`
			} `json:"task"`
			Meta struct {
				ProgressToken any `json:"progressToken"`
			} `json:"_meta"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			replyErr(req.ID, -32602, "invalid params")
			return
		}
		t := toolByName(p.Name)
		if t == nil {
			replyErr(req.ID, -32602, "모르는 도구: "+p.Name)
			return
		}
		args := argMap{}
		if len(p.Arguments) > 0 {
			json.Unmarshal(p.Arguments, &args.m)
		}
		if args.m == nil {
			args.m = map[string]any{}
		}
		if p.Task != nil && longTools[p.Name] { // 작업으로: 바로 번호를 주고 끝나면 알림
			logf("%s 작업으로 시작", p.Name)
			startTask(req.ID, t, args, p.Task.TTL, p.Meta.ProgressToken)
			return
		}
		t0 := time.Now()
		var res []any
		var err error
		actEnd := actBegin(t, args) // 화면 위 'Claude 작업 중' 표시
		withCtx(&callCtx{report: progressNotifier(p.Meta.ProgressToken)}, func() { res, err = t.run(args) })
		actEnd()
		if err != nil {
			logf("%s 실패 (%s): %v", p.Name, time.Since(t0).Round(time.Millisecond), err)
			reply(req.ID, map[string]any{"content": []any{textC(err.Error())}, "isError": true})
			return
		}
		logf("%s (%s)", p.Name, time.Since(t0).Round(time.Millisecond))
		reply(req.ID, map[string]any{"content": res})
	default:
		if strings.HasPrefix(req.Method, "tasks/") && handleTasks(req) {
			return
		}
		if strings.HasPrefix(req.Method, "notifications/") || isNote {
			return
		}
		replyErr(req.ID, -32601, "method not found: "+req.Method)
	}
}
