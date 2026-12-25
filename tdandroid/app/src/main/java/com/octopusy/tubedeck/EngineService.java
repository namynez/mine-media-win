package com.octopusy.tubedeck;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.BroadcastReceiver;
import android.content.IntentFilter;
import android.content.pm.ServiceInfo;
import android.media.AudioManager;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.SystemClock;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import android.util.Log;

import java.io.File;
import java.net.InetAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * TubeDeck 엔진(Go로 만든 프로그램)을 띄워 두고, 앱을 내려도 소리가 이어지도록 앞쪽 서비스로 유지.
 * 엔진은 127.0.0.1:37861 에서 화면(WebView)에 유튜브 목록·재생 정보를 줌.
 */
public class EngineService extends Service {
    static final String TAG = "TubeDeck";
    static final String CH = "playback";
    static final int NOTI_ID = 1;
    static final String ACTION_STOP = "com.octopusy.tubedeck.STOP";
    static final String ACTION_LEAVE = "com.octopusy.tubedeck.LEAVE"; // TV: 앱을 나감 → 최근 앱에서 닫은 것과 같이
    static final String ACTION_CMD = "com.octopusy.tubedeck.CMD"; // 알림창 ⏮ ⏯ ⏭

    private static Process engine;
    static volatile EngineService instance;
    private static volatile boolean stopping;
    private PowerManager.WakeLock wake;
    private android.net.wifi.WifiManager.WifiLock wifi; // 화면이 꺼져도 와이파이가 절전으로 느려지지 않게 (재생 중에만)
    private String nowTitle = "";
    private boolean playing;
    // 오프라인 저장: 받는 동안 알림창에 진행률, 화면이 꺼져도 계속 받음
    static final String CH_OFF = "offline";
    static final int NOTI_OFF = 2;
    private volatile boolean offActive;      // 지금 받는 중 (Wi-Fi 기다림 제외)
    private volatile boolean offPending;     // 받을 영상이 남아 있음 (기다림 포함)
    private volatile boolean quitWhenDone;   // 최근 앱 목록에서 닫았지만 저장이 끝날 때까지 기다림
    private int offDoneSeen = -1, offErrSeen = -1;
    private String lastNet = null;
    private Thread offThread;
    // 미디어 세션: 블루투스 이어폰·자동차(AVRCP)·잠금 화면의 재생/멈춤/다음/이전 버튼을 받음
    private MediaSession session;
    private boolean noisyOn;
    private final BroadcastReceiver noisy = new BroadcastReceiver() { // 이어폰이 빠지거나 블루투스가 끊기면 멈춤 (다른 플레이어처럼)
        @Override public void onReceive(Context c, Intent i) { if (playing) cmd("pause"); }
    };

    @Override
    public IBinder onBind(Intent intent) { return null; }

    @Override
    public void onCreate() {
        super.onCreate();
        NotificationManager nm = getSystemService(NotificationManager.class);
        NotificationChannel ch = new NotificationChannel(CH, "재생", NotificationManager.IMPORTANCE_LOW);
        ch.setShowBadge(false);
        nm.createNotificationChannel(ch);
        NotificationChannel chOff = new NotificationChannel(CH_OFF, "오프라인 저장", NotificationManager.IMPORTANCE_LOW);
        chOff.setShowBadge(false);
        nm.createNotificationChannel(chOff);
        PowerManager pm = (PowerManager) getSystemService(Context.POWER_SERVICE);
        wake = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "TubeDeck:play");
        try {
            android.net.wifi.WifiManager wm = (android.net.wifi.WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            wifi = wm.createWifiLock(Build.VERSION.SDK_INT >= 29 ? android.net.wifi.WifiManager.WIFI_MODE_FULL_LOW_LATENCY : android.net.wifi.WifiManager.WIFI_MODE_FULL_HIGH_PERF, "TubeDeck:play");
            wifi.setReferenceCounted(false);
        } catch (Exception ignored) { }
        try {
            session = new MediaSession(this, "TubeDeck");
            session.setCallback(new MediaSession.Callback() {
                @Override public void onPlay() { cmd("play"); }
                @Override public void onPause() { cmd("pause"); }
                @Override public void onStop() { cmd("pause"); }
                @Override public void onSkipToNext() { cmd("next"); }
                @Override public void onSkipToPrevious() { cmd("prev"); }
                @Override public void onFastForward() { cmd("fwd"); }
                @Override public void onRewind() { cmd("back"); }
                @Override public void onSeekTo(long ms) { cmd("seek:" + (ms / 1000.0)); }
            });
            Intent open = new Intent(this, MainActivity.class).setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
            session.setSessionActivity(PendingIntent.getActivity(this, 5, open, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
            setState(false, 0, 0, 1f);
        } catch (Exception e) { Log.e(TAG, "media session", e); }
        instance = this;
        offThread = new Thread(this::offLoop, "offline-watch");
        offThread.setDaemon(true);
        offThread.start();
    }

    // ---- 오프라인 저장 지켜보기: 엔진(127.0.0.1:37861)에 2초마다 물어 알림을 갱신 ----
    private void offLoop() {
        while (!stopping && instance == this) {
            try {
                reportNet();
                pollOffline();
            } catch (Exception e) { Log.w(TAG, "offline poll: " + e); }
            try { Thread.sleep(offPending ? 2000 : 10000); } catch (InterruptedException e) { return; }
        }
    }

    /** 지금 연결을 엔진에 알림 (앱 화면이 없어도 'Wi-Fi에서만 받기'가 맞게) */
    private void reportNet() {
        String t = netType(this);
        if (t.equals(lastNet) && !offPending) return;
        if (http("POST", "/api/offline/net", "{\"Type\":\"" + t + "\"}") != null) lastNet = t;
    }

    static String netType(Context ctx) {
        try {
            ConnectivityManager cm = ctx.getSystemService(ConnectivityManager.class);
            if (cm == null) return "";
            Network n = cm.getActiveNetwork();
            if (n == null) return "none";
            android.net.NetworkCapabilities c = cm.getNetworkCapabilities(n);
            if (c == null || !c.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)) return "none";
            return cm.isActiveNetworkMetered() ? "cell" : "wifi";
        } catch (Exception e) { return ""; }
    }

    private static String http(String method, String path, String body) {
        java.net.HttpURLConnection c = null;
        try {
            c = (java.net.HttpURLConnection) new java.net.URL("http://127.0.0.1:37861" + path).openConnection();
            c.setConnectTimeout(1500);
            c.setReadTimeout(3000);
            c.setRequestMethod(method);
            if (body != null) {
                c.setDoOutput(true);
                c.setRequestProperty("Content-Type", "application/json");
                c.getOutputStream().write(body.getBytes("UTF-8"));
            }
            if (c.getResponseCode() >= 300) return null;
            java.io.InputStream in = c.getInputStream();
            java.io.ByteArrayOutputStream bo = new java.io.ByteArrayOutputStream();
            byte[] buf = new byte[8192];
            int n;
            while ((n = in.read(buf)) > 0) bo.write(buf, 0, n);
            return bo.toString("UTF-8");
        } catch (Exception e) {
            return null;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    private void pollOffline() throws Exception {
        String s = http("GET", "/api/offline", null);
        if (s == null) return;
        org.json.JSONObject j = new org.json.JSONObject(s);
        org.json.JSONArray items = j.optJSONArray("items");
        String wait = j.optString("wait", "");
        int queued = 0, done = 0, errs = 0;
        String curTitle = null;
        double curPct = 0;
        if (items != null) for (int i = 0; i < items.length(); i++) {
            org.json.JSONObject it = items.getJSONObject(i);
            String st = it.optString("status");
            if ("downloading".equals(st)) { curTitle = it.optString("title"); curPct = it.optDouble("progress", 0); }
            else if ("queued".equals(st)) queued++;
            else if ("done".equals(st)) done++;
            else if ("error".equals(st)) errs++;
        }
        boolean pending = curTitle != null || queued > 0;
        boolean active = curTitle != null || (queued > 0 && wait.isEmpty());
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (pending) {
            nm.notify(NOTI_OFF, offNotification(curTitle, curPct, queued, wait));
        } else if (offPending) {
            nm.cancel(NOTI_OFF);
            // 다 받았으면 알림 (실패가 있으면 함께)
            int newDone = offDoneSeen >= 0 ? done - offDoneSeen : 0, newErr = offErrSeen >= 0 ? errs - offErrSeen : 0;
            if (newDone > 0 || newErr > 0) nm.notify(NOTI_OFF + 1, offDoneNotification(newDone, newErr));
        }
        if (!offPending || !pending) { offDoneSeen = done; offErrSeen = errs; }
        offPending = pending;
        if (active != offActive) { offActive = active; updateLocks(); }
        if (!pending && quitWhenDone) { // 앱을 닫았고 저장도 끝났으면 엔진도 끝냄
            quitWhenDone = false;
            new android.os.Handler(android.os.Looper.getMainLooper()).post(this::stopAll);
        }
    }

    private PendingIntent openApp(int req) {
        Intent open = new Intent(this, MainActivity.class).setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
        return PendingIntent.getActivity(this, req, open, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private Notification offNotification(String title, double pct, int queued, String wait) {
        Notification.Builder nb = new Notification.Builder(this, CH_OFF)
                .setSmallIcon(android.R.drawable.stat_sys_download)
                .setContentIntent(openApp(6))
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setShowWhen(false);
        if (title != null) {
            int p = (int) Math.round(pct * 100);
            nb.setContentTitle("오프라인 저장 중 " + p + "%" + (queued > 0 ? " · " + queued + "개 남음" : ""))
              .setContentText(title)
              .setProgress(100, p, false);
        } else if ("wifi".equals(wait)) {
            nb.setSmallIcon(android.R.drawable.stat_sys_download_done)
              .setContentTitle("오프라인 저장: Wi-Fi 기다리는 중")
              .setContentText(queued + "개 · Wi-Fi에 연결되면 받아요");
        } else if ("net".equals(wait)) {
            nb.setContentTitle("오프라인 저장: 인터넷 기다리는 중").setContentText(queued + "개 · 인터넷에 연결되면 받아요");
        } else {
            nb.setContentTitle("오프라인 저장 준비 중").setContentText(queued + "개").setProgress(0, 0, true);
        }
        return nb.build();
    }

    private Notification offDoneNotification(int done, int errs) {
        String t = done > 0 ? "오프라인 저장을 마쳤어요" : "오프라인 저장을 하지 못했어요";
        String x = (done > 0 ? done + "개 저장" : "") + (errs > 0 ? (done > 0 ? " · " : "") + errs + "개 실패 (보관함에서 다시 시도)" : "") + " · 인터넷 없이 볼 수 있어요";
        if (done == 0) x = errs + "개 실패 · TubeDeck › 오프라인 보관함에서 다시 시도해 주세요";
        return new Notification.Builder(this, CH_OFF)
                .setSmallIcon(android.R.drawable.stat_sys_download_done)
                .setContentTitle(t)
                .setContentText(x)
                .setContentIntent(openApp(7))
                .setAutoCancel(true)
                .build();
    }

    /** 재생 중이거나 받는 중이면 화면이 꺼져도 CPU·와이파이가 잠들지 않게 */
    private synchronized void updateLocks() {
        boolean need = playing || offActive;
        try {
            if (need) {
                if (!wake.isHeld()) wake.acquire(6 * 60 * 60 * 1000L);
                if (wifi != null && !wifi.isHeld()) wifi.acquire();
            } else {
                if (wake.isHeld()) wake.release();
                if (wifi != null && wifi.isHeld()) wifi.release();
            }
        } catch (Exception e) { Log.w(TAG, "locks: " + e); }
    }

    /** 미디어 버튼 → 화면(WebView)의 플레이어 */
    void cmd(String a) {
        sendBroadcast(new Intent(MainActivity.ACTION_PIP).setPackage(getPackageName()).putExtra("a", a));
    }

    private void setState(boolean on, double posSec, double durSec, float rate) {
        if (session == null) return;
        long acts = PlaybackState.ACTION_PLAY | PlaybackState.ACTION_PAUSE | PlaybackState.ACTION_PLAY_PAUSE | PlaybackState.ACTION_STOP
                | PlaybackState.ACTION_SKIP_TO_NEXT | PlaybackState.ACTION_SKIP_TO_PREVIOUS | PlaybackState.ACTION_FAST_FORWARD | PlaybackState.ACTION_REWIND;
        if (durSec > 0) acts |= PlaybackState.ACTION_SEEK_TO;
        session.setPlaybackState(new PlaybackState.Builder()
                .setActions(acts)
                .setState(on ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED, (long) (posSec * 1000), on ? rate : 0f, SystemClock.elapsedRealtime())
                .build());
    }

    /** 화면에서 재생 정보가 바뀔 때: 제목·채널·길이·위치 (미디어 세션과 알림창) */
    void setMedia(boolean on, String title, String artist, double posSec, double durSec, float rate) {
        if (session == null) return;
        try {
            MediaMetadata.Builder m = new MediaMetadata.Builder()
                    .putString(MediaMetadata.METADATA_KEY_TITLE, title == null ? "" : title)
                    .putString(MediaMetadata.METADATA_KEY_ARTIST, artist == null ? "" : artist)
                    .putString(MediaMetadata.METADATA_KEY_ALBUM, "TubeDeck");
            if (durSec > 0) m.putLong(MediaMetadata.METADATA_KEY_DURATION, (long) (durSec * 1000));
            session.setMetadata(m.build());
            setState(on, posSec, durSec, rate);
            if (!session.isActive()) session.setActive(true);
            if (on && !noisyOn) {
                if (Build.VERSION.SDK_INT >= 33) registerReceiver(noisy, new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY), Context.RECEIVER_EXPORTED);
                else registerReceiver(noisy, new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY));
                noisyOn = true;
            } else if (!on && noisyOn) {
                try { unregisterReceiver(noisy); } catch (Exception ignored) { }
                noisyOn = false;
            }
        } catch (Exception e) { Log.e(TAG, "setMedia", e); }
    }

    /** 화면에서 재생 상태가 바뀔 때 (앱이 뒤에 있어도 부를 수 있게 서비스를 다시 시작하지 않고 바로) */
    void setPlaying(boolean on, String title) {
        playing = on;
        if (title != null) nowTitle = title;
        updateLocks(); // 받는 중이면 멈춰도 잠들지 않게
        getSystemService(NotificationManager.class).notify(NOTI_ID, buildNotification());
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String a = intent != null ? intent.getAction() : null;
        if (ACTION_STOP.equals(a)) {
            stopAll();
            return START_NOT_STICKY;
        }
        if (ACTION_LEAVE.equals(a)) {
            if (engine == null) { stopSelf(); return START_NOT_STICKY; } // 이미 꺼져 있음 (새로 켜지 않음)
            leave();
            return START_NOT_STICKY;
        }
        if (ACTION_CMD.equals(a) && intent.getStringExtra("a") != null) cmd(intent.getStringExtra("a"));
        Notification n = buildNotification();
        if (Build.VERSION.SDK_INT >= 29) startForeground(NOTI_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
        else startForeground(NOTI_ID, n);
        stopping = false;
        quitWhenDone = false; // 앱을 다시 열었으면 계속 사용
        startEngine(this);
        return START_STICKY;
    }

    private Notification buildNotification() {
        Intent open = new Intent(this, MainActivity.class).setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
        PendingIntent pOpen = PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Intent stop = new Intent(this, EngineService.class).setAction(ACTION_STOP);
        PendingIntent pStop = PendingIntent.getService(this, 1, stop, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        String text = playing && !nowTitle.isEmpty() ? nowTitle : (playing ? "재생 중" : "준비됨");
        Notification.Builder nb = new Notification.Builder(this, CH)
                .setSmallIcon(android.R.drawable.ic_media_play)
                .setContentTitle("TubeDeck")
                .setContentText(text)
                .setContentIntent(pOpen)
                .setOngoing(true)
                .setShowWhen(false)
                .setVisibility(Notification.VISIBILITY_PUBLIC);
        if (session != null && session.isActive()) {
            // 잠금 화면·알림창의 ⏮ ⏯ ⏭
            nb.addAction(mediaAction(android.R.drawable.ic_media_previous, "이전", "prev", 2));
            nb.addAction(mediaAction(playing ? android.R.drawable.ic_media_pause : android.R.drawable.ic_media_play, playing ? "멈춤" : "재생", "toggle", 3));
            nb.addAction(mediaAction(android.R.drawable.ic_media_next, "다음", "next", 4));
            nb.addAction(new Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource("android", android.R.drawable.ic_menu_close_clear_cancel), "끝내기", pStop).build());
            nb.setStyle(new Notification.MediaStyle().setMediaSession(session.getSessionToken()).setShowActionsInCompactView(0, 1, 2));
        } else {
            nb.addAction(new Notification.Action.Builder(null, "끝내기", pStop).build());
        }
        return nb.build();
    }

    private Notification.Action mediaAction(int icon, String title, String a, int req) {
        Intent i = new Intent(this, EngineService.class).setAction(ACTION_CMD).putExtra("a", a);
        PendingIntent pi = PendingIntent.getService(this, req, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        return new Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource("android", icon), title, pi).build();
    }

    /** 엔진이 없으면 띄우고, 죽으면 다시 띄움 */
    static synchronized void startEngine(Context ctx) {
        if (engine != null && engine.isAlive()) return;
        try {
            File exe = new File(ctx.getApplicationInfo().nativeLibraryDir, "libtubedeck.so");
            File data = new File(ctx.getFilesDir(), "tubedeck");
            data.mkdirs();
            ProcessBuilder pb = new ProcessBuilder(exe.getAbsolutePath());
            Map<String, String> env = pb.environment();
            env.put("TD_ANDROID", "1");
            env.put("TD_APPKEY", LoginSync.key(ctx)); // 앱 화면에 넣을 로그인 정보를 이 앱만 받게
            try { // 다른 기기로 로그인 넘길 때 보일 이 기기 이름 (설정의 '기기 이름', 없으면 모델명)
                String dn = android.provider.Settings.Global.getString(ctx.getContentResolver(), "device_name");
                if (dn == null || dn.trim().isEmpty()) dn = android.os.Build.MODEL;
                env.put("TD_DEVNAME", dn);
            } catch (Exception ignored) { }
            env.put("TD_DATA", data.getAbsolutePath());
            env.put("TD_DNS", dnsServers(ctx));
            env.put("HOME", ctx.getFilesDir().getAbsolutePath());
            env.put("TMPDIR", ctx.getCacheDir().getAbsolutePath());
            env.put("TZ", java.util.TimeZone.getDefault().getID()); // 폰의 시간대 (예: Asia/Seoul)
            env.put("SSL_CERT_DIR", "/system/etc/security/cacerts"); // 인터넷 인증서 (안드로이드 시스템 인증서)
            pb.redirectErrorStream(true);
            pb.redirectOutput(ProcessBuilder.Redirect.appendTo(new File(data, "engine-out.txt")));
            engine = pb.start();
            final Process p = engine;
            final Context app = ctx.getApplicationContext();
            new Thread(() -> {
                try { p.waitFor(); } catch (InterruptedException ignored) { }
                Log.w(TAG, "engine exited " + p.exitValue() + (stopping ? " (stopping)" : " → restart"));
                if (!stopping) {
                    try { Thread.sleep(1500); } catch (InterruptedException ignored) { }
                    startEngine(app);
                }
            }, "engine-watch").start();
        } catch (Exception e) {
            Log.e(TAG, "engine start failed", e);
        }
    }

    static String dnsServers(Context ctx) {
        List<String> out = new ArrayList<>();
        try {
            ConnectivityManager cm = ctx.getSystemService(ConnectivityManager.class);
            Network n = cm.getActiveNetwork();
            LinkProperties lp = n != null ? cm.getLinkProperties(n) : null;
            if (lp != null) for (InetAddress d : lp.getDnsServers()) {
                String h = d.getHostAddress();
                if (h == null) continue;
                int pct = h.indexOf('%');
                if (pct > 0) h = h.substring(0, pct);
                out.add(h.contains(":") ? "[" + h + "]:53" : h + ":53");
            }
        } catch (Exception ignored) { }
        return String.join(",", out);
    }

    private void stopAll() {
        stopping = true;
        if (noisyOn) { try { unregisterReceiver(noisy); } catch (Exception ignored) { } noisyOn = false; }
        if (session != null) { try { session.setActive(false); session.release(); } catch (Exception ignored) { } session = null; }
        if (wake.isHeld()) wake.release();
        if (wifi != null && wifi.isHeld()) wifi.release();
        synchronized (EngineService.class) {
            if (engine != null) { engine.destroy(); engine = null; }
        }
        sendBroadcast(new Intent(MainActivity.ACTION_FINISH).setPackage(getPackageName()));
        try { getSystemService(NotificationManager.class).cancel(NOTI_OFF); } catch (Exception ignored) { }
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    // 최근 앱 목록에서 밀어서 닫으면 화면(재생)도 없어지므로 엔진도 끝냄
    @Override
    public void onTaskRemoved(Intent rootIntent) {
        leave();
        super.onTaskRemoved(rootIntent);
    }

    private void leave() {
        if (stopping) return;
        if (offPending) { // 오프라인 저장 중: 다 받은 뒤 끝냄 (알림창에서 진행 상황이 보임)
            quitWhenDone = true;
            playing = false;
            updateLocks();
            Log.i(TAG, "task removed while saving offline → quit when done");
        } else {
            stopAll();
        }
    }

    @Override
    public void onDestroy() {
        instance = null;
        if (offThread != null) offThread.interrupt();
        if (noisyOn) { try { unregisterReceiver(noisy); } catch (Exception ignored) { } noisyOn = false; }
        if (session != null) { try { session.release(); } catch (Exception ignored) { } session = null; }
        if (wake != null && wake.isHeld()) wake.release();
        if (wifi != null && wifi.isHeld()) wifi.release();
        super.onDestroy();
    }
}
