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
import java.util.HashMap;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;

/**
 * TubeDeck 로그인과 앱 화면의 유튜브(브라우저 모드 공식 플레이어·퍼가기 막힌 영상의 유튜브 화면) 로그인을 맞춤 (12-25 사용자).
 * 20초마다 화면의 유튜브 쿠키를 엔진 /api/applogin 에 보내고, 엔진(appLoginSync)이 정함:
 *  같은 계정이면 화면에서 바뀐 값(구글이 돌린 것)을 TubeDeck 으로 · TubeDeck 이 로그인 안 됐는데 화면에서 스스로 로그인했으면 그것을 TubeDeck 로그인으로 ·
 *  그 밖(TubeDeck 에서 로그인·로그아웃·계정 바꿈)은 TubeDeck 것을 화면으로. '로그인 정보 함께 보내기'를 따름.
 * /api/applogin 은 이 앱이 만든 열쇠(TD_APPKEY)를 아는 쪽만 받음 — 같은 폰의 다른 앱은 못 받음.
 */
final class LoginSync {
    private static final Handler ui = new Handler(Looper.getMainLooper());
    private static String key;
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

    private static boolean jsCookie(String n) { return n.contains("APISID") || n.equals("PREF"); }

    private static void check(Context ctx) {
        try {
            SharedPreferences p = ctx.getSharedPreferences("td_login", Context.MODE_PRIVATE);
            String applied = p.getString("applied", "");
            Map<String, String[]> known = new HashMap<>(); // 이름 → 넣을 때의 domain·path
            for (String e : p.getStringSet("set", new HashSet<>())) {
                String[] f = e.split("\t", 3);
                if (f.length == 3) known.put(f[0], new String[]{f[1], f[2]});
            }
            JSONArray win = new JSONArray();
            String raw = CookieManager.getInstance().getCookie("https://www.youtube.com/");
            if (raw != null) for (String part : raw.split(";")) {
                int i = part.indexOf('=');
                if (i <= 0) continue;
                String name = part.substring(0, i).trim(), val = part.substring(i + 1).trim();
                if (name.isEmpty()) continue;
                String[] k = known.get(name);
                JSONObject o = new JSONObject();
                o.put("name", name).put("value", val)
                        .put("domain", k != null ? k[0] : (name.startsWith("__Host-") ? "www.youtube.com" : ".youtube.com"))
                        .put("path", k != null ? k[1] : "/")
                        .put("secure", true).put("httpOnly", !jsCookie(name)); // 안드로이드는 이름·값만 읽힘 (만료일은 엔진이 원래 것을 씀)
                win.put(o);
            }
            JSONObject req = new JSONObject().put("applied", applied).put("cookies", win);
            HttpURLConnection c = (HttpURLConnection) new URL(MainActivity.BASE + "api/applogin").openConnection();
            c.setConnectTimeout(3000);
            c.setReadTimeout(5000);
            c.setRequestMethod("POST");
            c.setDoOutput(true);
            c.setRequestProperty("Content-Type", "application/json");
            c.setRequestProperty("X-TD-App", key(ctx));
            try (java.io.OutputStream out = c.getOutputStream()) { out.write(req.toString().getBytes("UTF-8")); }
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
            if (!o.optBoolean("apply")) {
                if (!s.equals(applied)) p.edit().putString("applied", s).apply();
                return;
            }
            JSONArray arr = o.optJSONArray("cookies");
            ui.post(() -> apply(ctx, s, arr, win));
        } catch (Exception ignored) { }
    }

    private static String host(String domain) { return domain.startsWith(".") ? domain.substring(1) : domain; }

    private static void apply(Context ctx, String s, JSONArray arr, JSONArray win) {
        CookieManager cm = CookieManager.getInstance();
        SharedPreferences p = ctx.getSharedPreferences("td_login", Context.MODE_PRIVATE);
        // 화면의 지금 유튜브 로그인 지우기 (로그아웃·계정 바꾸기)
        for (int i = 0; win != null && i < win.length(); i++) {
            JSONObject k = win.optJSONObject(i);
            if (k == null) continue;
            String d = k.optString("domain"), path = k.optString("path", "/"), name = k.optString("name");
            cm.setCookie("https://" + host(d) + path, name + "=; Max-Age=0; Path=" + path + (d.startsWith(".") && !name.startsWith("__Host-") ? "; Domain=" + d : ""));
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
        p.edit().putStringSet("set", now).putString("applied", s).apply();
    }

    // ---- Firefox 엔진 앱 화면 (GkScreen): 쿠키는 내장 확장(bg.js 의 cookies)으로 읽고 넣음. 맞춘 표시는 WebView 판과 따로(appliedG) ----
    private static boolean runningGk;

    static void startGk(Context app, GkScreen g) {
        if (runningGk) return;
        runningGk = true;
        Runnable tick = new Runnable() {
            @Override public void run() {
                new Thread(() -> checkGk(app, g), "login-sync").start();
                ui.postDelayed(this, 20000);
            }
        };
        ui.postDelayed(tick, 3000);
    }

    private static Object bgWait(GkScreen g, JSONObject m, long ms) {
        final Object[] out = new Object[1];
        final java.util.concurrent.CountDownLatch l = new java.util.concurrent.CountDownLatch(1);
        g.bg(m, v -> { out[0] = v; l.countDown(); });
        try { l.await(ms, java.util.concurrent.TimeUnit.MILLISECONDS); } catch (InterruptedException ignored) { }
        return out[0];
    }

    private static void checkGk(Context ctx, GkScreen g) {
        try {
            Object r = bgWait(g, new JSONObject().put("t", "ck-get"), 9000);
            if (!(r instanceof JSONArray)) { if (r != null) android.util.Log.w("TDGk", "로그인 읽기: " + r); return; }
            JSONArray win = (JSONArray) r;
            SharedPreferences p = ctx.getSharedPreferences("td_login", Context.MODE_PRIVATE);
            String applied = p.getString("appliedG", "");
            JSONObject o = post(ctx, applied, win);
            if (o == null) return;
            String sig = o.optString("sig", "");
            if (!o.optBoolean("apply")) {
                if (!sig.equals(applied)) p.edit().putString("appliedG", sig).apply();
                return;
            }
            JSONArray arr = o.optJSONArray("cookies");
            Object res = bgWait(g, new JSONObject().put("t", "ck-set").put("clear", win).put("set", arr == null ? new JSONArray() : arr), 9000);
            android.util.Log.i("TDGk", "로그인 맞춤: " + res);
            if (res instanceof JSONObject && !((JSONObject) res).has("err")) p.edit().putString("appliedG", sig).apply();
        } catch (Exception e) { android.util.Log.w("TDGk", "로그인 맞춤: " + e); }
    }

    private static JSONObject post(Context ctx, String applied, JSONArray cookies) throws Exception {
        JSONObject req = new JSONObject().put("applied", applied).put("cookies", cookies);
        HttpURLConnection c = (HttpURLConnection) new URL(MainActivity.BASE + "api/applogin").openConnection();
        c.setConnectTimeout(3000);
        c.setReadTimeout(5000);
        c.setRequestMethod("POST");
        c.setDoOutput(true);
        c.setRequestProperty("Content-Type", "application/json");
        c.setRequestProperty("X-TD-App", key(ctx));
        try (java.io.OutputStream out = c.getOutputStream()) { out.write(req.toString().getBytes("UTF-8")); }
        if (c.getResponseCode() != 200) { c.disconnect(); return null; }
        try (InputStream in = c.getInputStream()) {
            java.io.ByteArrayOutputStream o = new java.io.ByteArrayOutputStream();
            byte[] b = new byte[8192];
            int n;
            while ((n = in.read(b)) > 0) o.write(b, 0, n);
            return new JSONObject(o.toString("UTF-8"));
        } finally { c.disconnect(); }
    }
}
