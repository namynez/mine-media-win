package com.octopusy.tubedeck;

import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;
import android.os.Handler;
import android.util.Log;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;

import org.json.JSONArray;
import org.json.JSONObject;
import org.mozilla.geckoview.AllowOrDeny;
import org.mozilla.geckoview.GeckoResult;
import org.mozilla.geckoview.GeckoSession;
import org.mozilla.geckoview.GeckoSessionSettings;
import org.mozilla.geckoview.GeckoView;
import org.mozilla.geckoview.WebExtension;

import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

/**
 * 퍼가기 막힌 영상의 유튜브 화면 — Firefox 엔진 판 (YwOverlay.java 의 WebView 판과 같은 일).
 * 앱 화면 위 영상 칸 자리에 www.youtube.com 영상 화면(데스크톱)을 겹침. 조작은 web/ywpage.js(내장 확장이 넣음), 통로는 내장 확장의 yt.js.
 * 웹 화면 → TDAndroid.yw([...]) → handle · 유튜브 화면 → yt.js → state → 웹 화면의 __ywState / __ywCmd
 */
final class GkYw {
    private static final String TAG = "TDYw";
    private final MainActivity act;
    private final FrameLayout root;
    private final View host;
    private final Consumer<String> hostJs;
    private final Handler ui;
    private final FrameLayout clip;
    private GeckoView view;
    private GeckoSession session;
    private WebExtension.Port port;
    private String id = "";
    private boolean ready;
    private final List<JSONObject> pending = new ArrayList<>();
    private JSONArray lastPos;

    GkYw(MainActivity act, FrameLayout root, View host, Consumer<String> hostJs, Handler ui) {
        this.act = act; this.root = root; this.host = host; this.hostJs = hostJs; this.ui = ui;
        clip = new FrameLayout(act);
        clip.setBackgroundColor(Color.BLACK);
        clip.setClipChildren(true);
        clip.setVisibility(View.INVISIBLE);
        root.addView(clip, new FrameLayout.LayoutParams(1, 1));
    }

    void handle(String json) {
        try {
            JSONArray a = new JSONArray(json);
            switch (a.optString(0)) {
                case "open": open(a.optString(1), a.optInt(2)); break;
                case "close": close(); break;
                case "pos": place(a); break;
                case "play": run("play", null); break;
                case "pause": run("pause", null); break;
                case "seek": run("seek", a.optDouble(1)); break;
                case "rate": run("rate", a.optDouble(1)); break;
                case "vol": run("vol", new JSONArray().put(a.optDouble(1)).put(a.optBoolean(2))); break;
                case "full": run("full", a.optBoolean(1)); break;
            }
        } catch (Exception ignored) { }
    }

    private void make() {
        GeckoView v = new GeckoView(act);
        try { v.setViewBackend(GeckoView.BACKEND_TEXTURE_VIEW); } catch (Throwable ignored) { } // 앱 화면(Firefox 엔진) 위에 겹쳐 보이게
        GeckoSession s = new GeckoSession(new GeckoSessionSettings.Builder()
                .usePrivateMode(false).useTrackingProtection(false)
                // 데스크톱 www.youtube.com 화면 (PC 창과 같게, 12-28: 모바일 m.youtube.com 은 Firefox 엔진에서도 재생 0.2초 뒤 유튜브 스스로 pauseVideo — PC 크롬 엔진에서도 그랬음)
                .userAgentMode(GeckoSessionSettings.USER_AGENT_MODE_DESKTOP)
                .viewportMode(GeckoSessionSettings.VIEWPORT_MODE_MOBILE) // 화면 폭 그대로 (넓게 그린 뒤 줄이면 여는 동안 크기가 바뀌어 보임)
                .suspendMediaWhenInactive(false)
                .build());
        s.setNavigationDelegate(new GeckoSession.NavigationDelegate() {
            @Override
            public GeckoResult<AllowOrDeny> onLoadRequest(GeckoSession g, LoadRequest r) {
                Uri u = Uri.parse(r.uri);
                String h = u.getHost() == null ? "" : u.getHost(), sc = u.getScheme() == null ? "" : u.getScheme();
                String vid = MainActivity.youtubeId(r.uri);
                if (vid != null && !vid.equals(id) && (h.endsWith("youtube.com") || h.equals("youtu.be"))) { act.openInApp(vid); return GeckoResult.deny(); } // 다른 영상은 TubeDeck 에서
                if (!sc.startsWith("http") || h.endsWith("youtube.com") || h.endsWith("google.com") || h.endsWith("gstatic.com") || h.endsWith("googlevideo.com")) return GeckoResult.allow();
                ui.post(() -> { try { act.startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) { } });
                return GeckoResult.deny();
            }
            @Override
            public GeckoResult<GeckoSession> onNewSession(GeckoSession g, String uri) { // 새 창: 유튜브 영상이면 TubeDeck 에서
                String vid = MainActivity.youtubeId(uri);
                if (vid != null) act.openInApp(vid);
                return null;
            }
        });
        s.setContentDelegate(new GeckoSession.ContentDelegate() {
            @Override public void onCrash(GeckoSession g) { restart(g); }
            @Override public void onKill(GeckoSession g) { restart(g); }
            // 오래 걸리는 스크립트를 멈추지 않음 (멈추면 유튜브 플레이어가 고장 날 수 있음)
            @Override public GeckoResult<org.mozilla.geckoview.SlowScriptResponse> onSlowScript(GeckoSession g, String file) {
                Log.w("TDGk", "느린 스크립트 (계속): " + file);
                return GeckoResult.fromValue(org.mozilla.geckoview.SlowScriptResponse.CONTINUE);
            }
        });
        s.setPermissionDelegate(Gk.permissions());
        s.open(Gk.runtime(act));
        v.setSession(s);
        s.setActive(true);
        Gk.whenExt(ext -> { if (session == s) s.getWebExtensionController().setMessageDelegate(ext, messages, "td"); });
        clip.addView(v, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        view = v;
        session = s;
    }

    private void restart(GeckoSession g) {
        ui.post(() -> {
            if (g != session) return;
            Log.w(TAG, "유튜브 화면 프로세스 끝남 → 다시");
            String old = id;
            destroy();
            if (!old.isEmpty()) open(old, 0);
        });
    }

    private final WebExtension.MessageDelegate messages = new WebExtension.MessageDelegate() {
        @Override
        public void onConnect(WebExtension.Port p) {
            ui.post(() -> {
                port = p;
                alive = false; // 새 페이지: 다시 준비(ok)될 때까지
                p.setDelegate(new WebExtension.PortDelegate() {
                    @Override public void onPortMessage(Object m, WebExtension.Port pp) {
                        if (m instanceof JSONObject && "yw".equals(((JSONObject) m).optString("t"))) { String j = ((JSONObject) m).optString("j"); ui.post(() -> state(j)); }
                    }
                    @Override public void onDisconnect(WebExtension.Port pp) { ui.post(() -> { if (port == pp) port = null; }); }
                });
            });
        }
    };

    private void open(String vid, int t) {
        if (vid == null || vid.length() != 11) return;
        if (view == null) { make(); if (lastPos != null) place(lastPos); }
        if (vid.equals(id)) return;
        id = vid;
        ready = false;
        pending.clear();
        openAt = System.currentTimeMillis(); okLogged = false; playLogged = false;
        final String u = "https://www.youtube.com/watch?v=" + vid + (t > 3 ? "&t=" + t + "s" : "");
        reveal(false); // 유튜브 화면이 준비될 때까지(ok) 검게
        if (alive && port != null) { // 떠 있는 유튜브 화면에서 영상만 바꿈 (12-28 사용자: 부드럽게)
            Log.i(TAG, "열기 " + vid + " (떠 있는 화면에서 바꿈)");
            try { port.postMessage(new JSONObject().put("t", "ywc").put("c", "load").put("a", new JSONArray().put(vid).put(t))); return; }
            catch (Exception e) { Log.w(TAG, "바꾸기: " + e); }
        }
        Log.i(TAG, "열기 " + vid + " (페이지 새로)");
        alive = false;
        final GeckoSession s = session;
        if (Gk.extFailed()) s.loadUri(u); else Gk.whenExt(e -> { if (session == s) s.loadUri(u); }); // 조작 스크립트(확장)가 붙은 뒤에
    }

    private boolean alive; // 유튜브 화면(ywpage.js)이 떠 있어 영상만 바꿀 수 있음
    private long openAt;
    private boolean okLogged, playLogged;

    /** 미리 만들어 둠 (첫 영상도 엔진 화면을 만드는 시간 없이) */
    void warm() { if (view == null) { make(); if (lastPos != null) place(lastPos); } }

    /** 영상을 닫음: 유튜브 화면은 버리지 않고 멈춰 둠 → 다음 영상은 이 화면에서 바로 */
    void close() {
        id = "";
        ready = false;
        pending.clear();
        clip.setVisibility(View.INVISIBLE);
        if (alive && port != null) {
            try { port.postMessage(new JSONObject().put("t", "ywc").put("c", "pause")); } catch (Exception ignored) { }
            return;
        }
        if (session != null) session.loadUri("about:blank");
    }

    /** 앱 화면이 없어질 때·화면 프로세스가 죽었을 때: 버림 */
    void destroy() {
        id = "";
        ready = false;
        alive = false;
        pending.clear();
        port = null;
        clip.setVisibility(View.INVISIBLE);
        if (view != null) {
            GeckoView v = view;
            GeckoSession s = session;
            view = null;
            session = null;
            try { v.releaseSession(); } catch (Throwable ignored) { }
            clip.removeView(v);
            try { if (s != null) s.close(); } catch (Throwable ignored) { } // 소리가 남지 않게 버림 (다음에 새로)
        }
    }

    // 웹 화면의 CSS 자리 → 화면 픽셀 (YwOverlay 와 같은 계산), 위쪽 고정 막대 밑으로 잘라 냄
    private void place(JSONArray a) {
        lastPos = a;
        double x = a.optDouble(1), y = a.optDouble(2), w = a.optDouble(3), h = a.optDouble(4);
        boolean vis = a.optBoolean(5);
        double top = a.optDouble(6, 0), vh = a.optDouble(7, 0), vw = a.optDouble(8, 0);
        if (vw <= 0) vw = host.getWidth() / act.getResources().getDisplayMetrics().density;
        float sc = host.getWidth() / (float) Math.max(1, vw);
        double y0 = Math.max(y, top), y1 = Math.min(y + h, vh > 0 ? vh : host.getHeight() / sc);
        if (!vis || y1 - y0 < 20 || w < 20 || view == null) { clip.setVisibility(View.INVISIBLE); return; }
        int ox = host.getLeft() - root.getPaddingLeft(), oy = host.getTop() - root.getPaddingTop();
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) clip.getLayoutParams();
        int L = ox + Math.round((float) x * sc), T = oy + Math.round((float) y0 * sc);
        int W = Math.max(1, Math.round((float) w * sc)), H = Math.max(1, Math.round((float) (y1 - y0) * sc));
        if (lp.leftMargin != L || lp.topMargin != T || lp.width != W || lp.height != H) {
            lp.leftMargin = L; lp.topMargin = T; lp.width = W; lp.height = H;
            clip.setLayoutParams(lp);
        }
        FrameLayout.LayoutParams wl = (FrameLayout.LayoutParams) view.getLayoutParams();
        int WH = Math.max(1, Math.round((float) h * sc));
        if (wl.width != W || wl.height != WH) { wl.width = W; wl.height = WH; view.setLayoutParams(wl); }
        view.setTranslationY(Math.round((float) (y - y0) * sc));
        clip.setVisibility(View.VISIBLE);
        clip.bringToFront();
    }

    private final Runnable revealLate = () -> reveal(true);
    private void reveal(boolean on) {
        if (view == null) return;
        ui.removeCallbacks(revealLate);
        if (on) view.animate().alpha(1f).setDuration(150).start();
        else { view.animate().cancel(); view.setAlpha(0f); ui.postDelayed(revealLate, 5000); }
    }

    private void run(String c, Object arg) {
        try {
            JSONObject m = new JSONObject().put("t", "ywc").put("c", c);
            if (arg != null) m.put("a", arg);
            if (view == null || !ready || port == null) { pending.add(m); return; }
            port.postMessage(m);
        } catch (Exception e) { Log.w(TAG, "명령: " + e); }
    }

    private void state(String json) {
        try {
            JSONObject o = new JSONObject(json);
            String c = o.optString("cmd", "");
            if (c.equals("kick")) { if (port != null) port.postMessage(new JSONObject().put("t", "ywc").put("c", "kick")); return; }
            if (c.equals("fs") || c.equals("x") || c.equals("rot")) { hostJs.accept("window.__ywCmd&&window.__ywCmd('" + c + "')"); return; }
            if (o.optBoolean("ok") && !ready && view != null) {
                ready = true;
                alive = true;
                if (!okLogged) { okLogged = true; Log.i(TAG, "준비 " + (System.currentTimeMillis() - openAt) + "ms"); }
                ui.postDelayed(() -> reveal(true), 250);
                List<JSONObject> p = new ArrayList<>(pending);
                pending.clear();
                for (JSONObject m : p) { if (port != null) port.postMessage(m); }
            }
            if (!playLogged && o.has("p") && !o.optBoolean("p", true)) { playLogged = true; Log.i(TAG, "재생 시작 " + (System.currentTimeMillis() - openAt) + "ms"); }
            // 유튜브 화면이 보낸 글은 다시 만든 JSON 으로만 넘김 (그대로 넣으면 웹 화면에서 코드가 될 수 있음)
            hostJs.accept("window.__ywState&&window.__ywState(" + o.toString() + ")");
        } catch (Exception ignored) { }
    }
}
