package main

import (
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var pubNet struct {
	sync.Mutex
	at  time.Time
	val []string
}

// '공용 네트워크'로 설정된 연결 이름 (Windows는 공용 네트워크에서 들어오는 접속을 막음)
// 단, 우리 방화벽 허용 규칙이 공용 네트워크까지 덮고 있으면 빈 목록 (안내 안 함)
// 출력은 UTF-8로 받음 (한글 연결 이름이 깨지지 않게)
func publicNetworks() []string {
	pubNet.Lock()
	defer pubNet.Unlock()
	if time.Since(pubNet.at) < time.Minute {
		return pubNet.val
	}
	pubNet.at = time.Now()
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; "+
			// 설치 프로그램이 넣은 허용 규칙이 공용 네트워크도 덮고 있으면(profile=any) 공용이어도 접속되므로 알릴 필요 없음
			"if (Get-NetFirewallRule -DisplayName 'MineMedia Remote - *' -Direction Inbound -Action Allow -Enabled True -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -notlike '*mDNS*' -and ([string]$_.Profile -match 'Any|Public') }) { exit 0 }; "+
			"Get-NetConnectionProfile | Where-Object { $_.NetworkCategory -eq 'Public' } | ForEach-Object { $_.InterfaceAlias + ' (' + $_.Name + ')' }")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	pubNet.val = nil
	if err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			l = strings.TrimSpace(l)
			ll := strings.ToLower(l)
			if l == "" || strings.Contains(ll, "vethernet") || strings.Contains(ll, "virtualbox") || strings.Contains(ll, "vmware") || strings.Contains(ll, "hamachi") || strings.Contains(ll, "vpn") || strings.Contains(ll, "wsl") {
				continue
			}
			pubNet.val = append(pubNet.val, l)
		}
	}
	return pubNet.val
}
