package com.octopusy.tubedeck;

import android.annotation.SuppressLint;
import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;
import android.os.Handler;
import android.view.View;
import android.view.ViewGroup;
import android.util.Log;
import android.webkit.ConsoleMessage;
import android.webkit.JavascriptInterface;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * 퍼가기가 막힌 영상 (브라우저 모드, 아이폰 YwOverlay 와 같은 일): m.youtube.com 영상 페이지를 TubeDeck 플레이어 자리에 얹고
 * 영상만 보이게 (web/ywpage.js: 유튜브 조작은 숨기고 TubeDeck 모양 조작, 터치는 이 조작이 다 받음).
 * 웹 화면 → TDAndroid.yw(['open',id,t] · ['pos',x,y,w,h,vis,top,vh,vw] · ['close'] · ['play'] · ['pause'] · ['seek',t] · ['vol',v,m] · ['rate',r] · ['full',on])
 * 유튜브 화면 → TDYw.post(상태 JSON 또는 {cmd}) → 웹 화면의 __ywState / __ywCmd
 */
final class YwOverlay {
    private final MainActivity act;
    private final FrameLayout root;
    private final WebView host;
    private final Handler ui;
    private final FrameLayout clip;
    private WebView web;
    private String id = "";
    private boolean ready;
    private final List<String> pending = new ArrayList<>();
    private String pageJS; // web/ywpage.js (엔진에서 한 번)
    private JSONArray lastPos; // 마지막 자리 — 화면(WebView)을 만들기 전에 온 자리도 기억했다가 만든 뒤에 붙임

    YwOverlay(MainActivity act, FrameLayout root, WebView host, Handler ui) {
        this.act = act; this.root = root; this.host = host; this.ui = ui;
        clip = new FrameLayout(act);
        clip.setBackgroundColor(Color.BLACK);
        clip.setClipChildren(true);
        clip.setVisibility(View.INVISIBLE);
        root.addView(clip, new FrameLayout.LayoutParams(1, 1));
    }

    void handle(String json) {
        try {
            JSONArray a = new JSONArray(json);
            String cmd = a.optString(0);
            switch (cmd) {
                case "open": open(a.optString(1), a.optInt(2)); break;
                case "close": close(); break;
                case "pos": place(a); break;
                case "play": run("play", null); break;
                case "pause": run("pause", null); break;
                case "seek": run("seek", String.valueOf(a.optDouble(1))); break;
                case "rate": run("rate", String.valueOf(a.optDouble(1))); break;
                case "vol": run("vol", "[" + a.optDouble(1) + "," + a.optBoolean(2) + "]"); break;
                case "full": run("full", a.optBoolean(1) ? "true" : "false"); break;
            }
        } catch (Exception ignored) { }
    }

    @SuppressLint({"SetJavaScriptEnabled", "AddJavascriptInterface"})
    private WebView make() {
        WebView w = new WebView(act);
        w.setBackgroundColor(Color.BLACK);
        WebSettings s = w.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setSupportZoom(false);
        w.setVerticalScrollBarEnabled(false);
        w.setHorizontalScrollBarEnabled(false);
        w.addJavascriptInterface(new Bridge(), "TDYw");
        // 데스크톱 www.youtube.com 화면으로 (12-28: 모바일 m.youtube.com 은 재생 0.2초 뒤 유튜브 스스로 멈춤 — PC·Firefox 엔진 판도 같아서 데스크톱으로 바꿈)
        String ua = s.getUserAgentString();
        java.util.regex.Matcher cm = java.util.regex.Pattern.compile("Chrome/([0-9.]+)").matcher(ua == null ? "" : ua);
        s.setUserAgentString("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + (cm.find() ? cm.group(1) : "131.0.0.0") + " Safari/537.36");
        // 넓은 화면(980px)으로 그린 뒤 줄이면 여는 동안 크기가 바뀌어 보임 → 화면 폭 그대로 (플레이어는 ywpage.js 가 화면에 꽉)
        s.setUseWideViewPort(false);
        s.setLoadWithOverviewMode(false);
        // 유튜브 화면이 앱에 알리는 길: 아이폰과 같은 이름(webkit.messageHandlers.yw)으로
        String shim = "window.__ywTouch=1;if(!window.webkit||!window.webkit.messageHandlers||!window.webkit.messageHandlers.yw){window.webkit={messageHandlers:{yw:{postMessage:function(o){try{TDYw.post(JSON.stringify(o))}catch(e){}}}}};}";
        String js = shim + "\n;\n" + (pageJS == null ? "" : pageJS);
        if (AdBlock.supported()) AdBlock.attach(w, js);
        // 유튜브 화면의 진단 줄([TDYW] …)을 logcat 태그 TDYw 로 (재생이 멈추는 까닭 찾기)
        w.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onConsoleMessage(ConsoleMessage m) {
                String s = m.message();
                if (s != null && s.startsWith("[TDYW]")) { Log.i("TDYw", s); return true; }
                return false;
            }
        });
        w.setWebViewClient(new WebViewClient() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) { return AdBlock.intercept(r.getUrl().toString()); }

            @Override
            public void onPageStarted(WebView v, String url, android.graphics.Bitmap f) {
                if (v == web) alive = false; // 새 페이지: ywpage.js 가 다시 준비(ok)될 때까지 영상만 바꾸기는 안 됨
                if (!AdBlock.supported()) v.evaluateJavascript(js, null); // 시작 스크립트를 못 쓰는 오래된 WebView: 최선으로
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                String h = u.getHost() == null ? "" : u.getHost();
                String vid = MainActivity.youtubeId(u.toString());
                if (vid != null && !vid.equals(id) && (h.endsWith("youtube.com") || h.equals("youtu.be"))) { act.openInApp(vid); return true; } // 다른 영상은 TubeDeck 에서
                if (h.endsWith("youtube.com") || h.endsWith("google.com") || h.endsWith("gstatic.com") || h.endsWith("googlevideo.com")) return false;
                try { act.startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) { }
                return true;
            }

            @Override
            public boolean onRenderProcessGone(WebView v, android.webkit.RenderProcessGoneDetail d) {
                clip.removeView(v);
                v.destroy();
                if (web == v) { web = null; alive = false; String old = id; id = ""; if (!old.isEmpty()) ui.post(() -> open(old, 0)); }
                return true;
            }
        });
        clip.addView(w, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        return w;
    }

    private void open(String vid, int t) {
        if (vid == null || vid.length() != 11) return;
        if (pageJS == null) { // 처음 한 번: 엔진에서 조작 스크립트·광고 차단 규칙
            new Thread(() -> {
                String p = "";
                try { p = fetch("ywpage.js"); } catch (Exception ignored) { }
                AdBlock.load();
                final String pp = p;
                ui.post(() -> { pageJS = pp; open(vid, t); });
            }, "yw-open").start();
            return;
        }
        if (web == null) { web = make(); if (lastPos != null) place(lastPos); } // 12-28: 처음 열 때 자리가 먼저 와서 버려지면 화면이 계속 숨어 있었음 → 검은 화면, 유튜브는 숨은 화면이라 곧 멈춤
        if (vid.equals(id) && web.getUrl() != null) return;
        id = vid;
        ready = false;
        pending.clear();
        openAt = System.currentTimeMillis(); okLogged = false; playLogged = false;
        reveal(false); // 유튜브 화면이 준비될 때까지(ok) 검게 — 여는 동안 페이지가 바뀌는 모습이 보이지 않게
        if (alive) { // 12-28 사용자 "부드럽게 이어지는 것이 중요": 떠 있는 유튜브 화면에서 영상만 바꿈 (페이지·WebView 를 새로 만들지 않음)
            Log.i("TDYw", "열기 " + vid + " (떠 있는 화면에서 바꿈)");
            web.evaluateJavascript("window.__yw&&__yw.cmd('load',['" + vid + "'," + t + "])", null);
            return;
        }
        Log.i("TDYw", "열기 " + vid + " (페이지 새로)");
        web.loadUrl("https://www.youtube.com/watch?v=" + vid + (t > 3 ? "&t=" + t + "s" : ""));
    }

    private boolean alive; // 유튜브 화면(ywpage.js)이 떠 있어 영상만 바꿀 수 있음
    private long openAt;
    private boolean okLogged, playLogged;

    /** 미리 만들어 둠 (첫 영상도 WebView 를 만드는 시간 없이) */
    void warm() {
        if (web != null) return;
        if (pageJS == null) {
            new Thread(() -> {
                String p = "";
                try { p = fetch("ywpage.js"); } catch (Exception ignored) { }
                AdBlock.load();
                final String pp = p;
                ui.post(() -> { if (pageJS == null) pageJS = pp; warm(); });
            }, "yw-warm").start();
            return;
        }
        web = make();
        if (lastPos != null) place(lastPos);
        web.loadUrl("about:blank");
    }

    private static String fetch(String path) throws Exception {
        java.net.HttpURLConnection c = (java.net.HttpURLConnection) new java.net.URL(MainActivity.BASE + path).openConnection();
        c.setConnectTimeout(3000);
        c.setReadTimeout(5000);
        try (java.io.InputStream in = c.getInputStream()) {
            java.io.ByteArrayOutputStream o = new java.io.ByteArrayOutputStream();
            byte[] b = new byte[16384];
            int n;
            while ((n = in.read(b)) > 0) o.write(b, 0, n);
            return o.toString("UTF-8");
        } finally { c.disconnect(); }
    }

    void close() {
        id = "";
        ready = false;
        pending.clear();
        clip.setVisibility(View.INVISIBLE);
        if (web == null) return;
        if (alive) { // 버리지 않고 멈춰 둠 → 다음 영상은 이 화면에서 바로 (12-28 사용자: 메모리를 조금 더 써도 부드럽게)
            web.evaluateJavascript("try{window.__yw&&__yw.cmd('pause');document.querySelectorAll('video').forEach(function(v){v.pause()})}catch(e){}", null);
            return;
        }
        web.stopLoading();
        web.loadUrl("about:blank");
    }

    /** 앱 화면이 없어질 때: 버림 */
    void destroy() {
        close();
        if (web != null) { WebView w = web; web = null; alive = false; clip.removeView(w); w.stopLoading(); w.destroy(); }
    }

    // 웹 화면의 CSS 자리 → 화면 픽셀 (TvInline 과 같은 계산), 위쪽 고정 막대 밑으로 잘라 냄
    private void place(JSONArray a) {
        lastPos = a;
        double x = a.optDouble(1), y = a.optDouble(2), w = a.optDouble(3), h = a.optDouble(4);
        boolean vis = a.optBoolean(5);
        double top = a.optDouble(6, 0), vh = a.optDouble(7, 0), vw = a.optDouble(8, 0);
        if (vw <= 0) vw = host.getWidth() / act.getResources().getDisplayMetrics().density;
        float sc = host.getWidth() / (float) Math.max(1, vw);
        double y0 = Math.max(y, top), y1 = Math.min(y + h, vh > 0 ? vh : host.getHeight() / sc);
        if (!vis || y1 - y0 < 20 || w < 20 || web == null) { if (clip.getVisibility() == View.VISIBLE || web == null) Log.i("TDYw", "화면 숨김 vis=" + vis + " h=" + Math.round(y1 - y0) + " w=" + Math.round(w) + " web=" + (web != null)); clip.setVisibility(View.INVISIBLE); return; }
        int ox = host.getLeft() - root.getPaddingLeft(), oy = host.getTop() - root.getPaddingTop();
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) clip.getLayoutParams();
        int L = ox + Math.round((float) x * sc), T = oy + Math.round((float) y0 * sc);
        int W = Math.max(1, Math.round((float) w * sc)), H = Math.max(1, Math.round((float) (y1 - y0) * sc));
        if (lp.leftMargin != L || lp.topMargin != T || lp.width != W || lp.height != H) {
            lp.leftMargin = L; lp.topMargin = T; lp.width = W; lp.height = H;
            clip.setLayoutParams(lp);
        }
        FrameLayout.LayoutParams wl = (FrameLayout.LayoutParams) web.getLayoutParams();
        int WH = Math.max(1, Math.round((float) h * sc));
        if (wl.width != W || wl.height != WH) { wl.width = W; wl.height = WH; web.setLayoutParams(wl); }
        web.setTranslationY(Math.round((float) (y - y0) * sc));
        if (clip.getVisibility() != View.VISIBLE) Log.i("TDYw", "화면 보임 " + W + "x" + H);
        clip.setVisibility(View.VISIBLE);
        clip.bringToFront();
    }

    private final Runnable revealLate = () -> reveal(true);
    private void reveal(boolean on) {
        if (web == null) return;
        ui.removeCallbacks(revealLate);
        if (on) web.animate().alpha(1f).setDuration(150).start();
        else { web.animate().cancel(); web.setAlpha(0f); ui.postDelayed(revealLate, 5000); } // 안 되면 5초 뒤엔 그냥 보이게
    }

    private void run(String c, String arg) {
        Log.i("TDYw", "app→화면 " + c + (arg == null ? "" : " " + arg) + (web == null || !ready ? " (대기)" : ""));
        String js = "window.__yw&&__yw.cmd('" + c + "'" + (arg == null ? "" : "," + arg) + ")";
        if (web == null || !ready) { pending.add(js); return; }
        web.evaluateJavascript(js, null);
    }

    private void state(String json) {
        try {
            JSONObject o = new JSONObject(json);
            String c = o.optString("cmd", "");
            if (c.equals("kick")) { if (web != null) web.evaluateJavascript("window.__yw&&__yw.cmd('kick')", null); return; }
            if (c.equals("fs") || c.equals("x") || c.equals("rot")) { host.evaluateJavascript("window.__ywCmd&&window.__ywCmd('" + c + "')", null); return; }
            if (o.optBoolean("ok") && !ready && web != null) {
                ready = true;
                alive = true;
                if (!okLogged) { okLogged = true; Log.i("TDYw", "준비 " + (System.currentTimeMillis() - openAt) + "ms"); }
                ui.postDelayed(() -> reveal(true), 250);
                for (String p : pending) web.evaluateJavascript(p, null);
                pending.clear();
            }
            if (!playLogged && o.has("p") && !o.optBoolean("p", true)) { playLogged = true; Log.i("TDYw", "재생 시작 " + (System.currentTimeMillis() - openAt) + "ms"); }
            // 유튜브 화면이 보낸 글은 다시 만든 JSON 으로만 넘김 (그대로 넣으면 웹 화면에서 코드가 될 수 있음)
            host.evaluateJavascript("window.__ywState&&window.__ywState(" + o.toString() + ")", null);
        } catch (Exception ignored) { }
    }

    final class Bridge {
        @JavascriptInterface public void post(String json) { ui.post(() -> state(json)); }
    }
}
