package com.octopusy.tubedeck;

import android.app.Activity;
import android.app.AlertDialog;
import android.graphics.Color;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import android.webkit.ValueCallback;

import org.json.JSONObject;
import org.mozilla.geckoview.AllowOrDeny;
import org.mozilla.geckoview.GeckoResult;
import org.mozilla.geckoview.GeckoSession;
import org.mozilla.geckoview.GeckoSessionSettings;
import org.mozilla.geckoview.GeckoView;
import org.mozilla.geckoview.WebExtension;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * TubeDeck 앱 화면을 Firefox 엔진(GeckoView)으로 (폰·태블릿, Gk.usable). WebView 판에서 MainActivity 가 하던 일을 같은 모양으로:
 * 주소 열기·앱 → 화면 코드 실행(js)·뒤로·전체 화면·밖 주소는 다른 앱으로·<select> 고르기 창.
 * 화면 → 앱은 GkBridge(window.TDAndroid), 앱 → 화면은 내장 확장의 page.js 와 이어진 통로(port).
 */
final class GkScreen {
    interface Host {
        void onFull(boolean on);
        void onCrash();
        /** 화면 밖으로 가는 주소: 처리했으면 true (막음) */
        boolean route(Uri u);
        void onHistory(boolean back, boolean fwd);
        void onPage(String url);
    }

    private static final String TAG = "TDGk";
    final GeckoView view;
    private final Activity act;
    private final GkBridge bridge;
    private final Host host;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private GeckoSession session;
    private WebExtension.Port port;
    private final List<JSONObject> backlog = new ArrayList<>();
    private final Map<Integer, ValueCallback<String>> cbs = new HashMap<>();
    private final Map<Integer, GeckoResult.Consumer<Object>> bgCbs = new HashMap<>();
    private int seq;
    String url = "";

    GkScreen(Activity act, GkBridge bridge, Host host) {
        this.act = act; this.bridge = bridge; this.host = host;
        view = new GeckoView(act);
        view.setBackgroundColor(Color.parseColor("#0b0b10"));
        try { view.coverUntilFirstPaint(Color.parseColor("#0b0b10")); } catch (Throwable ignored) { }
        open();
    }

    private void open() {
        GeckoSessionSettings st = new GeckoSessionSettings.Builder()
                .usePrivateMode(false)
                .useTrackingProtection(false)
                .userAgentMode(GeckoSessionSettings.USER_AGENT_MODE_MOBILE)
                .viewportMode(GeckoSessionSettings.VIEWPORT_MODE_MOBILE)
                .suspendMediaWhenInactive(false) // 다른 앱으로 가도 소리 계속 (WebView 판과 같게)
                .build();
        GeckoSession s = new GeckoSession(st);
        session = s;
        s.setContentDelegate(new GeckoSession.ContentDelegate() {
            @Override public void onFullScreen(GeckoSession g, boolean full) { if (g == session) host.onFull(full); }
            @Override public void onCrash(GeckoSession g) { if (g == session) { Log.w(TAG, "화면 프로세스 죽음"); host.onCrash(); } }
            @Override public void onKill(GeckoSession g) { if (g == session) { Log.w(TAG, "화면 프로세스 끝남"); host.onCrash(); } }
            // 오래 걸리는 스크립트를 멈추지 않음 (멈추면 유튜브 플레이어가 고장 날 수 있음)
            @Override public GeckoResult<org.mozilla.geckoview.SlowScriptResponse> onSlowScript(GeckoSession g, String file) {
                Log.w("TDGk", "느린 스크립트 (계속): " + file);
                return GeckoResult.fromValue(org.mozilla.geckoview.SlowScriptResponse.CONTINUE);
            }
        });
        s.setNavigationDelegate(new GeckoSession.NavigationDelegate() {
            @Override
            public GeckoResult<AllowOrDeny> onLoadRequest(GeckoSession g, LoadRequest r) {
                Uri u = Uri.parse(r.uri);
                String sc = u.getScheme() == null ? "" : u.getScheme();
                if (sc.equals("about") || sc.equals("data") || sc.equals("blob") || sc.equals("resource") || "127.0.0.1".equals(u.getHost())) return GeckoResult.allow();
                return host.route(u) ? GeckoResult.deny() : GeckoResult.allow();
            }
            @Override
            public GeckoResult<GeckoSession> onNewSession(GeckoSession g, String uri) { // 새 창: 유튜브 영상이면 앱에서, 아니면 다른 앱으로
                ui.post(() -> host.route(Uri.parse(uri)));
                return null;
            }
        });
        s.setHistoryDelegate(new GeckoSession.HistoryDelegate() {
            @Override
            public void onHistoryStateChange(GeckoSession g, GeckoSession.HistoryDelegate.HistoryList h) {
                if (g != session) return;
                int i = h.getCurrentIndex();
                boolean b = i > 0 && i - 1 < h.size() && String.valueOf(h.get(i - 1).getUri()).startsWith(MainActivity.BASE);
                boolean f = i + 1 < h.size() && String.valueOf(h.get(i + 1).getUri()).startsWith(MainActivity.BASE);
                host.onHistory(b, f);
            }
        });
        s.setProgressDelegate(new GeckoSession.ProgressDelegate() {
            @Override public void onPageStart(GeckoSession g, String u) { if (g == session) url = u == null ? "" : u; }
            @Override public void onPageStop(GeckoSession g, boolean ok) { if (g == session) host.onPage(url); }
        });
        s.setPermissionDelegate(Gk.permissions());
        s.setPromptDelegate(new Prompts());
        s.open(Gk.runtime(act));
        view.setSession(s);
        s.setActive(true);
        s.setFocused(true);
        Gk.whenExt(ext -> { if (session == s) s.getWebExtensionController().setMessageDelegate(ext, messages, "td"); });
    }

    private final WebExtension.MessageDelegate messages = new WebExtension.MessageDelegate() {
        @Override
        public void onConnect(WebExtension.Port p) {
            ui.post(() -> {
                port = p;
                p.setDelegate(portDelegate);
                List<JSONObject> b = new ArrayList<>(backlog);
                backlog.clear();
                for (JSONObject m : b) post(m);
            });
        }
    };

    private final WebExtension.PortDelegate portDelegate = new WebExtension.PortDelegate() {
        @Override
        public void onPortMessage(Object m, WebExtension.Port p) {
            if (!(m instanceof JSONObject)) return;
            JSONObject o = (JSONObject) m;
            ui.post(() -> {
                String t = o.optString("t");
                if (t.equals("r")) { ValueCallback<String> cb = cbs.remove(o.optInt("id")); if (cb != null) cb.onReceiveValue(o.isNull("v") ? "null" : o.optString("v")); }
                else if (t.equals("bgr")) { GeckoResult.Consumer<Object> cb = bgCbs.remove(o.optInt("id")); if (cb != null) try { cb.accept(o.opt("v")); } catch (Throwable ignored) { } }
                else if (t.equals("hi")) Log.i(TAG, "화면 이어짐 " + o.optString("u"));
            });
        }
        @Override
        public void onDisconnect(WebExtension.Port p) { ui.post(() -> { if (port == p) port = null; }); }
    };

    private void post(JSONObject m) {
        if (port == null) { backlog.add(m); if (backlog.size() > 200) backlog.remove(0); return; }
        try { port.postMessage(m); } catch (Throwable t) { Log.w(TAG, "보내기: " + t); port = null; backlog.add(m); }
    }

    /** 앱 → 화면 코드 실행. cb 는 결과(JSON 글)를, 1.5초 안에 답이 없으면 null */
    void js(String code, ValueCallback<String> cb) {
        ui.post(() -> {
            try {
                JSONObject m = new JSONObject().put("t", "e").put("c", code);
                if (cb != null) {
                    final int id = ++seq;
                    AtomicBoolean done = new AtomicBoolean();
                    ValueCallback<String> once = v -> { if (done.compareAndSet(false, true)) cb.onReceiveValue(v); };
                    cbs.put(id, once);
                    m.put("id", id);
                    ui.postDelayed(() -> { if (cbs.remove(id) != null) once.onReceiveValue(null); }, 1500);
                }
                post(m);
            } catch (Exception e) { Log.w(TAG, "js: " + e); }
        });
    }

    /** 확장 바탕(bg.js)에 부탁 (page.js 를 거침). 답은 화면 줄에서 */
    void bg(JSONObject msg, GeckoResult.Consumer<Object> cb) {
        ui.post(() -> {
            try {
                final int id = ++seq;
                bgCbs.put(id, cb);
                ui.postDelayed(() -> { GeckoResult.Consumer<Object> c = bgCbs.remove(id); if (c != null) try { c.accept(null); } catch (Throwable ignored) { } }, 8000);
                post(new JSONObject().put("t", "bg").put("id", id).put("m", msg));
            } catch (Exception e) { Log.w(TAG, "bg: " + e); }
        });
    }

    void load(String u) {
        final String tagged = bridge.tag(u);
        // 앱 화면은 내장 확장(page.js)이 준비된 뒤에 엶 (확장 설치가 실패했으면 그냥)
        if (u != null && u.startsWith(MainActivity.BASE) && !Gk.extFailed()) Gk.whenExt(e -> { if (session != null) session.loadUri(tagged); });
        else if (session != null) session.loadUri(tagged);
    }

    void loadData(String html) { if (session != null) session.load(new GeckoSession.Loader().data(html, "text/html")); }

    void back() { if (session != null) session.goBack(); }

    void reload() { if (session != null) session.reload(); }

    void purgeHistory() { if (session != null) session.purgeHistory(); }

    void exitFullScreen() { if (session != null) session.exitFullScreen(); }

    /** 화면 프로세스가 죽은 뒤: 새로 열어 이어서 */
    void reopen(String u) {
        port = null;
        try { if (session != null) { view.releaseSession(); session.close(); } } catch (Throwable ignored) { }
        open();
        load(u);
    }

    void close() {
        try { view.releaseSession(); } catch (Throwable ignored) { }
        try { if (session != null) session.close(); } catch (Throwable ignored) { }
        session = null;
    }

    /** <select> 고르기·알림·확인 창 (GeckoView 는 앱이 그려야 함) */
    private final class Prompts implements GeckoSession.PromptDelegate {
        @Override
        public GeckoResult<PromptResponse> onChoicePrompt(GeckoSession s, ChoicePrompt p) {
            GeckoResult<PromptResponse> res = new GeckoResult<>();
            AtomicBoolean done = new AtomicBoolean();
            List<ChoicePrompt.Choice> flat = new ArrayList<>();
            flatten(p.choices, flat);
            String[] labels = new String[flat.size()];
            int checked = -1;
            for (int i = 0; i < flat.size(); i++) { labels[i] = flat.get(i).label; if (flat.get(i).selected) checked = i; }
            try {
                new AlertDialog.Builder(act)
                        .setTitle(p.title)
                        .setSingleChoiceItems(labels, checked, (d, w) -> { if (done.compareAndSet(false, true)) res.complete(p.confirm(flat.get(w).id)); d.dismiss(); })
                        .setOnDismissListener(d -> { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); })
                        .show();
            } catch (Exception e) { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); }
            return res;
        }

        private void flatten(ChoicePrompt.Choice[] cs, List<ChoicePrompt.Choice> out) {
            if (cs == null) return;
            for (ChoicePrompt.Choice c : cs) {
                if (c.items != null && c.items.length > 0) flatten(c.items, out);
                else if (!c.separator && !c.disabled) out.add(c);
            }
        }

        @Override
        public GeckoResult<PromptResponse> onAlertPrompt(GeckoSession s, AlertPrompt p) {
            GeckoResult<PromptResponse> res = new GeckoResult<>();
            AtomicBoolean done = new AtomicBoolean();
            try {
                new AlertDialog.Builder(act).setMessage(p.message).setPositiveButton(android.R.string.ok, null)
                        .setOnDismissListener(d -> { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); }).show();
            } catch (Exception e) { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); }
            return res;
        }

        @Override
        public GeckoResult<PromptResponse> onButtonPrompt(GeckoSession s, ButtonPrompt p) {
            GeckoResult<PromptResponse> res = new GeckoResult<>();
            AtomicBoolean done = new AtomicBoolean();
            try {
                new AlertDialog.Builder(act).setMessage(p.message)
                        .setPositiveButton(android.R.string.ok, (d, w) -> { if (done.compareAndSet(false, true)) res.complete(p.confirm(ButtonPrompt.Type.POSITIVE)); })
                        .setNegativeButton(android.R.string.cancel, (d, w) -> { if (done.compareAndSet(false, true)) res.complete(p.confirm(ButtonPrompt.Type.NEGATIVE)); })
                        .setOnDismissListener(d -> { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); }).show();
            } catch (Exception e) { if (done.compareAndSet(false, true)) res.complete(p.dismiss()); }
            return res;
        }
    }
}
