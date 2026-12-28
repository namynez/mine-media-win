package com.octopusy.tubedeck;

import android.content.Context;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;

import org.mozilla.geckoview.ContentBlocking;
import org.mozilla.geckoview.GeckoResult;
import org.mozilla.geckoview.GeckoRuntime;
import org.mozilla.geckoview.GeckoRuntimeSettings;
import org.mozilla.geckoview.GeckoSession;
import org.mozilla.geckoview.WebExtension;
import org.mozilla.geckoview.WebExtensionController;

import java.io.File;
import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.List;

/**
 * 폰·태블릿 앱 화면의 Firefox 엔진(GeckoView) 공용: 엔진 하나(앱 전체에 하나만), 내장 확장(assets/tdext) 설치.
 * 12-28 사용자 결정: 안드로이드 WebView 에서는 유튜브 플레이어가 재생 0.3초 뒤 스스로 멈춤(WebView 의 앱 확인 기능을 부른 뒤) → 앱 화면을 Firefox 엔진으로.
 * TV·32비트 기기·PC 가상 기기(x86_64)는 Firefox 엔진을 넣지 않았으므로 WebView 그대로. 설정 '화면 엔진'에서 WebView 로 되돌릴 수 있음.
 */
final class Gk {
    static final String TAG = "TDGk";
    static final String EXT_ID = "tdext@octopusy.com";
    private static GeckoRuntime rt;
    private static WebExtension ext;
    private static boolean extFailed;
    private static final List<GeckoResult.Consumer<WebExtension>> waiting = new ArrayList<>();
    private static final Handler ui = new Handler(Looper.getMainLooper());

    /** 이 기기에서 Firefox 엔진 화면을 쓸지: 64비트 ARM 이고, 엔진 파일이 있고, TV 가 아니고, 설정에서 끄지 않았을 때 */
    static boolean usable(Context c, boolean tv) {
        if (tv) return false;
        if ("webview".equals(c.getSharedPreferences("td", Context.MODE_PRIVATE).getString("screenEngine", ""))) return false;
        return installed(c);
    }

    /** 엔진 파일이 이 기기에 맞게 들어 있는지 (설정에 '화면 엔진'을 보일지) */
    static boolean installed(Context c) {
        String[] abis = Build.SUPPORTED_ABIS;
        if (abis == null || abis.length == 0 || !"arm64-v8a".equals(abis[0])) return false;
        try { return new File(c.getApplicationInfo().nativeLibraryDir, "libxul.so").exists(); } catch (Exception e) { return false; }
    }

    static synchronized GeckoRuntime runtime(Context c) {
        if (rt != null) return rt;
        GeckoRuntimeSettings s = new GeckoRuntimeSettings.Builder()
                .consoleOutput(true) // 화면의 console.log → logcat (GeckoConsole)
                .aboutConfigEnabled(false)
                .doubleTapZoomingEnabled(false)
                .inputAutoZoomEnabled(false)
                .automaticFontSizeAdjustment(false)
                .preferredColorScheme(GeckoRuntimeSettings.COLOR_SCHEME_DARK)
                // 공식 플레이어(TubeDeck 화면 안의 유튜브 iframe)에 유튜브 로그인이 그대로 가게: 추적 막기·쿠키 나눠 담기 끔
                .contentBlocking(new ContentBlocking.Settings.Builder()
                        .antiTracking(ContentBlocking.AntiTracking.NONE)
                        .cookieBehavior(ContentBlocking.CookieBehavior.ACCEPT_ALL)
                        .enhancedTrackingProtectionLevel(ContentBlocking.EtpLevel.NONE)
                        .safeBrowsing(ContentBlocking.SafeBrowsing.NONE)
                        .build())
                .build();
        rt = GeckoRuntime.create(c.getApplicationContext(), s);
        final WebExtensionController wc = rt.getWebExtensionController();
        wc.ensureBuiltIn("resource://android/assets/tdext/", EXT_ID).accept(e -> {
            Log.i(TAG, "내장 확장 준비: " + (e == null ? "null" : e.id));
            if (e == null) { extFailed = true; return; }
            ext = e;
            grantUserScripts(wc, e);
            List<GeckoResult.Consumer<WebExtension>> w = new ArrayList<>(waiting);
            waiting.clear();
            for (GeckoResult.Consumer<WebExtension> k : w) try { k.accept(e); } catch (Throwable t) { Log.w(TAG, "확장 대기: " + t); }
        }, err -> {
            extFailed = true;
            Log.e(TAG, "내장 확장 설치 실패", err);
        });
        return rt;
    }

    /** 받아 온 광고 차단 스크립트를 유튜브 화면에 넣는 권한(선택 권한이라 앱이 줌). GeckoView 판마다 함수 모양이 달라 이름으로 찾아 부름 */
    private static void grantUserScripts(WebExtensionController wc, WebExtension e) {
        try {
            for (Method m : wc.getClass().getMethods()) {
                if (!m.getName().equals("addOptionalPermissions")) continue;
                int n = m.getParameterTypes().length;
                Object[] args = n == 4 ? new Object[]{e.id, new String[]{"userScripts"}, new String[0], new String[0]}
                        : n == 3 ? new Object[]{e.id, new String[]{"userScripts"}, new String[0]} : null;
                if (args == null) continue;
                Object r = m.invoke(wc, args);
                if (r instanceof GeckoResult) {
                    @SuppressWarnings("unchecked") GeckoResult<Object> g = (GeckoResult<Object>) r;
                    g.accept(x -> Log.i(TAG, "userScripts 권한 받음"), x -> Log.w(TAG, "userScripts 권한: " + x));
                }
                return;
            }
            Log.w(TAG, "userScripts 권한: addOptionalPermissions 없음");
        } catch (Throwable t) { Log.w(TAG, "userScripts 권한: " + t); }
    }

    /** 내장 확장이 준비되면 (이미 됐으면 바로) */
    static void whenExt(GeckoResult.Consumer<WebExtension> k) {
        ui.post(() -> {
            if (ext != null) { try { k.accept(ext); } catch (Throwable t) { Log.w(TAG, "확장: " + t); } return; }
            if (extFailed) { Log.w(TAG, "내장 확장 없이 계속"); return; }
            waiting.add(k);
        });
    }

    /** 확장 없이도 화면은 열리게 (설치가 실패한 경우) */
    static boolean extFailed() { return extFailed; }

    /** 자동 재생 허락 (공식 플레이어·유튜브 화면은 앱이 재생을 시작함) */
    static GeckoSession.PermissionDelegate permissions() {
        return new GeckoSession.PermissionDelegate() {
            @Override
            public GeckoResult<Integer> onContentPermissionRequest(GeckoSession s, ContentPermission p) {
                int k = p.permission;
                if (k == PERMISSION_AUTOPLAY_AUDIBLE || k == PERMISSION_AUTOPLAY_INAUDIBLE || k == PERMISSION_MEDIA_KEY_SYSTEM_ACCESS)
                    return GeckoResult.fromValue(ContentPermission.VALUE_ALLOW);
                return GeckoResult.fromValue(ContentPermission.VALUE_DENY);
            }
        };
    }
}
