package com.octopusy.minemusic;

import android.Manifest;
import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.window.OnBackInvokedDispatcher;

import org.json.JSONObject;

import java.net.HttpURLConnection;
import java.net.URL;

/**
 * MineMusicPlayer for Android: 음악 엔진(Go)이 127.0.0.1:37851 에 여는 화면을 WebView로 보여 줌.
 * 재생은 화면(WebView) 안에서, 앱을 내려도 소리가 이어지도록 EngineService 가 앞쪽 서비스로 붙잡아 둠.
 * (TubeDeck 안드로이드 앱과 같은 구조)
 */
public class MainActivity extends Activity {
    static final String BASE = "http://127.0.0.1:37851/";
    static final String ACTION_FINISH = "com.octopusy.minemusic.FINISH";
    static final String ACTION_CMD = "com.octopusy.minemusic.WEBCMD";
    static final int REQ_AUDIO = 21;

    private FrameLayout root;
    private WebView web;
    private boolean loaded;
    private volatile boolean tvMode; // TV 화면(설정 '화면 모양'): 앱을 나가면(홈·뒤로) 음악을 멈추고 완전히 끝냄
    private String pendingSync;
    private String pendingAdd;   // TubeDeck 에서 넘긴 영상 (JSON) 또는 공유받은 글 ("share:" + 글)
    private final Handler ui = new Handler(Looper.getMainLooper());

    private final BroadcastReceiver receiver = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) {
            if (ACTION_CMD.equals(i.getAction())) { js("window.mmCmd && mmCmd(" + JSONObject.quote(i.getStringExtra("a")) + ")"); return; }
            finishAndRemoveTask();
        }
    };

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        }
        IntentFilter f = new IntentFilter(ACTION_FINISH);
        f.addAction(ACTION_CMD);
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(receiver, f, Context.RECEIVER_NOT_EXPORTED);
        else registerReceiver(receiver, f);

        final Thread.UncaughtExceptionHandler prev = Thread.getDefaultUncaughtExceptionHandler();
        Thread.setDefaultUncaughtExceptionHandler((t, e) -> {
            java.io.StringWriter sw = new java.io.StringWriter();
            e.printStackTrace(new java.io.PrintWriter(sw));
            appLog("앱 오류: " + sw);
            if (prev != null) prev.uncaughtException(t, e);
        });
        startForegroundService(new Intent(this, EngineService.class));

        root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#0f1115"));
        setContentView(root);
        // 안드로이드 15 이상은 화면이 상태바·내비게이션 바 밑까지 그려지므로 그만큼 비켜 둠
        root.setOnApplyWindowInsetsListener((v, in) -> {
            int l, t, r, bt;
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                l = i.left; t = i.top; r = i.right; bt = i.bottom;
            } else {
                l = in.getSystemWindowInsetLeft(); t = in.getSystemWindowInsetTop(); r = in.getSystemWindowInsetRight(); bt = in.getSystemWindowInsetBottom();
            }
            v.setPadding(l, t, r, bt);
            // 여백은 여기서 이미 줬으므로 화면(WebView)에는 넘기지 않음 — 넘기면 화면 안에서 아래 여백이 한 번 더 생김
            return Build.VERSION.SDK_INT >= 30 ? WindowInsets.CONSUMED : in.consumeSystemWindowInsets();
        });
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::handleBack);
        }

        makeWeb();
        web.loadDataWithBaseURL(null,
                "<html><body style='background:#0f1115;color:#9aa1ad;font-family:sans-serif;display:flex;height:100vh;margin:0;align-items:center;justify-content:center'>MineMusic 준비 중…</body></html>",
                "text/html", "utf-8", null);
        handleIntent(getIntent());
        waitEngine();
    }

    /** 가장자리 여백(천분율): 고른 적 없으면 TV는 2.5%(안드로이드 TV 권장 여백), 그 밖은 0 */
    private int tvMarginPref() { return getSharedPreferences("tv", MODE_PRIVATE).getInt("margin", new Bridge().isTV() ? 25 : 0); }

    /** TV 화면 가장자리 맞춤 적용: 화면(WebView)을 안쪽으로 줄이고 둘레는 검게 */
    private boolean applyTvMargin() {
        if (web == null || root == null) return false;
        int w = root.getWidth(), h = root.getHeight();
        if (w == 0 || h == 0) { // 아직 화면 배치 전: 화면 크기로 (TV 앱은 화면 전체를 씀)
            android.util.DisplayMetrics dm = getResources().getDisplayMetrics();
            w = dm.widthPixels; h = dm.heightPixels;
        }
        int pm = tvMarginPref();
        int mx = w * pm / 1000, my = h * pm / 1000;
        root.setBackgroundColor(Color.BLACK);
        ViewGroup.LayoutParams p = web.getLayoutParams();
        if (!(p instanceof FrameLayout.LayoutParams)) return false;
        FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) p;
        if (lp.leftMargin == mx && lp.topMargin == my && lp.rightMargin == mx && lp.bottomMargin == my) return false;
        lp.setMargins(mx, my, mx, my);
        web.setLayoutParams(lp);
        return true;
    }

    /** 화면(WebView) 만들기 */
    private void makeWeb() {
        web = new WebView(this);
        web.setBackgroundColor(Color.parseColor("#0f1115"));
        root.addView(web, 0, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setSupportZoom(false);
        s.setUseWideViewPort(true);
        s.setLoadWithOverviewMode(true);
        s.setUserAgentString(s.getUserAgentString() + " MineMusicAndroid/1");
        web.addJavascriptInterface(new Bridge(), "MMAndroid");
        applyTvMargin(); // TV 화면 가장자리 맞춤: 화면을 불러오기 전에 (불러온 뒤 크기가 바뀌면 TV 배율이 어긋남)
        if (new Bridge().isTV()) { web.setFocusable(true); web.setFocusableInTouchMode(true); web.requestFocus(); } // TV: 리모컨 키가 화면(WebView)으로 오게
        // 화면의 confirm()·prompt()·alert(): WebView는 처리기가 없으면 조용히 '아니오'로 끝남 → 폰 대화 상자로
        web.setWebChromeClient(new android.webkit.WebChromeClient() {
            @Override
            public boolean onJsAlert(WebView v, String url, String msg, android.webkit.JsResult r) {
                dlg().setMessage(msg).setPositiveButton("확인", (d, w) -> r.confirm()).setOnCancelListener(d -> r.confirm()).show();
                return true;
            }

            @Override
            public boolean onJsConfirm(WebView v, String url, String msg, android.webkit.JsResult r) {
                dlg().setMessage(msg).setPositiveButton("확인", (d, w) -> r.confirm()).setNegativeButton("취소", (d, w) -> r.cancel())
                        .setOnCancelListener(d -> r.cancel()).show();
                return true;
            }

            @Override
            public boolean onJsPrompt(WebView v, String url, String msg, String def, android.webkit.JsPromptResult r) {
                final android.widget.EditText in = new android.widget.EditText(MainActivity.this);
                in.setSingleLine(true);
                if (def != null) { in.setText(def); in.setSelection(def.length()); }
                FrameLayout box = new FrameLayout(MainActivity.this);
                int pad = (int) (20 * getResources().getDisplayMetrics().density);
                box.setPadding(pad, pad / 2, pad, 0);
                box.addView(in);
                android.app.AlertDialog d = dlg().setMessage(msg).setView(box)
                        .setPositiveButton("확인", (dd, w) -> r.confirm(in.getText().toString()))
                        .setNegativeButton("취소", (dd, w) -> r.cancel())
                        .setOnCancelListener(dd -> r.cancel()).create();
                d.getWindow().setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_STATE_VISIBLE);
                d.show();
                in.requestFocus();
                return true;
            }
        });
        web.setWebViewClient(new WebViewClient() {
            // 화면을 그리는 부분이 죽으면 앱 전체가 끝나지 않게 새로 만들어 이어서
            @Override
            public boolean onRenderProcessGone(WebView v, android.webkit.RenderProcessGoneDetail d) {
                appLog("WebView 화면 프로세스 종료 (crash=" + d.didCrash() + ") → 다시 띄움");
                root.removeView(v);
                v.destroy();
                if (web == v) web = null;
                ui.postDelayed(() -> { makeWeb(); web.loadUrl(BASE); }, 300);
                return true;
            }

            @Override
            public void doUpdateVisitedHistory(WebView v, String url, boolean reload) {
                if (clearOnLoad && url != null && url.startsWith(BASE)) { clearOnLoad = false; v.clearHistory(); }
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                if (clearOnLoad && url != null && url.startsWith(BASE)) { clearOnLoad = false; v.clearHistory(); }
                if (loaded && url != null && !url.startsWith(BASE) && !url.startsWith("http")) { appLog("앱 밖 화면으로 돌아옴 → 다시 열기: " + url); v.loadUrl(BASE); }
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                if ("127.0.0.1".equals(u.getHost())) return false;
                try { startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) { }
                return true;
            }
        });
    }

    private android.app.AlertDialog.Builder dlg() {
        return new android.app.AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert);
    }

    /** 문제 기록: files/minemusic/app-log.txt */
    void appLog(String m) {
        try (java.io.FileWriter w = new java.io.FileWriter(new java.io.File(EngineService.dataDir(this), "app-log.txt"), true)) {
            w.write(new java.text.SimpleDateFormat("MM-dd HH:mm:ss", java.util.Locale.US).format(new java.util.Date()) + " " + m + "\n");
        } catch (Exception ignored) { }
    }

    /** 엔진이 대답할 때까지 기다렸다가 화면을 엶 */
    private void waitEngine() {
        appLog("start: 엔진 기다리는 중");
        new Thread(() -> {
            for (int i = 0; i < 100; i++) {
                if (ping()) { appLog("start: 엔진 응답 (" + (i * 200) + "ms)"); ui.post(this::openMain); return; }
                if (i == 10) { appLog("start: 2초간 응답 없음 → 엔진 다시 시작"); EngineService.startEngine(getApplicationContext()); }
                try { Thread.sleep(200); } catch (InterruptedException ignored) { }
            }
            appLog("start: 20초간 엔진 응답 없음");
            ui.post(() -> web.loadDataWithBaseURL(null,
                    "<html><body style='background:#0f1115;color:#ddd;font-family:sans-serif;padding:24px'>음악 엔진을 시작하지 못했어요.<br><br>앱을 완전히 닫았다가 다시 열어 주세요.</body></html>",
                    "text/html", "utf-8", null));
        }, "wait-engine").start();
    }

    private boolean ping() {
        try {
            HttpURLConnection c = (HttpURLConnection) new URL(BASE + "api/version").openConnection();
            c.setConnectTimeout(500); c.setReadTimeout(800);
            int code = c.getResponseCode();
            c.disconnect();
            return code == 200;
        } catch (Exception e) { return false; }
    }

    private volatile boolean clearOnLoad;

    private void openMain() {
        loaded = true;
        clearOnLoad = true; // 기록은 앱 화면이 실제로 열린 뒤에 지움 (먼저 지우면 대기 화면이 기록에 남음)
        web.loadUrl(BASE);
        if (pendingSync != null) { String u = pendingSync; pendingSync = null; ui.postDelayed(() -> syncQr(u), 2500); }
        if (pendingAdd != null) { String a = pendingAdd; pendingAdd = null; ui.postDelayed(() -> addFromApp(a), 2500); }
    }

    private void js(String code) { if (web != null) web.evaluateJavascript(code, null); }

    private void syncQr(String raw) { js("window.mmSyncQr && mmSyncQr(" + JSONObject.quote(raw) + ")"); }

    // ---- PC와 동기화: 앱 안에서 QR 찍기 (구글 Play 서비스의 코드 스캐너, 카메라 권한을 따로 받지 않음) ----
    private void scanQr() {
        try {
            com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions o = new com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions.Builder()
                    .setBarcodeFormats(com.google.mlkit.vision.barcode.common.Barcode.FORMAT_QR_CODE).build();
            com.google.mlkit.vision.codescanner.GmsBarcodeScanning.getClient(this, o).startScan()
                    .addOnSuccessListener(bc -> syncQr(bc.getRawValue()))
                    .addOnCanceledListener(() -> { })
                    .addOnFailureListener(e -> { appLog("scanQr: " + e); openCameraApp(); });
        } catch (Throwable t) {
            appLog("scanQr: " + t);
            openCameraApp();
        }
    }

    /** 스캐너를 쓸 수 없는 폰: 기본 카메라 앱 (QR을 비추면 링크가 뜸 → 브라우저 → 이 앱) */
    private void openCameraApp() {
        try {
            startActivity(new Intent(android.provider.MediaStore.INTENT_ACTION_STILL_IMAGE_CAMERA));
            js("toast('카메라로 PC 화면의 QR을 비춘 뒤, 뜨는 링크를 눌러 주세요')");
        } catch (Exception e) {
            js("toast('카메라를 열지 못했어요. 기본 카메라 앱으로 QR을 찍어 주세요')");
        }
    }

    // ---- 음악 파일 읽기 권한 ----
    static String audioPerm() {
        return Build.VERSION.SDK_INT >= 33 ? Manifest.permission.READ_MEDIA_AUDIO : Manifest.permission.READ_EXTERNAL_STORAGE;
    }

    private boolean hasAudioPerm() {
        if (checkSelfPermission(audioPerm()) != PackageManager.PERMISSION_GRANTED) return false;
        // 안드로이드 10 이하: PC에서 받은 음악을 음악 폴더에 쓰려면 쓰기 권한도
        return Build.VERSION.SDK_INT > 29 || checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) == PackageManager.PERMISSION_GRANTED;
    }

    private void askAudioPerm() {
        if (hasAudioPerm()) { js("window.mmAudioPerm && mmAudioPerm(true)"); return; }
        if (Build.VERSION.SDK_INT <= 29) requestPermissions(new String[]{audioPerm(), Manifest.permission.WRITE_EXTERNAL_STORAGE}, REQ_AUDIO);
        else requestPermissions(new String[]{audioPerm()}, REQ_AUDIO);
    }

    @Override
    public void onRequestPermissionsResult(int req, String[] perms, int[] res) {
        super.onRequestPermissionsResult(req, perms, res);
        if (req != REQ_AUDIO) return;
        boolean ok = hasAudioPerm();
        appLog("음악 파일 권한: " + ok);
        if (!ok && !shouldShowRequestPermissionRationale(audioPerm())) {
            // 다시 묻지 않음으로 막혔으면 앱 정보 화면으로
            js("toast('설정 › 권한 › 음악 및 오디오를 허용해 주세요')");
            try { startActivity(new Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName()))); } catch (Exception ignored) { }
        }
        js("window.mmAudioPerm && mmAudioPerm(" + ok + ")");
    }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration c) {
        super.onConfigurationChanged(c);
        if (web != null) ui.postDelayed(() -> web.evaluateJavascript("window.dispatchEvent(new Event('resize'))", null), 300);
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        handleIntent(i);
    }

    // TubeDeck 'MineMusic으로 듣기' / 유튜브 앱 공유 → 화면(mmAddFromTube / mmAddFromShare)
    private void addFromApp(String a) {
        if (a.startsWith("share:")) js("window.mmAddFromShare && mmAddFromShare(" + JSONObject.quote(a.substring(6)) + ")");
        else js("window.mmAddFromTube && mmAddFromTube(" + JSONObject.quote(a) + ")");
    }

    /** 기본 카메라로 찍은 QR → 브라우저 → minemusic://sync?u=... */
    private void handleIntent(Intent i) {
        if (i == null) return;
        if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) == 0) {
            String add = null;
            if (Intent.ACTION_SEND.equals(i.getAction())) {
                String t = i.getStringExtra(Intent.EXTRA_TEXT);
                if (t != null) add = "share:" + t;
            } else if (Intent.ACTION_VIEW.equals(i.getAction()) && i.getData() != null && "minemusic".equals(i.getData().getScheme()) && "add".equals(i.getData().getHost())) {
                add = i.getStringExtra("td");
                if (add == null) add = i.getData().getQueryParameter("d");
            }
            if (add != null) {
                setIntent(new Intent(Intent.ACTION_MAIN)); // 최근 앱 목록에서 다시 열 때 또 하지 않게
                if (loaded) addFromApp(add); else pendingAdd = add;
                return;
            }
        }
        Uri d = i.getData();
        if (!Intent.ACTION_VIEW.equals(i.getAction()) || d == null || !"minemusic".equals(d.getScheme()) || !"sync".equals(d.getHost())) return;
        setIntent(new Intent(Intent.ACTION_MAIN)); // 최근 앱 목록에서 다시 열 때 또 하지 않게
        if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        String u = d.getQueryParameter("u");
        if (u == null) return;
        if (loaded) syncQr(u); else pendingSync = u;
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() { handleBack(); }

    private void handleBack() {
        if (!loaded || web == null) { if (tvMode) quitTv("뒤로"); else moveTaskToBack(true); return; }
        web.evaluateJavascript("(window.mmBack && mmBack()) ? 1 : 0", r -> {
            if ("1".equals(r)) return;
            if (tvMode) quitTv("뒤로"); // TV: 음악이 뒤에서 계속 나오지 않게 완전히 끝냄
            else moveTaskToBack(true); // 앱을 끄지 않고 뒤로 (음악은 계속)
        });
    }

    @Override
    protected void onUserLeaveHint() { // 홈 버튼 등으로 앱을 나감
        super.onUserLeaveHint();
        if (tvMode) quitTv("홈");
    }

    // TV: 앱을 나가면 음악을 멈추고 앱·엔진을 끝냄 (알림창의 [끝내기]와 같음)
    private boolean quitting;
    private void quitTv(String why) {
        if (quitting) return; quitting = true;
        appLog("TV: 앱을 나가서 끝냄 (" + why + ")");
        if (web != null) web.evaluateJavascript("try{document.querySelectorAll('audio,video').forEach(function(v){v.pause()})}catch(e){}", null);
        try { startService(new Intent(this, EngineService.class).setAction(EngineService.ACTION_STOP)); } catch (Exception ignored) { }
        finishAndRemoveTask();
    }

    @Override
    protected void onDestroy() {
        try { unregisterReceiver(receiver); } catch (Exception ignored) { }
        if (web != null) web.destroy();
        super.onDestroy();
    }

    /** 화면(JS)에서 부르는 함수: window.MMAndroid.xxx() */
    class Bridge {
        /** TV 화면 가장자리 맞춤: 한쪽 여백(천분율, 0~60). TV가 가장자리를 잘라 보여 줄 때 화면 전체를 안쪽으로 */
        @JavascriptInterface
        public void setTvMargin(int permille) {
            getSharedPreferences("tv", MODE_PRIVATE).edit().putInt("margin", Math.max(0, Math.min(60, permille))).apply();
            ui.post(() -> { if (applyTvMargin() && web != null) web.postDelayed(web::reload, 150); }); // 크기가 바뀌면 화면을 다시 불러와 TV 배율을 새로 맞춤
        }

        @JavascriptInterface
        public int tvMargin() { return tvMarginPref(); }

        /** TV: 글자 칸에서 확인을 누르면 화면 키보드 */
        @JavascriptInterface
        public void showIme() {
            ui.post(() -> {
                if (web == null) return;
                web.requestFocus();
                android.view.inputmethod.InputMethodManager imm = (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
                if (imm != null) imm.showSoftInput(web, 0);
            });
        }

        /** TV(안드로이드 TV·구글 TV·셋톱박스)인지: 화면을 리모컨용으로 */
        @JavascriptInterface
        public boolean isTV() {
            try {
                android.app.UiModeManager um = (android.app.UiModeManager) getSystemService(UI_MODE_SERVICE);
                if (um != null && um.getCurrentModeType() == android.content.res.Configuration.UI_MODE_TYPE_TELEVISION) return true;
                android.content.pm.PackageManager pm = getPackageManager();
                return pm.hasSystemFeature(android.content.pm.PackageManager.FEATURE_LEANBACK) || !pm.hasSystemFeature(android.content.pm.PackageManager.FEATURE_TOUCHSCREEN);
            } catch (Exception e) { return false; }
        }

        /** 재생 정보 → 미디어 세션(블루투스·자동차·잠금 화면)과 알림창. art: 엔진 주소의 경로(/img?u=…) */
        @JavascriptInterface
        public void media(boolean on, String title, String artist, String album, String art, double pos, double dur, double rate) {
            ui.post(() -> {
                EngineService es = EngineService.instance;
                if (es != null) es.setMedia(on, title, artist, album, art, pos, dur, (float) rate);
            });
        }

        /** 잠금 화면 정보 카드 (JSON: 목록·순서·이전·다음 곡·음량 모양·색·설정 상태 / {"off":true} / {"radio":true,…}) */
        @JavascriptInterface
        public void live(String json) {
            ui.post(() -> {
                EngineService es = EngineService.instance;
                if (es != null) es.setLive(json);
            });
        }

        @JavascriptInterface
        public void scanQr() { ui.post(MainActivity.this::scanQr); }

        @JavascriptInterface
        public boolean hasAudio() { return hasAudioPerm(); }

        @JavascriptInterface
        public void askAudio() { ui.post(MainActivity.this::askAudioPerm); }

        /** "wifi" | "cell" | "none" */
        @JavascriptInterface
        public String netType() { return EngineService.netType(MainActivity.this); }

        @JavascriptInterface
        public String version() {
            try { return getPackageManager().getPackageInfo(getPackageName(), 0).versionName; } catch (Exception e) { return ""; }
        }

        /** 바깥 앱으로 열기 (유튜브 주소면 유튜브 앱, 아니면 브라우저) */
        @JavascriptInterface
        public void openUrl(String url) {
            if (url == null || !(url.startsWith("https://") || url.startsWith("http://"))) return;
            ui.post(() -> {
                try { startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); } catch (Exception e) { appLog("openUrl: " + e); }
            });
        }

        /** TubeDeck 앱으로 뮤직비디오 열기 — 영상 ID가 있으면 영상 링크를 '공유'로 넘김(예전 TubeDeck도 받음), 없으면 검색(tubedeck://find). 못 열면 false */
        @JavascriptInterface
        public boolean openTubeDeck(String q, String id) {
            try {
                Intent i;
                if (id != null && id.matches("[A-Za-z0-9_-]{11}")) {
                    i = new Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, "https://www.youtube.com/watch?v=" + id);
                } else if (q != null && !q.trim().isEmpty()) {
                    i = new Intent(Intent.ACTION_VIEW, Uri.parse("tubedeck://find?q=" + Uri.encode(q.trim())));
                } else return false;
                i.setPackage("com.octopusy.tubedeck").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                startActivity(i);
                appLog("뮤직비디오 → TubeDeck " + (id != null && !id.isEmpty() ? id : q));
                return true;
            } catch (Exception e) {
                appLog("openTubeDeck: " + e);
                return false;
            }
        }

        @JavascriptInterface
        public void copy(String text) {
            if (text == null) return;
            ui.post(() -> {
                try {
                    android.content.ClipboardManager cm = (android.content.ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
                    cm.setPrimaryClip(android.content.ClipData.newPlainText("MineMusic", text));
                } catch (Exception e) { appLog("copy: " + e); }
            });
        }

        // 벨소리 만들기 (곡의 ⋯ 메뉴 › 벨소리 편집 탭): {path, start, dur, fade, set, name, artist}
        @JavascriptInterface
        public void ringtone(String json) {
            new Thread(() -> {
                boolean ok;
                String msg;
                try {
                    msg = RingtoneMaker.make(MainActivity.this, new JSONObject(json));
                    ok = true;
                } catch (Throwable e) {
                    appLog("ringtone: " + e);
                    msg = "벨소리를 만들지 못했어요: " + (e.getMessage() != null ? e.getMessage() : e.toString());
                    ok = false;
                }
                final String js = "window.__rtDone&&window.__rtDone(" + ok + "," + JSONObject.quote(msg) + ")";
                ui.post(() -> { if (web != null) web.evaluateJavascript(js, null); });
            }, "ringtone").start();
        }

        // 한 영상 여러 곡: 받아 둔 소리의 0.1초마다 크기 → 화면(__gapDone) → 엔진이 곡 사이를 찾음
        @JavascriptInterface
        public void gapLevels(String path, int k) { gapLevels2(path, k, null); }

        /** ft: 음악 특징도 재서 남길 파일 (엔진이 알려 줌, 곡 사이 찾기 v4) */
        @JavascriptInterface
        public void gapLevels2(String path, int k, String ft) {
            new Thread(() -> {
                String r = null;
                try {
                    long t0 = System.currentTimeMillis();
                    r = GapLevels.levels(path, (start, csv) -> { // 푼 만큼 먼저 (화면이 곡 구간을 앞에서부터 채움)
                        final String pj = "window.__gapPart&&window.__gapPart(" + k + "," + start + "," + JSONObject.quote(csv) + ")";
                        ui.post(() -> { if (web != null) web.evaluateJavascript(pj, null); });
                    }, ft);
                    appLog("gapLevels " + (System.currentTimeMillis() - t0) + "ms " + r.length() + "B");
                } catch (Throwable e) {
                    appLog("gapLevels: " + e);
                }
                final String js = "window.__gapDone&&window.__gapDone(" + k + "," + (r == null ? "null" : JSONObject.quote(r)) + ")";
                ui.post(() -> { if (web != null) web.evaluateJavascript(js, null); });
            }, "gapLevels").start();
        }

        @JavascriptInterface
        public void tvOn(boolean on) { tvMode = on; }

        @JavascriptInterface
        public void quit() {
            startService(new Intent(MainActivity.this, EngineService.class).setAction(EngineService.ACTION_STOP));
        }
    }
}
