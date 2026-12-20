package com.octopusy.tubedeck;

import android.media.AudioFormat;
import android.media.MediaCodec;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.os.Build;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;

/**
 * 한 영상에 여러 곡이 든 음원: 곡 사이 조용한 곳을 찾을 재료.
 * 받아 둔 소리 파일(m4a·webm Opus)을 MediaCodec 으로 조금씩 풀며 0.1초마다 크기(dBFS, 정수)를 잼 → "-31,-30,…"
 * 곡 사이 찾기는 엔진(Go, MineMusic 과 같은 findSongGaps)이 함 (/api/segments/levels). 메모리는 풀린 조각 하나만 씀.
 * MineMusic(mmandroid) GapLevels.java 와 같음 — 고치면 양쪽 같이.
 * 느린 폰: 앞에서부터 5분(3000칸)어치를 풀 때마다 part 로 먼저 넘김 → 화면이 그만큼 곡 구간을 먼저 보여 줌. 돌려주는 건 남은 꼬리만.
 */
final class GapLevels {
    private static final long TO = 10_000; // µs
    static final int PART = 3000;          // 0.1초 × 3000 = 5분

    interface Part { void part(int start, String csv); }

    static String levels(String src, Part cb) throws Exception { return levels(src, cb, null); }

    /** ftOut: 음악 특징(MusicFeat)도 재서 이 파일로 (곡 사이 찾기 v4, null 이면 크기만) */
    static String levels(String src, Part cb, String ftOut) throws Exception {
        MusicFeat mf = null;
        MediaExtractor ex = new MediaExtractor();
        MediaCodec dec = null;
        try {
            ex.setDataSource(src);
            int ti = -1;
            MediaFormat inF = null;
            for (int i = 0; i < ex.getTrackCount(); i++) {
                MediaFormat f = ex.getTrackFormat(i);
                String m = f.getString(MediaFormat.KEY_MIME);
                if (m != null && m.startsWith("audio/")) { ti = i; inF = f; break; }
            }
            if (ti < 0) throw new Exception("소리를 찾지 못했어요");
            ex.selectTrack(ti);
            dec = MediaCodec.createDecoderByType(inF.getString(MediaFormat.KEY_MIME));
            dec.configure(inF, null, null, 0);
            dec.start();
            int sr = inF.getInteger(MediaFormat.KEY_SAMPLE_RATE), ch = inF.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
            boolean floatPcm = false;
            int win = sr / 10;               // 0.1초에 든 표본 수 (채널당)
            double sum = 0;
            int cnt = 0;                     // 이번 0.1초에 더한 표본 수 (채널당)
            StringBuilder out = new StringBuilder(1 << 16);
            int sent = 0, inOut = 0;         // 넘긴 칸 수, out 에 든 칸 수
            boolean inEos = false, outEos = false;
            MediaCodec.BufferInfo bi = new MediaCodec.BufferInfo();
            // 긴 영상(5시간)은 느린 폰에서 20분을 넘김 → 정해진 시간 대신 '3분 넘게 하나도 못 풂'일 때만 그만 (12-20 26곡에서 멈춘 것)
            long t0 = System.currentTimeMillis(), lastOut = t0;
            while (!outEos) {
                long now = System.currentTimeMillis();
                if (now - lastOut > 3 * 60_000L || now - t0 > 3 * 3600_000L) throw new Exception("소리를 풀다 멈췄어요");
                if (!inEos) {
                    int ii = dec.dequeueInputBuffer(TO);
                    if (ii >= 0) {
                        ByteBuffer b = dec.getInputBuffer(ii);
                        int n = ex.readSampleData(b, 0);
                        if (n < 0) {
                            dec.queueInputBuffer(ii, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inEos = true;
                        } else {
                            dec.queueInputBuffer(ii, 0, n, ex.getSampleTime(), 0);
                            ex.advance();
                        }
                    }
                }
                int oi = dec.dequeueOutputBuffer(bi, TO);
                if (oi == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    MediaFormat of = dec.getOutputFormat();
                    sr = of.getInteger(MediaFormat.KEY_SAMPLE_RATE);
                    ch = of.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
                    win = Math.max(1, sr / 10);
                    if (Build.VERSION.SDK_INT >= 24 && of.containsKey(MediaFormat.KEY_PCM_ENCODING))
                        floatPcm = of.getInteger(MediaFormat.KEY_PCM_ENCODING) == AudioFormat.ENCODING_PCM_FLOAT;
                } else if (oi >= 0) {
                    ByteBuffer ob = dec.getOutputBuffer(oi);
                    if (bi.size > 0 && ob != null) {
                        lastOut = System.currentTimeMillis();
                        ob.position(bi.offset).limit(bi.offset + bi.size);
                        ob.order(ByteOrder.nativeOrder());
                        int bps = floatPcm ? 4 : 2, frames = bi.size / (bps * ch);
                        if (ftOut != null && mf == null) mf = new MusicFeat(sr);
                        for (int f = 0; f < frames; f++) {
                            double s2 = 0, mono = 0;
                            for (int c = 0; c < ch; c++) {
                                double v = floatPcm ? ob.getFloat() : ob.getShort() / 32768.0;
                                s2 += v * v;
                                mono += v;
                            }
                            if (mf != null) mf.push(mono / ch);
                            sum += s2 / ch;
                            if (++cnt >= win) {
                                if (out.length() > 0) out.append(',');
                                out.append(Math.round(10 * Math.log10(sum / cnt + 1e-12)));
                                sum = 0;
                                cnt = 0;
                                if (++inOut >= PART && cb != null) {
                                    cb.part(sent, out.toString());
                                    sent += inOut;
                                    inOut = 0;
                                    out.setLength(0);
                                }
                            }
                        }
                    }
                    dec.releaseOutputBuffer(oi, false);
                    if ((bi.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) outEos = true;
                }
            }
            if (mf != null) {
                try { mf.save(ftOut); } catch (Exception e) { /* 특징이 없으면 엔진이 크기만으로 */ }
            }
            return out.toString();
        } finally {
            try { if (dec != null) { dec.stop(); dec.release(); } } catch (Exception ignored) {}
            ex.release();
        }
    }
}
