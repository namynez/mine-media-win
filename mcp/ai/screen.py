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

class Ducker:
    def __init__(self, pid):
        self.pid, self.saved, self.on = pid, {}, False

    def set(self, on, level=0.3):
        if not IS_WIN or on == self.on:
            return
        self.on = on
        try:
            from pycaw.pycaw import AudioUtilities
            tree = proc_tree(self.pid)
            for s in AudioUtilities.GetAllSessions():
                if s.Process and s.Process.pid in tree:
                    v = s.SimpleAudioVolume
                    key = s.Process.pid
                    if on:
                        self.saved[key] = v.GetMasterVolume()
                        v.SetMasterVolume(max(0.0, min(1.0, self.saved[key] * level)), None)
                    elif key in self.saved:
                        v.SetMasterVolume(self.saved.pop(key), None)
        except Exception as e:
            log("소리 줄이기 실패", e)


# ---------------- 창 화면 + 그 프로그램 소리 → Feed 와 같은 모양 ----------------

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

class Overlay:
    def __init__(self, on_menu=None):
        self.q = queue.Queue()
        self.on_menu = on_menu or (lambda k: None)
        self.ok = threading.Event()
        self.err = ""
        self.anchor = None  # 따라다닐 창 hwnd
        self.moved = False
        self.big = 1.0
        threading.Thread(target=self._run, daemon=True).start()
        self.ok.wait(10)

    def _run(self):
        try:
            if IS_WIN:
                try:
                    ctypes.windll.shcore.SetProcessDpiAwareness(2)
                except Exception:
                    pass
            import tkinter as tk
            import tkinter.font as tkfont
        except Exception as e:
            self.err = "자막 창을 띄울 수 없습니다: %s" % e
            self.ok.set()
            return
        r = self.root = tk.Tk()
        r.title("MineMedia 자막")
        r.overrideredirect(True)
        r.attributes("-topmost", True)
        try:
            r.attributes("-alpha", 0.9)
        except Exception:
            pass
        r.configure(bg="#111")
        fam = "Malgun Gothic" if IS_WIN else "Noto Sans CJK KR"
        self.f_src = tkfont.Font(family=fam, size=12)
        self.f_txt = tkfont.Font(family=fam, size=22, weight="bold")
        self.l_src = tk.Label(r, text="", fg="#cfcfcf", bg="#111", font=self.f_src, justify="center")
        self.l_txt = tk.Label(r, text="", fg="#ffffff", bg="#111", font=self.f_txt, justify="center")
        self.l_src.pack(padx=16, pady=(6, 0))
        self.l_txt.pack(padx=16, pady=(0, 8))
        drag = {}

        def press(e):
            drag["x"], drag["y"] = e.x_root - r.winfo_x(), e.y_root - r.winfo_y()

        def move(e):
            r.geometry("+%d+%d" % (e.x_root - drag.get("x", 0), e.y_root - drag.get("y", 0)))
            self.moved = True
        m = tk.Menu(r, tearoff=0)
        for label, key in [("통역 음성 켜기/끄기", "voice"), ("원문 보기/숨기기", "original"), ("글자 크게", "bigger"), ("글자 작게", "smaller"),
                           ("창 아래로 되돌리기", "reset"), ("번역 끄기", "off")]:
            m.add_command(label=label, command=lambda k=key: self._menu(k))
        for w in (r, self.l_src, self.l_txt):
            w.bind("<Button-1>", press)
            w.bind("<B1-Motion>", move)
            w.bind("<Button-3>", lambda e: m.tk_popup(e.x_root, e.y_root))
        self.ok.set()
        r.after(100, self._tick)
        r.mainloop()
        # Tk 는 만든 스레드에서 지워야 함 (다른 스레드에서 지워지면 도우미가 통째로 죽음)
        self.root = self.l_src = self.l_txt = self.f_src = self.f_txt = None
        del r, m, w, drag
        import gc
        gc.collect()
        self.closed = True

    def _menu(self, k):
        if k == "bigger":
            self.big = min(2.5, self.big * 1.15)
        elif k == "smaller":
            self.big = max(0.5, self.big / 1.15)
        elif k == "reset":
            self.moved = False
        if k in ("bigger", "smaller"):
            self.f_txt.configure(size=int(22 * self.big))
            self.f_src.configure(size=int(12 * self.big))
        self.on_menu(k)

    def _place(self):
        r = self.root
        r.update_idletasks()
        w, h = r.winfo_reqwidth(), r.winfo_reqheight()
        if self.moved:
            return
        x0, y0, x1, y1 = 0, 0, r.winfo_screenwidth(), r.winfo_screenheight()
        if self.anchor and IS_WIN:
            rc = window_rect(self.anchor)
            if rc and not window_minimized(self.anchor):
                x0, y0, x1, y1 = rc
        r.geometry("+%d+%d" % (int((x0 + x1 - w) / 2), int(y1 - h - max(40, (y1 - y0) * 0.1))))

    def _tick(self):
        try:
            while True:
                kind, a, b = self.q.get_nowait()
                if kind == "quit":
                    self.root.destroy()
                    return
                if kind == "show":
                    wrap = int(self.root.winfo_screenwidth() * 0.6)
                    self.l_src.configure(text=a or "", wraplength=wrap)
                    self.l_txt.configure(text=b or "", wraplength=wrap)
                    if a:
                        self.l_src.pack(padx=16, pady=(6, 0), before=self.l_txt)
                    else:
                        self.l_src.pack_forget()
                    if b or a:
                        self.root.deiconify()
                    else:
                        self.root.withdraw()
        except queue.Empty:
            pass
        except Exception as e:
            log("자막 창 오류", e)
        if self.root is None:
            return
        try:
            if self.root.state() != "withdrawn":
                self._place()
                self.root.attributes("-topmost", True)
        except Exception:
            pass
        self.root.after(150, self._tick)

    def show(self, src, text):
        if not getattr(self, "closed", False):
            self.q.put(("show", src, text))

    def close(self):
        self.q.put(("quit", None, None))


# ---------------- 다른 창 실시간 번역·통역 ----------------

SCREEN = {"s": None}


class ScreenInterp(Interp):
    """그 프로그램 소리 → 받아 적기 → 번역 → 화면 위 자막 창 (+ 통역 음성, 그동안 그 프로그램 소리 줄임)"""

    def __init__(self, a, win):
        a = dict(a, mode="stream")
        super().__init__(a)
        self.win = win
        self.original = bool(a.get("original"))
        self.duck_on = a.get("duck", True) is not False
        self.feed = ScreenFeed(win["hwnd"], win["pid"], video=False, audio=True)
        self.ducker = Ducker(win["pid"])
        self.overlay = Overlay(self.menu)
        self.overlay.anchor = win["hwnd"]
        if self.overlay.err:
            self.err = self.overlay.err
        self.overlay.show("", "실시간 번역을 켰어요 · '%s' 의 소리를 듣는 중 (처음엔 모델을 올리느라 10~30초)" % win["title"][:40])
        self.shown = -1
        self.shown_at = time.time()
        self.playq = queue.Queue()
        threading.Thread(target=self.pump, daemon=True).start()
        threading.Thread(target=self.display, daemon=True).start()
        threading.Thread(target=self.speaker, daemon=True).start()

    def menu(self, k):
        if k == "voice":
            self.voice = not self.voice
            self.overlay.show("", "통역 음성 " + ("켬" if self.voice else "끔"))
        elif k == "original":
            self.original = not self.original
        elif k == "off":
            threading.Thread(target=screen_stop, daemon=True).start()

    def pump(self):
        n0 = 0
        while not self.stop_ev.wait(0.5):
            n0, a48 = self.feed.audio_from(n0)
            if len(a48):
                a16 = to16k(a48)
                with self.lock:
                    for t0, t1, a in self.seg.push(a16, time.time()):
                        self.q.put(("audio", t0, (t1, a), self.gen))
                self.latest_t = time.time()
            if self.feed.ended:
                self.overlay.show("", "창이 닫혀 번역을 끝냅니다")
                time.sleep(3)
                screen_stop()
                return
            if self.feed.err and not self.err:
                self.err = self.feed.err
            self.last_pull = time.time()  # 창 쪽이 묻지 않아도 끝나지 않게

    def display(self):
        while not self.stop_ev.wait(0.2):
            with self.lock:
                last = self.segs[-1] if self.segs else None
            if last and last["i"] != self.shown:
                self.shown, self.shown_at = last["i"], time.time()
                self.overlay.show(last["src"] if self.original and last["src"] != last["text"] else "", last["text"])
                if self.voice and last.get("audio"):
                    self.playq.put(os.path.join(TTS_DIR, last["audio"].split("f=", 1)[1]))
            elif last and time.time() - self.shown_at > max(6, (last["end"] - last["start"]) + 4):
                self.overlay.show("", "")
                self.shown_at = time.time() + 1e9

    def speaker(self):
        while not self.stop_ev.is_set():
            try:
                p = self.playq.get(timeout=0.5)
            except queue.Empty:
                if self.duck_on and self.playq.empty():
                    self.ducker.set(False)
                continue
            if self.playq.qsize() > 2:  # 너무 밀리면 오래된 것 건너뜀
                continue
            if self.duck_on:
                self.ducker.set(True)
            d = wav_dur(p)
            if IS_WIN:
                import winsound
                winsound.PlaySound(p, winsound.SND_FILENAME | winsound.SND_ASYNC | winsound.SND_NODEFAULT)
            t_end = time.time() + d
            while time.time() < t_end and not self.stop_ev.is_set():
                time.sleep(0.05)
        self.ducker.set(False)

    def stop(self):
        self.stop_ev.set()
        self.feed.close()
        self.ducker.set(False)
        if IS_WIN:
            try:
                import winsound
                winsound.PlaySound(None, 0)
            except Exception:
                pass
        self.overlay.close()


def screen_start(q, b):
    screen_stop()
    w = find_window(b.get("window"))
    if w["minimized"]:
        raise RuntimeError("'%s' 창이 최소화돼 있습니다. 창을 열어 두세요" % w["title"])
    s = ScreenInterp(b, w)
    SCREEN["s"] = s
    SESS[s.id] = s
    return 200, {"id": s.id, "window": {k: w[k] for k in ("title", "process", "hwnd", "pid")}, "voice": s.voice, "to": s.to, "error": s.err}


def screen_stop(q=None, b=None):
    s = SCREEN.pop("s", None)
    if s:
        SESS.pop(s.id, None)
        s.stop()
    return 200, {"on": False}


def screen_status(q):
    s = SCREEN.get("s")
    if not s:
        return 200, {"on": False}
    with s.lock:
        last = s.segs[-1] if s.segs else None
    return 200, {"on": True, "window": s.win["title"], "to": s.to, "voice": s.voice, "state": s.state, "error": s.err or s.feed.err,
                 "lines": len(s.segs), "last": last and {"src": last["src"], "text": last["text"]}}


def screen_windows(q):
    return 200, {"windows": list_windows()}


GET_ROUTES.update({"/screen/windows": screen_windows, "/screen/status": screen_status})
POST_ROUTES.update({"/screen/start": screen_start, "/screen/stop": screen_stop})
