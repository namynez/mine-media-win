package com.octopusy.tubedeck;

import android.util.Log;
import android.webkit.JavascriptInterface;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.lang.reflect.Method;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.HashMap;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Firefox 엔진 앱 화면의 window.TDAndroid → MainActivity.Bridge (WebView 판의 addJavascriptInterface 대신).
 * 앱 안 작은 HTTP 다리(127.0.0.1 의 아무 빈 포트, 앱을 켤 때마다 새 열쇠)로 확장 쪽 스크립트(page.js)가 바로(동기) 부르고 답을 받음.
 * 열쇠는 앱이 연 화면 주소(?tdb=포트-열쇠)로만 건넴 → 같은 폰의 다른 앱은 부를 수 없음.
 * WebView 판과 같이 다리 함수는 화면 줄이 아닌 줄에서 불림 (화면 일은 함수 안에서 ui.post).
 */
final class GkBridge {
    private static final String TAG = "TDGk";
    final int port;
    final String token;
    private final Object target;
    private final Map<String, Method> methods = new HashMap<>();
    private final ServerSocket ss;
    private final ExecutorService pool = Executors.newCachedThreadPool();

    GkBridge(Object target, Set<String> skip) throws Exception {
        this.target = target;
        for (Method m : target.getClass().getDeclaredMethods()) {
            if (m.isAnnotationPresent(JavascriptInterface.class) && !skip.contains(m.getName())) { m.setAccessible(true); methods.put(m.getName(), m); }
        }
        byte[] b = new byte[24];
        new SecureRandom().nextBytes(b);
        StringBuilder sb = new StringBuilder();
        for (byte x : b) sb.append(String.format("%02x", x));
        token = sb.toString();
        ss = new ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"));
        port = ss.getLocalPort();
        Thread t = new Thread(() -> {
            while (!ss.isClosed()) {
                try { Socket s = ss.accept(); pool.execute(() -> handle(s)); } catch (Exception e) { if (!ss.isClosed()) Log.w(TAG, "다리: " + e); }
            }
        }, "gk-bridge");
        t.setDaemon(true);
        t.start();
        Log.i(TAG, "다리 " + port + " 함수 " + methods.size() + "개");
    }

    void close() {
        try { ss.close(); } catch (Exception ignored) { }
        pool.shutdown();
    }

    /** 화면 주소에 다리 주소·열쇠를 붙임 (BASE 뒤, # 앞) */
    String tag(String url) {
        if (url == null || !url.startsWith(MainActivity.BASE)) return url;
        String rest = url.substring(MainActivity.BASE.length());
        int h = rest.indexOf('#');
        String path = h < 0 ? rest : rest.substring(0, h), hash = h < 0 ? "" : rest.substring(h);
        if (path.contains("tdb=")) return url;
        return MainActivity.BASE + path + (path.contains("?") ? "&" : "?") + "tdb=" + port + "-" + token + hash;
    }

    private static String line(InputStream in) throws Exception {
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        int c;
        while ((c = in.read()) >= 0) { if (c == '\n') break; if (c != '\r') o.write(c); if (o.size() > 8192) break; }
        return o.toString("UTF-8");
    }

    private void handle(Socket s) {
        try (Socket sock = s) {
            sock.setSoTimeout(15000);
            InputStream in = new BufferedInputStream(sock.getInputStream());
            String first = line(in);
            int len = 0;
            for (String h = line(in); !h.isEmpty(); h = line(in)) {
                int i = h.indexOf(':');
                if (i > 0 && h.substring(0, i).trim().equalsIgnoreCase("content-length")) len = Integer.parseInt(h.substring(i + 1).trim());
            }
            String[] p = first.split(" ");
            String method = p.length > 0 ? p[0] : "", path = p.length > 1 ? p[1] : "";
            if (method.equals("OPTIONS")) { reply(sock, 204, ""); return; }
            if (!path.equals("/c?k=" + token)) { reply(sock, 403, "{}"); return; }
            byte[] body = new byte[Math.max(0, Math.min(len, 64 << 20))];
            int got = 0;
            while (got < body.length) { int n = in.read(body, got, body.length - got); if (n < 0) break; got += n; }
            JSONObject req = new JSONObject(new String(body, 0, got, StandardCharsets.UTF_8));
            String n = req.optString("n");
            JSONArray a = req.optJSONArray("a");
            if (a == null) a = new JSONArray();
            Object v;
            if (n.equals("__names")) v = new JSONArray(methods.keySet());
            else {
                Method m = methods.get(n);
                if (m == null) { reply(sock, 404, "{}"); return; }
                Class<?>[] ts = m.getParameterTypes();
                Object[] args = new Object[ts.length];
                for (int i = 0; i < ts.length; i++) args[i] = conv(ts[i], a, i);
                v = m.invoke(target, args);
            }
            JSONObject out = new JSONObject();
            out.put("v", v == null ? JSONObject.NULL : v);
            reply(sock, 200, out.toString());
        } catch (Throwable e) {
            Log.w(TAG, "다리 부름: " + e);
        }
    }

    private static Object conv(Class<?> t, JSONArray a, int i) {
        boolean none = i >= a.length() || a.isNull(i);
        if (t == String.class) return none ? null : String.valueOf(a.opt(i));
        if (t == boolean.class) return !none && a.optBoolean(i, false);
        if (t == int.class) return none ? 0 : (int) a.optDouble(i, 0);
        if (t == long.class) return none ? 0L : (long) a.optDouble(i, 0);
        if (t == float.class) return none ? 0f : (float) a.optDouble(i, 0);
        if (t == double.class) return none ? 0d : a.optDouble(i, 0);
        return none ? null : a.opt(i);
    }

    private static void reply(Socket s, int code, String body) throws Exception {
        byte[] b = body.getBytes(StandardCharsets.UTF_8);
        String head = "HTTP/1.1 " + code + (code == 200 ? " OK" : code == 204 ? " No Content" : " Error") + "\r\n"
                + "Content-Type: application/json; charset=utf-8\r\n"
                + "Access-Control-Allow-Origin: *\r\n"
                + "Access-Control-Allow-Headers: *\r\n"
                + "Access-Control-Allow-Methods: POST, OPTIONS\r\n"
                + "Cache-Control: no-store\r\n"
                + "Content-Length: " + b.length + "\r\n"
                + "Connection: close\r\n\r\n";
        OutputStream o = s.getOutputStream();
        o.write(head.getBytes(StandardCharsets.UTF_8));
        o.write(b);
        o.flush();
    }
}
