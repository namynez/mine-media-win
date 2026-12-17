package com.octopusy.minemusic;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Shader;
import android.graphics.Typeface;
import android.text.TextUtils;
import android.text.TextPaint;

import org.json.JSONArray;
import org.json.JSONObject;

/** 재생 알림(잠금 화면) 그림: 라디오 카드·그림 없는 곡 음표 */
final class LiveCard {
    private LiveCard() { }

    static int color(String hex, int def) {
        try { if (hex != null && hex.matches("#[0-9a-fA-F]{6}")) return Color.parseColor(hex); } catch (Exception ignored) { }
        return def;
    }

    static int darker(int c, float f) {
        return Color.rgb(Math.round(Color.red(c) * f), Math.round(Color.green(c) * f), Math.round(Color.blue(c) * f));
    }

    private static int mix(int a, int b, float t, int alpha) {
        return Color.argb(alpha, Math.round(Color.red(a) + (Color.red(b) - Color.red(a)) * t),
                Math.round(Color.green(a) + (Color.green(b) - Color.green(a)) * t), Math.round(Color.blue(a) + (Color.blue(b) - Color.blue(a)) * t));
    }

    private static TextPaint text(float size, boolean bold, int alpha) {
        TextPaint p = new TextPaint(Paint.ANTI_ALIAS_FLAG);
        p.setTextSize(size);
        p.setColor(Color.argb(alpha, 255, 255, 255));
        p.setTypeface(bold ? Typeface.create(Typeface.DEFAULT, Typeface.BOLD) : Typeface.DEFAULT);
        p.setShadowLayer(3, 0, 1, 0x55000000);
        return p;
    }

    private static void draw(Canvas c, String s, float x, float y, float maxW, TextPaint p) {
        if (s == null) s = "";
        CharSequence t = TextUtils.ellipsize(s, p, maxW, TextUtils.TruncateAt.END);
        c.drawText(t, 0, t.length(), x, y, p);
    }

    /** 라디오 카드 (잠금 화면 재생 창 그림): 방송사 색 + 전파 무늬 + 이름·주파수 + ON AIR */
    static Bitmap radio(JSONObject d) {
        int S = 800;
        Bitmap b = Bitmap.createBitmap(S, S, Bitmap.Config.ARGB_8888);
        Canvas c = new Canvas(b);
        int col = color(d.optString("c1"), 0xFF3A5BD9);
        Paint bg = new Paint(); bg.setShader(new LinearGradient(0, 0, S * 0.6f, S, col, darker(col, 0.32f), Shader.TileMode.CLAMP));
        c.drawRect(0, 0, S, S, bg);
        Paint ring = new Paint(Paint.ANTI_ALIAS_FLAG); ring.setStyle(Paint.Style.STROKE); ring.setStrokeWidth(3);
        for (int k = 1; k <= 6; k++) { ring.setColor(Color.argb(Math.max(8, 28 - k * 3), 255, 255, 255)); c.drawCircle(S * 0.82f, S * 0.2f, k * 95, ring); }
        Paint pill = new Paint(Paint.ANTI_ALIAS_FLAG); pill.setColor(0xE6FF404D);
        c.drawRoundRect(new RectF(60, 70, 270, 134), 32, 32, pill);
        Paint dot = new Paint(Paint.ANTI_ALIAS_FLAG); dot.setColor(Color.WHITE); c.drawCircle(93, 102, 9, dot);
        c.drawText("ON AIR", 116, 113, text(30, true, 255));
        center(c, d.optString("name", "라디오"), 400, 104, true, 255, S);
        String sub = d.optString("freq") + (d.optString("group").isEmpty() ? "" : " · " + d.optString("group"));
        center(c, sub, 500, 44, true, 215, S);
        center(c, d.optString("desc"), 570, 34, false, 180, S);
        center(c, "인터넷 라디오 · MineMusic", S - 80, 28, false, 140, S);
        return b;
    }

    private static void center(Canvas c, String s, float y, float size, boolean bold, int alpha, int S) {
        TextPaint p = text(size, bold, alpha);
        while (p.measureText(s) > S - 120 && p.getTextSize() > size * 0.5f) p.setTextSize(p.getTextSize() - 4);
        CharSequence t = TextUtils.ellipsize(s, p, S - 120, TextUtils.TruncateAt.END);
        c.drawText(t, 0, t.length(), (S - p.measureText(t, 0, t.length())) / 2, y, p);
    }

    /** 앨범 그림이 없는 곡: 앨범 색 바탕 + 음표 */
    static Bitmap note(JSONObject d) {
        int S = 600;
        Bitmap b = Bitmap.createBitmap(S, S, Bitmap.Config.ARGB_8888);
        Canvas c = new Canvas(b);
        int c1 = color(d.optString("c1"), 0xFF6F8BFF), c2 = color(d.optString("c2"), 0xFFB58CFF);
        Paint bg = new Paint(); bg.setShader(new LinearGradient(0, 0, S, S, darker(c1, 0.75f), darker(c2, 0.45f), Shader.TileMode.CLAMP));
        c.drawRect(0, 0, S, S, bg);
        TextPaint p = text(240, false, 220);
        c.drawText("♪", (S - p.measureText("♪")) / 2, S / 2f + 85, p);
        return b;
    }
}
