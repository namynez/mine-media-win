package com.octopusy.tubedeck;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.webkit.CookieManager;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * 방송사(MBC·SBS) 로그인 화면. 사용자가 방송사 페이지에 직접 로그인하고 [로그인 완료]를 누르면,
 * 그 사이트 쿠키만 앱 안의 TubeDeck 엔진에 넘김 (비밀번호는 방송사 페이지에만 입력되고 앱은 보지 않음).
 */
public class LoginActivity extends Activity {
    static final String EXTRA_SITE = "site";

    private WebView web;
    private String site, name, domain;
    private String[] cookieUrls;
    private Button done;
    private final Handler ui = new Handler(Looper.getMainLooper());

    static String[] siteInfo(String key) {
        // { 이름, 도메인, 로그인 주소 }
        if ("mbc".equals(key)) return new String[]{"MBC", "imbc.com", "https://member.imbc.com/Login/Login.aspx"};
        if ("sbs".equals(key)) return new String[]{"SBS", "sbs.co.kr", "https://join.sbs.co.kr/login/login.do?returnUrl=https%3A%2F%2Fwww.sbs.co.kr%2Flive%2FS01"};
        return null;
    }

    static String[] cookieUrls(String key) {
        if ("mbc".equals(key)) return new String[]{"https://imbc.com/", "https://www.imbc.com/", "https://member.imbc.com/", "https://onair.imbc.com/", "https://playvod.imbc.com/", "https://control.imbc.com/"};
        if ("sbs".equals(key)) return new String[]{"https://sbs.co.kr/", "https://www.sbs.co.kr/", "https://join.sbs.co.kr/", "https://apis.sbs.co.kr/", "https://allvod.sbs.co.kr/", "https://static.apis.sbs.co.kr/"};
        return new String[0];
    }

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        site = getIntent().getStringExtra(EXTRA_SITE);
        String[] info = siteInfo(site);
        if (info == null) { finish(); return; }
        name = info[0]; domain = info[1];
        cookieUrls = cookieUrls(site);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Color.parseColor("#0b0b10"));
        root.setOnApplyWindowInsetsListener((v, in) -> {
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                v.setPadding(i.left, i.top, i.right, i.bottom);
            } else {
                v.setPadding(in.getSystemWindowInsetLeft(), in.getSystemWindowInsetTop(), in.getSystemWindowInsetRight(), in.getSystemWindowInsetBottom());
            }
            return in;
        });

        LinearLayout bar = new LinearLayout(this);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        int p = dp(10);
        bar.setPadding(p, p / 2, p, p / 2);
        Button close = new Button(this);
        close.setText("닫기");
        close.setOnClickListener(v -> { setResult(RESULT_CANCELED); finish(); });
        TextView title = new TextView(this);
        title.setText(name + " 로그인");
        title.setTextColor(Color.WHITE);
        title.setTextSize(17);
        title.setPadding(p, 0, p, 0);
        done = new Button(this);
        done.setText("로그인 완료");
        done.setOnClickListener(v -> finishLogin());
        bar.addView(close);
        bar.addView(title, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        bar.addView(done);
        root.addView(bar);

        TextView hint = new TextView(this);
        hint.setText("아래 " + name + " 페이지에서 직접 로그인한 뒤 [로그인 완료]를 누르세요. 비밀번호는 " + name + " 페이지에만 입력되고 TubeDeck은 보지 않아요.");
        hint.setTextColor(Color.parseColor("#9a9aaa"));
        hint.setTextSize(12.5f);
        hint.setPadding(p, 0, p, p / 2);
        root.addView(hint);

        ProgressBar prog = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
        prog.setMax(100);
        root.addView(prog, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(3)));

        web = new WebView(this);
        root.addView(web, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
        setContentView(root);

        CookieManager.getInstance().setAcceptCookie(true);
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setSupportMultipleWindows(false);
        s.setJavaScriptCanOpenWindowsAutomatically(false);
        web.setWebViewClient(new WebViewClient());
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onProgressChanged(WebView v, int n) {
                prog.setProgress(n);
                prog.setVisibility(n >= 100 ? android.view.View.INVISIBLE : android.view.View.VISIBLE);
            }
        });
        web.loadUrl(info[2]);
    }

    private int dp(int v) { return Math.round(v * getResources().getDisplayMetrics().density); }

    /** 이 방송사 도메인의 쿠키를 모아 엔진에 넘김 */
    private void finishLogin() {
        done.setEnabled(false);
        done.setText("확인 중…");
        CookieManager cm = CookieManager.getInstance();
        cm.flush();
        Map<String, String> all = new LinkedHashMap<>();
        for (String u : cookieUrls) {
            String c = cm.getCookie(u);
            if (c == null) continue;
            for (String part : c.split(";")) {
                int eq = part.indexOf('=');
                if (eq <= 0) continue;
                all.put(part.substring(0, eq).trim(), part.substring(eq + 1).trim());
            }
        }
        new Thread(() -> {
            boolean ok = false;
            try {
                JSONArray arr = new JSONArray();
                for (Map.Entry<String, String> e : all.entrySet()) {
                    JSONObject o = new JSONObject();
                    o.put("name", e.getKey());
                    o.put("value", e.getValue());
                    o.put("domain", "." + domain);
                    o.put("path", "/");
                    o.put("secure", true);
                    arr.put(o);
                }
                String res = post(MainActivity.BASE + "api/tv/cookies?site=" + site, arr.toString());
                ok = new JSONObject(res).optBoolean("ok");
            } catch (Exception ignored) { }
            final boolean fok = ok;
            ui.post(() -> {
                if (!fok) {
                    done.setEnabled(true);
                    done.setText("로그인 완료");
                    android.widget.Toast.makeText(this, "아직 로그인이 확인되지 않았어요. 로그인을 마친 뒤 다시 눌러 주세요.", android.widget.Toast.LENGTH_LONG).show();
                    return;
                }
                setResult(RESULT_OK, new Intent().putExtra("name", name).putExtra("ok", true));
                finish();
            });
        }, "tv-login").start();
    }

    static String post(String url, String body) throws Exception {
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setRequestMethod("POST");
        c.setDoOutput(true);
        c.setConnectTimeout(3000);
        c.setReadTimeout(30000);
        c.setRequestProperty("Content-Type", "application/json");
        try (OutputStream o = c.getOutputStream()) { o.write(body.getBytes(StandardCharsets.UTF_8)); }
        String r = readAll(c.getInputStream());
        c.disconnect();
        return r;
    }

    static String readAll(java.io.InputStream in) throws java.io.IOException {
        java.io.ByteArrayOutputStream bo = new java.io.ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        for (int n; (n = in.read(buf)) > 0; ) bo.write(buf, 0, n);
        in.close();
        return new String(bo.toByteArray(), StandardCharsets.UTF_8);
    }

    /** 로그아웃: 이 방송사 쿠키를 앱 WebView 에서도 지움 (다음 로그인 때 로그인 화면이 다시 나오게) */
    static void clearSite(String key) {
        CookieManager cm = CookieManager.getInstance();
        String[] info = siteInfo(key);
        if (info == null) return;
        for (String u : cookieUrls(key)) {
            String c = cm.getCookie(u);
            if (c == null) continue;
            for (String part : c.split(";")) {
                int eq = part.indexOf('=');
                if (eq <= 0) continue;
                String n = part.substring(0, eq).trim();
                cm.setCookie(u, n + "=; Max-Age=0; Path=/");
                cm.setCookie(u, n + "=; Max-Age=0; Path=/; Domain=." + info[1]);
            }
        }
        cm.flush();
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onBackPressed() {
        if (web != null && web.canGoBack()) web.goBack();
        else super.onBackPressed();
    }

    @Override
    protected void onDestroy() {
        if (web != null) web.destroy();
        super.onDestroy();
    }
}
