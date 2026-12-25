package com.octopusy.tubedeck;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.Handler;
import android.os.Looper;
import android.webkit.CookieManager;
import android.webkit.WebView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.security.SecureRandom;
import java.util.HashSet;
import java.util.Set;

/**
 * TubeDeck 에 로그인돼 있고 '로그인 정보 함께 보내기'(기본 켬)가 켜져 있으면 앱 화면의 유튜브(브라우저 모드 공식 플레이어·퍼가기 막힌 영상의 유튜브 화면)도
 * 같은 계정으로 (12-25 사용자). 엔진 /api/applogin 은 이 앱이 만든 열쇠(TD_APPKEY)를 아는 쪽만 받음 — 같은 폰의 다른 앱은 못 받음.
 * 로그아웃·계정 바꾸기·설정 끄기도 따라감 (앱이 앞에 있을 때 20초마다 비교만).
 */
final class LoginSync {
    private static final Handler ui = new Handler(Looper.getMainLooper());
    private static String key;
    private static String sig; // 화면에 넣은 로그인 (null: 아직 안 맞춤)
    private static boolean running;

    static synchronized String key(Context ctx) {
        if (key != null) return key;
        SharedPreferences p = ctx.getSharedPreferences("td_login", Context.MODE_PRIVATE);
        String k = p.getString("key", "");
        if (k.length() < 32) {
            byte[] b = new byte[24];
            new SecureRandom().nextBytes(b);
            StringBuilder sb = new StringBuilder();
            for (byte x : b) sb.append(String.format("%02x", x));
            k = sb.toString();
            p.edit().putString("key", k).apply();
        }
        key = k;
        return k;
    }

    static void start(WebView web) {
        try { CookieManager.getInstance().setAcceptCookie(true); CookieManager.getInstance().setAcceptThirdPartyCookies(web, true); } catch (Exception ignored) { } // 공식 플레이어는 TubeDeck 화면 안의 다른 곳(iframe)
        if (running) return;
        running = true;
        Context app = web.getContext().getApplicationContext();
        Runnable tick = new Runnable() {
            @Override public void run() {
                new Thread(() -> check(app), "login-sync").start();
                ui.postDelayed(this, 20000);
            }
        };
        ui.postDelayed(tick, 1500);
    }

    private static void check(Context ctx) {
        try {
            HttpURLConnection c = (HttpURLConnection) new URL(MainActivity.BASE + "api/applogin").openConnection();
            c.setConnectTimeout(3000);
            c.setReadTimeout(5000);
            c.setRequestProperty("X-TD-App", key(ctx));
            if (c.getResponseCode() != 200) { c.disconnect(); return; }
            String body;
            try (InputStream in = c.getInputStream()) {
                java.io.ByteArrayOutputStream o = new java.io.ByteArrayOutputStream();
                byte[] b = new byte[8192];
                int n;
                while ((n = in.read(b)) > 0) o.write(b, 0, n);
                body = o.toString("UTF-8");
            } finally { c.disconnect(); }
            JSONObject o = new JSONObject(body);
            String s = o.optString("sig", "");
            if (s.equals(sig)) return;
            JSONArray arr = o.optJSONArray("cookies");
            ui.post(() -> apply(ctx, s, arr));
        } catch (Exception ignored) { }
    }

    private static String host(String domain) { return domain.startsWith(".") ? domain.substring(1) : domain; }

    private static void apply(Context ctx, String s, JSONArray arr) {
        CookieManager cm = CookieManager.getInstance();
        SharedPreferences p = ctx.getSharedPreferences("td_login", Context.MODE_PRIVATE);
        // 예전에 넣은 것 지우기 (로그아웃·계정 바꾸기·처음 켤 때 — 앱이 꺼져 있는 동안 로그아웃했을 수 있음)
        for (String e : p.getStringSet("set", new HashSet<>())) {
            String[] f = e.split("\t", 3);
            if (f.length < 3) continue;
            String d = f[1];
            cm.setCookie("https://" + host(d) + f[2], f[0] + "=; Max-Age=0; Path=" + f[2] + (d.startsWith(".") ? "; Domain=" + d : ""));
        }
        Set<String> now = new HashSet<>();
        long t = System.currentTimeMillis() / 1000;
        for (int i = 0; arr != null && i < arr.length(); i++) {
            JSONObject k = arr.optJSONObject(i);
            if (k == null) continue;
            String name = k.optString("name"), d = k.optString("domain"), path = k.optString("path", "/");
            if (name.isEmpty() || d.isEmpty()) continue;
            StringBuilder h = new StringBuilder(name).append('=').append(k.optString("value")).append("; Path=").append(path);
            if (d.startsWith(".") && !name.startsWith("__Host-")) h.append("; Domain=").append(d);
            double exp = k.optDouble("expires", 0);
            if (exp > t) h.append("; Max-Age=").append((long) exp - t);
            if (k.optBoolean("secure")) h.append("; Secure; SameSite=None"); // 공식 플레이어는 다른 곳 안(iframe)이라 SameSite=None
            if (k.optBoolean("httpOnly")) h.append("; HttpOnly");
            cm.setCookie("https://" + host(d) + path, h.toString());
            now.add(name + "\t" + d + "\t" + path);
        }
        cm.flush();
        p.edit().putStringSet("set", now).apply();
        sig = s;
    }
}
