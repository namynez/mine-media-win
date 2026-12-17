package com.octopusy.mineremote;

import android.annotation.SuppressLint;
import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothDevice;
import android.bluetooth.BluetoothGatt;
import android.bluetooth.BluetoothGattCallback;
import android.bluetooth.BluetoothGattCharacteristic;
import android.bluetooth.BluetoothGattDescriptor;
import android.bluetooth.BluetoothGattService;
import android.bluetooth.BluetoothManager;
import android.bluetooth.BluetoothProfile;
import android.bluetooth.le.BluetoothLeScanner;
import android.bluetooth.le.ScanCallback;
import android.bluetooth.le.ScanFilter;
import android.bluetooth.le.ScanResult;
import android.bluetooth.le.ScanSettings;
import android.content.Context;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.ParcelUuid;

import java.util.Collections;
import java.util.UUID;
import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;

/**
 * 블루투스(BLE)로 PC의 MinePCRemote에 붙음. Windows 설정에서 짝 맺기 없이 바로 (GATT, 암호화 없는 연결).
 *  - 찾기: PC가 광고하는 서비스 주소로 거름
 *  - 연결: MTU 키우기 → 빠른 연결 간격 → 서비스 찾기 → 정보 읽기 → 알림 켜기 → TunnelMux.linkUp
 *  - 끊기면 저절로 다시 연결 (앱이 그 PC를 쓰는 동안)
 * 안드로이드는 GATT 작업을 한 번에 하나씩만 하므로 쓰기는 앞의 쓰기가 끝난 뒤에.
 */
@SuppressLint("MissingPermission")
public class BtLink {
    static final UUID SVC = UUID.fromString("6d696e65-7263-4b52-8000-00000000b001");
    static final UUID RX = UUID.fromString("6d696e65-7263-4b52-8000-00000000b002");   // 폰 → PC
    static final UUID TX = UUID.fromString("6d696e65-7263-4b52-8000-00000000b003");   // PC → 폰 (알림)
    static final UUID INFO = UUID.fromString("6d696e65-7263-4b52-8000-00000000b004");
    static final UUID CCCD = UUID.fromString("00002902-0000-1000-8000-00805f9b34fb");

    public interface Events {
        void onFound(String addr, String name, int rssi);
        void onScanEnd();
        void onReady(String addr, String infoJson);   // 연결돼서 쓸 수 있음 (처음과 다시 연결 모두)
        void onLost(String addr, boolean willRetry);  // 끊김
        void onLog(String m);
    }

    private final Context ctx;
    private final Events ev;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private BluetoothLeScanner scanner;
    private ScanCallback scanCb;

    private String addr;
    private BluetoothGatt gatt;
    private BluetoothGattCharacteristic rx;
    private int mtu = 23;
    private volatile boolean want;      // 이 PC를 쓰는 중 (끊기면 다시 연결)
    private volatile boolean linked;
    private int retry;
    private final Semaphore writeOk = new Semaphore(1);
    private TunnelMux mux;

    public BtLink(Context c, Events e) { ctx = c.getApplicationContext(); ev = e; }

    BluetoothAdapter adapter() {
        BluetoothManager bm = (BluetoothManager) ctx.getSystemService(Context.BLUETOOTH_SERVICE);
        return bm == null ? null : bm.getAdapter();
    }

    public boolean supported() { return adapter() != null && ctx.getPackageManager().hasSystemFeature("android.hardware.bluetooth_le"); }
    public boolean enabled() { BluetoothAdapter a = adapter(); return a != null && a.isEnabled(); }

    // ---------- 찾기 ----------
    public void scan(long ms) {
        BluetoothAdapter a = adapter();
        if (a == null || !a.isEnabled()) { ev.onScanEnd(); return; }
        try { if (scanner != null && scanCb != null) scanner.stopScan(scanCb); } catch (Exception ignored) { }
        scanCb = null;
        scanner = a.getBluetoothLeScanner();
        if (scanner == null) { ev.onScanEnd(); return; }
        scanCb = new ScanCallback() {
            @Override public void onScanResult(int type, ScanResult r) {
                BluetoothDevice d = r.getDevice();
                String n = r.getScanRecord() != null ? r.getScanRecord().getDeviceName() : null;
                if (n == null) { try { n = d.getName(); } catch (Exception ignored) { } }
                ev.onFound(d.getAddress(), n == null ? "" : n, r.getRssi());
            }
            @Override public void onScanFailed(int code) { ev.onLog("BLE 찾기 실패 " + code); ev.onScanEnd(); }
        };
        ScanFilter f = new ScanFilter.Builder().setServiceUuid(new ParcelUuid(SVC)).build();
        // 이미 PC와 블루투스로 이어져 있으면 약하게 찾음 (세게 찾으면 이어진 연결이 끊기는 폰이 있음)
        ScanSettings s = new ScanSettings.Builder().setScanMode(linked ? ScanSettings.SCAN_MODE_BALANCED : ScanSettings.SCAN_MODE_LOW_LATENCY).build();
        try { scanner.startScan(Collections.singletonList(f), s, scanCb); } catch (Exception e) { ev.onLog("startScan: " + e); ev.onScanEnd(); return; }
        final ScanCallback mine = scanCb;
        ui.postDelayed(() -> { if (scanCb == mine) stopScan(); }, ms);
    }

    /** 찾기 멈춤 (찾는 중이었으면 끝났다고 알림) */
    public void stopScan() {
        boolean was = scanCb != null;
        try { if (scanner != null && scanCb != null) scanner.stopScan(scanCb); } catch (Exception ignored) { }
        scanCb = null;
        if (was) ev.onScanEnd();
    }

    // ---------- 연결 ----------
    /** 이 PC에 연결 (이미 같은 PC면 그대로). 돌려주는 값: 폰 안의 주소 포트 */
    public synchronized int open(String address) throws Exception {
        if (mux == null) {
            mux = new TunnelMux(this::write, new TunnelMux.Listener() {
                @Override public void onReady(String info) { retry = 0; ev.onReady(addr, info); }
                @Override public void onLog(String m) { ev.onLog(m); }
            });
            mux.start();
        }
        if (address.equals(addr) && want) return mux.port();
        close();
        addr = address;
        want = true;
        retry = 0;
        ui.post(this::connect);
        return mux.port();
    }

    public String current() { return want ? addr : null; }
    public boolean isLinked() { return linked && mux != null && mux.isReady(); }

    public synchronized void close() {
        want = false;
        linked = false;
        if (mux != null) mux.linkDown();
        BluetoothGatt g = gatt;
        gatt = null;
        if (g != null) { try { g.disconnect(); g.close(); } catch (Exception ignored) { } }
    }

    private void connect() {
        if (!want || addr == null) return;
        BluetoothAdapter a = adapter();
        if (a == null || !a.isEnabled()) { ev.onLost(addr, false); return; }
        try {
            BluetoothDevice d = a.getRemoteDevice(addr);
            gatt = d.connectGatt(ctx, false, cb, BluetoothDevice.TRANSPORT_LE);
            // 10초 안에 준비 안 되면 다시
            final BluetoothGatt g = gatt;
            ui.postDelayed(() -> { if (want && gatt == g && !linked) { ev.onLog("BLE 연결 시간 초과"); lost(g); } }, 12000);
        } catch (Exception e) {
            ev.onLog("connectGatt: " + e);
            lost(null);
        }
    }

    private void lost(BluetoothGatt g) {
        if (g != null) { try { g.close(); } catch (Exception ignored) { } }
        if (g != null && g != gatt) return; // 이미 바뀜
        gatt = null;
        boolean was = linked;
        linked = false;
        if (mux != null) mux.linkDown();
        writeOk.drainPermits();
        writeOk.release();
        if (!want) return;
        retry++;
        boolean again = retry <= 1000;
        ev.onLost(addr, again);
        if (again) ui.postDelayed(this::connect, was ? 500 : Math.min(8000, 1000L * retry));
    }

    private final BluetoothGattCallback cb = new BluetoothGattCallback() {
        @Override public void onConnectionStateChange(BluetoothGatt g, int status, int state) {
            if (g != gatt) { try { g.close(); } catch (Exception ignored) { } return; }
            if (state == BluetoothProfile.STATE_CONNECTED && status == BluetoothGatt.GATT_SUCCESS) {
                ui.post(() -> { if (!g.requestMtu(517)) g.discoverServices(); });
            } else {
                ui.post(() -> lost(g));
            }
        }

        @Override public void onMtuChanged(BluetoothGatt g, int m, int status) {
            if (status == BluetoothGatt.GATT_SUCCESS) mtu = m;
            ui.post(() -> {
                g.requestConnectionPriority(BluetoothGatt.CONNECTION_PRIORITY_HIGH);
                g.discoverServices();
            });
        }

        @Override public void onServicesDiscovered(BluetoothGatt g, int status) {
            BluetoothGattService s = g.getService(SVC);
            if (status != BluetoothGatt.GATT_SUCCESS || s == null) { ev.onLog("서비스 없음 " + status); ui.post(() -> lost(g)); return; }
            rx = s.getCharacteristic(RX);
            BluetoothGattCharacteristic tx = s.getCharacteristic(TX);
            if (rx == null || tx == null) { ui.post(() -> lost(g)); return; }
            rx.setWriteType(BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE);
            g.setCharacteristicNotification(tx, true);
            BluetoothGattDescriptor d = tx.getDescriptor(CCCD);
            if (d == null) { ui.post(() -> lost(g)); return; }
            ui.post(() -> {
                if (Build.VERSION.SDK_INT >= 33) g.writeDescriptor(d, BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE);
                else { d.setValue(BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE); g.writeDescriptor(d); }
            });
        }

        @Override public void onDescriptorWrite(BluetoothGatt g, BluetoothGattDescriptor d, int status) {
            if (status != BluetoothGatt.GATT_SUCCESS) { ev.onLog("알림 켜기 실패 " + status); ui.post(() -> lost(g)); return; }
            linked = true;
            writeOk.drainPermits();
            writeOk.release();
            ev.onLog("BLE 준비됨 (MTU " + mtu + ")");
            mux.linkUp(mtu);
        }

        @Override public void onCharacteristicWrite(BluetoothGatt g, BluetoothGattCharacteristic c, int status) {
            writeOk.release();
        }

        // 안드로이드 13 이상
        @Override public void onCharacteristicChanged(BluetoothGatt g, BluetoothGattCharacteristic c, byte[] value) {
            if (TX.equals(c.getUuid()) && mux != null) mux.onPacket(value);
        }

        // 안드로이드 12 이하
        @SuppressWarnings("deprecation")
        @Override public void onCharacteristicChanged(BluetoothGatt g, BluetoothGattCharacteristic c) {
            if (Build.VERSION.SDK_INT >= 33) return;
            if (TX.equals(c.getUuid()) && mux != null) mux.onPacket(c.getValue());
        }
    };

    /** TunnelMux가 부름 (보내는 스레드): 앞의 쓰기가 끝나길 기다렸다가 씀 */
    @SuppressWarnings("deprecation")
    private boolean write(byte[] p) {
        for (int tries = 0; tries < 200; tries++) {
            BluetoothGatt g = gatt;
            if (!linked || g == null || rx == null) return false;
            boolean got;
            try {
                got = writeOk.tryAcquire(2, TimeUnit.SECONDS); // 못 받아도(끝났다는 알림을 놓침) 그냥 씀
            } catch (InterruptedException e) { return false; }
            boolean ok;
            if (Build.VERSION.SDK_INT >= 33) {
                ok = g.writeCharacteristic(rx, p, BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE) == BluetoothGatt.GATT_SUCCESS;
            } else {
                rx.setWriteType(BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE);
                rx.setValue(p);
                ok = g.writeCharacteristic(rx);
            }
            if (ok) return true;
            if (got) writeOk.release(); // 바쁨: 잠깐 뒤 다시
            try { Thread.sleep(5); } catch (InterruptedException e) { return false; }
        }
        return false;
    }

    public int port() { return mux == null ? 0 : mux.port(); }
}
