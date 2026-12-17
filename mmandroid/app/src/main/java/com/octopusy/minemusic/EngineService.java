package com.octopusy.minemusic;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ServiceInfo;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.media.AudioManager;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.os.Build;
import android.os.Environment;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;
import android.util.Log;

import java.io.File;
import java.net.InetAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * 음악 엔진(Go로 만든 프로그램)을 띄워 두고, 앱을 내려도 소리가 이어지도록 앞쪽 서비스로 유지.
 * 엔진은 127.0.0.1:37851 에서 화면(WebView)에 차트·검색·리스트·소리를 줌.
 * 미디어 세션: 블루투스 이어폰·자동차(AVRCP)·잠금 화면·알림창의 재생/멈춤/다음/이전.
 */
public class EngineService extends Service {
    static final String TAG = "MineMusic";
    static final String CH = "playback";
    static final int NOTI_ID = 1;
    static final String CH_CARD = "card";   // (예전) 정보 카드 알림 — 지우기용
    static final int NOTI_CARD = 2;
    static final String ACTION_STOP = "com.octopusy.minemusic.STOP";
    static final String ACTION_CMD = "com.octopusy.minemusic.CMD"; // 알림창 ⏮ ⏯ ⏭

    private static Process engine;
    static volatile EngineService instance;
    private static volatile boolean stopping;
    private PowerManager.WakeLock wake;
    private android.net.wifi.WifiManager.WifiLock wifi; // 화면이 꺼져도 와이파이가 절전으로 느려지지 않게 (재생 중에만)
    private boolean playing;
    private String nowTitle = "", nowArtist = "", artPath = "";
    private Bitmap artBmp;
    private MediaSession session;
    private boolean noisyOn;
    private String lastNet;
    private Thread netThread;
    private final BroadcastReceiver noisy = new BroadcastReceiver() { // 이어폰이 빠지거나 블루투스가 끊기면 멈춤
        @Override public void onReceive(Context c, Intent i) { if (playing) cmd("pause"); }
    };

    static File dataDir(Context ctx) {
        File d = new File(ctx.getFilesDir(), "minemusic");
        d.mkdirs();
        return d;
    }

    @Override
    public IBinder onBind(Intent intent) { return null; }

    @Override
    public void onCreate() {
        super.onCreate();
        NotificationManager nm = getSystemService(NotificationManager.class);
        NotificationChannel ch = new NotificationChannel(CH, "재생", NotificationManager.IMPORTANCE_LOW);
        ch.setShowBadge(false);
        nm.createNotificationChannel(ch);
        try { nm.cancel(NOTI_CARD); nm.deleteNotificationChannel(CH_CARD); } catch (Exception ignored) { } // 1.0.28 의 정보 카드 알림 정리 (하지 않기로)
        PowerManager pm = (PowerManager) getSystemService(Context.POWER_SERVICE);
        wake = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "MineMusic:play");
        try {
            android.net.wifi.WifiManager wm = (android.net.wifi.WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            wifi = wm.createWifiLock(Build.VERSION.SDK_INT >= 29 ? android.net.wifi.WifiManager.WIFI_MODE_FULL_LOW_LATENCY : android.net.wifi.WifiManager.WIFI_MODE_FULL_HIGH_PERF, "MineMusic:play");
            wifi.setReferenceCounted(false);
        } catch (Exception ignored) { }
        try {
            session = new MediaSession(this, "MineMusic");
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
            session.setSessionActivity(openApp(5));
            setState(false, 0, 0, 1f);
        } catch (Exception e) { Log.e(TAG, "media session", e); }
        instance = this;
        netThread = new Thread(this::netLoop, "net-watch");
        netThread.setDaemon(true);
        netThread.start();
        decThread = new Thread(this::decodeLoop, "decode");
        decThread.setDaemon(true);
        decThread.start();
    }

    // ---- 화면(WebView)이 못 여는 음악 파일(ALAC 무손실 등): 안드로이드 디코더로 풀어 WAV로 (엔진이 일감을 줌) ----
    private Thread decThread;

    private void decodeLoop() {
        while (!stopping && instance == this) {
            java.net.HttpURLConnection c = null;
            String path = null, out = null;
            try {
                c = (java.net.HttpURLConnection) new java.net.URL("http://127.0.0.1:37851/api/phone/decjob").openConnection();
                c.setConnectTimeout(1500);
                c.setReadTimeout(30000);
                if (c.getResponseCode() == 200) {
                    java.io.ByteArrayOutputStream bo = new java.io.ByteArrayOutputStream();
                    java.io.InputStream in = c.getInputStream();
                    byte[] buf = new byte[4096];
                    for (int n; (n = in.read(buf)) > 0; ) bo.write(buf, 0, n);
                    org.json.JSONObject j = new org.json.JSONObject(bo.toString("UTF-8"));
                    path = j.getString("path");
                    out = j.getString("out");
                }
            } catch (Exception e) {
                try { Thread.sleep(3000); } catch (InterruptedException ie) { return; }
            } finally {
                if (c != null) c.disconnect();
            }
            if (path == null) continue;
            String err = "";
            try { decodeToWav(path, out); } catch (Throwable t) { err = String.valueOf(t.getMessage() != null ? t.getMessage() : t); Log.w(TAG, "decode", t); }
            try {
                org.json.JSONObject r = new org.json.JSONObject();
                r.put("Out", out);
                r.put("Err", err);
                http("POST", "/api/phone/decdone", r.toString());
            } catch (Exception ignored) { }
        }
    }

    static void decodeToWav(String src, String out) throws Exception {
        android.media.MediaExtractor ex = new android.media.MediaExtractor();
        android.media.MediaCodec dec = null;
        File tmp = new File(out + ".part");
        try (java.io.RandomAccessFile raf = new java.io.RandomAccessFile(tmp, "rw")) {
            ex.setDataSource(src);
            int tr = -1;
            android.media.MediaFormat fmt = null;
            for (int i = 0; i < ex.getTrackCount(); i++) {
                android.media.MediaFormat f = ex.getTrackFormat(i);
                String m = f.getString(android.media.MediaFormat.KEY_MIME);
                if (m != null && m.startsWith("audio/")) { tr = i; fmt = f; break; }
            }
            if (tr < 0) throw new Exception("소리 트랙 없음");
            ex.selectTrack(tr);
            String mime = fmt.getString(android.media.MediaFormat.KEY_MIME);
            dec = android.media.MediaCodec.createDecoderByType(mime);
            dec.configure(fmt, null, null, 0);
            dec.start();
            int rate = fmt.getInteger(android.media.MediaFormat.KEY_SAMPLE_RATE);
            int ch = fmt.getInteger(android.media.MediaFormat.KEY_CHANNEL_COUNT);
            int enc = 2; // AudioFormat.ENCODING_PCM_16BIT
            raf.setLength(0);
            raf.write(new byte[44]);
            long total = 0;
            boolean inEos = false, outEos = false;
            android.media.MediaCodec.BufferInfo info = new android.media.MediaCodec.BufferInfo();
            byte[] chunk = new byte[0];
            long started = SystemClock.elapsedRealtime();
            while (!outEos) {
                if (SystemClock.elapsedRealtime() - started > 150000) throw new Exception("시간 초과");
                if (!inEos) {
                    int ii = dec.dequeueInputBuffer(10000);
                    if (ii >= 0) {
                        java.nio.ByteBuffer b = dec.getInputBuffer(ii);
                        int n = ex.readSampleData(b, 0);
                        if (n < 0) {
                            dec.queueInputBuffer(ii, 0, 0, 0, android.media.MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inEos = true;
                        } else {
                            dec.queueInputBuffer(ii, 0, n, ex.getSampleTime(), 0);
                            ex.advance();
                        }
                    }
                }
                int oi = dec.dequeueOutputBuffer(info, 10000);
                if (oi == android.media.MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    android.media.MediaFormat of = dec.getOutputFormat();
                    rate = of.getInteger(android.media.MediaFormat.KEY_SAMPLE_RATE);
                    ch = of.getInteger(android.media.MediaFormat.KEY_CHANNEL_COUNT);
                    if (of.containsKey(android.media.MediaFormat.KEY_PCM_ENCODING)) enc = of.getInteger(android.media.MediaFormat.KEY_PCM_ENCODING);
                } else if (oi >= 0) {
                    if (info.size > 0) {
                        java.nio.ByteBuffer ob = dec.getOutputBuffer(oi);
                        if (chunk.length < info.size) chunk = new byte[info.size];
                        ob.position(info.offset);
                        ob.get(chunk, 0, info.size);
                        raf.write(chunk, 0, info.size);
                        total += info.size;
                    }
                    dec.releaseOutputBuffer(oi, false);
                    if ((info.flags & android.media.MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) outEos = true;
                }
            }
            if (total == 0) throw new Exception("풀린 소리가 없음");
            // WAV 머리: 16비트(1)·8비트(3)·24비트(21)·32비트 정수(22)는 PCM, 실수(4)는 IEEE float
            int bits = enc == 3 ? 8 : enc == 21 ? 24 : (enc == 22 || enc == 4) ? 32 : 16;
            int tag = enc == 4 ? 3 : 1;
            java.nio.ByteBuffer h = java.nio.ByteBuffer.allocate(44).order(java.nio.ByteOrder.LITTLE_ENDIAN);
            h.put("RIFF".getBytes("US-ASCII")).putInt((int) Math.min(0xffffffffL, 36 + total)).put("WAVE".getBytes("US-ASCII"));
            h.put("fmt ".getBytes("US-ASCII")).putInt(16).putShort((short) tag).putShort((short) ch).putInt(rate)
                    .putInt(rate * ch * bits / 8).putShort((short) (ch * bits / 8)).putShort((short) bits);
            h.put("data".getBytes("US-ASCII")).putInt((int) Math.min(0xffffffffL, total));
            raf.seek(0);
            raf.write(h.array());
        } finally {
            try { if (dec != null) { dec.stop(); dec.release(); } } catch (Exception ignored) { }
            ex.release();
        }
        if (!tmp.renameTo(new File(out))) throw new Exception("파일 저장 실패");
    }

    // ---- 지금 연결(Wi-Fi/모바일 데이터)을 엔진에 알림: 리스트 곡 보관을 Wi-Fi에서만 하려고 ----
    private void netLoop() {
        while (!stopping && instance == this) {
            try {
                String t = netType(this);
                if (!t.equals(lastNet) && http("POST", "/api/phone/net", "{\"Type\":\"" + t + "\"}")) lastNet = t;
            } catch (Exception e) { Log.w(TAG, "net: " + e); }
            try { Thread.sleep(lastNet == null ? 2000 : 8000); } catch (InterruptedException e) { return; }
        }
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

    private static boolean http(String method, String path, String body) {
        java.net.HttpURLConnection c = null;
        try {
            c = (java.net.HttpURLConnection) new java.net.URL("http://127.0.0.1:37851" + path).openConnection();
            c.setConnectTimeout(1500);
            c.setReadTimeout(3000);
            c.setRequestMethod(method);
            if (body != null) {
                c.setDoOutput(true);
                c.setRequestProperty("Content-Type", "application/json");
                c.getOutputStream().write(body.getBytes("UTF-8"));
            }
            return c.getResponseCode() < 300;
        } catch (Exception e) {
            return false;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    // ---------------- 재생 알림 그림: 라디오 카드·그림 없는 곡 음표 (화면이 live() 로 알려 줌) ----------------
    private boolean artIsRadio;

    void setLive(String json) {
        org.json.JSONObject d;
        try { d = new org.json.JSONObject(json); } catch (Exception e) { return; }
        if (d.optBoolean("off") || !artPath.isEmpty()) return;
        if (d.optBoolean("radio")) { artBmp = LiveCard.radio(d); artIsRadio = true; }
        else if (artBmp == null || artIsRadio) { artBmp = LiveCard.note(d); artIsRadio = false; }
        else return;
        pushMeta(lastDur);
        refreshNotification();
    }

    /** 엔진에서 앨범 사진 받기 (잠금 화면·알림창용) */
    private void loadArt(final String path) {
        new Thread(() -> {
            Bitmap bm = null;
            java.net.HttpURLConnection c = null;
            try {
                c = (java.net.HttpURLConnection) new java.net.URL("http://127.0.0.1:37851" + path).openConnection();
                c.setConnectTimeout(1500);
                c.setReadTimeout(8000);
                if (c.getResponseCode() == 200) {
                    BitmapFactory.Options o = new BitmapFactory.Options();
                    o.inPreferredConfig = Bitmap.Config.RGB_565;
                    bm = BitmapFactory.decodeStream(c.getInputStream(), null, o);
                    if (bm != null && (bm.getWidth() > 512 || bm.getHeight() > 512)) {
                        float s = 512f / Math.max(bm.getWidth(), bm.getHeight());
                        bm = Bitmap.createScaledBitmap(bm, Math.round(bm.getWidth() * s), Math.round(bm.getHeight() * s), true);
                    }
                }
            } catch (Exception ignored) {
            } finally {
                if (c != null) c.disconnect();
            }
            final Bitmap b = bm;
            new android.os.Handler(android.os.Looper.getMainLooper()).post(() -> {
                if (!path.equals(artPath)) return; // 그 사이 곡이 바뀜
                artBmp = b;
                pushMeta(lastDur);
                refreshNotification();
            });
        }, "art").start();
    }

    private PendingIntent openApp(int req) {
        Intent open = new Intent(this, MainActivity.class).setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
        return PendingIntent.getActivity(this, req, open, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** 재생 중이면 화면이 꺼져도 CPU·와이파이가 잠들지 않게 */
    private synchronized void updateLocks() {
        try {
            if (playing) {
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
        sendBroadcast(new Intent(MainActivity.ACTION_CMD).setPackage(getPackageName()).putExtra("a", a));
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

    private String nowAlbum = "";
    private double lastDur;

    private void pushMeta(double durSec) {
        if (session == null) return;
        MediaMetadata.Builder m = new MediaMetadata.Builder()
                .putString(MediaMetadata.METADATA_KEY_TITLE, nowTitle)
                .putString(MediaMetadata.METADATA_KEY_ARTIST, nowArtist)
                .putString(MediaMetadata.METADATA_KEY_ALBUM, nowAlbum);
        if (durSec > 0) m.putLong(MediaMetadata.METADATA_KEY_DURATION, (long) (durSec * 1000));
        if (artBmp != null) m.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, artBmp);
        session.setMetadata(m.build());
    }

    /** 화면에서 재생 정보가 바뀔 때: 제목·가수·앨범·사진·길이·위치 */
    void setMedia(boolean on, String title, String artist, String album, String art, double posSec, double durSec, float rate) {
        if (session == null) return;
        try {
            boolean changed = !eq(title, nowTitle) || !eq(artist, nowArtist) || !eq(album, nowAlbum) || durSec != lastDur;
            nowTitle = title == null ? "" : title;
            nowArtist = artist == null ? "" : artist;
            nowAlbum = album == null ? "" : album;
            lastDur = durSec;
            String ap = art == null ? "" : art;
            if (!ap.equals(artPath)) {
                artPath = ap;
                artBmp = null;
                changed = true;
                if (ap.startsWith("/")) loadArt(ap);
            }
            if (changed) pushMeta(durSec);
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
            if (on != playing || changed) {
                playing = on;
                updateLocks();
                refreshNotification();
            }
        } catch (Exception e) { Log.e(TAG, "setMedia", e); }
    }

    private static boolean eq(String a, String b) { return (a == null ? "" : a).equals(b == null ? "" : b); }

    private void refreshNotification() {
        try { getSystemService(NotificationManager.class).notify(NOTI_ID, buildNotification()); } catch (Exception ignored) { }
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String a = intent != null ? intent.getAction() : null;
        if (ACTION_STOP.equals(a)) {
            stopAll();
            return START_NOT_STICKY;
        }
        if (ACTION_CMD.equals(a) && intent.getStringExtra("a") != null) cmd(intent.getStringExtra("a"));
        Notification n = buildNotification();
        if (Build.VERSION.SDK_INT >= 29) startForeground(NOTI_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
        else startForeground(NOTI_ID, n);
        stopping = false;
        startEngine(this);
        return START_STICKY;
    }

    private Notification buildNotification() {
        Intent stop = new Intent(this, EngineService.class).setAction(ACTION_STOP);
        PendingIntent pStop = PendingIntent.getService(this, 1, stop, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        boolean has = !nowTitle.isEmpty();
        Notification.Builder nb = new Notification.Builder(this, CH)
                .setSmallIcon(android.R.drawable.ic_media_play)
                .setContentTitle(has ? nowTitle : "MineMusic")
                .setContentText(has ? nowArtist : (playing ? "재생 중" : "준비됨"))
                .setContentIntent(openApp(0))
                .setOngoing(true)
                .setShowWhen(false)
                .setVisibility(Notification.VISIBILITY_PUBLIC);
        if (artBmp != null) nb.setLargeIcon(artBmp);
        if (session != null && session.isActive()) {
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
            File exe = new File(ctx.getApplicationInfo().nativeLibraryDir, "libminemusic.so");
            File data = dataDir(ctx);
            ProcessBuilder pb = new ProcessBuilder(exe.getAbsolutePath());
            Map<String, String> env = pb.environment();
            env.put("MM_ANDROID", "1");
            env.put("MM_DATA", data.getAbsolutePath());
            env.put("MM_STORAGE", Environment.getExternalStorageDirectory().getAbsolutePath()); // 폰 저장소 (/storage/emulated/0)
            env.put("MM_DEVNAME", (android.os.Build.MANUFACTURER + " " + android.os.Build.MODEL).trim()); // 동기화할 때 보여 줄 이 폰의 이름
            env.put("MM_DNS", dnsServers(ctx));
            env.put("HOME", ctx.getFilesDir().getAbsolutePath());
            env.put("TMPDIR", ctx.getCacheDir().getAbsolutePath());
            env.put("TZ", java.util.TimeZone.getDefault().getID());
            env.put("SSL_CERT_DIR", "/system/etc/security/cacerts");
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
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    // 최근 앱 목록에서 밀어서 닫으면 화면(재생)도 없어지므로 엔진도 끝냄
    @Override
    public void onTaskRemoved(Intent rootIntent) {
        stopAll();
        super.onTaskRemoved(rootIntent);
    }

    @Override
    public void onDestroy() {
        instance = null;
        if (netThread != null) netThread.interrupt();
        if (noisyOn) { try { unregisterReceiver(noisy); } catch (Exception ignored) { } noisyOn = false; }
        if (session != null) { try { session.release(); } catch (Exception ignored) { } session = null; }
        if (wake != null && wake.isHeld()) wake.release();
        if (wifi != null && wifi.isHeld()) wifi.release();
        super.onDestroy();
    }
}
