package com.octopusy.tubedeck;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.TextView;

import androidx.media3.common.AudioAttributes;
import androidx.media3.common.C;
import androidx.media3.common.MediaItem;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.ui.PlayerView;

/**
 * TV 모드 전체 화면: 안드로이드 기본 영상 재생기(ExoPlayer)로 재생.
 * 웹 화면 안에서 그리는 영상과 달리 TV의 영상 재생 경로를 타서, TV의 화질 보정(색·선명도)과 높은 화질을 그대로 받음.
 * 엔진이 주는 HLS 재생목록(127.0.0.1)을 그대로 씀. 끝나면(뒤로 키·영상 끝) 위치를 화면(웹)에 돌려줌.
 */
public class NativePlayerActivity extends Activity {
    static final String X_URL = "url", X_FALLBACK = "fallback", X_TITLE = "title", X_POS = "pos", X_LIVE = "live", X_MARGIN = "margin";
    static final String R_POS = "pos", R_PLAYING = "playing", R_ENDED = "ended", R_ERROR = "error";

    private ExoPlayer player;
    private PlayerView view;
    private TextView title;
    private String url, fallback;
    private boolean triedFallback, ended, live;
    private final Handler ui = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        Intent i = getIntent();
        url = i.getStringExtra(X_URL);
        fallback = i.getStringExtra(X_FALLBACK);
        live = i.getBooleanExtra(X_LIVE, false);
        long pos = i.getLongExtra(X_POS, 0);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        // TV가 가장자리를 잘라 보여 주는 만큼 안쪽으로 (설정의 '화면 가장자리 맞춤', 천분율)
        int pm = Math.max(0, Math.min(60, i.getIntExtra(X_MARGIN, 0)));
        if (pm > 0) {
            android.util.DisplayMetrics dm = getResources().getDisplayMetrics();
            int mx = dm.widthPixels * pm / 1000, my = dm.heightPixels * pm / 1000;
            root.setPadding(mx, my, mx, my);
        }
        view = new PlayerView(this);
        view.setKeepScreenOn(true);
        view.setShowNextButton(false);
        view.setShowPreviousButton(false);
        view.setControllerShowTimeoutMs(3500);
        root.addView(view, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        // 제목: 조작 막대가 보일 때만
        title = new TextView(this);
        title.setTextColor(Color.WHITE);
        title.setTextSize(20);
        title.setShadowLayer(6, 0, 1, Color.BLACK);
        title.setPadding(48, 28, 48, 0);
        title.setMaxLines(2);
        title.setText(i.getStringExtra(X_TITLE));
        root.addView(title, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP));
        view.setControllerVisibilityListener((PlayerView.ControllerVisibilityListener) v -> title.setVisibility(v));
        setContentView(root);
        immersive();

        player = new ExoPlayer.Builder(this).setSeekBackIncrementMs(10000).setSeekForwardIncrementMs(10000).build();
        player.setAudioAttributes(new AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true);
        player.addListener(new Player.Listener() {
            @Override
            public void onPlayerError(PlaybackException e) {
                // VP9를 못 푸는 TV면 H.264로 한 번 더
                if (!triedFallback && fallback != null && !fallback.isEmpty() && !fallback.equals(url)) {
                    triedFallback = true;
                    long p = player.getCurrentPosition();
                    load(fallback, p);
                    return;
                }
                finishWith(e.getErrorCodeName());
            }

            @Override
            public void onPlaybackStateChanged(int st) {
                if (st == Player.STATE_ENDED && !live) { ended = true; finishWith(null); }
            }
        });
        view.setPlayer(player);
        load(url, pos);
    }

    private void load(String u, long posMs) {
        MediaItem.Builder mb = new MediaItem.Builder().setUri(u).setMimeType(MimeTypes.APPLICATION_M3U8);
        player.setMediaItem(mb.build(), live ? C.TIME_UNSET : Math.max(0, posMs));
        player.prepare();
        player.setPlayWhenReady(true);
    }

    private void immersive() {
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c != null) {
                c.hide(WindowInsets.Type.statusBars() | WindowInsets.Type.navigationBars());
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            }
        } else {
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
        }
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent e) {
        // 조작 막대가 숨어 있을 때 ←/→ 는 10초 이동, 확인은 재생/멈춤 (보이면 막대 안에서 이동)
        if (e.getAction() == KeyEvent.ACTION_DOWN && player != null && !view.isControllerFullyVisible()) {
            switch (e.getKeyCode()) {
                case KeyEvent.KEYCODE_DPAD_LEFT: if (!live || player.isCurrentMediaItemSeekable()) player.seekBack(); view.showController(); return true;
                case KeyEvent.KEYCODE_DPAD_RIGHT: if (!live || player.isCurrentMediaItemSeekable()) player.seekForward(); view.showController(); return true;
                case KeyEvent.KEYCODE_DPAD_CENTER: case KeyEvent.KEYCODE_ENTER: case KeyEvent.KEYCODE_NUMPAD_ENTER:
                    if (e.getRepeatCount() == 0) { if (player.isPlaying()) player.pause(); else player.play(); view.showController(); }
                    return true;
                case KeyEvent.KEYCODE_DPAD_UP: case KeyEvent.KEYCODE_DPAD_DOWN:
                    view.showController(); return true;
            }
        }
        // 진행 막대를 골랐을 때 ←/→: 직접 앞뒤로 (누르고 있으면 점점 크게)
        int kc = e.getKeyCode();
        if (player != null && view.isControllerFullyVisible() && (kc == KeyEvent.KEYCODE_DPAD_LEFT || kc == KeyEvent.KEYCODE_DPAD_RIGHT)) {
            View f = view.findFocus();
            if (f != null && f.getId() == androidx.media3.ui.R.id.exo_progress) {
                if (e.getAction() == KeyEvent.ACTION_DOWN && (!live || player.isCurrentMediaItemSeekable())) {
                    long d = player.getDuration(), p = player.getCurrentPosition();
                    int rep = e.getRepeatCount();
                    long step = Math.max(10000, d > 0 ? d / 200 : 0) * (rep > 20 ? 6 : rep > 8 ? 3 : 1);
                    long t = p + (kc == KeyEvent.KEYCODE_DPAD_LEFT ? -step : step);
                    if (d > 0) t = Math.min(t, d - 1000);
                    player.seekTo(Math.max(0, t));
                    view.showController();
                }
                return true;
            }
        }
        if (e.getKeyCode() != KeyEvent.KEYCODE_BACK && view.dispatchKeyEvent(e)) return true; // 조작 막대 안의 이동·재생 키
        return super.dispatchKeyEvent(e);
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() {
        if (view.isControllerFullyVisible()) { view.hideController(); return; } // 먼저 조작 막대 닫기
        finishWith(null);
    }

    private void finishWith(String err) {
        if (isFinishing()) return;
        Intent r = new Intent();
        if (player != null) {
            r.putExtra(R_POS, player.getCurrentPosition() / 1000.0);
            r.putExtra(R_PLAYING, player.getPlayWhenReady() && !ended);
        }
        r.putExtra(R_ENDED, ended);
        if (err != null) r.putExtra(R_ERROR, err);
        setResult(RESULT_OK, r);
        finish();
    }

    @Override
    protected void onStop() {
        super.onStop();
        if (player != null && !isFinishing()) player.pause(); // 홈 버튼 등으로 나가면 멈춤
    }

    @Override
    protected void onDestroy() {
        if (player != null) { player.release(); player = null; }
        super.onDestroy();
    }
}
