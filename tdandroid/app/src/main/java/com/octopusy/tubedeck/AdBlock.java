package com.octopusy.tubedeck;

import android.os.Handler;
import android.os.Looper;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;

import androidx.webkit.ScriptHandler;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayInputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.WeakHashMap;
import java.util.regex.Pattern;

/**
 * 브라우저 모드 광고 차단 (12-25 사용자, 안드로이드): 엔진(adblock.go)이 하루에 한 번 공개 목록(AdGuard)에서 받아 바꿔 둔 규칙을
 * /api/adblock 으로 받아 씀 → 앱을 고치지 않아도 규칙이 계속 새것으로.
 *  · 유튜브 화면(공식 플레이어 iframe · 퍼가기 막힌 영상의 m.youtube.com)에 시작 스크립트로: 앱 안 기본(web/adblock-base.js) + 받아 온 것
 *  · 광고 주소는 요청을 가로채 빈 응답으로 (shouldInterceptRequest)
 */
final class AdBlock {
    static final Set<String> ORIGINS = new HashSet<>(java.util.Arrays.asList(
            "https://www.youtube.com", "https://m.youtube.com", "https://www.youtube-nocookie.com"));
    private static volatile List<Pattern> block = new ArrayList<>();
    private static volatile String script = "";
    private static long at = -1;
    private static final Handler ui = new Handler(Looper.getMainLooper());
    private static final WeakHashMap<WebView, ScriptHandler> handlers = new WeakHashMap<>();

    static boolean supported() { return WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT); }

    /** 광고 주소면 빈 응답 (안 막으면 null) */
    static WebResourceResponse intercept(String url) {
        if (url == null || !(url.startsWith("https://") || url.startsWith("http://"))) return null;
        for (Pattern p : block) {
            if (p.matcher(url).find()) return new WebResourceResponse("text/plain", "utf-8", 204, "No Content", new java.util.HashMap<>(), new ByteArrayInputStream(new byte[0]));
        }
        return null;
    }

    /** 지금 스크립트 (부르기 전에 load) */
    static String script() { return script; }

    private static String get(String path) throws Exception {
        HttpURLConnection c = (HttpURLConnection) new URL(MainActivity.BASE + path).openConnection();
        c.setConnectTimeout(3000);
        c.setReadTimeout(5000);
        try (InputStream in = c.getInputStream()) {
            java.io.ByteArrayOutputStream o = new java.io.ByteArrayOutputStream();
            byte[] b = new byte[16384];
            int n;
            while ((n = in.read(b)) > 0) o.write(b, 0, n);
            return o.toString("UTF-8");
        } finally { c.disconnect(); }
    }

    /** 엔진에서 받아 옴 (바뀌었으면 true). 화면 줄이 아닌 곳에서 부름 */
    static synchronized boolean load() {
        try {
            JSONObject o = new JSONObject(get("api/adblock"));
            long a = o.optLong("at", 0);
            if (a == at && !script.isEmpty()) return false;
            String base = get("adblock-base.js");
            List<Pattern> ps = new ArrayList<>();
            JSONArray arr = o.optJSONArray("block");
            for (int i = 0; arr != null && i < arr.length(); i++) {
                try { ps.add(Pattern.compile(arr.getString(i))); } catch (Exception ignored) { }
            }
            block = ps;
            script = base + "\n;\n" + o.optString("script", "");
            at = a;
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /** 이 화면의 유튜브 쪽(모든 프레임)에 시작 스크립트로 붙임 (extra: 앞에 붙일 것) */
    static void attach(WebView w, String extra) {
        if (w == null || !supported()) return;
        ScriptHandler old = handlers.remove(w);
        if (old != null) try { old.remove(); } catch (Exception ignored) { }
        String s = (extra == null ? "" : extra + "\n;\n") + script;
        if (s.trim().isEmpty()) return;
        try { handlers.put(w, WebViewCompat.addDocumentStartJavaScript(w, s, ORIGINS)); } catch (Exception ignored) { }
    }

    /** 엔진이 준비된 뒤: 받아 와서 붙임 (새 규칙은 다음에 열리는 유튜브 화면부터) */
    static void refreshAsync(WebView w) {
        new Thread(() -> {
            boolean changed = load();
            if (changed || !handlers.containsKey(w)) ui.post(() -> attach(w, null));
        }, "adblock").start();
    }
}
