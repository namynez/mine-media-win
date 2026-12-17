package com.octopusy.tubedeck;

import android.app.Activity;
import android.graphics.Color;
import android.os.Handler;
import android.util.Log;
import android.graphics.Bitmap;
import android.view.PixelCopy;
import android.view.SurfaceView;
import android.util.Base64;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.WebView;
import android.widget.FrameLayout;

import androidx.media3.common.AudioAttributes;
import androidx.media3.common.C;
import androidx.media3.common.MediaItem;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.PlaybackParameters;
import androidx.media3.common.Player;
import androidx.media3.common.VideoSize;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.analytics.AnalyticsListener;
import androidx.media3.exoplayer.source.LoadEventInfo;
import androidx.media3.exoplayer.source.MediaLoadData;
import androidx.media3.exoplayer.trackselection.DefaultTrackSelector;
import androidx.media3.ui.AspectRatioFrameLayout;
import androidx.media3.ui.PlayerView;

import org.json.JSONObject;

/**
 * TV 모드: 재생 화면의 영상 칸 안에서 안드로이드 기본 영상 재생기(ExoPlayer)로 재생 (web/tvnative.js 와 짝).
 * 재생기 화면은 앱 화면(WebView) 뒤에 두고, 앱 화면은 영상 칸만 투명하게 비움 → 조작 막대·자막·메뉴는 앱 화면이 그 위에 그림.
 * 화면(JS)이 영상 칸 위치를 알려 주면 그 자리로 옮기고, 재생 상태는 0.25초마다 화면에 알려 줌.
 */
class TvInline {
    private final Activity act;
    private final FrameLayout root;
    private final WebView web;
    private final Handler ui;
    private ExoPlayer player;
    private PlayerView view;
    private String url;
    private boolean live, triedFallback;
    private float vol = 1f;

    private final Runnable tick = new Runnable() {
        @Override public void run() {
            push(null);
            if (player != null) ui.postDelayed(this, 250);
        }
    };

    // 진단 기록 (adb logcat -s TubeDeck, TubeDeck-Android-Log.bat 이 모음)
    static TvInline cur;
    private int logN = 0;
    static void d(String m) {
        Log.i("TubeDeck", "nv " + m);
        TvInline t = cur;
        if (t != null && t.logN++ < 140 && t.act instanceof MainActivity) ((MainActivity) t.act).appLog("nv " + m); // 앱 기록(app-log.txt)에도
    }
    private String lastRectLog = "";

    TvInline(Activity act, FrameLayout root, WebView web, Handler ui) { this.act = act; this.root = root; this.web = web; this.ui = ui; cur = this; }

    private void ensure() {
        if (player != null) return;
        web.setBackgroundColor(Color.TRANSPARENT); // 영상 칸만 비우면 뒤의 재생기가 보이게
        view = new PlayerView(act);
        view.setUseController(false); // 조작 막대는 앱 화면(TubeDeck)이 그림
        view.setResizeMode(AspectRatioFrameLayout.RESIZE_MODE_FIT);
        view.setShutterBackgroundColor(Color.BLACK);
        view.setKeepContentOnPlayerReset(true);
        view.setFocusable(false);
        view.setVisibility(View.INVISIBLE);
        root.addView(view, 0, new FrameLayout.LayoutParams(1, 1)); // 앱 화면(WebView) 뒤
        // 앱 화면 바깥 가장자리(TV 가장자리 맞춤 여백·상태 표시줄 자리) 가리개: 영상 칸이 굴러 화면 위로 올라가면
        // 재생기 화면(SurfaceView)은 앱 화면 틀에 잘리지 않아서 위쪽 빈 여백에 영상이 비쳐 지나갔음 → 재생기 바로 위에 여백만 덮는 판 4개
        root.setClipToPadding(false);
        int bg = root.getBackground() instanceof android.graphics.drawable.ColorDrawable ? ((android.graphics.drawable.ColorDrawable) root.getBackground()).getColor() : Color.BLACK;
        for (int i = 0; i < 4; i++) { masks[i] = new View(act); masks[i].setBackgroundColor(bg); masks[i].setFocusable(false); root.addView(masks[i], 1, new FrameLayout.LayoutParams(0, 0)); }
        StringBuilder kids = new StringBuilder();
        for (int i = 0; i < root.getChildCount(); i++) { View c = root.getChildAt(i); kids.append(i).append(':').append(c.getClass().getSimpleName()).append(c.getVisibility() == View.VISIBLE ? "" : "(숨김)").append(' '); }
        d("ensure root=" + root.getClass().getSimpleName() + " " + root.getWidth() + "x" + root.getHeight() + " bg=" + root.getBackground() + " children=[" + kids + "] webLayer=" + web.getLayerType() + " surface=" + (view.getVideoSurfaceView() == null ? "null" : view.getVideoSurfaceView().getClass().getSimpleName()));
        // 성능 위주: 받는 속도 추정·화면 크기로 화질을 낮추지 않고, 기기가 풀 수 있는 가장 높은 화질로
        DefaultTrackSelector ts = new DefaultTrackSelector(act);
        ts.setParameters(ts.buildUponParameters().setForceHighestSupportedBitrate(true).build());
        player = new ExoPlayer.Builder(act).setTrackSelector(ts).build();
        player.setAudioAttributes(new AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true);
        player.addListener(new Player.Listener() {
            @Override public void onPlayerError(PlaybackException e) {
                // VP9를 못 푸는 TV면 H.264 재생목록으로 같은 자리에서 한 번 더
                if (!triedFallback && url != null && url.contains("fam=vp09")) {
                    triedFallback = true;
                    long p = player.getCurrentPosition();
                    boolean pw = player.getPlayWhenReady();
                    url = url.replace("fam=vp09", "fam=avc1");
                    prepare(p, pw);
                    return;
                }
                if (e.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW && live) {
                    // 실시간: 멈춰 있거나 늦어지는 동안 방송 창(유튜브 초저지연은 3초 남짓)이 앞으로 지나가 버림 → 지금 방송 자리로 다시 붙음 (ExoPlayer 권장 처리)
                    d("behind window → live edge pwr=" + player.getPlayWhenReady() + " pos=" + player.getCurrentPosition() + " win=" + player.getDuration());
                    player.seekToDefaultPosition();
                    player.prepare();
                    return;
                }
                d("error " + e.getErrorCodeName() + " " + e.getMessage() + " cause=" + e.getCause());
                push(e.getErrorCodeName());
            }
            @Override public void onPlaybackStateChanged(int s) { d("state " + s + " pwr=" + player.getPlayWhenReady()); push(null); }
            @Override public void onRenderedFirstFrame() { d("firstFrame view=" + view.getWidth() + "x" + view.getHeight() + " vis=" + view.getVisibility() + " at " + view.getLeft() + "," + view.getTop()); }
            @Override public void onIsPlayingChanged(boolean p) { push(null); }
            @Override public void onPositionDiscontinuity(Player.PositionInfo a, Player.PositionInfo b, int reason) {
                if (live) d("jump reason=" + reason + " " + a.positionMs + "→" + b.positionMs + " win=" + player.getDuration() + " pwr=" + player.getPlayWhenReady());
            }
            @Override public void onVideoSizeChanged(VideoSize v) { d("videoSize " + v.width + "x" + v.height); push(null); }
        });
        player.addAnalyticsListener(new AnalyticsListener() {
            int ok = 0;
            @Override public void onLoadCompleted(AnalyticsListener.EventTime t, LoadEventInfo i, MediaLoadData m) {
                if (ok++ < 12) d("loaded type=" + m.dataType + " track=" + m.trackType + " fmt=" + (m.trackFormat == null ? "-" : m.trackFormat.codecs + " " + m.trackFormat.width + "x" + m.trackFormat.height) + " bytes=" + i.bytesLoaded + " ms=" + i.loadDurationMs + " " + shortUri(i.uri));
            }
            @Override public void onLoadError(AnalyticsListener.EventTime t, LoadEventInfo i, MediaLoadData m, java.io.IOException e, boolean canceled) {
                d("loadError type=" + m.dataType + " track=" + m.trackType + " " + shortUri(i.uri) + " err=" + e);
            }
            @Override public void onVideoDecoderInitialized(AnalyticsListener.EventTime t, String name, long initMs, long dur) { d("videoDecoder " + name); }
            @Override public void onAudioDecoderInitialized(AnalyticsListener.EventTime t, String name, long initMs, long dur) { d("audioDecoder " + name); }
            @Override public void onTracksChanged(AnalyticsListener.EventTime t, androidx.media3.common.Tracks tr) {
                StringBuilder b = new StringBuilder();
                for (androidx.media3.common.Tracks.Group g : tr.getGroups()) for (int k = 0; k < g.length; k++) {
                    androidx.media3.common.Format f = g.getTrackFormat(k);
                    b.append(g.getType() == C.TRACK_TYPE_VIDEO ? "V" : g.getType() == C.TRACK_TYPE_AUDIO ? "A" : "T").append(':').append(f.codecs).append(' ').append(f.height).append('p').append(g.isTrackSupported(k) ? "" : "(미지원)").append(g.isTrackSelected(k) ? "*" : "").append(", ");
                }
                d("tracks " + b);
            }
            @Override public void onDroppedVideoFrames(AnalyticsListener.EventTime t, int n, long ms) { d("dropped " + n + " in " + ms + "ms"); }
        });
        view.setPlayer(player);
        ui.post(tick);
        // 상태 표시줄 숨기기·화면 돌리기처럼 웹 위치는 그대로인데 앱 틀이 바뀌면 다시 맞춤
        if (!layoutHooked) { layoutHooked = true; web.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> { if (view != null && pendingRect != null && (l != ol || t != ot || r != or || b != ob)) ui.post(() -> { if (pendingRect != null) rect(pendingRect); }); }); }
        if (pendingRect != null) rect(pendingRect); // 원인: 처음 위치가 재생기 화면을 만들기 전에 와서 버려지고, 화면은 같은 위치를 다시 안 보내서 재생기 화면이 1x1 숨김으로 남았음
    }

    private void prepare(long posMs, boolean play) {
        player.setMediaItem(new MediaItem.Builder().setUri(url).setMimeType(MimeTypes.APPLICATION_M3U8).build(), live ? C.TIME_UNSET : Math.max(0, posMs));
        player.prepare();
        player.setPlayWhenReady(play);
    }

    // {url, start(초), live, play, vol, rate}
    void load(String json) {
        try {
            JSONObject o = new JSONObject(json);
            logN = 0; // 영상마다 진단 기록을 새로
            ensure();
            url = o.getString("url");
            d("load " + url + " start=" + o.optDouble("start", 0) + " play=" + o.optBoolean("play", false));
            live = o.optBoolean("live", false);
            triedFallback = false;
            vol = (float) o.optDouble("vol", 1);
            player.setVolume(vol);
            player.setPlaybackParameters(new PlaybackParameters((float) o.optDouble("rate", 1)));
            prepare((long) (o.optDouble("start", 0) * 1000), o.optBoolean("play", false));
        } catch (Exception e) { push("load"); }
    }

    void play() { if (player != null) { if (player.getPlaybackState() == Player.STATE_ENDED) player.seekTo(0); player.play(); } }
    void pause() { if (player != null) player.pause(); }
    void seek(double sec) {
        if (player == null) return;
        long ms = (long) (sec * 1000) - (player.isCurrentMediaItemLive() ? liveBase : 0);
        if (live) d("seek " + sec + " → " + ms + " base=" + liveBase + " win=" + player.getDuration() + " pos=" + player.getCurrentPosition());
        player.seekTo(ms);
    } // 실시간: 화면 시간 → 창 안 위치
    void volume(double v) { vol = (float) Math.max(0, Math.min(1, v)); if (player != null) player.setVolume(vol); }
    void rate(double r) { if (player != null) player.setPlaybackParameters(new PlaybackParameters((float) Math.max(0.25, Math.min(4, r)))); }

    // 영상 칸 위치 {x, y, w, h(화면 CSS 픽셀), vw(화면 폭 CSS 픽셀), vis}
    private boolean layoutHooked;
    private int liveLogN;
    private long liveBase; // 실시간: 창 시작이 방송을 연 뒤 몇 ms 지점인지
    private final View[] masks = new View[4];
    private void placeMasks() {
        if (masks[0] == null) return;
        int W = root.getWidth(), H = root.getHeight(), l = web.getLeft(), t = web.getTop(), r = web.getRight(), b = web.getBottom();
        int[][] a = { { 0, 0, W, t }, { 0, b, W, H - b }, { 0, t, l, b - t }, { r, t, W - r, b - t } }; // 위·아래·왼쪽·오른쪽 (x, y, 너비, 높이)
        for (int i = 0; i < 4; i++) {
            FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) masks[i].getLayoutParams();
            int x = a[i][0] - root.getPaddingLeft(), y = a[i][1] - root.getPaddingTop(), w = Math.max(0, a[i][2]), h = Math.max(0, a[i][3]);
            if (lp.leftMargin != x || lp.topMargin != y || lp.width != w || lp.height != h) { lp.leftMargin = x; lp.topMargin = y; lp.width = w; lp.height = h; masks[i].setLayoutParams(lp); }
        }
    }
    private String pendingRect; // 재생기 화면이 만들어지기 전에 온 위치 (화면은 같은 위치를 다시 보내지 않으므로 기억했다가 씀)
    void rect(String json) {
        pendingRect = json;
        if (view == null) return;
        try {
            JSONObject o = new JSONObject(json);
            if (!o.optBoolean("vis", false)) { if (!"hidden".equals(lastRectLog)) { lastRectLog = "hidden"; d("rect hidden"); } view.setVisibility(View.INVISIBLE); return; }
            float sc = web.getWidth() / (float) Math.max(1, o.optDouble("vw", 1));
            // FrameLayout은 자식을 안쪽 여백(상태 표시줄·TV 가장자리 맞춤) 안에서 배치하므로, 여백을 빼야 웹 화면과 같은 자리에 놓임
            int x = web.getLeft() - root.getPaddingLeft() + Math.round((float) o.optDouble("x") * sc), y = web.getTop() - root.getPaddingTop() + Math.round((float) o.optDouble("y") * sc);
            int w = Math.max(1, Math.round((float) o.optDouble("w") * sc)), h = Math.max(1, Math.round((float) o.optDouble("h") * sc));
            FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) view.getLayoutParams();
            if (lp.width != w || lp.height != h || lp.leftMargin != x || lp.topMargin != y) {
                lp.width = w; lp.height = h; lp.leftMargin = x; lp.topMargin = y;
                view.setLayoutParams(lp);
            }
            view.setVisibility(View.VISIBLE);
            placeMasks();
            String k = x + "," + y + " " + w + "x" + h;
            if (!k.equals(lastRectLog)) { lastRectLog = k; d("rect " + k + " css=" + json + " web=" + web.getLeft() + "," + web.getTop() + " " + web.getWidth() + "x" + web.getHeight() + " webBg=" + web.getBackground()); }
        } catch (Exception e) { d("rect fail " + e); }
    }

    /** 지금 장면을 JPEG로 (앱 화면은 빼고 영상만) → 화면에 TVNV.onSnap(b64 또는 '') */
    void snap() {
        try {
            if (view == null || android.os.Build.VERSION.SDK_INT < 24) { web.evaluateJavascript("window.TVNV&&TVNV.onSnap&&TVNV.onSnap('')", null); return; }
            View sv = view.getVideoSurfaceView();
            VideoSize vs = player != null ? player.getVideoSize() : null;
            if (!(sv instanceof SurfaceView) || vs == null || vs.width <= 0) { web.evaluateJavascript("window.TVNV&&TVNV.onSnap&&TVNV.onSnap('')", null); return; }
            final Bitmap bm = Bitmap.createBitmap(Math.max(1, sv.getWidth()), Math.max(1, sv.getHeight()), Bitmap.Config.ARGB_8888);
            PixelCopy.request((SurfaceView) sv, bm, r -> {
                String b64 = "";
                if (r == PixelCopy.SUCCESS) {
                    java.io.ByteArrayOutputStream os = new java.io.ByteArrayOutputStream();
                    bm.compress(Bitmap.CompressFormat.JPEG, 95, os);
                    b64 = Base64.encodeToString(os.toByteArray(), Base64.NO_WRAP);
                }
                bm.recycle();
                web.evaluateJavascript("window.TVNV&&TVNV.onSnap&&TVNV.onSnap('" + b64 + "')", null);
            }, ui);
        } catch (Exception e) { web.evaluateJavascript("window.TVNV&&TVNV.onSnap&&TVNV.onSnap('')", null); }
    }

    static String shortUri(android.net.Uri u) { if (u == null) return "-"; String s = u.toString(); int q = s.indexOf('?'); String h = u.getHost(); return (h == null ? "" : h) + " " + (q > 0 ? s.substring(0, Math.min(q, 140)) : s.substring(0, Math.min(140, s.length()))).replaceFirst("^https?://[^/]+", ""); }

    void stop() {
        d("stop");
        ui.removeCallbacks(tick);
        if (player != null) { player.release(); player = null; }
        if (view != null) { root.removeView(view); view = null; }
        for (int i = 0; i < 4; i++) if (masks[i] != null) { root.removeView(masks[i]); masks[i] = null; }
    }

    // 화면에 상태 알림: {t, d, playing, pwr, state, w, h, buf, err}
    private void push(String err) {
        if (player == null) return;
        try {
            JSONObject o = new JSONObject();
            if (err != null) o.put("err", err);
            long d = player.getDuration();
            boolean live = player.isCurrentMediaItemLive();
            // 실시간 방송: 재생기의 위치는 '지금 받아 둔 짧은 창(유튜브는 3초)' 기준이라 창이 밀릴 때마다 0~1초를 왔다갔다 함
            // → 방송을 연 뒤부터 계속 늘어나는 시간(창 시작 + 창 안 위치)으로 바꿔서 알림 (진행 막대가 앞쪽에서 왔다갔다 하던 원인)
            liveBase = 0;
            if (live) {
                androidx.media3.common.Timeline tl = player.getCurrentTimeline();
                if (!tl.isEmpty()) liveBase = tl.getWindow(player.getCurrentMediaItemIndex(), new androidx.media3.common.Timeline.Window()).positionInFirstPeriodUs / 1000;
            }
            o.put("t", (player.getCurrentPosition() + liveBase) / 1000.0);
            o.put("d", live ? -2 : d == C.TIME_UNSET ? -1 : d / 1000.0);
            if (live && d != C.TIME_UNSET) { o.put("ls", liveBase / 1000.0); o.put("le", (liveBase + d) / 1000.0); } // 되감을 수 있는 범위 (끝 = 실시간)
            o.put("playing", player.isPlaying());
            o.put("pwr", player.getPlayWhenReady());
            o.put("state", player.getPlaybackState());
            VideoSize vs = player.getVideoSize();
            o.put("w", vs.width);
            o.put("h", vs.height);
            o.put("buf", (player.getBufferedPosition() + liveBase) / 1000.0);
            web.evaluateJavascript("window.TVNV&&TVNV.onState&&TVNV.onState(" + o + ")", null);
        } catch (Exception ignored) { }
    }
}
