package com.octopusy.minemusic;

import java.io.File;
import java.io.FileOutputStream;

/**
 * 곡 사이 찾기 v4 재료 (엔진 kpopplayer/music.go featAcc 와 같은 계산 — 고치면 양쪽 같이, TubeDeck 사본도):
 * 약 8kHz 로 줄인 소리를 0.5초마다 4096 창으로 FFT →
 *   조성 12칸(65~2000Hz 를 12음으로, 합 1) ×255, 음색 24칸(100~3800Hz mel 띠의 log10 세기) (log+10)×20 → 36바이트
 * 엔진이 seg/<id>.ft 로 읽어 '음악 내용 변화'를 계산. 메모리: 창 하나 + 결과(5시간 ≈ 1.3MB)
 */
final class MusicFeat {
    static final int NF = 4096;
    private final int dec;        // 몇 표본씩 평균내 줄일지 (44.1k → 5 = 8.82k, 48k → 6 = 8k)
    private final double sr;      // 줄인 뒤 표본률
    private final int hop;        // 0.5초
    private final float[] ring = new float[NF * 2];
    private int have = 0;         // ring 에 든 표본
    private long total = 0, next = 0;
    private double acc = 0;
    private int accN = 0;
    private final double[] win = new double[NF], re = new double[NF], im = new double[NF];
    private final int[] pcBin = new int[NF / 2 + 1];
    private final double[][] melW = new double[24][];
    private final int[] melLo = new int[24];
    private final java.io.ByteArrayOutputStream out = new java.io.ByteArrayOutputStream(1 << 20);

    MusicFeat(int srcRate) {
        dec = Math.max(1, Math.round(srcRate / 8000f));
        sr = (double) srcRate / dec;
        hop = (int) Math.round(sr / 2);
        for (int i = 0; i < NF; i++) win[i] = 0.5 - 0.5 * Math.cos(2 * Math.PI * i / (NF - 1));
        for (int b = 0; b <= NF / 2; b++) {
            double f = b * sr / NF;
            pcBin[b] = -1;
            if (f >= 65 && f <= 2000) pcBin[b] = (((int) Math.round(12 * Math.log(f / 440) / Math.log(2))) % 12 + 12) % 12;
        }
        double[] edges = new double[26];
        for (int i = 0; i < 26; i++) edges[i] = mel2hz(hz2mel(100) + (hz2mel(3800) - hz2mel(100)) * i / 25.0);
        for (int i = 0; i < 24; i++) {
            double lo = edges[i], c = edges[i + 1], hi = edges[i + 2];
            java.util.ArrayList<Double> w = new java.util.ArrayList<>();
            int first = -1;
            for (int b = 0; b <= NF / 2; b++) {
                double f = b * sr / NF, v = Math.max(0, Math.min((f - lo) / (c - lo), (hi - f) / (hi - c)));
                if (v > 0) { if (first < 0) first = b; w.add(v); } else if (first >= 0) break;
            }
            melLo[i] = Math.max(0, first);
            melW[i] = new double[w.size()];
            for (int j = 0; j < w.size(); j++) melW[i][j] = w.get(j);
        }
    }

    private static double hz2mel(double f) { return 2595 * Math.log10(1 + f / 700); }
    private static double mel2hz(double m) { return 700 * (Math.pow(10, m / 2595) - 1); }

    /** 한 채널로 섞은 표본 하나 (원래 표본률) */
    void push(double v) {
        acc += v;
        if (++accN < dec) return;
        float s = (float) (acc / accN);
        acc = 0;
        accN = 0;
        if (have == ring.length) { // 앞을 버림 (다음 창에 필요한 것만 남김)
            int drop = (int) Math.max(0, Math.min(have, have - (total - next)));
            System.arraycopy(ring, drop, ring, 0, have - drop);
            have -= drop;
        }
        ring[have++] = s;
        total++;
        while (next + NF <= total) {
            int st = (int) (have - (total - next));
            frame(st);
            next += hop;
        }
    }

    private void frame(int st) {
        for (int i = 0; i < NF; i++) { re[i] = ring[st + i] * win[i]; im[i] = 0; }
        fft(re, im);
        double[] ch = new double[12];
        double[] pw = new double[NF / 2 + 1];
        for (int b = 0; b <= NF / 2; b++) {
            pw[b] = re[b] * re[b] + im[b] * im[b];
            if (pcBin[b] >= 0) ch[pcBin[b]] += pw[b];
        }
        double tot = 1e-9;
        for (double v : ch) tot += v;
        for (int i = 0; i < 12; i++) out.write(q((ch[i] + 1e-9 / 12) / tot * 255));
        for (int i = 0; i < 24; i++) {
            double sum = 0;
            for (int j = 0; j < melW[i].length; j++) sum += melW[i][j] * pw[melLo[i] + j];
            out.write(q((Math.log10(sum + 1e-9) + 10) * 20));
        }
    }

    private static int q(double v) { return (int) Math.max(0, Math.min(255, Math.round(v))); }

    private static void fft(double[] re, double[] im) {
        int n = re.length;
        for (int i = 1, j = 0; i < n; i++) {
            int bit = n >> 1;
            for (; (j & bit) != 0; bit >>= 1) j ^= bit;
            j ^= bit;
            if (i < j) { double t = re[i]; re[i] = re[j]; re[j] = t; t = im[i]; im[i] = im[j]; im[j] = t; }
        }
        for (int len = 2; len <= n; len <<= 1) {
            double ang = -2 * Math.PI / len, wr = Math.cos(ang), wi = Math.sin(ang);
            for (int i = 0; i < n; i += len) {
                double cr = 1, ci = 0;
                for (int k = 0; k < len / 2; k++) {
                    int a = i + k, b = i + k + len / 2;
                    double vr = re[b] * cr - im[b] * ci, vi = re[b] * ci + im[b] * cr;
                    re[b] = re[a] - vr; im[b] = im[a] - vi;
                    re[a] += vr; im[a] += vi;
                    double t = cr * wr - ci * wi; ci = cr * wi + ci * wr; cr = t;
                }
            }
        }
    }

    /** 다 풀었으면 파일로 (엔진이 읽는 seg/<id>.ft) — 다 쓰고 이름을 바꿈 */
    void save(String path) throws Exception {
        if (path == null || path.isEmpty() || out.size() < 36 * 100) return;
        File f = new File(path), tmp = new File(path + ".part");
        if (f.getParentFile() != null) f.getParentFile().mkdirs();
        try (FileOutputStream o = new FileOutputStream(tmp)) { out.writeTo(o); }
        if (!tmp.renameTo(f)) { f.delete(); tmp.renameTo(f); }
    }
}
