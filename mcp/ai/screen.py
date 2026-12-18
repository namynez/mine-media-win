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
            out.append({"hwnd": hv, "title": title, "pid": pid.value, "process": proc_name(pid.value), "w": w, "h": hh, "minimized": mini})
        except Exception as e:
            log("창 목록 오류", e)
        return True
    u.EnumWindows(PROC(cb), 0)
    return out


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

    def __init__(self, hwnd, pid, video=True, audio=True, fps=1.0, size=(1280, 720), ring=0):
        self.hwnd, self.pid, self.fps, self.size = hwnd, pid, fps, size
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
                while not self.stop_ev.wait(0.1 if self.ring_sec else 1.0 / self.fps):
                    a = np.zeros((360, 640, 3), dtype=np.uint8)
                    a[:, :, int(time.time()) % 3] = 200
                    if self.ring_sec:
                        self._push_ring(a)
                    self._put_frame(a)
            threading.Thread(target=fake, daemon=True).start()
            return
        from windows_capture import WindowsCapture
        kw = dict(cursor_capture=False, minimum_update_interval=int(1000 / (10 if self.ring_sec else max(0.2, self.fps))), window_hwnd=int(self.hwnd))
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
                with self.lock:
                    self.audio.append((time.time(), a))
                    self.audio_n += 1
                    while len(self.audio) > 1200:
                        self.audio.popleft()
            return
        try:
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
            x = np.frombuffer(b[: len(b) - len(b) % 8], dtype=np.float32).reshape(-1, 2).mean(1)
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


def make_feed(src, live, video=True, audio=True, fps=1.0, size=(1280, 720), ring=0):
    hp = parse_screen_src(src)
    if hp:
        return ScreenFeed(hp[0], hp[1], video, audio, fps, size, ring)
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
