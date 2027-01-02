package com.octopusy.tubedeck;

import android.Manifest;
import android.app.Activity;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.webkit.JavascriptInterface;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.app.PictureInPictureParams;
import android.util.Base64;
import android.util.Rational;

import org.json.JSONObject;

import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import android.window.OnBackInvokedDispatcher;

import java.net.HttpURLConnection;
import java.net.URL;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public class MainActivity extends Activity {
    static final java.util.Set<Integer> gapStopped = java.util.Collections.newSetFromMap(new java.util.concurrent.ConcurrentHashMap<>()); // 구간 분석 멈춤
    static final String BASE = "http://127.0.0.1:37861/";
    static final String ACTION_FINISH = "com.octopusy.tubedeck.FINISH";
    static final String ACTION_PIP = "com.octopusy.tubedeck.PIP";
    private int vidW = 16, vidH = 9;

    private FrameLayout root;
    private WebView web;
    private View fullView;
    private boolean fakeFs; // 앱 화면 안 전체 화면 (fakeFull)
    private WebChromeClient.CustomViewCallback fullCb;
    private boolean loaded;
    private String pendingHash = "";
    private Uri pendingXfer;
    private volatile boolean playingNow;
    private volatile boolean autoPip; // 설정 [홈 버튼을 누르면 작은 창(PIP)으로] (기본 끔: 다른 앱처럼 뒤로 가고 소리는 계속)
    private boolean started; // 화면이 보이는 상태(작은 창 포함). 작은 창을 ✕로 닫으면 false
    private volatile boolean tvMode; // TV 화면(설정 '화면 모양'): 앱을 나가면(홈·뒤로) 재생을 멈추고 완전히 끝냄
    static final int REQ_TV = 11;
    static final int REQ_VOICE = 12;
    static final int REQ_NATIVE = 13; // TV 모드 전체 화면 (ExoPlayer)
    private TvInline tvInline; // TV 모드: 영상 칸 안의 재생기
    private YwOverlay ywo; // 브라우저 모드: 퍼가기 막힌 영상의 유튜브 화면
    // 폰·태블릿 앱 화면을 Firefox 엔진(GeckoView)으로 (12-28 사용자 결정, Gk.usable). 이때 web 은 null
    private GkScreen gk;
    private GkBridge gkb;
    private GkYw gyw;
    private boolean gkFull; // Firefox 엔진 화면의 전체 화면
    // Firefox 엔진 화면에 내놓지 않는 다리 함수: TV 재생기(앱 화면 뒤의 안드로이드 재생기 — 이 화면은 투명하게 비울 수 없음) → 웹 재생기로
    static final java.util.Set<String> GK_SKIP = new java.util.HashSet<>(java.util.Arrays.asList(
            "nvLoad", "nvPlay", "nvPause", "nvSeek", "nvVolume", "nvRate", "nvRect", "nvSnap", "nvStop"));
    static final String WAIT_HTML = "<html><body style='background:#0b0b10;color:#9a9aaa;font-family:sans-serif;display:flex;height:100vh;margin:0;align-items:center;justify-content:center'>TubeDeck 준비 중…</body></html>";
    private final Handler ui = new Handler(Looper.getMainLooper());

    private final BroadcastReceiver finisher = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) {
            if (ACTION_PIP.equals(i.getAction())) { js("window.tdPipAction && tdPipAction(" + JSONObject.quote(i.getStringExtra("a")) + ")"); return; }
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
        f.addAction(ACTION_PIP);
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(finisher, f, Context.RECEIVER_NOT_EXPORTED);
        else registerReceiver(finisher, f);

        final Thread.UncaughtExceptionHandler prev = Thread.getDefaultUncaughtExceptionHandler();
        Thread.setDefaultUncaughtExceptionHandler((t, e) -> {
            java.io.StringWriter sw = new java.io.StringWriter();
            e.printStackTrace(new java.io.PrintWriter(sw));
            appLog("앱 오류: " + sw);
            if (prev != null) prev.uncaughtException(t, e);
        });
        startForegroundService(new Intent(this, EngineService.class));

        root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#0b0b10"));
        setContentView(root);
        // 안드로이드 15 이상은 화면이 상태바·내비게이션 바 밑까지 그려지므로 그만큼 비켜 둠 (전체 화면 영상일 때는 꽉 채움)
        root.setOnApplyWindowInsetsListener((v, in) -> {
            int l, t, r, bt;
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                l = i.left; t = i.top; r = i.right; bt = i.bottom;
            } else {
                l = in.getSystemWindowInsetLeft(); t = in.getSystemWindowInsetTop(); r = in.getSystemWindowInsetRight(); bt = in.getSystemWindowInsetBottom();
            }
            if (fullView != null || fakeFs || gkFull || (Build.VERSION.SDK_INT >= 26 && isInPictureInPictureMode())) v.setPadding(0, 0, 0, 0); else v.setPadding(l, t, r, bt);
            return in;
        });
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::handleBack);
        }


        if (Gk.usable(this, new Bridge().isTV())) {
            try { makeGk(); appLog("화면: Firefox 엔진 (다리 " + gkb.port + ")"); }
            catch (Throwable t) { appLog("Firefox 엔진 화면을 열지 못함 → WebView: " + t); gk = null; }
        }
        if (gk != null) gk.loadData(WAIT_HTML);
        else {
            makeWeb();
            web.loadDataWithBaseURL(null, WAIT_HTML, "text/html", "utf-8", null);
        }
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

    /** 화면(Firefox 엔진) 만들기 */
    private void makeGk() throws Exception {
        if (gkb == null) gkb = new GkBridge(new Bridge(), GK_SKIP);
        gk = new GkScreen(this, gkb, new GkScreen.Host() {
            @Override public void onFull(boolean on) {
                gkFull = on;
                if (on) setRequestedOrientation(vidH > vidW && vidW > 0 ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT : ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
                else setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
                immersive(on);
                root.requestApplyInsets();
                if (!on) { ui.postDelayed(() -> js("window.dispatchEvent(new Event('resize'))"), 400); ui.postDelayed(() -> js("window.dispatchEvent(new Event('resize'))"), 1200); }
            }
            @Override public void onCrash() {
                appLog("Firefox 엔진 화면 프로세스 끝남 → 다시 띄움");
                if (gyw != null) { gyw.destroy(); gyw = null; }
                final String last = gk.url;
                ui.postDelayed(() -> { if (gk != null) gk.reopen(last != null && last.startsWith(BASE) ? last : BASE); }, 300);
            }
            @Override public boolean route(Uri u) {
                String id = youtubeId(u.toString());
                if (id != null) { load(BASE + "#/watch/" + id); return true; }
                try { startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) { }
                return true;
            }
            @Override public void onHistory(boolean b, boolean f) {
                canBack = b; canFwd = f;
                if (clearOnLoad && gk != null && gk.url.startsWith(BASE)) { clearOnLoad = false; gk.purgeHistory(); canBack = false; }
            }
            @Override public void onPage(String url) {
                if (clearOnLoad && url != null && url.startsWith(BASE)) { clearOnLoad = false; gk.purgeHistory(); canBack = false; }
                if (loaded && url != null && !url.startsWith(BASE) && !url.startsWith("http")) { appLog("앱 밖 화면으로 돌아옴 → 다시 열기: " + url); load(BASE); }
            }
        });
        root.addView(gk.view, 0, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
    }

    /** 앱 화면에 주소 열기 (WebView·Firefox 엔진 어느 쪽이든) */
    private void load(String url) {
        if (gk != null) gk.load(url);
        else if (web != null) web.loadUrl(url);
    }

    /** 화면(WebView) 만들기 */
    private void makeWeb() {
        web = new WebView(this);
        web.setBackgroundColor(Color.parseColor("#0b0b10"));
        root.addView(web, 0, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setSupportZoom(false);
        s.setUseWideViewPort(true);
        s.setLoadWithOverviewMode(true);
        s.setUserAgentString(s.getUserAgentString() + " TubeDeckAndroid/1");
        web.addJavascriptInterface(new Bridge(), "TDAndroid");
        applyTvMargin(); // TV 화면 가장자리 맞춤: 화면을 불러오기 전에 (불러온 뒤 크기가 바뀌면 TV 배율이 어긋남)
        if (new Bridge().isTV()) { web.setFocusable(true); web.setFocusableInTouchMode(true); web.requestFocus(); } // TV: 리모컨 키가 화면(WebView)으로 오게
        web.setWebViewClient(new WebViewClient() {
            // 화면을 그리는 WebView 부분이 죽으면(작은 창 전환 중 등) 앱 전체가 끝나지 않게, 새로 만들어 이어서
            // 브라우저 모드 광고 차단: 광고 주소는 빈 응답 (공식 플레이어 iframe 안 요청도 여기로 옴)
            @Override
            public android.webkit.WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) { return AdBlock.intercept(r.getUrl().toString()); }

            @Override
            public boolean onRenderProcessGone(WebView v, android.webkit.RenderProcessGoneDetail d) {
                String last = v.getUrl();
                if (ywo != null) { ywo.destroy(); ywo = null; }
                appLog("WebView 화면 프로세스 종료 (crash=" + d.didCrash() + ") → 다시 띄움");
                root.removeView(v);
                v.destroy();
                if (web == v) web = null;
                ui.postDelayed(() -> {
                    makeWeb();
                    web.loadUrl(last != null && last.startsWith(BASE) ? last : BASE);
                }, 300);
                return true;
            }

            // 앞뒤로 갈 곳이 TubeDeck 화면인지 (화면의 좌우 밀기가 물어봄)
            @Override
            public void doUpdateVisitedHistory(WebView v, String url, boolean reload) {
                updNav(v);
                if (clearOnLoad && url != null && url.startsWith(BASE)) { clearOnLoad = false; v.clearHistory(); updNav(v); }
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                if (clearOnLoad && url != null && url.startsWith(BASE)) { clearOnLoad = false; v.clearHistory(); }
                updNav(v);
                // 화면이 열린 뒤에 앱 화면이 아닌 곳(시작 대기 화면 등)으로 돌아왔으면 바로 앱 화면으로
                if (loaded && url != null && !url.startsWith(BASE) && !url.startsWith("http")) { appLog("앱 밖 화면으로 돌아옴 → 다시 열기: " + url); v.loadUrl(BASE); }
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                if ("127.0.0.1".equals(u.getHost())) return false;
                String id = youtubeId(u.toString());
                if (id != null) { v.loadUrl(BASE + "#/watch/" + id); return true; }
                try { startActivity(new Intent(Intent.ACTION_VIEW, u)); } catch (Exception ignored) { }
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onShowCustomView(View view, CustomViewCallback cb) {
                if (fullView != null) { cb.onCustomViewHidden(); return; }
                fullView = view; fullCb = cb;
                root.addView(view, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
                web.setVisibility(View.GONE);
                // 가로 영상은 가로로, 세로 영상(쇼츠)은 세로 그대로
                setRequestedOrientation(vidH > vidW && vidW > 0 ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT : ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
                immersive(true);
                root.requestApplyInsets();
            }
            @Override
            public void onHideCustomView() {
                if (fullView == null) return;
                root.removeView(fullView);
                fullView = null;
                web.setVisibility(View.VISIBLE);
                setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
                immersive(false);
                root.requestApplyInsets();
                if (fullCb != null) fullCb.onCustomViewHidden();
                fullCb = null;
                // 가로 전체 화면에서 돌아오면 화면 크기를 다시 계산하게 (영상이 폭을 다 채우지 못하는 문제)
                ui.postDelayed(() -> web.evaluateJavascript("window.dispatchEvent(new Event('resize'))", null), 400);
                ui.postDelayed(() -> web.evaluateJavascript("window.dispatchEvent(new Event('resize'))", null), 1200);
            }
        });
    }

    /** 문제 기록: files/tubedeck/app-log.txt */
    void appLog(String m) {
        try (java.io.FileWriter w = new java.io.FileWriter(new java.io.File(new java.io.File(getFilesDir(), "tubedeck"), "app-log.txt"), true)) {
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
            final String fail = "<html><body style='background:#0b0b10;color:#ddd;font-family:sans-serif;padding:24px'>TubeDeck 엔진을 시작하지 못했어요.<br><br>앱을 완전히 닫았다가 다시 열어 주세요.</body></html>";
            ui.post(() -> { if (gk != null) gk.loadData(fail); else if (web != null) web.loadDataWithBaseURL(null, fail, "text/html", "utf-8", null); });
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

    private volatile boolean clearOnLoad, canBack, canFwd;

    /** 뒤/앞 기록이 TubeDeck 화면일 때만 갈 수 있게 (시작 대기 화면으로 돌아가지 않게) */
    private void updNav(WebView v) {
        try {
            android.webkit.WebBackForwardList l = v.copyBackForwardList();
            int i = l.getCurrentIndex();
            canBack = i > 0 && l.getItemAtIndex(i - 1).getUrl().startsWith(BASE);
            canFwd = i + 1 < l.getSize() && l.getItemAtIndex(i + 1).getUrl().startsWith(BASE);
        } catch (Exception e) { canBack = canFwd = false; }
    }

    private void openMain() {
        loaded = true;
        clearOnLoad = true; // 기록은 앱 화면이 실제로 열린 뒤에 지움 (먼저 지우면 대기 화면이 기록에 남음)
        load(BASE + pendingHash);
        pendingHash = "";
        if (gk != null) LoginSync.startGk(getApplicationContext(), gk); // 광고 차단 규칙은 내장 확장이 화면을 열 때마다 엔진에서
        else {
            AdBlock.refreshAsync(web); // 브라우저 모드 광고 차단 규칙 (엔진이 매일 공개 목록에서)
            LoginSync.start(web); // TubeDeck 로그인을 화면의 유튜브(공식 플레이어·유튜브 화면)에도
        }
        if (pendingXfer != null) { Uri u = pendingXfer; pendingXfer = null; ui.postDelayed(() -> doXfer(u), 2500); }
        // 퍼가기 막힌 영상의 유튜브 화면을 미리 만들어 둠 (첫 영상도 바로, 12-28 사용자: 부드럽게) — 브라우저 모드가 되는 폰만
        ui.postDelayed(() -> {
            if (!new Bridge().bmOK() || new Bridge().isTV()) return; // TV 는 퍼가기 막힌 영상을 TubeDeck 방식으로 (유튜브 화면 안 씀)
            if (gk != null) { if (gyw == null) gyw = new GkYw(this, root, gk.view, this::js, ui); gyw.warm(); }
            else if (web != null) { if (ywo == null) ywo = new YwOverlay(this, root, web, ui); ywo.warm(); }
        }, 4000);
    }

    /** PC의 TubeDeck에서 로그인 받아 오기 (QR → 브라우저 → 이 앱): 암호문을 받아 열쇠로 풀고 엔진에 넣음 */
    private void doXfer(Uri u) {
        final String h = u.getQueryParameter("h"), c = u.getQueryParameter("c"), k = u.getQueryParameter("k");
        if (h == null || c == null || k == null || !h.matches("[0-9a-zA-Z.:\\[\\]-]+") || !c.matches("[0-9a-f]+") || !k.matches("[0-9a-f]{64}")) return;
        js("toast('PC에서 로그인을 가져오는 중…')");
        new Thread(() -> {
            String result;
            try {
                HttpURLConnection con = (HttpURLConnection) new URL("http://" + h + "/x/" + c + "/data").openConnection();
                con.setConnectTimeout(5000); con.setReadTimeout(15000);
                if (con.getResponseCode() != 200) throw new Exception(con.getResponseCode() == 410 ? "QR이 만료됐거나 이미 사용됐어요. PC에서 다시 만들어 주세요." : "PC가 응답하지 않아요 (" + con.getResponseCode() + ")");
                byte[] sealed = Base64.decode(LoginActivity.readAll(con.getInputStream()).trim(), Base64.DEFAULT);
                byte[] key = new byte[32];
                for (int i = 0; i < 32; i++) key[i] = (byte) Integer.parseInt(k.substring(i * 2, i * 2 + 2), 16);
                Cipher ci = Cipher.getInstance("AES/GCM/NoPadding");
                ci.init(Cipher.DECRYPT_MODE, new SecretKeySpec(key, "AES"), new GCMParameterSpec(128, sealed, 0, 12));
                ci.updateAAD("tubedeck-xfer".getBytes(java.nio.charset.StandardCharsets.UTF_8));
                byte[] plain = ci.doFinal(sealed, 12, sealed.length - 12);
                result = LoginActivity.post(BASE + "api/xfer/import", new String(plain, java.nio.charset.StandardCharsets.UTF_8));
                new JSONObject(result); // 형식 확인
            } catch (Exception e) {
                String m = e.getMessage() != null ? e.getMessage() : e.toString();
                if (e instanceof java.net.ConnectException || e instanceof java.net.SocketTimeoutException) m = "PC에 연결하지 못했어요. 폰과 PC가 같은 Wi-Fi인지 확인해 주세요.";
                result = "{\"error\":" + JSONObject.quote(m) + "}";
            }
            final String r = result;
            ui.post(() -> js("window.tdXferDone && tdXferDone(" + r + ")"));
        }, "xfer").start();
    }

    private void scanXferQr() {
        try {
            com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions o = new com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions.Builder()
                    .setBarcodeFormats(com.google.mlkit.vision.barcode.common.Barcode.FORMAT_QR_CODE).build();
            com.google.mlkit.vision.codescanner.GmsBarcodeScanning.getClient(this, o).startScan()
                    .addOnSuccessListener(b -> onXferQr(b.getRawValue()))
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
            js("toast('카메라로 PC 화면의 QR을 비춘 뒤, 뜨는 링크를 눌러 주세요', {ms: 6000})");
        } catch (Exception e) {
            js("toast('카메라를 열지 못했어요. 기본 카메라 앱으로 QR을 찍어 주세요', {err: true, ms: 6000})");
        }
    }

    /** 찍은 QR: http://<PC>:37862/x/<코드>#<열쇠> → 바로 로그인 받기 */
    private void onXferQr(String raw) {
        Matcher m = raw == null ? null : Pattern.compile("^https?://([0-9a-zA-Z.:\\[\\]-]+)/x/([0-9a-f]+)#([0-9a-f]{64})$").matcher(raw.trim());
        if (m == null || !m.find()) {
            js("toast('TubeDeck 로그인 QR이 아니에요. PC의 TubeDeck 설정 › 계정 › [QR 보기]의 QR을 찍어 주세요', {err: true, ms: 6000})");
            return;
        }
        js("document.querySelector('#modal') && document.querySelector('#modal').classList.remove('on')");
        Uri u = new Uri.Builder().scheme("tubedeck").authority("xfer")
                .appendQueryParameter("h", m.group(1)).appendQueryParameter("c", m.group(2)).appendQueryParameter("k", m.group(3)).build();
        getSharedPreferences("td", MODE_PRIVATE).edit().putString("xferUsed", m.group(2)).apply();
        doXfer(u);
    }

    // 재생 중에는 화면 켜 두기 (구글 TV 화면 보호기·폰 화면 꺼짐 막기). 멈추면 1분 뒤에 풂 —
    // 다음 영상으로 넘어가는 사이에 바로 풀면 오래 손대지 않은 TV 는 그 틈에 화면 보호기가 떠 버림
    private final Runnable screenOff = () -> getWindow().clearFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    private void keepScreen(boolean on) {
        ui.removeCallbacks(screenOff);
        if (on) getWindow().addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else ui.postDelayed(screenOff, 60_000);
    }

    // 유튜브 화면(퍼가기 막힌 영상) 안에서 다른 영상(추천·끝 화면 등)을 누르면 유튜브 앱이 아니라 TubeDeck 에서 (01-02 사용자)
    void openInApp(String id) {
        if (id == null || !id.matches("[A-Za-z0-9_-]{11}")) return;
        ui.post(() -> { appLog("유튜브 화면 링크 → TubeDeck 에서 열기 " + id); js("location.hash='#/watch/" + id + "'"); });
    }

    private void js(String code) { if (gk != null) gk.js(code, null); else if (web != null) web.evaluateJavascript(code, null); }

    @Override
    protected void onActivityResult(int req, int res, Intent data) {
        super.onActivityResult(req, res, data);
        if (req == REQ_TV && res == RESULT_OK && data != null) {
            js("window.tdTvLoginDone && tdTvLoginDone(true, " + JSONObject.quote(data.getStringExtra("name")) + ")");
        }
        if (req == REQ_NATIVE) { // TV 전체 화면 재생이 끝남: 위치·재생 중·끝남·오류를 화면에
            JSONObject o = new JSONObject();
            try {
                if (data != null) {
                    o.put("pos", data.getDoubleExtra(NativePlayerActivity.R_POS, -1));
                    o.put("playing", data.getBooleanExtra(NativePlayerActivity.R_PLAYING, false));
                    o.put("ended", data.getBooleanExtra(NativePlayerActivity.R_ENDED, false));
                    String er = data.getStringExtra(NativePlayerActivity.R_ERROR);
                    if (er != null) o.put("error", er);
                } else o.put("pos", -1);
            } catch (Exception ignored) { }
            js("window.tdNativeDone && tdNativeDone(" + o + ")");
        }
        if (req == REQ_VOICE) { // 음성 검색: 알아들은 말 중 첫 번째
            String t = "";
            if (res == RESULT_OK && data != null) {
                java.util.ArrayList<String> r = data.getStringArrayListExtra(android.speech.RecognizerIntent.EXTRA_RESULTS);
                if (r != null && !r.isEmpty() && r.get(0) != null) t = r.get(0);
            }
            js("window.tdVoice && tdVoice(" + JSONObject.quote(t) + ")");
        }
    }

    // ---- PIP 작은 창 ----
    // 작은 창 버튼: 가운데 ▶/❚❚, 다음 영상 (왼쪽 위 톱니바퀴·가운데 크게 보기·닫기 버튼은 안드로이드가 넣는 것이라 뺄 수 없음)
    private PictureInPictureParams pipParams() {
        PictureInPictureParams.Builder b = new PictureInPictureParams.Builder();
        int w = Math.max(1, vidW), h = Math.max(1, vidH);
        float r = (float) w / h;
        if (r > 2.39f) { w = 239; h = 100; } else if (r < 0.42f) { w = 42; h = 100; } // 안드로이드가 받는 범위
        b.setAspectRatio(new Rational(w, h));
        java.util.List<android.app.RemoteAction> acts = new java.util.ArrayList<>();
        acts.add(pipAction(playingNow ? android.R.drawable.ic_media_pause : android.R.drawable.ic_media_play, playingNow ? "멈춤" : "재생", "toggle", 1));
        acts.add(pipAction(android.R.drawable.ic_media_next, "다음 영상", "next", 2));
        b.setActions(acts);
        if (Build.VERSION.SDK_INT >= 31) b.setAutoEnterEnabled(playingNow && autoPip); // 설정을 켰을 때만: 재생 중에 홈으로 나가면 바로 작은 창
        return b.build();
    }

    private android.app.RemoteAction pipAction(int icon, String title, String a, int req) {
        Intent i = new Intent(ACTION_PIP).setPackage(getPackageName()).putExtra("a", a);
        PendingIntent pi = PendingIntent.getBroadcast(this, req, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        return new android.app.RemoteAction(android.graphics.drawable.Icon.createWithResource("android", icon), title, title, pi);
    }

    private void updatePip() {
        if (Build.VERSION.SDK_INT < 26) return;
        try { setPictureInPictureParams(pipParams()); } catch (Exception ignored) { }
    }

    private void enterPip() {
        if (Build.VERSION.SDK_INT < 26 || isInPictureInPictureMode()) return;
        js("window.tdPip && tdPip(true)"); // 영상만 보이게 먼저 바꿔 두고 들어감 (작은 창으로 줄어드는 동안 화면이 흔들리지 않게)
        try { enterPictureInPictureMode(pipParams()); } catch (Exception e) { js("window.tdPip && tdPip(false)"); }
    }

    @Override
    protected void onUserLeaveHint() {
        super.onUserLeaveHint();
        if (tvMode) { quitTv("홈"); return; }
        if (Build.VERSION.SDK_INT < 31 && playingNow && autoPip) enterPip(); // 31 이상은 자동으로 들어감
    }

    @Override
    public void onPictureInPictureModeChanged(boolean on, android.content.res.Configuration c) {
        super.onPictureInPictureModeChanged(on, c);
        appLog("작은 창 " + (on ? "들어감" : "나옴"));
        root.requestApplyInsets();
        js("window.tdPip && tdPip(" + on + ")");
        // 작은 창을 ✕로 닫았으면(앱으로 돌아온 게 아니면) PC처럼 영상을 멈춤. 크게 보기를 누른 경우는 그대로 이어서
        if (!on) ui.postDelayed(() -> { if (!started) { appLog("작은 창을 닫아 멈춤"); js("window.tdPipAction && tdPipAction('pause')"); } }, 400);
    }

    @Override
    protected void onStart() { super.onStart(); started = true; }

    @Override
    protected void onStop() { super.onStop(); started = false; }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration c) {
        super.onConfigurationChanged(c);
        if ((web != null || gk != null) && !(Build.VERSION.SDK_INT >= 26 && isInPictureInPictureMode())) ui.postDelayed(() -> js("window.dispatchEvent(new Event('resize'))"), 300);
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        handleIntent(i);
    }

    /** 다른 앱에서 유튜브 링크를 공유하면 그 영상을 엶 */
    private void handleIntent(Intent i) {
        if (i == null) return;
        Uri d = i.getData();
        if (Intent.ACTION_VIEW.equals(i.getAction()) && d != null && "tubedeck".equals(d.getScheme()) && "xfer".equals(d.getHost())) {
            // 최근 앱 목록에서 다시 열면 안드로이드가 처음 열 때의 QR 주소를 또 넘겨줌 → 이미 쓴 것은 무시
            setIntent(new Intent(Intent.ACTION_MAIN));
            String code = d.getQueryParameter("c");
            android.content.SharedPreferences sp = getSharedPreferences("td", MODE_PRIVATE);
            if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0 || code == null || code.equals(sp.getString("xferUsed", ""))) {
                appLog("xfer: 이미 쓴 QR 주소라 건너뜀");
                return;
            }
            sp.edit().putString("xferUsed", code).apply();
            if (loaded) doXfer(d); else pendingXfer = d;
            return;
        }
        if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return; // 공유로 받은 영상도 다시 열지 않음
        if (Intent.ACTION_VIEW.equals(i.getAction()) && d != null && "tubedeck".equals(d.getScheme()) && "find".equals(d.getHost())) {
            // MineMusic 앱의 [뮤직비디오 보기]: PC판과 같은 #/find (검색해서 첫 영상 재생)
            setIntent(new Intent(Intent.ACTION_MAIN));
            String q = d.getQueryParameter("q");
            if (q == null || q.trim().isEmpty()) return;
            String h = "#/find?q=" + Uri.encode(q.trim());
            if (loaded) load(BASE + h); else pendingHash = h;
            return;
        }
        if (!Intent.ACTION_SEND.equals(i.getAction())) return;
        String id = youtubeId(i.getStringExtra(Intent.EXTRA_TEXT));
        if (id == null) return;
        String h = "#/watch/" + id;
        if (loaded) load(BASE + h); else pendingHash = h;
    }

    static String youtubeId(String s) {
        if (s == null || s.contains("tdext=1")) return null; // 회원 가입 등 일부러 유튜브로 보내는 것
        Matcher m = Pattern.compile("(?:youtu\\.be/|[?&]v=|/shorts/|/live/|/embed/)([A-Za-z0-9_-]{11})").matcher(s);
        return m.find() ? m.group(1) : null;
    }

    private void immersive(boolean on) {
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c == null) return;
            if (on) {
                c.hide(WindowInsets.Type.systemBars());
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            } else c.show(WindowInsets.Type.systemBars());
        } else {
            getWindow().getDecorView().setSystemUiVisibility(on
                    ? View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                    : 0);
        }
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() { handleBack(); }

    private void handleBack() {
        if (gk != null) {
            if (gkFull) { gk.exitFullScreen(); return; }
            if (!loaded) { moveTaskToBack(true); return; }
            gk.js("(window.tdBack && tdBack()) ? 1 : 0", r -> {
                if ("1".equals(r)) return;
                if (canBack) gk.back();
                else moveTaskToBack(true); // 앱을 끄지 않고 뒤로 (소리는 계속)
            });
            return;
        }
        if (fullView != null) { web.getWebChromeClient().onHideCustomView(); return; }
        if (!loaded) { if (tvMode) quitTv("뒤로"); else moveTaskToBack(true); return; }
        web.evaluateJavascript("(window.tdBack && tdBack()) ? 1 : 0", r -> {
            if ("1".equals(r)) return;
            updNav(web);
            if (canBack) web.goBack();
            else if (tvMode) quitTv("뒤로"); // TV: 보던 영상이 뒤에서 계속 나오지 않게 완전히 끝냄
            else moveTaskToBack(true); // 앱을 끄지 않고 뒤로 (소리는 계속)
        });
    }

    // TV: 앱을 나가면 재생을 멈추고 앱·엔진을 끝냄 (오프라인 저장 중이면 엔진은 저장을 마친 뒤 끝냄)
    private boolean quitting;
    private void quitTv(String why) {
        if (quitting) return; quitting = true;
        appLog("TV: 앱을 나가서 끝냄 (" + why + ")");
        if (tvInline != null) tvInline.stop();
        js("try{document.querySelectorAll('video').forEach(function(v){v.pause()})}catch(e){}");
        try { startService(new Intent(this, EngineService.class).setAction(EngineService.ACTION_LEAVE)); } catch (Exception ignored) { }
        finishAndRemoveTask();
    }

    @Override
    protected void onDestroy() {
        try { unregisterReceiver(finisher); } catch (Exception ignored) { }
        if (tvInline != null) tvInline.stop();
        if (web != null) { web.destroy(); }
        if (ywo != null) { ywo.destroy(); ywo = null; }
        if (gyw != null) { gyw.destroy(); gyw = null; }
        if (gk != null) { gk.close(); gk = null; }
        if (gkb != null) { gkb.close(); gkb = null; }
        super.onDestroy();
    }

    /** 화면(JS)에서 부르는 함수: window.TDAndroid.xxx() */
    class Bridge {
        // ---- 브라우저 모드 (유튜브 공식 플레이어 + 광고 차단): TV 가 아니고 WebView 가 시작 스크립트를 지원할 때 ----
        // TV 도 됨 (12-28 사용자: TV 브라우저 모드 — 유튜브 조작 막대 없이 TubeDeck TV 조작 막대로, 퍼가기 막힌 영상은 그 영상만 TubeDeck 방식). 기본은 TubeDeck 모드(app.js)
        @JavascriptInterface public boolean bmOK() { return gk != null || AdBlock.supported(); }
        /** 설정 '화면 엔진': "gecko"(Firefox 엔진) · "webview"(안드로이드 WebView) · ""(이 기기는 고를 수 없음) */
        @JavascriptInterface public String screenEngine() { return isTV() || !Gk.installed(MainActivity.this) ? "" : (gk != null ? "gecko" : "webview"); }
        /** 화면 엔진 바꾸기: 저장하고 앱 화면을 다시 엶 */
        @JavascriptInterface public void setScreenEngine(String e) {
            if (!"gecko".equals(e) && !"webview".equals(e)) return;
            getSharedPreferences("td", MODE_PRIVATE).edit().putString("screenEngine", e).apply();
            appLog("화면 엔진 → " + e);
            ui.post(MainActivity.this::recreate);
        }
        /** 퍼가기 막힌 영상: 유튜브 화면 (YwOverlay) */
        @JavascriptInterface public void yw(String json) {
            ui.post(() -> {
                if (gk != null) {
                    if (gyw == null) gyw = new GkYw(MainActivity.this, root, gk.view, MainActivity.this::js, ui);
                    gyw.handle(json);
                    return;
                }
                if (web == null) return;
                if (ywo == null) ywo = new YwOverlay(MainActivity.this, root, web, ui);
                ywo.handle(json);
            });
        }
        // ---- TV 모드: 영상 칸 안의 안드로이드 기본 영상 재생기 (TvInline.java, web/tvnative.js) ----
        private TvInline tvi() { if (tvInline == null) tvInline = new TvInline(MainActivity.this, root, web, ui); return tvInline; }
        @JavascriptInterface public void nvLoad(String json) { ui.post(() -> tvi().load(json)); }
        @JavascriptInterface public void nvPlay() { ui.post(() -> tvi().play()); }
        @JavascriptInterface public void nvPause() { ui.post(() -> tvi().pause()); }
        @JavascriptInterface public void nvSeek(double sec) { ui.post(() -> tvi().seek(sec)); }
        @JavascriptInterface public void nvVolume(double v) { ui.post(() -> tvi().volume(v)); }
        @JavascriptInterface public void nvRate(double r) { ui.post(() -> tvi().rate(r)); }
        @JavascriptInterface public void nvRect(String json) { ui.post(() -> tvi().rect(json)); }
        @JavascriptInterface public void nvSnap() { ui.post(() -> { if (tvInline != null) tvInline.snap(); else js("window.TVNV&&TVNV.onSnap&&TVNV.onSnap('')"); }); }
        /** 폰·태블릿: 앱 화면 안에서 꽉 채우는 전체 화면 (안드로이드 재생기가 앱 화면 뒤에 있어서 웹 전체 화면 대신) */
        @JavascriptInterface public void fakeFull(boolean on, boolean portrait) {
            ui.post(() -> {
                fakeFs = on;
                setRequestedOrientation(on ? (portrait ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT : ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE) : ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
                immersive(on);
                root.requestApplyInsets();
            });
        }
        /** 전체 화면에서 가로·세로 바꾸기 */
        @JavascriptInterface public void fakeRotate() {
            ui.post(() -> {
                if (!fakeFs) return;
                boolean land = getResources().getConfiguration().orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE;
                setRequestedOrientation(land ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT : ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
            });
        }
        @JavascriptInterface public void nvStop() { ui.post(() -> { if (tvInline != null) tvInline.stop(); }); }

        /** TV 모드 전체 화면을 안드로이드 기본 영상 재생기로: {url, fallback, title, pos(초), live} */
        @JavascriptInterface
        public boolean nativePlay(String json) {
            try {
                JSONObject o = new JSONObject(json);
                Intent i = new Intent(MainActivity.this, NativePlayerActivity.class)
                        .putExtra(NativePlayerActivity.X_URL, o.getString("url"))
                        .putExtra(NativePlayerActivity.X_FALLBACK, o.optString("fallback", ""))
                        .putExtra(NativePlayerActivity.X_TITLE, o.optString("title", ""))
                        .putExtra(NativePlayerActivity.X_POS, (long) (o.optDouble("pos", 0) * 1000))
                        .putExtra(NativePlayerActivity.X_LIVE, o.optBoolean("live", false))
                        .putExtra(NativePlayerActivity.X_MARGIN, tvMarginPref()); // 앱 화면과 같은 가장자리 여백
                ui.post(() -> { try { startActivityForResult(i, REQ_NATIVE); } catch (Exception e) { js("window.tdNativeDone && tdNativeDone({pos:-1,error:'start'})"); } });
                return true;
            } catch (Exception e) { return false; }
        }

        /** TV 화면 가장자리 맞춤: 한쪽 여백(천분율, 0~60). TV가 가장자리를 잘라 보여 줄 때 화면 전체를 안쪽으로 */
        @JavascriptInterface
        public void setTvMargin(int permille) {
            getSharedPreferences("tv", MODE_PRIVATE).edit().putInt("margin", Math.max(0, Math.min(60, permille))).apply();
            ui.post(() -> { if (applyTvMargin() && web != null) web.postDelayed(web::reload, 150); }); // 크기가 바뀌면 화면을 다시 불러와 TV 배율을 새로 맞춤
        }

        @JavascriptInterface
        public int tvMargin() { return tvMarginPref(); }

        /** 구간 분석: 엔진이 받아 둔 소리(m4a)의 0.1초마다 크기 → 화면(__gapPart 조금씩, __gapDone 남은 꼬리) → 엔진이 곡 사이를 찾음 */
        /** 구간 분석 멈춤: 다음 조각(5분어치)을 넘길 때 끊음 */
        @JavascriptInterface
        public void gapStop(int k) { gapStopped.add(k); }

        @JavascriptInterface
        public void gapLevels(String path, int k) { gapLevels2(path, k, null); }

        /** ft: 음악 특징도 재서 남길 파일 (seg/<id>.ft, 곡 사이 찾기 v4) */
        @JavascriptInterface
        public void gapLevels2(String path, int k, String ft) {
            new Thread(() -> {
                String r = null, err = "";
                try {
                    long t0 = System.currentTimeMillis();
                    r = GapLevels.levels(path, (start, csv) -> {
                        if (gapStopped.contains(k)) throw new RuntimeException("멈춤");
                        final String pj = "window.__gapPart&&window.__gapPart(" + k + "," + start + "," + JSONObject.quote(csv) + ")";
                        ui.post(() -> js(pj));
                    }, ft);
                    appLog("gapLevels " + (System.currentTimeMillis() - t0) + "ms " + r.length() + "B");
                } catch (Throwable e) {
                    err = String.valueOf(e.getMessage());
                    appLog("gapLevels: " + e);
                }
                final String dj = "window.__gapDone&&window.__gapDone(" + k + "," + (r == null ? "null" : JSONObject.quote(r)) + "," + JSONObject.quote(err) + ")";
                ui.post(() -> js(dj));
            }, "gapLevels").start();
        }

        /** 'MineMusic으로 듣기': 영상 정보(+구간)를 MineMusic 앱으로 넘겨 그 앱을 띄움. 앱이 없으면 false */
        @JavascriptInterface
        public boolean toMineMusic(String json) {
            try {
                Intent i = new Intent(Intent.ACTION_VIEW, Uri.parse("minemusic://add"));
                i.setPackage("com.octopusy.minemusic");
                i.putExtra("td", json);
                i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                startActivity(i);
                return true;
            } catch (Exception e) { return false; }
        }

        /** TV: 글자 칸에서 확인을 누르면 화면 키보드 */
        @JavascriptInterface
        public void showIme() {
            ui.post(() -> {
                View sv = gk != null ? gk.view : web;
                if (sv == null) return;
                sv.requestFocus();
                android.view.inputmethod.InputMethodManager imm = (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
                if (imm != null) imm.showSoftInput(sv, 0);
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

        @JavascriptInterface
        public String version() { // 설정에 '앱 버전 (엔진 버전)'
            try { return getPackageManager().getPackageInfo(getPackageName(), 0).versionName; } catch (Exception e) { return ""; }
        }

        @JavascriptInterface
        public void playing(boolean on, String title) {
            playingNow = on;
            ui.post(() -> {
                keepScreen(on);
                updatePip();
                EngineService es = EngineService.instance;
                if (es != null) es.setPlaying(on, title == null ? "" : title);
            });
        }

        /** 주소 복사: 기기 클립보드에 */
        @JavascriptInterface
        public void copy(String text) {
            if (text == null) return;
            ui.post(() -> {
                try {
                    android.content.ClipboardManager cm = (android.content.ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
                    cm.setPrimaryClip(android.content.ClipData.newPlainText("TubeDeck", text));
                } catch (Exception e) { appLog("copy: " + e); }
            });
        }

        /** 지금 연결: "wifi"(요금이 붙지 않는 Wi-Fi·유선) | "cell"(모바일 데이터 등 요금이 붙는 연결) | "none" — 오프라인 저장 'Wi-Fi에서만' 용 */
        @JavascriptInterface
        public String netType() { return EngineService.netType(MainActivity.this); }

        /** 로그인 받기: PC 화면의 QR을 앱 안에서 바로 찍음 (브라우저를 거치지 않음) */
        @JavascriptInterface
        public void scanQr() { ui.post(MainActivity.this::scanXferQr); }

        /** 좌우 밀기: 뒤로·앞으로 갈 수 있는지 ("b" 뒤, "f" 앞) */
        @JavascriptInterface
        public String nav() { return (canBack ? "b" : "") + (canFwd ? "f" : ""); }

        /** 재생 정보 → 미디어 세션 (블루투스·자동차·잠금 화면) */
        @JavascriptInterface
        public void media(boolean on, String title, String artist, double pos, double dur, double rate) {
            ui.post(() -> {
                EngineService es = EngineService.instance;
                if (es != null) es.setMedia(on, title, artist, pos, dur, (float) rate);
            });
        }

        /** 기기의 공유 화면 (카카오톡·메시지·링크 복사 등). 맨 위에 영상 제목과 주소가 보이게 */
        @JavascriptInterface
        public void share(String title, String url) {
            if (url == null || !url.startsWith("https://")) return;
            ui.post(() -> {
                Intent send = new Intent(Intent.ACTION_SEND).setType("text/plain")
                        .putExtra(Intent.EXTRA_TEXT, url)
                        .putExtra(Intent.EXTRA_SUBJECT, title)
                        .putExtra(Intent.EXTRA_TITLE, title == null || title.isEmpty() ? url : title);
                Intent ch = Intent.createChooser(send, null);
                // 공유 대상 목록에 TubeDeck 자신은 빼기
                ch.putExtra(Intent.EXTRA_EXCLUDE_COMPONENTS, new android.content.ComponentName[]{new android.content.ComponentName(MainActivity.this, MainActivity.class)});
                try { startActivity(ch); } catch (Exception ignored) { }
            });
        }

        @JavascriptInterface
        public void tvLogin(String site) {
            if (LoginActivity.siteInfo(site) == null) return;
            ui.post(() -> startActivityForResult(new Intent(MainActivity.this, LoginActivity.class).putExtra(LoginActivity.EXTRA_SITE, site), REQ_TV));
        }

        @JavascriptInterface
        public void tvLogout(String site) { ui.post(() -> LoginActivity.clearSite(site)); }

        @JavascriptInterface
        public void videoSize(int w, int h) {
            if (w <= 0 || h <= 0 || (w == vidW && h == vidH)) return;
            vidW = w; vidH = h;
            ui.post(MainActivity.this::updatePip);
        }

        @JavascriptInterface
        public void pip() { ui.post(MainActivity.this::enterPip); }

        /** 음성 검색: 폰의 음성 인식 화면(구글)을 열고, 알아들은 말을 화면으로 돌려줌 (마이크 권한은 음성 인식 앱이 가짐) */
        @JavascriptInterface
        public void voice() {
            ui.post(() -> {
                Intent i = new Intent(android.speech.RecognizerIntent.ACTION_RECOGNIZE_SPEECH);
                i.putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE_MODEL, android.speech.RecognizerIntent.LANGUAGE_MODEL_WEB_SEARCH);
                i.putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE, java.util.Locale.getDefault().toLanguageTag());
                i.putExtra(android.speech.RecognizerIntent.EXTRA_PROMPT, "찾을 영상을 말해 주세요");
                i.putExtra(android.speech.RecognizerIntent.EXTRA_MAX_RESULTS, 1);
                try { startActivityForResult(i, REQ_VOICE); }
                catch (Exception e) { appLog("음성 검색 없음: " + e); js("window.tdVoice && tdVoice(null)"); }
            });
        }

        @JavascriptInterface
        public void setAutoPip(boolean on) {
            if (autoPip == on) return;
            autoPip = on;
            ui.post(MainActivity.this::updatePip);
        }

        /** 바깥 앱으로 열기 (유튜브 주소면 유튜브 앱, 아니면 브라우저) */
        @JavascriptInterface
        public void openUrl(String url) {
            if (url == null || !(url.startsWith("https://") || url.startsWith("http://"))) return;
            ui.post(() -> {
                Intent i = new Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                try { startActivity(i); } catch (Exception e) { appLog("openUrl: " + e); }
            });
        }

        /** 지금 장면을 갤러리(사진/TubeDeck)에 저장. 결과: "ok" 또는 오류 문구 */
        @JavascriptInterface
        public String saveImage(String b64, String name) {
            try {
                byte[] data = Base64.decode(b64, Base64.DEFAULT);
                String file = (name == null || name.isEmpty() ? "TubeDeck" : name).replaceAll("[\\\\/:*?\"<>|\\n\\r]", "_") + ".jpg";
                if (Build.VERSION.SDK_INT >= 29) {
                    android.content.ContentValues cv = new android.content.ContentValues();
                    cv.put(android.provider.MediaStore.Images.Media.DISPLAY_NAME, file);
                    cv.put(android.provider.MediaStore.Images.Media.MIME_TYPE, "image/jpeg");
                    cv.put(android.provider.MediaStore.Images.Media.RELATIVE_PATH, "Pictures/TubeDeck");
                    cv.put(android.provider.MediaStore.Images.Media.IS_PENDING, 1);
                    android.content.ContentResolver cr = getContentResolver();
                    Uri u = cr.insert(android.provider.MediaStore.Images.Media.EXTERNAL_CONTENT_URI, cv);
                    if (u == null) return "저장할 곳을 만들지 못했습니다";
                    try (java.io.OutputStream os = cr.openOutputStream(u)) { os.write(data); }
                    cv.clear(); cv.put(android.provider.MediaStore.Images.Media.IS_PENDING, 0);
                    cr.update(u, cv, null, null);
                    return "ok";
                }
                java.io.File dir = new java.io.File(getExternalFilesDir(android.os.Environment.DIRECTORY_PICTURES), "TubeDeck");
                dir.mkdirs();
                java.io.File f = new java.io.File(dir, file);
                try (java.io.FileOutputStream os = new java.io.FileOutputStream(f)) { os.write(data); }
                android.media.MediaScannerConnection.scanFile(MainActivity.this, new String[]{f.getAbsolutePath()}, new String[]{"image/jpeg"}, null);
                return "ok:" + f.getAbsolutePath();
            } catch (Exception e) {
                appLog("saveImage: " + e);
                return "저장하지 못했습니다 (" + e.getMessage() + ")";
            }
        }

        @JavascriptInterface
        public void tvOn(boolean on) { tvMode = on; }

        @JavascriptInterface
        public void quit() {
            startService(new Intent(MainActivity.this, EngineService.class).setAction(EngineService.ACTION_STOP));
        }
    }
}
