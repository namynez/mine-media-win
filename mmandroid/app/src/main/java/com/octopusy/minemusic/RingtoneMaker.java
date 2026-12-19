package com.octopusy.minemusic;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.media.AudioFormat;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.media.RingtoneManager;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.MediaStore;
import android.provider.Settings;

import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;

/**
 * 벨소리 만들기 (사용자 규칙의 예외: 폰 벨소리용 짧은 구간만, 이 폰에만 저장).
 * 곡 파일(m4a·webm Opus·폰의 음악 파일)의 [start, start+dur] 를 풀어(MediaCodec) 페이드를 넣고 AAC m4a 로 다시 담아
 * 폰의 벨소리 폴더(Ringtones)에 저장 → 설정의 벨소리 목록에 나타남. set 이면 바로 기본 벨소리로 (시스템 설정 변경 허락 필요).
 */
final class RingtoneMaker {
    private static final long TO = 10_000; // MediaCodec 기다림 (µs)

    /** 결과 글 (화면에 보임). 실패하면 예외 */
    static String make(Context ctx, JSONObject j) throws Exception {
        String src = j.getString("path");
        double start = j.optDouble("start", 0), dur = j.optDouble("dur", 30);
        boolean fade = j.optBoolean("fade", true), set = j.optBoolean("set", false);
        String name = j.optString("name", "MineMusic 벨소리").replaceAll("[\\\\/:*?\"<>|]+", " ").trim();
        if (name.length() > 60) name = name.substring(0, 60);
        if (dur < 1 || dur > 60) dur = 30;
        File tmp = new File(ctx.getCacheDir(), "ringtone.m4a");
        tmp.delete();
        transcode(src, start, dur, fade, tmp);
        if (!tmp.exists() || tmp.length() < 2000) throw new Exception("만든 파일이 비어 있어요");
        Uri uri = save(ctx, tmp, name, j.optString("artist", ""));
        tmp.delete();
        if (!set) return "벨소리로 저장했어요 · 설정 › 소리 › 벨소리에서 ‘" + name + "’를 고르세요";
        if (Build.VERSION.SDK_INT >= 23 && !Settings.System.canWrite(ctx)) {
            Intent i = new Intent(Settings.ACTION_MANAGE_WRITE_SETTINGS, Uri.parse("package:" + ctx.getPackageName()));
            i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            ctx.startActivity(i);
            return "저장했어요. 바로 지정하려면 열린 화면에서 MineMusic 을 ‘허용’한 뒤 한 번 더 눌러 주세요 (지금은 설정 › 소리 › 벨소리에서 고를 수도 있어요)";
        }
        RingtoneManager.setActualDefaultRingtoneUri(ctx, RingtoneManager.TYPE_RINGTONE, uri);
        return "저장하고 내 벨소리로 지정했어요 · " + name;
    }

    // ---- 풀기 → 페이드 → AAC ----
    static void transcode(String src, double start, double dur, boolean fade, File out) throws Exception {
        MediaExtractor ex = new MediaExtractor();
        MediaCodec dec = null, enc = null;
        MediaMuxer mux = null;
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
            final long startUs = (long) (start * 1e6), endUs = (long) ((start + dur) * 1e6);
            ex.seekTo(startUs, MediaExtractor.SEEK_TO_PREVIOUS_SYNC);
            dec = MediaCodec.createDecoderByType(inF.getString(MediaFormat.KEY_MIME));
            dec.configure(inF, null, null, 0);
            dec.start();

            int sr = inF.getInteger(MediaFormat.KEY_SAMPLE_RATE), ch = inF.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
            boolean floatPcm = false;
            final double fadeIn = fade ? Math.min(1.5, dur / 4) : 0.02, fadeOut = fade ? Math.min(2.5, dur / 3) : 0.03; // 페이드를 꺼도 딸깍 소리만 막음
            boolean inEos = false, decEos = false, encInEos = false;
            long written = 0;            // 인코더에 넣은 표본 수(채널당)
            ByteBuffer pend = null;      // 인코더에 아직 못 넣은 PCM
            int track = -1;
            boolean muxStarted = false;
            MediaCodec.BufferInfo bi = new MediaCodec.BufferInfo();
            long guard = System.currentTimeMillis() + 120_000;

            while (true) {
                if (System.currentTimeMillis() > guard) throw new Exception("시간이 너무 오래 걸려요");
                // 1) 풀기 입력
                if (!inEos) {
                    int ii = dec.dequeueInputBuffer(TO);
                    if (ii >= 0) {
                        ByteBuffer b = dec.getInputBuffer(ii);
                        int n = ex.readSampleData(b, 0);
                        long t = ex.getSampleTime();
                        if (n < 0 || t > endUs + 200_000) {
                            dec.queueInputBuffer(ii, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inEos = true;
                        } else {
                            dec.queueInputBuffer(ii, 0, n, t, 0);
                            ex.advance();
                        }
                    }
                }
                // 2) 풀린 PCM → 고른 구간만, 페이드
                if (!decEos && pend == null) {
                    int oi = dec.dequeueOutputBuffer(bi, TO);
                    if (oi == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                        MediaFormat of = dec.getOutputFormat();
                        sr = of.getInteger(MediaFormat.KEY_SAMPLE_RATE);
                        ch = of.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
                        if (Build.VERSION.SDK_INT >= 24 && of.containsKey(MediaFormat.KEY_PCM_ENCODING))
                            floatPcm = of.getInteger(MediaFormat.KEY_PCM_ENCODING) == AudioFormat.ENCODING_PCM_FLOAT;
                    } else if (oi >= 0) {
                        if (enc == null) { // 첫 PCM 에서 인코더 준비 (표본 주파수·채널은 풀린 소리에 맞춤)
                            MediaFormat ef = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_AAC, sr, Math.min(ch, 2));
                            ef.setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC);
                            ef.setInteger(MediaFormat.KEY_BIT_RATE, 192_000);
                            ef.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 1 << 16);
                            enc = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_AAC);
                            enc.configure(ef, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
                            enc.start();
                        }
                        ByteBuffer ob = dec.getOutputBuffer(oi);
                        if (bi.size > 0 && ob != null) {
                            ob.position(bi.offset).limit(bi.offset + bi.size);
                            ob.order(ByteOrder.nativeOrder());
                            int bps = floatPcm ? 4 : 2, frames = bi.size / (bps * ch), outCh = Math.min(ch, 2);
                            ByteBuffer pcm = ByteBuffer.allocate(frames * outCh * 2).order(ByteOrder.nativeOrder());
                            for (int f = 0; f < frames; f++) {
                                long t = bi.presentationTimeUs + (long) (f * 1e6 / sr);
                                boolean keep = t >= startUs && t < endUs;
                                double rel = (t - startUs) / 1e6, g = 1;
                                if (rel < fadeIn) g = Math.max(0, rel / fadeIn);
                                if (dur - rel < fadeOut) g = Math.min(g, Math.max(0, (dur - rel) / fadeOut));
                                for (int c = 0; c < ch; c++) {
                                    double v = floatPcm ? ob.getFloat() : ob.getShort() / 32768.0;
                                    if (keep && c < outCh) pcm.putShort((short) Math.max(-32768, Math.min(32767, Math.round(v * g * 32767))));
                                }
                            }
                            pcm.flip();
                            if (pcm.remaining() > 0) pend = pcm;
                        }
                        dec.releaseOutputBuffer(oi, false);
                        if ((bi.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) decEos = true;
                    }
                }
                if (enc == null) { if (decEos) throw new Exception("소리를 풀지 못했어요"); continue; }
                // 3) 인코더 입력
                if (pend != null || (decEos && !encInEos)) {
                    int ii = enc.dequeueInputBuffer(TO);
                    if (ii >= 0) {
                        ByteBuffer b = enc.getInputBuffer(ii);
                        long pts = written * 1_000_000L / sr;
                        if (pend != null) {
                            int n = Math.min(b.remaining(), pend.remaining());
                            n -= n % (2 * Math.min(ch, 2));
                            ByteBuffer slice = pend.duplicate(); slice.limit(slice.position() + n);
                            b.put(slice);
                            pend.position(pend.position() + n);
                            written += n / (2 * Math.min(ch, 2));
                            enc.queueInputBuffer(ii, 0, n, pts, 0);
                            if (!pend.hasRemaining()) pend = null;
                        } else {
                            enc.queueInputBuffer(ii, 0, 0, pts, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            encInEos = true;
                        }
                    }
                }
                // 4) 인코더 출력 → m4a
                int eo = enc.dequeueOutputBuffer(bi, TO);
                if (eo == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    mux = new MediaMuxer(out.getPath(), MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
                    track = mux.addTrack(enc.getOutputFormat());
                    mux.start();
                    muxStarted = true;
                } else if (eo >= 0) {
                    ByteBuffer ob = enc.getOutputBuffer(eo);
                    if ((bi.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) bi.size = 0;
                    if (bi.size > 0 && muxStarted && ob != null) {
                        ob.position(bi.offset).limit(bi.offset + bi.size);
                        mux.writeSampleData(track, ob, bi);
                    }
                    enc.releaseOutputBuffer(eo, false);
                    if ((bi.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) break;
                }
            }
        } finally {
            try { if (mux != null) { mux.stop(); mux.release(); } } catch (Exception ignored) { }
            try { if (enc != null) { enc.stop(); enc.release(); } } catch (Exception ignored) { }
            try { if (dec != null) { dec.stop(); dec.release(); } } catch (Exception ignored) { }
            ex.release();
        }
    }

    // ---- 벨소리 폴더에 저장 ----
    static Uri save(Context ctx, File f, String name, String artist) throws Exception {
        ContentResolver cr = ctx.getContentResolver();
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name + ".m4a");
        v.put(MediaStore.MediaColumns.TITLE, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, "audio/mp4");
        v.put(MediaStore.Audio.Media.ARTIST, artist);
        v.put(MediaStore.Audio.Media.IS_RINGTONE, true);
        v.put(MediaStore.Audio.Media.IS_NOTIFICATION, false);
        v.put(MediaStore.Audio.Media.IS_ALARM, false);
        v.put(MediaStore.Audio.Media.IS_MUSIC, false);
        if (Build.VERSION.SDK_INT >= 29) {
            v.put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_RINGTONES);
            v.put(MediaStore.MediaColumns.IS_PENDING, 1);
            Uri uri = cr.insert(MediaStore.Audio.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY), v);
            if (uri == null) throw new Exception("벨소리 폴더에 저장하지 못했어요");
            try (OutputStream os = cr.openOutputStream(uri); InputStream is = new FileInputStream(f)) {
                copy(is, os);
            }
            ContentValues done = new ContentValues();
            done.put(MediaStore.MediaColumns.IS_PENDING, 0);
            cr.update(uri, done, null, null);
            return uri;
        }
        // 안드로이드 9 이하: 공용 Ringtones 폴더 (저장 권한 필요)
        File dir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_RINGTONES);
        dir.mkdirs();
        File dst = new File(dir, name + ".m4a");
        for (int i = 2; dst.exists(); i++) dst = new File(dir, name + " " + i + ".m4a");
        try (OutputStream os = new FileOutputStream(dst); InputStream is = new FileInputStream(f)) {
            copy(is, os);
        } catch (Exception e) {
            throw new Exception("저장 권한이 없어 벨소리 폴더에 쓰지 못했어요 (설정 › 앱 › MineMusic › 권한 › 저장공간)");
        }
        v.put(MediaStore.MediaColumns.DATA, dst.getAbsolutePath());
        Uri uri = cr.insert(MediaStore.Audio.Media.EXTERNAL_CONTENT_URI, v);
        if (uri == null) throw new Exception("벨소리 목록에 넣지 못했어요");
        return uri;
    }

    private static void copy(InputStream is, OutputStream os) throws Exception {
        byte[] buf = new byte[64 * 1024];
        int n;
        while ((n = is.read(buf)) > 0) os.write(buf, 0, n);
    }
}
