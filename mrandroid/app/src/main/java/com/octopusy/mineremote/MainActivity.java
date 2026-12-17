package com.octopusy.mineremote;

import android.app.Activity;
import android.content.Context;
import android.content.SharedPreferences;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.window.OnBackInvokedDispatcher;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.NetworkInterface;
import java.net.URL;
import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Mine 리모컨: 같은 Wi-Fi의 PC(MinePCRemote, :37882)를 찾아 연결하고, PC가 주는 화면을 WebView로 보여 줌.
 *  - 첫 화면(앱 안 home.html): 저장된 PC · 이 네트워크에서 찾은 PC · QR 찍기 · 주소로 연결
 *  - 처음 연결: PC의 /pair (6자리 번호 또는 QR) → PC가 /?rk=열쇠 로 보내면 열쇠를 저장하고 /app 으로
 *  - 다음부터: /app?rk=열쇠 로 바로
 */
public class MainActivity extends Activity {
    static final int PORT = 37882;
    static final String HOME = "file:///android_asset/home.html";

    private FrameLayout root;
    private WebView web;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private volatile String pairing;      // 지금 연결(짝 맺기) 중인 PC 주소
    private volatile String pairingName;
    private volatile boolean clearNext;   // 다음 페이지가 열리면 기록을 지움 (뒤로 = 첫 화면)
    private volatile boolean scanning;
    private volatile boolean scanCancel;
    private BtLink bt;                    // 블루투스 연결 (쓸 때 만듦)
    private volatile String btWaiting;    // 블루투스 준비되면 열 PC ("bt:주소")
    private volatile String btWaitName;
    private volatile String btLinkedName = "";  // 지금 블루투스로 이어진 PC 이름 (PC가 알려 준 것)
    // 블루투스 주소는 PC가 광고를 다시 켤 때마다 바뀔 수 있음(Windows 임의 주소) → 저장된 블루투스 PC는 이름으로 다시 찾음
    private volatile String btFindName;   // 이 이름의 PC를 찾는 중이면 찾자마자 연결
    private volatile String btFindAddr;   // 그 PC의 예전 주소
    private volatile boolean btFromFind;  // 방금 이름으로 찾아서 연결하는 중 (또 실패하면 다시 찾지 않음)
    private final java.util.Map<String, Long> btSeenAt = new java.util.concurrent.ConcurrentHashMap<>(); // 찾은 시각
    private static final long BT_FRESH = 120_000; // 이보다 오래전에 본 주소는 바뀌었을 수 있음

    private boolean btFresh(String addr) { Long t = btSeenAt.get(addr); return t != null && System.currentTimeMillis() - t < BT_FRESH; }

    /** 블루투스 연결을 정리 (Wi-Fi로 바꿀 때·지울 때). PC가 다시 광고하면 주소가 바뀔 수 있어서 찾은 주소도 잊음 */
    private void btDrop() {
        BtLink l = bt;
        if (l != null && l.current() != null) l.close();
        btLinkedName = "";
        btSeen.clear();
        btSeenAt.clear();
    }

    /** 이 이름의 PC를 블루투스로 찾아서 찾자마자 연결 */
    private void btFind(String name, String oldAddr) {
        btFindName = name; btFindAddr = oldAddr;
        stopScans();
        btSeen.clear();
        BtLink l = bt();
        if (l.current() != null && !l.isLinked()) l.close(); // 예전 주소로 다시 붙으려던 것은 멈춤
        toast("블루투스로 " + name + " 찾는 중…");
        l.scan(9000);
    }
    private volatile String btQrPath;     // 블루투스가 준비되면 열 QR 연결 주소
    private final java.util.Map<String, String> btSeen = new java.util.concurrent.ConcurrentHashMap<>(); // 찾은 블루투스 PC: 주소 → 이름
    static final int REQ_BT_PERM = 31, REQ_BT_ON = 32;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#0e1014"));
        setContentView(root);
        root.setOnApplyWindowInsetsListener((v, in) -> {
            int l, t, r, bt;
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                l = i.left; t = i.top; r = i.right; bt = i.bottom;
            } else {
                l = in.getSystemWindowInsetLeft(); t = in.getSystemWindowInsetTop(); r = in.getSystemWindowInsetRight(); bt = in.getSystemWindowInsetBottom();
            }
            v.setPadding(l, t, r, bt);
            return Build.VERSION.SDK_INT >= 30 ? WindowInsets.CONSUMED : in.consumeSystemWindowInsets();
        });
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::handleBack);
        }
        CookieManager.getInstance().setAcceptCookie(true);
        makeWeb();
        web.loadUrl(HOME + "#auto=1");
    }

    private void makeWeb() {
        web = new WebView(this);
        web.setBackgroundColor(Color.parseColor("#0e1014"));
        root.addView(web, 0, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setSupportZoom(false);
        s.setUseWideViewPort(true);
        s.setLoadWithOverviewMode(true);
        s.setUserAgentString(s.getUserAgentString() + " MineRemoteAndroid/1");
        web.addJavascriptInterface(new Bridge(), "MRAndroid");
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
            @Override
            public boolean onRenderProcessGone(WebView v, android.webkit.RenderProcessGoneDetail d) {
                root.removeView(v);
                v.destroy();
                if (web == v) web = null;
                ui.postDelayed(() -> { makeWeb(); web.loadUrl(HOME); }, 300);
                return true;
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                String sc = u.getScheme();
                if ("file".equals(sc)) return false;
                if (("http".equals(sc)) && isLan(u.getHost())) return capture(u);
                // 그 밖(유튜브 등)은 바깥 앱으로
                try { startActivity(new android.content.Intent(android.content.Intent.ACTION_VIEW, u)); } catch (Exception ignored) { }
                return true;
            }

            @Override
            public void onPageStarted(WebView v, String url, Bitmap fav) {
                if (url != null && url.startsWith("http") && capture(Uri.parse(url))) v.stopLoading();
            }

            @Override
            public void doUpdateVisitedHistory(WebView v, String url, boolean reload) {
                if (clearNext && url != null && url.startsWith("http")) { clearNext = false; v.clearHistory(); }
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                if (clearNext && url != null && url.startsWith("http")) { clearNext = false; v.clearHistory(); }
                if (url != null && url.startsWith(HOME)) v.clearHistory();
            }

            @Override
            public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
                if (!r.isForMainFrame() || !"http".equals(r.getUrl().getScheme())) return;
                String key = keyFor(r.getUrl());
                if (key != null && key.startsWith("bt:")) { goHome("블루투스로 PC에 연결하지 못했어요. PC가 가까이 있고 MinePCRemote가 실행 중인지 확인해 주세요."); return; }
                String host = r.getUrl().getHost();
                goHome("PC(" + host + ")에 연결하지 못했어요. PC가 켜져 있고 MinePCRemote가 실행 중인지 확인해 주세요.");
            }

            @Override
            public void onReceivedHttpError(WebView v, WebResourceRequest r, WebResourceResponse res) {
                if (!r.isForMainFrame() || res.getStatusCode() != 401) return;
                // 열쇠가 더는 맞지 않음 (PC에서 이 폰을 지웠거나) → 다시 연결
                String key = keyFor(r.getUrl());
                if (key == null) return;
                setTok(key, null);
                ui.post(() -> startPair(key, null));
            }
        });
    }

    /** PC 주소의 열쇠(?rk=)를 챙김. 연결 직후(/?rk=)면 앱 화면(/app)으로 돌려 보냄. 돌려 보냈으면 true */
    private boolean capture(Uri u) {
        String key = keyFor(u), rk = u.getQueryParameter("rk");
        if (key == null || rk == null || rk.length() < 20) return false;
        String path = u.getPath() == null ? "/" : u.getPath();
        boolean fresh = key.equals(pairing) && (path.isEmpty() || "/".equals(path));
        setTok(key, rk);
        if (!fresh) return false;
        final String name = pairingName;
        pairing = null;
        pairingName = null;
        touch(key, name);
        ui.post(() -> { clearNext = true; web.loadUrl(base(key) + "/app?rk=" + Uri.encode(rk)); });
        if (name == null && !key.startsWith("bt:")) new Thread(() -> { JSONObject n = near(key, rk); if (n != null) touch(key, n.optString("name", null)); }, "near").start();
        return true;
    }

    /** 주소 → 저장 키: Wi-Fi는 PC의 IP, 블루투스는 "bt:주소" (폰 안의 127.0.0.1:포트로 들어감) */
    private String keyFor(Uri u) {
        String h = u.getHost();
        if (h == null) return null;
        if ("127.0.0.1".equals(h)) {
            BtLink b = bt;
            return b != null && b.current() != null && u.getPort() == b.port() ? "bt:" + b.current() : null;
        }
        return u.getPort() == PORT && isLan(h) ? h : null;
    }

    private String base(String key) {
        if (key.startsWith("bt:")) return "http://127.0.0.1:" + (bt == null ? 0 : bt.port());
        return "http://" + key + ":" + PORT;
    }

    static String wifiBase(String host) { return "http://" + host + ":" + PORT; }

    static boolean isLan(String h) {
        if (h == null) return false;
        if (h.equals("127.0.0.1") || h.startsWith("10.") || h.startsWith("192.168.") || h.startsWith("169.254.")) return true;
        if (h.startsWith("172.")) {
            try { int n = Integer.parseInt(h.split("\\.")[1]); return n >= 16 && n <= 31; } catch (Exception e) { return false; }
        }
        return h.endsWith(".local");
    }

    private void goHome(String msg) {
        ui.post(() -> {
            if (web == null) return;
            String u = HOME + (msg != null ? "#msg=" + Uri.encode(msg) : "");
            web.loadUrl(u);
        });
    }

    /** PC 화면으로 넘어갈 때: 첫 화면의 찾기(Wi-Fi·블루투스)를 멈춤 */
    private void stopScans() {
        scanCancel = true;
        if (bt != null) bt.stopScan();
    }

    private void startPair(String host, String name) {
        stopScans();
        pairing = host;
        pairingName = name;
        clearNext = true;
        web.loadUrl(base(host) + "/pair");
    }

    private void openPc(String host, String name) {
        stopScans();
        if (!host.startsWith("bt:") && bt != null && bt.current() != null) btDrop();
        String tok = getTok(host);
        if (tok == null) {
            // 같은 PC를 다른 길(Wi-Fi ↔ 블루투스)로 이미 연결했으면 그 열쇠를 그대로 씀 (PC는 열쇠로 폰을 알아봄)
            tok = tokByName(host, name);
            if (tok != null) setTok(host, tok);
        }
        if (tok == null) { startPair(host, name); return; }
        touch(host, name);
        clearNext = true;
        web.loadUrl(base(host) + "/app?rk=" + Uri.encode(tok));
    }

    // ---------- 블루투스 ----------
    private BtLink bt() {
        if (bt == null) bt = new BtLink(this, new BtLink.Events() {
            @Override public void onFound(String addr, String name, int rssi) {
                btSeen.put(addr, name == null ? "" : name);
                btSeenAt.put(addr, System.currentTimeMillis());
                String old = btRebind(addr, name);
                if (old != null) {
                    js("window.mrSaved && mrSaved()");
                    // 예전 주소로 다시 연결하려고 애쓰던 중이면 새 주소로
                    BtLink l = bt;
                    if (l != null && old.equals(l.current()) && !l.isLinked()) { try { l.open(addr); } catch (Exception ignored) { } }
                    if (("bt:" + old).equals(btWaiting)) btWaiting = "bt:" + addr;
                }
                String fn = btFindName;
                if (fn != null && (sameName(fn, name) || addr.equals(btFindAddr))) {
                    btFindName = null; btFindAddr = null;
                    ui.post(() -> { bt().stopScan(); btFromFind = true; openBt(addr, fn); });
                }
                try { js("window.mrBtFound && mrBtFound(" + new JSONObject().put("addr", addr).put("name", name).put("rssi", rssi) + ")"); } catch (Exception ignored) { }
            }
            @Override public void onScanEnd() {
                if (btFindName != null) {
                    String fn = btFindName;
                    btFindName = null; btFindAddr = null;
                    goHome("블루투스로 " + fn + "을(를) 찾지 못했어요. PC가 가까이 있고 MinePCRemote가 실행 중인지 확인해 주세요.");
                }
                js("window.mrBtScanDone && mrBtScanDone()");
            }
            @Override public void onReady(String addr, String info) {
                String key = "bt:" + addr;
                try { String n = new JSONObject(info).optString("name", ""); btLinkedName = n; btRebind(addr, n); touchName(key, n); } catch (Exception ignored) { }
                learnViaBt();
                if (key.equals(btWaiting)) {
                    btWaiting = null;
                    String qp = btQrPath;
                    btQrPath = null;
                    ui.post(() -> { if (qp != null) qrVia(key, qp); else openPc(key, btWaitName); });
                }
            }
            @Override public void onLost(String addr, boolean retry) {
                if (("bt:" + addr).equals(btWaiting) && !retry) {
                    btWaiting = null;
                    btQrPath = null;
                    goHome("블루투스로 PC에 연결하지 못했어요.");
                }
            }
            @Override public void onLog(String m) { android.util.Log.i("MineRemote", m); }
        });
        return bt;
    }

    String[] btPerms() {
        if (Build.VERSION.SDK_INT >= 31) return new String[]{"android.permission.BLUETOOTH_SCAN", "android.permission.BLUETOOTH_CONNECT"};
        return new String[]{"android.permission.ACCESS_FINE_LOCATION"};
    }

    boolean hasBtPerms() {
        for (String p : btPerms()) if (checkSelfPermission(p) != android.content.pm.PackageManager.PERMISSION_GRANTED) return false;
        return true;
    }

    /** 첫 화면이 물어봄: {supported, perm, on, loc} */
    String btState() {
        try {
            BtLink b = bt();
            boolean loc = true;
            if (Build.VERSION.SDK_INT <= 30 && Build.VERSION.SDK_INT >= 28) {
                android.location.LocationManager lm = (android.location.LocationManager) getSystemService(Context.LOCATION_SERVICE);
                loc = lm == null || lm.isLocationEnabled();
            }
            return new JSONObject().put("supported", b.supported()).put("perm", hasBtPerms()).put("on", b.enabled()).put("loc", loc).toString();
        } catch (Exception e) { return "{}"; }
    }

    /** 권한 → 블루투스 켜기 순서로 준비 (사용자는 '허용'만 누르면 됨) */
    void btPrepare() {
        if (!hasBtPerms()) { requestPermissions(btPerms(), REQ_BT_PERM); return; }
        if (!bt().enabled()) {
            try { startActivityForResult(new android.content.Intent(android.bluetooth.BluetoothAdapter.ACTION_REQUEST_ENABLE), REQ_BT_ON); }
            catch (Exception e) { toast("설정에서 블루투스를 켜 주세요"); }
            return;
        }
        js("window.mrBtState && mrBtState(" + btState() + ")");
    }

    @Override
    public void onRequestPermissionsResult(int req, String[] perms, int[] res) {
        super.onRequestPermissionsResult(req, perms, res);
        if (req != REQ_BT_PERM) return;
        if (hasBtPerms()) { btPrepare(); return; }
        boolean blocked = false;
        for (String p : btPerms()) if (!shouldShowRequestPermissionRationale(p)) blocked = true;
        if (blocked) {
            toast(Build.VERSION.SDK_INT >= 31 ? "설정 › 권한 › 근처 기기를 허용해 주세요" : "설정 › 권한 › 위치를 허용해 주세요 (블루투스 찾기에 필요)");
            try { startActivity(new android.content.Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName()))); } catch (Exception ignored) { }
        }
        js("window.mrBtState && mrBtState(" + btState() + ")");
    }

    @Override
    protected void onActivityResult(int req, int res, android.content.Intent data) {
        super.onActivityResult(req, res, data);
        if (req == REQ_BT_ON) js("window.mrBtState && mrBtState(" + btState() + ")");
    }

    /** 블루투스로 PC 열기: 폰 안의 주소를 열고 BLE가 준비되면 /app 또는 /pair */
    private void openBt(String addr, String name) {
        if (!hasBtPerms() || !bt().enabled()) { btPrepare(); return; }
        BtLink cur = bt();
        final boolean fromFind = btFromFind;
        btFromFind = false;
        boolean here = cur.isLinked() && addr.equals(cur.current());
        if (!here && !btFresh(addr)) {
            // 이 주소는 지금 안 보임: 같은 이름으로 보인 PC가 있으면 그 주소로, 없으면 잠깐 찾아서
            String n = name != null && !name.isEmpty() ? name : nameOf("bt:" + addr);
            String seen = null;
            if (cur.isLinked() && cur.current() != null && sameName(n, btLinkedName)) seen = cur.current(); // 같은 PC에 새 주소로 이미 이어져 있음
            if (seen == null) for (java.util.Map.Entry<String, String> e : btSeen.entrySet()) if (btFresh(e.getKey()) && sameName(n, e.getValue())) { seen = e.getKey(); break; }
            if (seen != null) { btRebind(seen, n); addr = seen; }
            else if (!isUnnamed(n) && !fromFind) { btFind(n, addr); return; }
        }
        String key = "bt:" + addr;
        bt().stopScan();
        try { bt().open(addr); } catch (Exception e) { toast("블루투스를 시작하지 못했어요: " + e.getMessage()); return; }
        // 127.0.0.1 쿠키는 PC마다 같은 이름이라, 다른 PC의 열쇠가 남지 않게 지움 (열쇠는 주소의 ?rk=로)
        CookieManager.getInstance().setCookie("http://127.0.0.1:" + bt().port(), "mm_remote_37882=; Max-Age=0; Path=/");
        CookieManager.getInstance().flush();
        if (bt().isLinked()) {
            String qp = btQrPath;
            btQrPath = null;
            if (qp != null) qrVia(key, qp); else openPc(key, name);
            return;
        }
        btWaiting = key;
        btWaitName = name;
        js("window.mrBtConnecting && mrBtConnecting(" + JSONObject.quote(addr) + ")");
        final String fname = name != null && !name.isEmpty() ? name : nameOf(key);
        ui.postDelayed(() -> {
            if (key.equals(btWaiting)) {
                btWaiting = null;
                // 주소가 바뀌었을 수 있음: 이름으로 한 번 더 찾아서 (이미 찾아서 온 거면 그만)
                if (!fromFind && !isUnnamed(fname) && btQrPath == null) { btFind(fname, key.substring(3)); return; }
                btQrPath = null;
                goHome("블루투스로 PC에 연결하지 못했어요. PC가 가까이 있고 MinePCRemote가 실행 중인지 확인해 주세요.");
            }
        }, 15000);
    }

    // ---------- 저장된 PC: [{ip,name,tok,last}] ----------
    private SharedPreferences prefs() { return getSharedPreferences("pcs", Context.MODE_PRIVATE); }

    private synchronized JSONArray loadPcs() {
        try { return new JSONArray(prefs().getString("list", "[]")); } catch (Exception e) { return new JSONArray(); }
    }

    private synchronized void savePcs(JSONArray a) { prefs().edit().putString("list", a.toString()).apply(); }

    private synchronized JSONObject findPc(JSONArray a, String ip) {
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o != null && ip.equals(o.optString("ip"))) return o;
        }
        return null;
    }

    private synchronized String getTok(String ip) {
        JSONObject o = findPc(loadPcs(), ip);
        String t = o == null ? null : o.optString("tok", "");
        return t == null || t.isEmpty() ? null : t;
    }

    private synchronized void setTok(String ip, String tok) {
        JSONArray a = loadPcs();
        JSONObject o = findPc(a, ip);
        try {
            if (o == null) {
                if (tok == null) return;
                o = new JSONObject().put("ip", ip).put("name", ip.startsWith("bt:") ? "블루투스 PC" : ip).put("last", System.currentTimeMillis());
                a.put(o);
            }
            if (tok == null) o.remove("tok"); else if (tok.equals(o.optString("tok"))) return; else o.put("tok", tok);
        } catch (Exception ignored) { }
        savePcs(a);
    }

    /** 마지막으로 쓴 시각·이름 */
    private synchronized void touch(String ip, String name) {
        JSONArray a = loadPcs();
        JSONObject o = findPc(a, ip);
        if (o == null) return;
        try {
            o.put("last", System.currentTimeMillis());
            if (name != null && !name.isEmpty()) o.put("name", name);
        } catch (Exception ignored) { }
        savePcs(a);
    }

    private synchronized void forget(String ip) {
        BtLink l = bt;
        if (l != null && ip.startsWith("bt:") && ip.substring(3).equals(l.current())) ui.post(this::btDrop);
        JSONArray a = loadPcs(), b = new JSONArray();
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o != null && !ip.equals(o.optString("ip"))) b.put(o);
        }
        savePcs(b);
    }

    static boolean isUnnamed(String n) { return n == null || n.trim().isEmpty() || n.equals("블루투스 PC"); }

    /** 같은 PC 이름인지 (대소문자 무시. 블루투스 광고는 이름이 잘려 올 수 있어서 6글자 이상이면 앞부분이 같아도 같음) */
    static boolean sameName(String a, String b) {
        if (isUnnamed(a) || isUnnamed(b)) return false;
        a = a.trim().toLowerCase(java.util.Locale.ROOT);
        b = b.trim().toLowerCase(java.util.Locale.ROOT);
        if (a.equals(b)) return true;
        String sh = a.length() < b.length() ? a : b, lo = sh == a ? b : a;
        return sh.length() >= 6 && lo.startsWith(sh);
    }

    private synchronized String nameOf(String key) {
        JSONObject o = findPc(loadPcs(), key);
        return o == null ? null : o.optString("name", null);
    }

    /**
     * 블루투스 PC를 이 주소에서 이 이름으로 봤음 → 같은 이름의 다른 주소 블루투스 항목을 이 주소로 합침.
     * 돌려주는 값: 옮겨진 예전 주소 (없으면 null)
     */
    private synchronized String btRebind(String addr, String name) {
        if (isUnnamed(name)) return null;
        String key = "bt:" + addr;
        JSONArray a = loadPcs();
        JSONObject cur = findPc(a, key), best = null;
        List<JSONObject> others = new ArrayList<>();
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o == null) continue;
            String ip = o.optString("ip");
            if (ip.startsWith("bt:") && !ip.equals(key) && sameName(o.optString("name"), name)) others.add(o);
        }
        if (others.isEmpty()) return null;
        for (JSONObject o : others) {
            boolean t = !o.optString("tok", "").isEmpty(), bt0 = best != null && !best.optString("tok", "").isEmpty();
            if (best == null || (t && !bt0) || (t == bt0 && o.optLong("last") > best.optLong("last"))) best = o;
        }
        String old = best.optString("ip").substring(3);
        try {
            if (cur == null) {
                best.put("ip", key);   // 가장 알맞은 예전 항목을 새 주소로 옮김
                others.remove(best);
            } else {
                if (cur.optString("tok", "").isEmpty() && !best.optString("tok", "").isEmpty()) cur.put("tok", best.optString("tok"));
                cur.put("last", Math.max(cur.optLong("last"), best.optLong("last")));
                if (isUnnamed(cur.optString("name"))) cur.put("name", best.optString("name"));
            }
        } catch (Exception ignored) { }
        JSONArray b = new JSONArray();
        for (int i = 0; i < a.length(); i++) { JSONObject o = a.optJSONObject(i); if (o != null && !others.contains(o)) b.put(o); }
        savePcs(b);
        return old;
    }

    /** Wi-Fi 찾기가 끝나면: 저장된 Wi-Fi PC가 예전 주소에서 응답이 없고, 같은 이름의 PC가 새 주소에서 보였으면 옮김 */
    private synchronized boolean movedAll(java.util.Map<String, String> seen) {
        JSONArray a = loadPcs();
        boolean ch = false;
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o == null) continue;
            String ip = o.optString("ip");
            if (ip.startsWith("bt:") || seen.containsKey(ip) || o.optString("tok", "").isEmpty()) continue;
            for (java.util.Map.Entry<String, String> e : seen.entrySet()) {
                if (findPc(a, e.getKey()) == null && sameName(o.optString("name"), e.getValue())) {
                    try { o.put("ip", e.getKey()); ch = true; } catch (Exception ignored) { }
                    break;
                }
            }
        }
        if (ch) savePcs(a);
        return ch;
    }

    // ---------- 같은 네트워크에서 PC 찾기 ----------
    static JSONObject near(String host, String tok) { return near(host, tok, tok != null ? 1200 : 350); }

    static JSONObject near(String host, String tok, int connectMs) { return nearAt(wifiBase(host), host, tok, connectMs); }

    static JSONObject nearAt(String base, String host, String tok, int connectMs) {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(base + "/near" + (tok != null ? "?rk=" + Uri.encode(tok) : "")).openConnection();
            c.setConnectTimeout(connectMs);
            c.setReadTimeout(1200);
            c.setUseCaches(false);
            if (c.getResponseCode() != 200) return null;
            InputStream in = c.getInputStream();
            ByteArrayOutputStream bo = new ByteArrayOutputStream();
            byte[] buf = new byte[2048];
            int n, tot = 0;
            while ((n = in.read(buf)) > 0 && tot < 8192) { bo.write(buf, 0, n); tot += n; }
            JSONObject o = new JSONObject(bo.toString("UTF-8"));
            if (!o.optString("app").contains("PCRemote")) return null;
            return o.put("ip", host);
        } catch (Exception e) {
            return null;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    // ---------- 주소 힌트: 한 번이라도 본 PC의 Wi-Fi 주소 (목록에서 지워도 남김 · 열쇠 없이 주소만) ----------
    private synchronized List<String> hints() {
        List<String> out = new ArrayList<>();
        try { JSONArray a = new JSONArray(prefs().getString("hints", "[]")); for (int i = 0; i < a.length(); i++) out.add(a.optString(i)); } catch (Exception ignored) { }
        return out;
    }

    /** PC가 알려 준 주소(/near 의 ips)와 찾은 주소를 기억 (최근 것 먼저, 24개까지) */
    private synchronized void learn(JSONObject o) {
        if (o == null) return;
        List<String> add = new ArrayList<>();
        String ip = o.optString("ip", "");
        if (isLan(ip) && !ip.equals("127.0.0.1")) add.add(ip);
        JSONArray ips = o.optJSONArray("ips");
        for (int i = 0; ips != null && i < ips.length(); i++) { String x = ips.optString(i); if (isLan(x) && !x.equals("127.0.0.1") && !add.contains(x)) add.add(x); }
        if (add.isEmpty()) return;
        List<String> h = hints();
        boolean same = h.size() >= add.size() && h.subList(0, add.size()).equals(add);
        if (same) return;
        h.removeAll(add);
        h.addAll(0, add);
        while (h.size() > 24) h.remove(h.size() - 1);
        prefs().edit().putString("hints", new JSONArray(h).toString()).apply();
    }

    /** 블루투스로 이어지면: PC에게 Wi-Fi 주소를 물어서 기억하고, Wi-Fi로도 닿는지 바로 확인 */
    private void learnViaBt() {
        final BtLink l = bt;
        if (l == null || l.port() == 0) return;
        new Thread(() -> {
            JSONObject o = nearAt("http://127.0.0.1:" + l.port(), "", null, 3000);
            if (o == null) return;
            JSONArray ips = o.optJSONArray("ips");
            try { o.put("ip", ""); } catch (Exception ignored) { }
            learn(o);
            for (int i = 0; ips != null && i < ips.length(); i++) {
                String ip = ips.optString(i);
                if (!isLan(ip) || ip.equals("127.0.0.1")) continue;
                JSONObject w = near(ip, null, 1500);
                if (w != null) js("window.mrFound && mrFound(" + w + ")");
            }
        }, "btips").start();
    }

    /** 이 폰의 Wi-Fi(또는 핫스팟) 주소들 */
    static List<Inet4Address> myAddrs() {
        List<Inet4Address> out = new ArrayList<>();
        try {
            for (NetworkInterface ni : Collections.list(NetworkInterface.getNetworkInterfaces())) {
                if (!ni.isUp() || ni.isLoopback()) continue;
                String n = ni.getName().toLowerCase();
                if (n.startsWith("rmnet") || n.startsWith("ccmni") || n.startsWith("pdp") || n.startsWith("v4-") || n.startsWith("dummy") || n.startsWith("tun")) continue;
                for (InetAddress a : Collections.list(ni.getInetAddresses())) {
                    if (a instanceof Inet4Address && a.isSiteLocalAddress()) out.add((Inet4Address) a);
                }
            }
        } catch (Exception ignored) { }
        return out;
    }

    private void scan() {
        if (scanning) return;
        scanning = true;
        scanCancel = false;
        new Thread(() -> {
            List<Inet4Address> mine = myAddrs();
            Set<String> hosts = new LinkedHashSet<>(), sure = new LinkedHashSet<>();
            JSONArray saved = loadPcs();
            for (int i = 0; i < saved.length(); i++) { JSONObject o = saved.optJSONObject(i); if (o != null && isLan(o.optString("ip"))) sure.add(o.optString("ip")); }
            sure.addAll(hints());
            sure.remove("127.0.0.1");
            hosts.addAll(sure);
            // 블루투스가 이어져 있으면 같은 2.4GHz를 나눠 써서 Wi-Fi 응답이 늦을 수 있음
            BtLink bl = bt;
            final int sweepMs = bl != null && bl.isLinked() ? 800 : 450;
            Set<String> me = new LinkedHashSet<>();
            for (Inet4Address a : mine) {
                String ip = a.getHostAddress();
                me.add(ip);
                String pre = ip.substring(0, ip.lastIndexOf('.') + 1);
                for (int i = 1; i < 255; i++) hosts.add(pre + i);
            }
            hosts.removeAll(me);
            if (mine.isEmpty()) js("window.mrNoWifi && mrNoWifi()");
            ExecutorService pool = Executors.newFixedThreadPool(48);
            AtomicInteger found = new AtomicInteger();
            final java.util.Map<String, String> seenWifi = new java.util.concurrent.ConcurrentHashMap<>();
            for (String h : hosts) {
                pool.submit(() -> {
                    if (scanCancel) return;
                    JSONObject o = near(h, null, sure.contains(h) ? 1500 : sweepMs);
                    if (o == null) return;
                    found.incrementAndGet();
                    learn(o);
                    seenWifi.put(h, o.optString("name", ""));
                    js("window.mrFound && mrFound(" + o + ")");
                });
            }
            pool.shutdown();
            try { pool.awaitTermination(20, TimeUnit.SECONDS); } catch (InterruptedException ignored) { }
            if (!scanCancel && movedAll(seenWifi)) js("window.mrSaved && mrSaved()");
            scanning = false;
            js("window.mrScanDone && mrScanDone(" + found.get() + ")");
        }, "scan").start();
    }

    // ---------- QR 찍기 ----------
    private void scanQr() {
        try {
            com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions o = new com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions.Builder()
                    .setBarcodeFormats(com.google.mlkit.vision.barcode.common.Barcode.FORMAT_QR_CODE).build();
            com.google.mlkit.vision.codescanner.GmsBarcodeScanning.getClient(this, o).startScan()
                    .addOnSuccessListener(bc -> onQr(bc.getRawValue()))
                    .addOnCanceledListener(() -> { })
                    .addOnFailureListener(e -> toast("QR 스캐너를 열지 못했어요. 6자리 번호로 연결해 주세요."));
        } catch (Throwable t) {
            toast("QR 스캐너를 열지 못했어요. 6자리 번호로 연결해 주세요.");
        }
    }

    private void onQr(String raw) {
        Uri u;
        try { u = Uri.parse(raw == null ? "" : raw.trim()); } catch (Exception e) { u = null; }
        if (u == null || !"http".equals(u.getScheme()) || !isLan(u.getHost())) { toast("Mine-Media의 연결 QR이 아니에요."); return; }
        if (u.getPort() != PORT) {
            toast(u.getPort() == 37852 || u.getPort() == 37862
                    ? "음악·TubeDeck 리모컨의 QR이에요. PC 리모컨(MinePCRemote)의 QR을 찍어 주세요."
                    : "PC 리모컨(MinePCRemote)의 QR을 찍어 주세요.");
            return;
        }
        final String host = u.getHost(), full = raw.trim();
        final String path = (u.getEncodedPath() == null || u.getEncodedPath().isEmpty() ? "/pair" : u.getEncodedPath()) + (u.getEncodedQuery() != null ? "?" + u.getEncodedQuery() : "");
        // 블루투스 PC의 연결 화면에서 찍었으면 블루투스로 (QR 안의 IP는 Wi-Fi 주소라 닿지 않을 수 있음)
        if (pairing != null && pairing.startsWith("bt:") && bt != null && bt.isLinked()) { qrVia(pairing, path); return; }
        toast("연결하는 중…");
        new Thread(() -> {
            boolean wifi = near(host, null) != null;
            ui.post(() -> {
                if (wifi) {
                    if (bt != null && bt.current() != null) btDrop();
                    pairing = host; pairingName = null; clearNext = true; web.loadUrl(full); return;
                }
                // Wi-Fi로는 닿지 않음 → 블루투스로 (연결 중이거나 찾은 PC가 하나뿐이면)
                if (bt != null && bt.current() != null) {
                    String k = "bt:" + bt.current();
                    if (bt.isLinked()) qrVia(k, path); else { btQrPath = path; btWaiting = k; toast("블루투스로 연결하는 중…"); }
                    return;
                }
                if (btSeen.size() == 1) {
                    String a = btSeen.keySet().iterator().next();
                    btQrPath = path;
                    openBt(a, btSeen.get(a));
                    return;
                }
                toast(btSeen.isEmpty()
                        ? "QR의 주소(" + host + ")에 닿지 않아요. 폰과 PC가 같은 Wi-Fi에 있는지 확인하거나, 블루투스로 찾은 PC를 눌러 연결해 주세요."
                        : "블루투스로 찾은 PC를 먼저 누른 뒤, 연결 화면에서 [QR 찍기]를 눌러 주세요.");
            });
        }, "qr").start();
    }

    /** QR의 연결 주소(/pair?k=…)를 이 PC 길(Wi-Fi 또는 블루투스)로 엶 */
    private void qrVia(String key, String path) {
        stopScans();
        pairing = key;
        pairingName = null;
        clearNext = true;
        web.loadUrl(base(key) + path);
    }

    private void toast(String m) { js("window.toast && toast(" + JSONObject.quote(m) + ")"); }

    private void js(String code) { ui.post(() -> { if (web != null) web.evaluateJavascript(code, null); }); }

    private android.app.AlertDialog.Builder dlg() {
        return new android.app.AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert);
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() { handleBack(); }

    private void handleBack() {
        if (web == null) { finish(); return; }
        String u = web.getUrl();
        if (u == null || u.startsWith(HOME)) { finish(); return; }
        // 화면 안에 열린 창(설정 등)이 있으면 그것부터 닫음
        web.evaluateJavascript("(window.mmBack && mmBack()) ? 1 : 0", r -> {
            if ("1".equals(r)) return;
            if (web.canGoBack()) web.goBack();
            else { pairing = null; web.loadUrl(HOME); }
        });
    }

    @Override
    protected void onPause() {
        super.onPause();
        CookieManager.getInstance().flush();
        if (bt != null) bt.stopScan(); // 앱을 내리면 찾기도 멈춤
        if (web != null) web.evaluateJavascript("window.mrPause && mrPause()", null);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (web != null) web.evaluateJavascript("window.mrResume && mrResume()", null);
    }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration c) {
        super.onConfigurationChanged(c);
        if (web != null) ui.postDelayed(() -> web.evaluateJavascript("window.dispatchEvent(new Event('resize'))", null), 300);
    }

    @Override
    protected void onDestroy() {
        if (bt != null) { bt.stopScan(); bt.close(); }
        if (web != null) web.destroy();
        super.onDestroy();
    }

    /** 첫 화면(home.html)에서 부르는 함수: window.MRAndroid.xxx() */
    class Bridge {
        @JavascriptInterface
        public String saved() {
            JSONArray a = loadPcs(), out = new JSONArray();
            for (int i = 0; i < a.length(); i++) {
                JSONObject o = a.optJSONObject(i);
                if (o == null) continue;
                try {
                    out.put(new JSONObject().put("ip", o.optString("ip")).put("name", o.optString("name")).put("last", o.optLong("last")).put("paired", !o.optString("tok", "").isEmpty()));
                } catch (Exception ignored) { }
            }
            return out.toString();
        }

        @JavascriptInterface
        public void scan() { MainActivity.this.scan(); }

        /** 저장된 PC가 켜져 있는지 (열쇠도 아직 맞는지) → mrProbe(ip, {..}|null) */
        @JavascriptInterface
        public void probe(String ip) {
            if (!isLan(ip)) return;
            new Thread(() -> {
                JSONObject o = near(ip, getTok(ip));
                if (o != null) touchName(ip, o.optString("name"));
                js("window.mrProbe && mrProbe(" + JSONObject.quote(ip) + "," + (o == null ? "null" : o.toString()) + ")");
            }, "probe").start();
        }

        @JavascriptInterface
        public void open(String ip, String name) {
            if (!isLan(ip)) { toast("집 안 네트워크의 주소만 쓸 수 있어요 (예: 192.168.0.10)"); return; }
            ui.post(() -> openPc(ip, name));
        }

        @JavascriptInterface
        public void forget(String ip) { MainActivity.this.forget(ip); }

        /** 첫 화면의 작은 설정 (PC마다 고른 연결 길 등) */
        @JavascriptInterface
        public String pref(String k) { return getSharedPreferences("ui", Context.MODE_PRIVATE).getString(k, ""); }

        @JavascriptInterface
        public void setPref(String k, String v) { getSharedPreferences("ui", Context.MODE_PRIVATE).edit().putString(k, v).apply(); }

        @JavascriptInterface
        public String btState() { return MainActivity.this.btState(); }

        /** 지금 블루투스로 이어진 PC 주소 (없으면 "") */
        @JavascriptInterface
        public String btLinked() { BtLink b = bt; return b != null && b.isLinked() && b.current() != null ? b.current() : ""; }

        @JavascriptInterface
        public String btLinkedName() { return btLinkedName == null ? "" : btLinkedName; }

        @JavascriptInterface
        public void btPrepare() { ui.post(MainActivity.this::btPrepare); }

        @JavascriptInterface
        public void btScan() {
            ui.post(() -> { if (hasBtPerms() && bt().enabled()) { btSeen.clear(); btSeenAt.clear(); bt().scan(10000); } else js("window.mrBtScanDone && mrBtScanDone()"); });
        }

        @JavascriptInterface
        public void btOpen(String addr, String name) {
            if (addr == null || !addr.matches("[0-9A-Fa-f:]{17}")) return;
            ui.post(() -> openBt(addr.toUpperCase(), name));
        }

        /** PC 화면(/app, PC 리모컨)에서: PC 고르기 화면(첫 화면)으로 */
        @JavascriptInterface
        public void home() { ui.post(() -> { pairing = null; btWaiting = null; btQrPath = null; if (web != null) web.loadUrl(HOME); }); }

        @JavascriptInterface
        public void qr() { ui.post(MainActivity.this::scanQr); }

        @JavascriptInterface
        public String me() {
            StringBuilder sb = new StringBuilder();
            for (Inet4Address a : myAddrs()) { if (sb.length() > 0) sb.append(", "); sb.append(a.getHostAddress()); }
            return sb.toString();
        }

        @JavascriptInterface
        public String version() {
            try { return getPackageManager().getPackageInfo(getPackageName(), 0).versionName; } catch (Exception e) { return ""; }
        }
    }

    /** 같은 이름(PC 이름)의 다른 항목이 가진 열쇠 */
    private synchronized String tokByName(String key, String name) {
        JSONArray a = loadPcs();
        JSONObject me = findPc(a, key);
        String n = me != null ? me.optString("name", "") : "";
        if ((n.isEmpty() || n.equals(key) || n.equals("블루투스 PC")) && name != null) n = name;
        if (n == null || n.isEmpty()) return null;
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o == null || key.equals(o.optString("ip")) || !n.equals(o.optString("name"))) continue;
            String t = o.optString("tok", "");
            if (!t.isEmpty()) return t;
        }
        return null;
    }

    private synchronized void touchName(String ip, String name) {
        if (name == null || name.isEmpty()) return;
        JSONArray a = loadPcs();
        JSONObject o = findPc(a, ip);
        if (o == null || name.equals(o.optString("name"))) return;
        try { o.put("name", name); } catch (Exception ignored) { }
        savePcs(a);
    }
}
