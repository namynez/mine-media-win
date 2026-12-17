package com.octopusy.mineremote;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.Deflater;
import java.util.zip.Inflater;

/**
 * 블루투스(BLE) 하나로 여러 TCP 연결을 PC에 보냄 (PC 쪽 btmux.go와 짝).
 * 폰 안에 127.0.0.1:임의 포트를 열고, WebView가 그 주소로 연결하면 PC의 리모컨 주소(127.0.0.1:37882)로 이어짐.
 * 패킷: [순번 2][종류 1][연결 번호 2][내용] — 1 HELLO · 2 OPEN · 3 DATA(raw deflate) · 4 CLOSE · 5 PING
 * 안드로이드 API를 쓰지 않음 (PC에서도 시험할 수 있게).
 */
public class TunnelMux {
    static final int HELLO = 1, OPEN = 2, DATA = 3, CLOSE = 4, PING = 5, HDR = 5;

    /** BLE 쪽: 패킷 하나를 보냄 (보낼 때까지 기다림). 못 보내면 false */
    public interface Link { boolean write(byte[] p); }

    public interface Listener {
        void onReady(String infoJson);   // PC가 HELLO에 대답함
        void onLog(String m);
    }

    private final Link link;
    private final Listener lis;
    private final Object lock = new Object();
    private ServerSocket server;
    private volatile boolean ready;
    private volatile boolean up;
    private int maxPay = 15;
    private int nextId = 1;
    private int txSeq;
    private int rr;
    private final Map<Integer, Stream> streams = new HashMap<>();
    private final List<Integer> order = new ArrayList<>();
    private final ArrayDeque<byte[]> ctrl = new ArrayDeque<>();
    private volatile boolean stopped;

    class Stream {
        final int id;
        final Socket sock;
        final ArrayDeque<byte[]> out = new ArrayDeque<>();
        final Inflater inf = new Inflater(true);
        boolean closed, sentClose;
        Stream(int id, Socket s) { this.id = id; this.sock = s; }
    }

    public TunnelMux(Link link, Listener lis) { this.link = link; this.lis = lis; }

    /** 폰 안의 주소를 열고 시작. 포트를 돌려줌 */
    public int start() throws Exception {
        server = new ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"));
        Thread a = new Thread(this::acceptLoop, "bt-accept"); a.setDaemon(true); a.start();
        Thread s = new Thread(this::sendLoop, "bt-send"); s.setDaemon(true); s.start();
        Thread p = new Thread(this::pingLoop, "bt-ping"); p.setDaemon(true); p.start();
        return server.getLocalPort();
    }

    public int port() { return server == null ? 0 : server.getLocalPort(); }
    public boolean isReady() { return ready; }

    public void stop() {
        stopped = true;
        linkDown();
        try { server.close(); } catch (Exception ignored) { }
        synchronized (lock) { lock.notifyAll(); }
    }

    /** BLE 연결이 준비됨 (알림 켜짐). mtu: 정해진 ATT MTU */
    public void linkUp(int mtu) {
        synchronized (lock) {
            resetLocked();
            up = true;
            ready = false;
            maxPay = Math.max(15, Math.min(507, mtu - 3 - HDR));
            txSeq = 0;
            ctrl.add(packet(HELLO, 0, ("{\"mtu\":" + mtu + "}").getBytes(StandardCharsets.UTF_8)));
            lock.notifyAll();
        }
    }

    /** BLE 연결이 끊김: 열린 연결을 모두 닫음 (WebView가 다시 연결함) */
    public void linkDown() {
        synchronized (lock) {
            up = false;
            ready = false;
            resetLocked();
            lock.notifyAll();
        }
    }

    private void resetLocked() {
        for (Stream s : streams.values()) closeQuiet(s);
        streams.clear();
        order.clear();
        ctrl.clear();
    }

    private static void closeQuiet(Stream s) {
        s.closed = true;
        try { s.sock.close(); } catch (Exception ignored) { }
        s.inf.end();
    }

    static byte[] packet(int typ, int sid, byte[] pay) {
        int n = pay == null ? 0 : pay.length;
        byte[] p = new byte[HDR + n];
        p[2] = (byte) typ;
        p[3] = (byte) (sid >> 8);
        p[4] = (byte) sid;
        if (n > 0) System.arraycopy(pay, 0, p, HDR, n);
        return p;
    }

    /** PC가 보낸 패킷 (BLE 알림, 순서대로 옴) */
    public void onPacket(byte[] p) {
        if (p == null || p.length < HDR) return;
        int typ = p[2] & 0xff, sid = ((p[3] & 0xff) << 8) | (p[4] & 0xff);
        if (typ == HELLO) {
            String info = new String(p, HDR, p.length - HDR, StandardCharsets.UTF_8);
            synchronized (lock) { ready = true; lock.notifyAll(); }
            lis.onReady(info);
            return;
        }
        if (typ == PING) return;
        Stream s;
        synchronized (lock) { s = streams.get(sid); }
        if (s == null) return;
        if (typ == CLOSE) {
            synchronized (lock) { s.sentClose = true; closeLocked(s, false); }
            return;
        }
        if (typ == DATA) {
            try {
                s.inf.setInput(p, HDR, p.length - HDR);
                byte[] buf = new byte[16384];
                OutputStream os = s.sock.getOutputStream();
                int n;
                while ((n = s.inf.inflate(buf)) > 0) os.write(buf, 0, n);
                os.flush();
            } catch (Exception e) {
                synchronized (lock) { closeLocked(s, true); }
            }
        }
    }

    private void acceptLoop() {
        while (!stopped) {
            try {
                Socket c = server.accept();
                c.setTcpNoDelay(true);
                Stream s;
                synchronized (lock) {
                    // BLE가 준비될 때까지 잠시 기다림 (다시 연결 중일 수 있음)
                    long until = System.currentTimeMillis() + 12000;
                    while (!ready && !stopped && System.currentTimeMillis() < until) lock.wait(500);
                    if (!ready) { c.close(); continue; }
                    int id = nextId;
                    nextId = nextId >= 65000 ? 1 : nextId + 1;
                    s = new Stream(id, c);
                    streams.put(id, s);
                    if (!order.contains(id)) order.add(id);
                    ctrl.add(packet(OPEN, id, null));
                    lock.notifyAll();
                }
                final Stream fs = s;
                Thread t = new Thread(() -> readLoop(fs), "bt-read-" + s.id);
                t.setDaemon(true);
                t.start();
            } catch (Exception e) {
                if (stopped) return;
            }
        }
    }

    /** WebView → PC: 읽어서 줄이고 잘라 보냄 */
    private void readLoop(Stream s) {
        Deflater def = new Deflater(5, true);
        byte[] buf = new byte[16384], zb = new byte[16384];
        try {
            InputStream in = s.sock.getInputStream();
            int n;
            while ((n = in.read(buf)) > 0) {
                def.setInput(buf, 0, n);
                ByteArrayOutputStream bo = new ByteArrayOutputStream();
                int z;
                do {
                    z = def.deflate(zb, 0, zb.length, Deflater.SYNC_FLUSH);
                    bo.write(zb, 0, z);
                } while (z == zb.length);
                if (!queue(s, bo.toByteArray())) break;
            }
        } catch (Exception ignored) {
        } finally {
            def.end();
            synchronized (lock) { closeLocked(s, true); }
        }
    }

    private boolean queue(Stream s, byte[] data) throws InterruptedException {
        synchronized (lock) {
            int off = 0;
            while (off < data.length) {
                while (s.out.size() > 64 && !s.closed) { lock.notifyAll(); lock.wait(); }
                if (s.closed) return false;
                int n = Math.min(maxPay, data.length - off);
                byte[] pay = new byte[n];
                System.arraycopy(data, off, pay, 0, n);
                s.out.add(packet(DATA, s.id, pay));
                off += n;
            }
            lock.notifyAll();
            return true;
        }
    }

    private void closeLocked(Stream s, boolean notify) {
        if (s.closed) return;
        s.closed = true;
        try { s.sock.close(); } catch (Exception ignored) { }
        if (notify && !s.sentClose && up) { s.sentClose = true; s.out.add(packet(CLOSE, s.id, null)); }
        if (s.out.isEmpty()) drop(s.id);
        lock.notifyAll();
    }

    private void drop(int id) {
        Stream s = streams.get(id);
        if (s != null && s.closed && s.out.isEmpty()) {
            streams.remove(id);
            order.remove(Integer.valueOf(id));
            s.inf.end();
        }
    }

    private void sendLoop() {
        while (!stopped) {
            byte[] p = null;
            try {
                synchronized (lock) {
                    while (p == null && !stopped) {
                        if (up && !ctrl.isEmpty()) { p = ctrl.poll(); break; }
                        if (up && ready) {
                            for (int i = 0; i < order.size() && p == null; i++) {
                                rr = (rr + 1) % order.size();
                                int id = order.get(rr);
                                Stream s = streams.get(id);
                                if (s != null && !s.out.isEmpty()) {
                                    p = s.out.poll();
                                    if (s.out.isEmpty() && s.closed) drop(id);
                                    lock.notifyAll();
                                }
                            }
                        }
                        if (p == null) lock.wait(1000);
                    }
                    if (p == null) continue;
                    p[0] = (byte) (txSeq >> 8);
                    p[1] = (byte) txSeq;
                    txSeq = (txSeq + 1) & 0xffff;
                }
                if (!link.write(p)) lis.onLog("BLE 쓰기 실패");
            } catch (InterruptedException e) {
                return;
            }
        }
    }

    private void pingLoop() {
        while (!stopped) {
            try { Thread.sleep(15000); } catch (InterruptedException e) { return; }
            synchronized (lock) {
                if (up && ready) { ctrl.add(packet(PING, 0, null)); lock.notifyAll(); }
            }
        }
    }
}
