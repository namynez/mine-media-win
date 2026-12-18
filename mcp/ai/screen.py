# MineMedia AI 도우미 — 다른 프로그램의 화면·소리 (server.py 이름 공간에서 실행됨)
#   창 목록 · 창 화면 잡기(Windows Graphics Capture: 가려져도 됨, 최소화하면 멈춤) · 그 프로그램 소리만 잡기(프로세스 루프백, Windows 10 2004+)
#   → 지켜보기(Watch)의 원본으로, 그리고 화면 위 자막 창(실시간 번역·통역)으로.
# 저작권 보호 영상(넷플릭스 등)은 화면이 까맣게 잡힐 수 있고, 우회하지 않음.

import ctypes

# ---------------- 창 목록 ----------------


def _u32():
    return ctypes.windll.user32


def proc_name(pid):
    try:
        import psutil
        return psutil.Process(pid).name()
    except Exception:
        return ""


def window_rect(hwnd):
    from ctypes import wintypes
    r = wintypes.RECT()
    if not _u32().GetWindowRect(wintypes.HWND(hwnd), ctypes.byref(r)):
        return None
    return r.left, r.top, r.right, r.bottom


def window_frame_rect(hwnd):
    """창의 보이는 테두리(그림자 뺀) 화면 좌표 — 창 화면 녹화(WGC) 그림과 같은 범위, 실제 픽셀"""
    from ctypes import wintypes
    r = wintypes.RECT()
    try:
        if ctypes.windll.dwmapi.DwmGetWindowAttribute(wintypes.HWND(hwnd), 9, ctypes.byref(r), ctypes.sizeof(r)) == 0:  # DWMWA_EXTENDED_FRAME_BOUNDS
            return r.left, r.top, r.right, r.bottom
    except Exception:
        pass
    return window_rect(hwnd)


def window_alive(hwnd):
    if not IS_WIN:
        return True
    return bool(_u32().IsWindow(ctypes.c_void_p(hwnd)))


def window_minimized(hwnd):
    return IS_WIN and bool(_u32().IsIconic(ctypes.c_void_p(hwnd)))


def list_windows():
    """보이는 프로그램 창들 [{hwnd, title, pid, process, w, h}] (앞에 있는 창부터)"""
    if FAKE and not IS_WIN:
        return [{"hwnd": 101, "title": "시험 창 - Chrome", "pid": os.getpid(), "process": "chrome.exe", "w": 1280, "h": 720, "minimized": False}]
    if not IS_WIN:
        return []
    from ctypes import wintypes
    u = _u32()
    out = []
    me = os.getpid()
    try:
        dwm = ctypes.windll.dwmapi
    except Exception:
        dwm = None
    PROC = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)

    def cb(h, _):
        try:
            if not u.IsWindowVisible(h):
                return True
            n = u.GetWindowTextLengthW(h)
            if n <= 0:
                return True
            if u.GetWindowLongW(h, -20) & 0x80:  # WS_EX_TOOLWINDOW
                return True
            if dwm:
                cl = ctypes.c_int(0)
                dwm.DwmGetWindowAttribute(h, 14, ctypes.byref(cl), ctypes.sizeof(cl))  # DWMWA_CLOAKED
                if cl.value:
                    return True
            buf = ctypes.create_unicode_buffer(n + 1)
            u.GetWindowTextW(h, buf, n + 1)
            title = buf.value.strip()
            pid = wintypes.DWORD()
            u.GetWindowThreadProcessId(h, ctypes.byref(pid))
            if pid.value == me or title in ("Program Manager", "MineMedia 자막"):
                return True
            hv = ctypes.cast(h, ctypes.c_void_p).value or 0
            r = window_rect(hv) or (0, 0, 0, 0)
            w, hh = r[2] - r[0], r[3] - r[1]
            mini = bool(u.IsIconic(h))
            if (w < 200 or hh < 120) and not mini:
                return True
            pv, pn = pid.value, proc_name(pid.value)
            if pn.lower() == "applicationframehost.exe":  # 스토어 앱: 창 주인은 틀(frame)이고 소리는 안쪽 앱이 냄
                pv2 = uwp_app_pid(hv, pv)
                if pv2:
                    pv, pn = pv2, proc_name(pv2)
            out.append({"hwnd": hv, "title": title, "pid": pv, "process": pn, "w": w, "h": hh, "minimized": mini})
        except Exception as e:
            log("창 목록 오류", e)
        return True
    u.EnumWindows(PROC(cb), 0)
    return out


def uwp_app_pid(hwnd, frame_pid):
    """스토어(UWP) 앱 창(ApplicationFrameHost) 안의 실제 앱 pid — 자식 창(Windows.UI.Core.CoreWindow) 중 pid 가 다른 것.
    (최소화돼 있으면 자식이 떨어져 있어 못 찾을 수 있음 → None)"""
    from ctypes import wintypes
    u = _u32()
    found = []
    PROC = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)

    def cb(h, _):
        pid = wintypes.DWORD()
        u.GetWindowThreadProcessId(h, ctypes.byref(pid))
        if pid.value and pid.value != frame_pid:
            cls = ctypes.create_unicode_buffer(128)
            u.GetClassNameW(h, cls, 128)
            found.append((cls.value == "Windows.UI.Core.CoreWindow", pid.value))
        return True
    try:
        u.EnumChildWindows(ctypes.c_void_p(hwnd), PROC(cb), 0)
    except Exception as e:
        log("스토어 앱 pid 못 찾음", repr(e))
    found.sort(reverse=True)
    return found[0][1] if found else None


def find_window(want):
    """창 고르기: hwnd 숫자 또는 제목·프로그램 이름 일부"""
    ws = list_windows()
    if not ws:
        raise RuntimeError("잡을 수 있는 창이 없습니다")
    s = str(want or "").strip()
    if s.isdigit():
        for w in ws:
            if w["hwnd"] == int(s):
                return w
        raise RuntimeError("그런 창이 없습니다 (hwnd %s)" % s)
    low = s.lower()
    hit = [w for w in ws if low in w["title"].lower()] or [w for w in ws if low and low in w["process"].lower()]
    if not hit:
        raise RuntimeError("'%s' 창을 찾지 못했습니다. 지금 창: %s" % (s, " | ".join(w["title"][:40] for w in ws[:15])))
    return hit[0]


def proc_tree(pid):
    try:
        import psutil
        p = psutil.Process(pid)
        return {pid} | {c.pid for c in p.children(recursive=True)}
    except Exception:
        return {pid}


# ---------------- 그 프로그램 소리만 줄이기 (통역 음성이 나오는 동안) ----------------

class ScreenFeed:
    """Feed 와 같은 쓰임새 (latest·audio_from·last_audio·ended·close). video: 창 화면, audio: 그 프로그램(과 자식) 소리"""

    def __init__(self, hwnd, pid, video=True, audio=True, fps=1.0, size=(1280, 720), ring=0, rec=None):
        self.hwnd, self.pid, self.fps, self.size = hwnd, pid, fps, size
        self.rec = ScreenRec(dict(rec, hwnd=hwnd)) if rec else None  # 창 화면·소리 녹화 (사용자가 켰을 때만)
        self.ring_sec = ring
        self.ring = collections.deque()  # 순간 영상용 (시각, JPEG) — ring 초 동안 초당 10장
        self._last_ring = 0.0
        self.lock = threading.Lock()
        self.stop_ev = threading.Event()
        self.frame, self.frame_n, self.frame_t = None, 0, 0.0
        self.audio = collections.deque()
        self.audio_n = 0
        self.ended, self.err = False, ""
        self.live = True
        self._cap_ctrl = self._tap = None
        self._last_conv = 0.0
        if video:
            self._start_video()
        if audio:
            threading.Thread(target=self._audio_run, daemon=True).start()
        threading.Thread(target=self._watchdog, daemon=True).start()

    def _put_frame(self, rgb):
        from PIL import Image
        w, h = self.size
        im = Image.fromarray(rgb)
        s = min(w / im.width, h / im.height)
        im = im.resize((max(1, int(im.width * s)), max(1, int(im.height * s))))
        canvas = Image.new("RGB", (w, h))
        canvas.paste(im, ((w - im.width) // 2, (h - im.height) // 2))
        self.inner = ((w - im.width) // 2, (h - im.height) // 2, im.width, im.height)  # 창 화면이 들어간 자리 (추적 표시를 창에 맞출 때)
        with self.lock:
            self.frame, self.frame_t = canvas, time.time()
            self.frame_n += 1

    def _push_ring(self, rgb):
        import io
        from PIL import Image
        im = Image.fromarray(rgb.copy() if not rgb.flags["C_CONTIGUOUS"] else rgb)
        if im.width > 1280:
            im = im.resize((1280, int(im.height * 1280 / im.width)))
        b = io.BytesIO()
        im.save(b, "JPEG", quality=80)
        now = time.time()
        with self.lock:
            self.ring.append((now, b.getvalue()))
            while self.ring and now - self.ring[0][0] > self.ring_sec:
                self.ring.popleft()

    def _start_video(self):
        if FAKE and not IS_WIN:
            def fake():
                import numpy as np
                while not self.stop_ev.wait(1.0 / self.rec.fps if self.rec else (0.1 if self.ring_sec else 1.0 / self.fps)):
                    a = np.zeros((360, 640, 3), dtype=np.uint8)
                    a[:, :, int(time.time()) % 3] = 200
                    a[100:140, (int(time.time() * 100) % 600):(int(time.time() * 100) % 600) + 40] = 255
                    if self.rec and not (os.environ.get("MINEMEDIA_FAKE_FREEZE") and time.time() - self.rec.created > float(os.environ["MINEMEDIA_FAKE_FREEZE"])):
                        self.rec.put(np.dstack([a[:, :, ::-1], np.full(a.shape[:2], 255, np.uint8)]))
                    if self.ring_sec:
                        self._push_ring(a)
                    self._put_frame(a)
            threading.Thread(target=fake, daemon=True).start()
            return
        from windows_capture import WindowsCapture
        rate = self.rec.fps if self.rec else (10 if self.ring_sec else max(0.2, self.fps))
        kw = dict(cursor_capture=False, minimum_update_interval=max(1, int(1000 / rate)), window_hwnd=int(self.hwnd))
        try:
            cap = WindowsCapture(draw_border=False, **kw)
        except Exception:
            cap = WindowsCapture(**kw)

        @cap.event
        def on_frame_arrived(frame, control):
            if self.stop_ev.is_set():
                control.stop()
                return
            now = time.time()
            try:
                if self.rec:
                    self.rec.put(frame.frame_buffer)
                if self.ring_sec and now - self._last_ring >= 0.095:
                    self._last_ring = now
                    self._push_ring(frame.frame_buffer[:, :, 2::-1])
                if now - self._last_conv < 1.0 / self.fps * 0.9:
                    return
                self._last_conv = now
                buf = frame.frame_buffer  # BGRA
                self._put_frame(buf[:, :, 2::-1].copy())
            except Exception as e:
                self.err = "화면: %s" % e

        @cap.event
        def on_closed():
            if not self.stop_ev.is_set():
                self.ended = True
        self._cap_ctrl = cap.start_free_threaded()

    def _audio_run(self):
        import numpy as np
        if FAKE and not IS_WIN:
            while not self.stop_ev.wait(0.25):
                t = np.arange(12000) / 48000.0
                a = (0.2 * np.sin(2 * np.pi * 300 * t) * (int(time.time() / 1.7) % 2)).astype(np.float32)
                if self.rec:
                    self.rec.audio(np.stack([a, a], 1))
                with self.lock:
                    self.audio.append((time.time(), a))
                    self.audio_n += 1
                    while len(self.audio) > 1200:
                        self.audio.popleft()
            return
        try:
            if proc_name(self.pid).lower() == "applicationframehost.exe":  # 스토어 앱: 안쪽 앱의 소리를 잡음
                for _ in range(20):
                    p2 = uwp_app_pid(self.hwnd, self.pid)
                    if p2:
                        log("스토어 앱 소리:", proc_name(p2))
                        self.pid = p2
                        break
                    if self.stop_ev.wait(0.5):
                        return
            from proctap import ProcessAudioCapture
            self._tap = ProcessAudioCapture(self.pid)
            self._tap.start()
        except Exception as e:
            self.err = "소리를 잡지 못했습니다 (Windows 10 2004 이상 필요): %s" % e
            log("proctap", repr(e))
            return
        pend = np.zeros(0, dtype=np.float32)
        while not self.stop_ev.is_set():
            try:
                b = self._tap.read(timeout=1.0)
            except queue.Empty:
                continue
            except Exception as e:
                self.err = "소리: %s" % e
                time.sleep(1)
                continue
            if not b:
                continue
            x2 = np.frombuffer(b[: len(b) - len(b) % 8], dtype=np.float32).reshape(-1, 2)
            if self.rec:
                self.rec.audio(x2)
            x = x2.mean(1)
            pend = np.concatenate([pend, x])
            while len(pend) >= 12000:
                with self.lock:
                    self.audio.append((time.time(), pend[:12000].copy()))
                    self.audio_n += 1
                    while len(self.audio) > 1200:
                        self.audio.popleft()
                pend = pend[12000:]

    def _watchdog(self):
        while not self.stop_ev.wait(2):
            if not window_alive(self.hwnd):
                self.ended, self.err = True, "창이 닫혔습니다"
                return

    latest = Feed.latest
    audio_from = Feed.audio_from
    last_audio = Feed.last_audio

    def close(self):
        self.stop_ev.set()
        if self.rec:
            self.rec.close()
        try:
            if self._cap_ctrl:
                self._cap_ctrl.stop()
        except Exception:
            pass
        try:
            if self._tap:
                self._tap.stop()
                self._tap.close()
        except Exception:
            pass


def screen_src(want):
    """'screen:hwnd=…' 원본 문자열 만들기 (지켜보기 src 로 씀)"""
    w = find_window(want)
    return "screen:hwnd=%d:pid=%d" % (w["hwnd"], w["pid"]), w


def parse_screen_src(src):
    m = re.match(r"screen:hwnd=(\d+):pid=(\d+)", src or "")
    if not m:
        return None
    return int(m.group(1)), int(m.group(2))


_orig_feed = Feed


def make_feed(src, live, video=True, audio=True, fps=1.0, size=(1280, 720), ring=0, rec=None):
    hp = parse_screen_src(src)
    if hp:
        return ScreenFeed(hp[0], hp[1], video, audio, fps, size, ring, rec)
    if rec:
        raise RuntimeError("녹화는 다른 프로그램 창(window)을 지켜볼 때만 됩니다")
    return _orig_feed(src, live, video=video, audio=audio, fps=fps, size=size)


# ---------------- 화면 위 자막 창 (tkinter, 항상 위, 끌어서 옮김, 오른쪽 클릭 메뉴) ----------------

BROWSERS = ("chrome.exe", "msedge.exe", "brave.exe", "whale.exe", "opera.exe", "firefox.exe", "vivaldi.exe")
URL_RE = re.compile(r"^(https?://)?([\w-]+\.)+[a-z]{2,}(:\d+)?(/\S*)?$", re.I)


def browser_url(hwnd, budget=1.5):
    """브라우저 창 주소창의 주소 (UI 자동화로 읽음, 웹 페이지 안은 뒤지지 않음). 못 읽으면 None"""
    if FAKE and not IS_WIN:
        return "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
    if not IS_WIN:
        return None
    try:
        import uiautomation as auto
    except Exception:
        return None
    t0 = time.time()
    with auto.UIAutomationInitializerInThread():
        top = auto.ControlFromHandle(int(hwnd))
        if not top:
            return None
        q = [top]
        while q and time.time() - t0 < budget:
            c = q.pop(0)
            try:
                tn = c.ControlTypeName
                if tn == "EditControl":
                    v = (c.GetValuePattern().Value or "").strip()
                    if v and " " not in v and URL_RE.match(v):
                        return v if v.lower().startswith("http") else "https://" + v
                if tn == "DocumentControl":  # 웹 페이지 내용은 건너뜀
                    continue
                q.extend(c.GetChildren())
            except Exception:
                continue
    return None


def screen_windows(q):
    ws = list_windows()
    for w in ws:
        if w.get("process", "").lower() in BROWSERS and not w.get("minimized"):
            try:
                u = browser_url(w["hwnd"])
                if u:
                    w["url"] = u
            except Exception as e:
                log("주소 못 읽음", w.get("title"), repr(e))
    return 200, {"windows": ws}


GET_ROUTES.update({"/screen/windows": screen_windows})


# ---------------- 창 화면·소리 녹화 (지켜보기 record_video) ----------------
# 일정한 빠르기(fps)로 가장 최근 화면을 ffmpeg 에 넣어 벽시계와 맞춤 (화면이 안 바뀌어도 같은 장면을 반복해 넣음).
# 소리는 그 프로그램 소리만 (48kHz 2채널), 빈 시간은 무음으로 채워 화면과 맞춤. 끝나면 합치고 배속을 되돌림(rec_finish).
# 복사 방지 영상은 윈도우가 까맣게 줌 — 우회하지 않음.

def heat_bbox(heat, n, lo=0.08, hi=0.85):
    """칸마다 바뀐 횟수 → 늘 바뀌던 가장 큰 덩어리의 네모 (칸 좌표) — 너무 작거나 거의 전체면 None"""
    import numpy as np
    import cv2
    m = (heat >= max(3, n * 0.08)).astype(np.uint8)
    m = cv2.morphologyEx(m, cv2.MORPH_CLOSE, np.ones((5, 5), np.uint8))
    k, lab, st, _ = cv2.connectedComponentsWithStats(m, 8)
    if k <= 1:
        return None
    i = 1 + int(np.argmax(st[1:, cv2.CC_STAT_AREA]))
    x, y, w, h = [int(v) for v in st[i, :4]]
    fw, fh = m.shape[1], m.shape[0]
    if w * h < fw * fh * lo or w * h > fw * fh * hi:
        return None
    return x, y, w, h


def detect_video_rect(hwnd, secs=2.0):
    """창에서 영상이 나오는 자리 찾기 (화면 좌표 [x0,y0,x1,y1]): 잠깐 화면을 받아 늘 바뀌는 네모 → 없으면 브라우저의 video 요소(UI 자동화)"""
    import numpy as np
    import cv2
    st = {"heat": None, "prev": None, "n": 0, "wh": None, "last": 0.0}
    done = threading.Event()

    def feed(buf):
        now = time.time()
        if now - st["last"] < 0.06:
            return
        st["last"] = now
        h, w = buf.shape[:2]
        st["wh"] = (w, h)
        g = cv2.cvtColor(cv2.resize(buf, (160, 90), interpolation=cv2.INTER_AREA), cv2.COLOR_BGRA2GRAY)
        if st["prev"] is not None:
            d = cv2.absdiff(g, st["prev"]) > 10
            if d.mean() > 0.005:
                st["heat"] = d.astype(np.uint32) if st["heat"] is None else st["heat"] + d
                st["n"] += 1
        st["prev"] = g
    how = ""
    if FAKE and not IS_WIN:
        for i in range(30):
            f = np.full((720, 1280, 4), 50, np.uint8)
            f[60:420, 80:720, :3] = np.random.randint(0, 255, (360, 640, 3), np.uint8)
            feed(f)
            st["last"] = 0
    else:
        from windows_capture import WindowsCapture
        kw = dict(cursor_capture=False, minimum_update_interval=50, window_hwnd=int(hwnd))
        try:
            cap = WindowsCapture(draw_border=False, **kw)
        except Exception:
            cap = WindowsCapture(**kw)

        @cap.event
        def on_frame_arrived(frame, control):
            if done.is_set():
                control.stop()
                return
            try:
                feed(frame.frame_buffer)
            except Exception as e:
                log("영상 자리 찾기", repr(e))

        @cap.event
        def on_closed():
            done.set()
        ctl = cap.start_free_threaded()
        done.wait(secs)
        done.set()
        try:
            ctl.stop()
        except Exception:
            pass
    rect = None
    if st["heat"] is not None and st["n"] >= 6 and st["wh"]:
        bb = heat_bbox(st["heat"], st["n"], lo=0.03, hi=0.97)
        if bb:
            w, h = st["wh"]
            L, T, R, B = window_frame_rect(hwnd) if IS_WIN else (0, 0, w, h)
            kx, ky = (R - L) / 160.0, (B - T) / 90.0
            x, y, bw, bh = bb
            rect, how = [int(L + x * kx), int(T + y * ky), int(L + (x + bw) * kx), int(T + (y + bh) * ky)], "움직임"
    if rect is None and IS_WIN:
        try:
            rect = _uia_video_rect(hwnd)
            how = "브라우저 영상 요소" if rect else ""
        except Exception as e:
            log("영상 요소 찾기", repr(e))
    return rect, how


def _uia_video_rect(hwnd, budget=1.5):
    import uiautomation as auto
    with auto.UIAutomationInitializerInThread():
        top = auto.ControlFromHandle(int(hwnd))
        if not top:
            return None
        t0, q, best = time.time(), [top], None
        while q and time.time() - t0 < budget:
            c = q.pop(0)
            try:
                lt = (c.LocalizedControlType or "").lower()
                cls = (c.ClassName or "").lower()
                if lt in ("video", "동영상", "비디오") or "html5-video" in cls or cls == "video-stream":
                    r = c.BoundingRectangle
                    if r.width() > 160 and r.height() > 90 and (best is None or r.width() * r.height() > best[2] * best[3]):
                        best = (r.left, r.top, r.width(), r.height())
                q.extend(c.GetChildren())
            except Exception:
                continue
        if best:
            return [best[0], best[1], best[0] + best[2], best[1] + best[3]]
    return None


def screen_detect_video(q):
    w = find_window(q.get("hwnd") or q.get("window"))
    rect, how = detect_video_rect(w["hwnd"], float(q.get("secs") or 2.0))
    return 200, {"rect": rect, "how": how, "window": w["title"]}


GET_ROUTES.update({"/screen/detect_video": screen_detect_video})


class ScreenRec:
    def __init__(self, o):
        self.dir = o["dir"]
        os.makedirs(self.dir, exist_ok=True)
        self.fps = max(5.0, min(60.0, float(o.get("fps") or 30)))
        self.maxw = int(o.get("width") or 1920)
        self.vpath = os.path.join(self.dir, "_화면.mp4")
        self.apath = os.path.join(self.dir, "_소리.wav")
        self.lock, self.alock = threading.Lock(), threading.Lock()
        self.latest, self.size = None, None
        self.t0, self.frames, self.proc, self.err = None, 0, None, ""
        self.closed = False
        self.done = threading.Event()
        self.wav, self.asamp = None, 0
        self.hwnd = o.get("hwnd")
        # 재생을 기다렸다가 시작: 그 프로그램 소리가 나거나 화면이 영상처럼 계속 바뀌면 그때부터 담음
        self.armed = bool(o.get("wait_play"))
        self._mprev, self._mhits = None, []
        # 재생에 맞춰: 일시정지(소리·움직임이 4초 넘게 없음)하면 녹화도 쉼, 다시 재생하면 이어 붙임. end_after 초 넘게 멈춰 있으면 끝(저장)
        self.follow = bool(o.get("follow_play"))
        self.end_after = float(o.get("end_after") or 0)
        self.paused, self.pause_t, self.pauses, self.t0_orig, self.ended = False, 0.0, [], None, False
        self.cuts = []  # 잘라 낼 구간 (파일 안의 초)
        self.last_motion = 0.0
        # 영상 부분만 남기기: 녹화하는 동안 작은 칸마다 바뀐 횟수를 세어, 끝날 때 늘 바뀌던 네모만 잘라 냄
        self.autocrop = bool(o.get("crop_auto"))
        # 사용자가 고른 영역(화면 좌표 [x0,y0,x1,y1]) → 처음 장면에서 창 안 좌표로 바꿔 그 부분만 담음 (자동 자르기 대신)
        self.region_screen = o.get("region_screen")
        self.region, self._rbase = None, None
        if self.region_screen:
            self.autocrop = False
        self._heat, self._hprev, self._hn, self._hlast = None, None, 0, 0.0
        self._lastwh, self._scale, self.resized = None, None, False
        self.region_lost = False
        self.last_put, self.last_loud = time.time(), 0.0
        self.created = time.time()
        threading.Thread(target=self._writer, daemon=True).start()

    def trigger(self, why):
        if self.armed:
            self.armed = False
            log("녹화 시작 신호:", why)

    def active_at(self):
        return max(self.last_loud, self.last_motion)

    def tick(self):
        """일시정지·끝 판단 (writer 가 자주 부름)"""
        if not self.t0 or self.closed:
            return
        now = time.time()
        idle = now - self.active_at()
        if self.follow and not self.paused and idle > 4:
            self.paused, self.pause_t = True, now
            self._cut_idle()
            log("녹화 쉼 (재생이 멈춘 듯)")
        elif self.paused and idle < 0.5:
            d = now - self.pause_t
            self.pauses.append((self.pause_t, now))
            self.paused = False
            with self.alock:
                self.t0 += d  # 쉰 시간만큼 뒤로 → 화면·소리가 이어 붙음
            log("녹화 이어 감 (%.0f초 쉼)" % d)
        if self.end_after and idle > self.end_after and not self.ended:
            self.ended = True
            if not self.paused:
                self._cut_idle()
            log("녹화 끝 (재생이 %.0f초 넘게 멈춤)" % idle)

    def crop_rect(self):
        """늘 바뀌던 가장 큰 네모 (녹화 화면 좌표, 짝수) — 창 전체에 가까우면 None"""
        import numpy as np
        import cv2
        if not self.autocrop or self._heat is None or self._hn < 15 or not self.size:
            return None
        if self.resized:  # 녹화 중에 창 크기가 바뀌면 영상 자리가 움직여 잘못 자를 수 있음 → 창 전체
            log("창 크기가 바뀌어 영상 부분만 남기기를 하지 않음")
            return None
        bb = heat_bbox(self._heat, self._hn)
        if not bb:
            return None
        x, y, w, h = bb
        fw, fh = self._heat.shape[1], self._heat.shape[0]
        W, H = self.size
        sx, sy = W / float(fw), H / float(fh)
        x0, y0 = max(0, int((x - 0.5) * sx)), max(0, int((y - 0.5) * sy))
        x1, y1 = min(W, int((x + w + 0.5) * sx)), min(H, int((y + h + 0.5) * sy))
        cw, ch = (x1 - x0) // 2 * 2, (y1 - y0) // 2 * 2
        if cw < 160 or ch < 90:
            return None
        return x0 // 2 * 2, y0 // 2 * 2, cw, ch

    def _cut_idle(self):
        """멈춘 걸 알아채기까지 이미 써 버린 멈춘 화면(약 4초)을 끝날 때 잘라 내도록 적어 둠 (파일 안의 초)"""
        a = max(0.0, self.active_at() - self.t0 + 0.5)
        b = self.frames / self.fps
        if b - a > 0.3:
            self.cuts.append((a, b))

    def rec_time(self, wall):
        """벽시계 → 녹화 파일 안의 시각 (쉰 시간을 뺌)"""
        if not self.t0_orig:
            return 0.0
        t = wall - self.t0_orig
        for a, b in self.pauses + ([(self.pause_t, time.time())] if self.paused else []):
            if b <= wall:
                t -= b - a
            elif a < wall:
                t -= wall - a
        return max(0.0, t)

    def _motion(self, fr):
        """작게 줄여 앞 장면과 비교 — 화면의 넓은 부분이 1초에 6번 넘게 바뀌면 재생 중"""
        import numpy as np
        import cv2
        g = cv2.cvtColor(cv2.resize(fr, (64, 36), interpolation=cv2.INTER_AREA), cv2.COLOR_BGRA2GRAY)
        if self._mprev is not None:
            ch = float((cv2.absdiff(g, self._mprev) > 12).mean())
            now = time.time()
            if ch > 0.03:
                self._mhits = [x for x in self._mhits if now - x < 1.0] + [now]
                if len(self._mhits) >= 3:
                    self.last_motion = now
                if len(self._mhits) >= 6:
                    self.trigger("화면이 계속 바뀜")
        self._mprev = g

    def warn(self):
        """녹화 화면이 멈췄는지: 최소화됐거나, 소리는 나는데 화면이 오래 안 바뀜(완전히 가려져 브라우저가 안 그림 등)"""
        if self.closed or not self.t0 or self.paused:
            return ""
        if self.hwnd and window_minimized(self.hwnd):
            return "창이 최소화돼 화면이 멈춤 — 창을 다시 띄워 주세요"
        now = time.time()
        if now - self.last_put > 6 and now - self.last_loud < 3:
            return "소리는 나는데 화면이 안 바뀜 — 창이 완전히 가려졌으면 조금이라도 보이게 해 주세요"
        return ""

    def put(self, bgra):
        import numpy as np
        import cv2
        self.last_put = time.time()
        h, w = bgra.shape[:2]
        if self.region_screen and self._rbase is None:
            self._rbase = (w, h)
            fr_ = window_frame_rect(self.hwnd) if (self.hwnd and IS_WIN) else (0, 0, w, h)
            if fr_:
                L, T, R, B = fr_
                kx, ky = w / float(max(1, R - L)), h / float(max(1, B - T))
                x0, y0, x1, y1 = [float(v) for v in self.region_screen]
                rx0, ry0 = max(0, int((x0 - L) * kx)), max(0, int((y0 - T) * ky))
                rx1, ry1 = min(w, int((x1 - L) * kx)), min(h, int((y1 - T) * ky))
                if rx1 - rx0 >= 64 and ry1 - ry0 >= 36:
                    self.region = (rx0, ry0, (rx1 - rx0) // 2 * 2, (ry1 - ry0) // 2 * 2)
                    log("고른 영역만 녹화: %dx%d+%d+%d (창 %dx%d)" % (self.region[2], self.region[3], rx0, ry0, w, h))
                else:
                    log("고른 영역이 창 밖이거나 너무 작아 창 전체를 녹화")
        if self.region:
            if (w, h) != self._rbase:  # 창 크기가 바뀌면 영역이 어긋남 → 창 전체로
                self.region, self.resized = None, True
                self.region_lost = True
                log("창 크기가 바뀌어 고른 영역 대신 창 전체를 녹화")
            else:
                x, y, rw, rh = self.region
                bgra = bgra[y:y + rh, x:x + rw]
                h, w = rh, rw
        if self.size is None:
            s = min(1.0, self.maxw / float(w))
            self.size = (max(2, int(w * s) // 2 * 2), max(2, int(h * s) // 2 * 2))
        W, H = self.size
        if (w, h) != (W, H):
            sw = W / float(w)
            if self.t0 and (self._lastwh is not None and (w, h) != self._lastwh) and abs(sw - (self._scale or sw)) > 0.02:
                self.resized = True  # 녹화 중에 창 크기가 바뀜
            self._lastwh = (w, h)
            s2 = min(W / float(w), H / float(h))  # 비율을 지켜 줄이고 남는 곳은 검게 (늘이거나 자르지 않음)
            nw, nh = max(2, int(w * s2)), max(2, int(h * s2))
            fr = np.zeros((H, W, 4), np.uint8)
            x0, y0 = (W - nw) // 2, (H - nh) // 2
            fr[y0:y0 + nh, x0:x0 + nw] = cv2.resize(bgra, (nw, nh), interpolation=cv2.INTER_AREA)
            if self._scale is None:
                self._scale = sw
        else:
            if self.t0 and self._lastwh is not None and (w, h) != self._lastwh:
                self.resized = True
            self._lastwh = (w, h)
            fr = np.array(bgra, copy=True, order="C")
        if self.armed or self.follow or self.end_after:
            self._motion(fr)
        if self.autocrop and self.t0 and not self.paused and time.time() - self._hlast > 0.2:
            self._hlast = time.time()
            g = cv2.cvtColor(cv2.resize(fr, (160, 90), interpolation=cv2.INTER_AREA), cv2.COLOR_BGRA2GRAY)
            if self._hprev is not None:
                d = cv2.absdiff(g, self._hprev) > 10
                if d.mean() > 0.01:
                    self._heat = d.astype(np.uint32) if self._heat is None else self._heat + d
                    self._hn += 1
            self._hprev = g
        with self.lock:
            self.latest = fr

    def _open(self, enc):
        W, H = self.size
        cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-f", "rawvideo", "-pix_fmt", "bgra", "-s", "%dx%d" % (W, H),
               "-framerate", "%g" % self.fps, "-i", "-"] + enc + PLAY_SAFE + [self.vpath]
        self._elog = open(os.path.join(self.dir, "_ffmpeg.log"), "ab")
        return subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=self._elog, creationflags=NOWIN)

    def _writer(self):
        try:
            while not self.closed and (self.latest is None or self.armed):
                time.sleep(0.02)
            if self.latest is None or self.armed:
                return
            enc = video_encoder()
            self.proc = self._open(enc)
            self.t0 = self.t0_orig = time.time()
            self.last_loud = max(self.last_loud, self.t0)
            while True:
                self.tick()
                if self.paused:
                    if self.closed:
                        break
                    time.sleep(0.05)
                    continue
                due = int((time.time() - self.t0) * self.fps) + 1
                with self.lock:
                    fr = self.latest
                try:
                    while self.frames < due:
                        self.proc.stdin.write(fr.data)
                        self.frames += 1
                except Exception as e:
                    if self.frames < self.fps * 3 and "nvenc" in " ".join(enc):  # 그래픽카드 인코더가 안 되면 x264 로 다시
                        log("녹화 NVENC 실패 → x264", repr(e))
                        enc = ["-c:v", "libx264", "-preset", "veryfast", "-crf", "21"]
                        self.proc = self._open(enc)
                        self.t0, self.frames = time.time(), 0
                        with self.alock:
                            self.asamp = 0
                            if self.wav:
                                self.wav.close()
                                self.wav = None
                        continue
                    self.err = "녹화 화면 저장 오류: %s" % e
                    log("녹화 오류", repr(e))
                    break
                if self.closed:
                    break
                time.sleep(max(0.002, self.t0 + self.frames / self.fps - time.time()))
        finally:
            try:
                if self.proc:
                    self.proc.stdin.close()
                    self.proc.wait(timeout=180)
            except Exception as e:
                log("녹화 마무리", repr(e))
            self.done.set()

    def audio(self, x2):
        import numpy as np
        loud = len(x2) and float(np.abs(x2).mean()) > 0.004
        if loud:
            self.last_loud = time.time()
            if self.armed:
                self.trigger("소리가 남")
        if self.t0 is None or self.closed or self.paused:
            return
        import soundfile as sf
        with self.alock:
            if self.wav is None:
                self.wav = sf.SoundFile(self.apath, "w", samplerate=48000, channels=2, subtype="PCM_16")
            end = time.time()
            want = int((end - len(x2) / 48000.0 - self.t0) * 48000)
            if want - self.asamp > 2400:  # 소리가 끊겼던 시간은 무음으로
                self.wav.write(np.zeros((want - self.asamp, 2), dtype=np.float32))
                self.asamp = want
            elif want < 0:
                x2 = x2[-want:]
            if len(x2):
                self.wav.write(np.clip(x2, -1, 1))
                self.asamp += len(x2)

    def seconds(self):
        return self.frames / self.fps if self.t0 else 0.0

    def close(self):
        self.closed = True
        self.done.wait(240)
        with self.alock:
            if self.wav:
                self.wav.close()
                self.wav = None


def _atempo(t):
    out = []
    while t < 0.5:
        out.append("atempo=0.5")
        t /= 0.5
    while t > 2.0:
        out.append("atempo=2.0")
        t /= 2.0
    out.append("atempo=%.5f" % t)
    return ",".join(out)


def rec_finish(rec, out, segs):
    """녹화 조각 → 결과 mp4. segs: [(녹화 시작부터 초, 그때 배속)] — 배속을 1 로 되돌림"""
    if rec and rec.armed:
        raise RuntimeError("영상 재생이 시작되지 않아 녹화하지 않았습니다")
    if not rec or not rec.frames or not os.path.exists(rec.vpath):
        raise RuntimeError(rec.err if rec and rec.err else "녹화된 화면이 없습니다 (창이 최소화돼 있었거나 복사 방지 영상)")
    dur = rec.frames / rec.fps
    has_a = os.path.exists(rec.apath) and os.path.getsize(rec.apath) > 1000
    segs = [(max(0.0, s), float(sp)) for s, sp in segs if s < dur] or [(0.0, 1.0)]
    segs = [x for i, x in enumerate(segs) if i == len(segs) - 1 or segs[i + 1][0] > x[0]]
    if segs[0][0] > 0:
        segs.insert(0, (0.0, 1.0))
    os.makedirs(os.path.dirname(out), exist_ok=True)
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", rec.vpath]
    if has_a:
        cmd += ["-i", rec.apath]
    enc_i = 0
    crop = rec.crop_rect() if hasattr(rec, "crop_rect") else None
    if crop:
        log("영상 부분만 남김: %dx%d+%d+%d (창 %dx%d)" % (crop[2], crop[3], crop[0], crop[1], rec.size[0], rec.size[1]))
    cf = "crop=%d:%d:%d:%d," % (crop[2], crop[3], crop[0], crop[1]) if crop else ""
    cuts = sorted(getattr(rec, "cuts", []))
    if all(abs(sp - 1) < 1e-3 for _, sp in segs) and not crop and not cuts:
        cmd += ["-map", "0:v"] + (["-map", "1:a", "-c:a", "aac", "-b:a", "192k"] if has_a else []) + ["-c:v", "copy", "-movflags", "+faststart", out]
    else:
        pieces = []  # (시작, 끝, 배속) — 배속 구간을 잘라 낼 구간으로 나눔
        for i, (s0, sp) in enumerate(segs):
            e0 = segs[i + 1][0] if i + 1 < len(segs) else dur + 1
            cur = s0
            for a, b in cuts:
                if b <= cur or a >= e0:
                    continue
                if a > cur:
                    pieces.append((cur, a, sp))
                cur = max(cur, b)
            if e0 - cur > 0.05:
                pieces.append((cur, e0, sp))
        if not pieces:
            raise RuntimeError("녹화된 영상 부분이 없습니다 (재생이 거의 안 됨)")
        segs = pieces
        fc, ins = [], ""
        for i, (s, e, sp) in enumerate(segs):
            fc.append("[0:v]%strim=start=%.3f:end=%.3f,setpts=(PTS-STARTPTS)*%.5f[v%d]" % (cf, s, e, sp, i))
            ins += "[v%d]" % i
            if has_a:
                fc.append("[1:a]atrim=start=%.3f:end=%.3f,asetpts=PTS-STARTPTS,%s[a%d]" % (s, e, _atempo(1.0 / sp), i))
                ins += "[a%d]" % i
        fc.append("%sconcat=n=%d:v=1:a=%d[v]%s" % (ins, len(segs), 1 if has_a else 0, "[a]" if has_a else ""))
        cmd += ["-filter_complex", ";".join(fc), "-map", "[v]"] + (["-map", "[a]", "-c:a", "aac", "-b:a", "192k"] if has_a else [])
        enc_i = len(cmd)
        cmd += video_encoder() + ["-r", "30"] + PLAY_SAFE + ["-movflags", "+faststart", out]
    p = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", errors="ignore", timeout=6 * 3600, creationflags=NOWIN)
    if p.returncode != 0 and enc_i and "nvenc" in " ".join(cmd):
        n = len(video_encoder())
        cmd = cmd[:enc_i] + X264_ENC + cmd[enc_i + n:]
        p = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", errors="ignore", timeout=6 * 3600, creationflags=NOWIN)
    if p.returncode != 0:
        raise RuntimeError("녹화 파일 만들기 실패: " + p.stderr[-400:])
    for f in (rec.vpath, rec.apath, os.path.join(rec.dir, "_ffmpeg.log")):
        try:
            os.remove(f)
        except Exception:
            pass
    try:
        os.rmdir(rec.dir)
    except Exception:
        pass
    return out


def watch_brief():
    """트레이에 보일 지켜보기 목록"""
    out = []
    for w in list(globals().get("WATCHES", {}).values()):
        if not w.stop_ev.is_set() or w.state == "녹화 파일 마무리 중":
            out.append({"name": w.name, "state": w.state, "events": len(w.events), "seconds": round(time.time() - w.started)})
    return out


def rec_list():
    out = []
    for w in list(globals().get("WATCHES", {}).values()):
        r = getattr(getattr(w, "feed", None), "rec", None)
        if r and not w.stop_ev.is_set() and r.t0:
            out.append({"id": w.id, "name": w.name, "seconds": round(r.seconds(), 1), "warn": r.warn(), "paused": r.paused})
        elif r and not w.stop_ev.is_set() and r.armed:
            out.append({"id": w.id, "name": w.name, "seconds": 0, "warn": "", "waiting": True})
    return out


# ---------------- 브라우저 창의 영상 플레이어 다루기 (그 자리로 옮기기·재생·멈춤·하이라이트 이어 틀기) ----------------
# UI 자동화로 페이지의 재생 위치 막대(slider)와 재생 단추를 찾음. 사이트마다 달라서 되는 만큼 (결과에 쓴 방법을 적음).

PLAY_RE = re.compile(r"(^|\W)(재생|play)(\W|$)", re.I)
PAUSE_RE = re.compile(r"(일시\s*정지|일시중지|정지|pause)", re.I)
SEEK_RE = re.compile(r"(seek|progress|time|탐색|진행|재생 위치|타임라인|timeline|position)", re.I)
FAKE_PLAYER = {"pos": 0.0, "playing": False}


def _activate(hwnd):
    u = _u32()
    if u.IsIconic(ctypes.c_void_p(hwnd)):
        u.ShowWindow(ctypes.c_void_p(hwnd), 9)
    u.SetForegroundWindow(ctypes.c_void_p(hwnd))


def _player_scan(hwnd, budget=4.0):
    import uiautomation as auto
    top = auto.ControlFromHandle(int(hwnd))
    sliders, buttons = [], []
    if not top:
        return sliders, buttons
    t0 = time.time()
    q = [top]
    while q and time.time() - t0 < budget:
        c = q.pop(0)
        try:
            tn = c.ControlTypeName
            if tn == "SliderControl":
                r = c.BoundingRectangle
                if r.width() > 80:
                    sliders.append((c, r))
            elif tn == "ButtonControl":
                nm = c.Name or ""
                if PLAY_RE.search(nm) or PAUSE_RE.search(nm):
                    buttons.append(c)
            q.extend(c.GetChildren())
        except Exception:
            continue
    return sliders, buttons


def _pick_slider(sliders):
    if not sliders:
        return None
    named = [x for x in sliders if SEEK_RE.search(x[0].Name or "")]
    return max(named or sliders, key=lambda x: x[1].width())


def _hover(hwnd):
    import uiautomation as auto
    r = window_rect(hwnd)
    if r:
        auto.MoveTo((r[0] + r[2]) // 2, (r[1] + r[3]) // 2 + 40, moveSpeed=0)
        time.sleep(0.4)
        auto.MoveTo((r[0] + r[2]) // 2, r[3] - 90, moveSpeed=0)
        time.sleep(0.3)


def player_seek(hwnd, sec, duration=None):
    if FAKE and not IS_WIN:
        FAKE_PLAYER["pos"] = float(sec)
        return {"ok": True, "method": "fake", "now": sec}
    import uiautomation as auto
    with auto.UIAutomationInitializerInThread():
        _activate(hwnd)
        _hover(hwnd)
        sl = _pick_slider(_player_scan(hwnd)[0])
        if not sl:
            return {"ok": False, "error": "이 페이지에서 재생 위치 막대를 찾지 못했습니다 (전체 화면이면 풀어 주세요)"}
        c, r = sl
        try:
            rv = c.GetRangeValuePattern()
            mn, mx = float(rv.Minimum), float(rv.Maximum)
        except Exception:
            rv, mn, mx = None, 0.0, 0.0
        if mx <= mn:
            if not duration:
                return {"ok": False, "error": "막대의 길이를 알 수 없습니다. duration(영상 길이 초)을 주세요"}
            frac = max(0.0, min(1.0, sec / float(duration)))
            val = None
        else:
            percent = duration and mx <= 100.5 and abs(mx - float(duration)) > max(5.0, float(duration) * 0.05)
            val = mn + (mx - mn) * sec / float(duration) if percent else max(mn, min(mx, float(sec)))
            frac = (val - mn) / (mx - mn)
            if rv and not rv.IsReadOnly:
                try:
                    rv.SetValue(val)
                    time.sleep(0.5)
                    now = float(c.GetRangeValuePattern().Value)
                    if abs(now - val) <= max(2.0, (mx - mn) * 0.01):
                        return {"ok": True, "method": "range", "now": now, "max": mx}
                except Exception as e:
                    log("막대 값 바꾸기 실패", repr(e))
        x = int(r.left + frac * r.width())
        y = int((r.top + r.bottom) / 2)
        auto.Click(x, y, waitTime=0.3)
        out = {"ok": True, "method": "click", "x": x, "y": y}
        try:
            out["now"] = float(c.GetRangeValuePattern().Value)
            out["max"] = mx
        except Exception:
            pass
        return out


def player_play(hwnd, play=True):
    if FAKE and not IS_WIN:
        FAKE_PLAYER["playing"] = play
        return {"ok": True, "method": "fake"}
    import uiautomation as auto
    with auto.UIAutomationInitializerInThread():
        _activate(hwnd)
        _hover(hwnd)
        btns = _player_scan(hwnd)[1]
        pb = [b for b in btns if PLAY_RE.search(b.Name or "") and not PAUSE_RE.search(b.Name or "")]
        ub = [b for b in btns if PAUSE_RE.search(b.Name or "")]
        if play and ub and not pb:
            return {"ok": True, "method": "already", "note": "이미 재생 중"}
        if not play and pb and not ub:
            return {"ok": True, "method": "already", "note": "이미 멈춤"}
        b = (pb if play else ub)
        if b:
            try:
                b[0].GetInvokePattern().Invoke()
            except Exception:
                b[0].Click(waitTime=0.2)
            return {"ok": True, "method": "button", "button": b[0].Name}
        r = window_rect(hwnd)
        auto.Click((r[0] + r[2]) // 2, (r[1] + r[3]) // 2, waitTime=0.2)  # 대부분의 플레이어는 화면을 누르면 재생/멈춤
        return {"ok": True, "method": "click-video", "note": "재생 단추를 못 찾아 영상 가운데를 눌렀습니다 (재생·멈춤이 반대로 됐을 수 있음)"}


class HighlightPlay:
    def __init__(self, hwnd, clips, duration=None):
        self.hwnd, self.clips, self.duration = hwnd, clips, duration
        self.i, self.state, self.log = -1, "준비", []
        self.stop_ev = threading.Event()
        threading.Thread(target=self.run, daemon=True).start()

    def run(self):
        try:
            for i, c in enumerate(self.clips):
                if self.stop_ev.is_set():
                    break
                self.i = i
                s, e = float(c["start"]), float(c["end"])
                self.state = "%d/%d %s" % (i + 1, len(self.clips), c.get("label") or "")
                r = player_seek(self.hwnd, s, self.duration)
                if not r.get("ok"):
                    self.state = "오류: " + r.get("error", "")
                    return
                if i == 0:
                    player_play(self.hwnd, True)
                self.log.append({"clip": i + 1, "seek": r})
                if self.stop_ev.wait(max(1.0, e - s)):
                    break
            player_play(self.hwnd, False)
            self.state = "끝" if not self.stop_ev.is_set() else "멈춤"
        except Exception as e:
            self.state = "오류: %s" % friendly(e)
            log("하이라이트 틀기 오류", repr(e), traceback.format_exc())


PLAYS = {}


def screen_player(q, b):
    w = find_window(b.get("window"))
    h = w["hwnd"]
    act = b.get("action") or "status"
    dur = float(b["duration"]) if b.get("duration") else None
    if act == "seek":
        return 200, dict(player_seek(h, float(b["sec"]), dur), window=w["title"])
    if act in ("play", "pause"):
        return 200, dict(player_play(h, act == "play"), window=w["title"])
    if act == "highlights":
        old = PLAYS.get(h)
        if old:
            old.stop_ev.set()
        clips = [c for c in (b.get("clips") or []) if float(c["end"]) > float(c["start"])]
        if not clips:
            raise RuntimeError("clips 가 비었습니다 ([{start, end, label}] 초)")
        PLAYS[h] = HighlightPlay(h, clips, dur)
        return 200, {"started": len(clips), "seconds": round(sum(float(c["end"]) - float(c["start"]) for c in clips)), "window": w["title"]}
    p = PLAYS.get(h)
    if act == "stop":
        if p:
            p.stop_ev.set()
        return 200, {"stopped": bool(p)}
    return 200, {"window": w["title"], "highlights": {"state": p.state, "clip": p.i + 1, "of": len(p.clips), "log": p.log[-3:]} if p else None,
                 "fake": FAKE_PLAYER if (FAKE and not IS_WIN) else None}


POST_ROUTES.update({"/screen/player": screen_player})
