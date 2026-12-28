// =======================================
// @author : parkjunhong77@gmail.com
// @title : DOCKMON1 브릿지 서버 어댑터 및 --setup-ssh-bridge 단위·통합 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package clipboard

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

func TestBridgeServerAndClipbridgeClientRoundTrip(t *testing.T) {
	t.Parallel()

	sockPath := filepath.Join(t.TempDir(), "bridge.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var received []string

	readyCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunBridgeServer(ctx, BridgeServerOptions{
			TCPAddr:    "127.0.0.1:0",
			SocketPath: sockPath,
			Handler: func(_ context.Context, text string) error {
				mu.Lock()
				received = append(received, text)
				mu.Unlock()
				return nil
			},
			OnReady: func(tcpAddr, _ string) {
				readyCh <- tcpAddr
			},
		})
	}()

	var tcpAddr string
	select {
	case tcpAddr = <-readyCh:
	case err := <-errCh:
		t.Fatalf("RunBridgeServer exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("RunBridgeServer did not become ready")
	}

	// 소켓 파일 권한 0600 검증
	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("stat unix socket: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("unix socket perm = %o, want 0600", perm)
	}

	// 1) Unix 소켓 경유 clipbridge.SendToBridge 전송
	if err := clipbridge.SendToBridge(ctx, "unix-payload-한글", sockPath, 0); err != nil {
		t.Fatalf("clipbridge.SendToBridge(unix) failed: %v", err)
	}

	// 2) 루프백 TCP 경유 clipbridge.Copy 오케스트레이션 검증
	_, portStr, err := net.SplitHostPort(tcpAddr)
	if err != nil {
		t.Fatalf("SplitHostPort(%s): %v", tcpAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("Atoi(%s): %v", portStr, err)
	}
	res, err := clipbridge.Copy(ctx, "tcp-payload-123", clipbridge.CopyOptions{
		Bridge:        clipbridge.BridgeOptions{Port: port},
		AllowLocal:    false,
		AllowLocalX11: false,
		AllowBridge:   true,
		AllowOSC52:    false,
	})
	if err != nil || !res.Verified || res.Method != "ssh-bridge" {
		t.Fatalf("clipbridge.Copy via bridge = (%+v, %v), want Verified=true Method=ssh-bridge", res, err)
	}

	// 3) 0.0.0.0 바인딩 보안 차단 검증
	if err := RunBridgeServer(ctx, BridgeServerOptions{TCPAddr: "0.0.0.0:24891"}); err == nil {
		t.Errorf("expected 0.0.0.0 bind to be rejected")
	}

	// 종료 후 소켓 파일 정리 검증
	cancel()
	select {
	case runErr := <-errCh:
		if runErr != nil {
			t.Fatalf("RunBridgeServer returned error: %v", runErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunBridgeServer did not stop after cancel")
	}

	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Errorf("unix socket should be removed after shutdown, stat err=%v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[0] != "unix-payload-한글" || received[1] != "tcp-payload-123" {
		t.Errorf("received payloads = %v", received)
	}
}

func TestSetupLocalSSHBridgeIdempotentAndSystemdUnit(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	var ranCmds []string
	var stdout, stderr bytes.Buffer

	opts := SetupOptions{
		BinPath:       "/usr/local/bin/dockmon",
		Port:          24891,
		HomeDir:       home,
		EnableSystemd: true,
		GOOS:          "linux",
		Stdout:        &stdout,
		Stderr:        &stderr,
		LookupEnv: func(k string) string {
			if k == "DISPLAY" {
				return ":0"
			}
			return ""
		},
		IsGraphicalActive: func(context.Context) bool { return true },
		ProbeBridge:       func(context.Context, string, int) bool { return false },
		RunCommand: func(_ context.Context, name string, args ...string) error {
			ranCmds = append(ranCmds, name+" "+strings.Join(args, " "))
			return nil
		},
	}

	// 1차 적용 및 2차 멱등 재적용
	if err := SetupLocalSSHBridge(context.Background(), opts); err != nil {
		t.Fatalf("SetupLocalSSHBridge 1st failed: %v", err)
	}
	if err := SetupLocalSSHBridge(context.Background(), opts); err != nil {
		t.Fatalf("SetupLocalSSHBridge 2nd failed: %v", err)
	}

	sshCfgPath := filepath.Join(home, ".ssh", "config")
	rawCfg, err := os.ReadFile(sshCfgPath)
	if err != nil {
		t.Fatalf("read ssh config: %v", err)
	}
	cfgText := string(rawCfg)
	if strings.Count(cfgText, SSHConfigMarkerStart) != 1 {
		t.Errorf("expected exactly 1 marker block after idempotent re-run, got:\n%s", cfgText)
	}
	wantMatch := "Match !user git !host github.com,*.github.com,gitlab.com,*.gitlab.com,bitbucket.org"
	if !strings.Contains(cfgText, wantMatch) {
		t.Errorf("ssh config missing Match !user git rule:\n%s", cfgText)
	}
	if strings.Contains(cfgText, "!gitlab.*") {
		t.Errorf("ssh config should not contain legacy !gitlab.* exclusion:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, "ControlMaster auto") || !strings.Contains(cfgText, wantMatch+` !exec "ssh -F /dev/null -O check`) {
		t.Errorf("ssh config missing ControlMaster / Match !user git !exec:\n%s", cfgText)
	}

	// 구버전 !gitlab.* 마커 블록이 이미 존재할 때 멱등 마이그레이션 검증
	legacyCfg := strings.Join([]string{
		"Host myserver",
		"    User admin",
		"",
		SSHConfigMarkerStart,
		"Host * !github.com !*.github.com !gitlab.com !*.gitlab.com !gitlab.* !bitbucket.org",
		"    ControlMaster auto",
		"    ControlPath ~/.ssh/cm-%C",
		"    ControlPersist 60s",
		`Match host *,!github.com,!*.github.com,!gitlab.com,!*.gitlab.com,!gitlab.*,!bitbucket.org !exec "ssh -F /dev/null -O check -S ~/.ssh/cm-%C %h >/dev/null 2>&1"`,
		"    RemoteForward 127.0.0.1:24891 127.0.0.1:24891",
		SSHConfigMarkerEnd,
		"",
	}, "\n")
	migrated := MergeSSHConfigBlock(legacyCfg, 24891)
	if strings.Contains(migrated, "!gitlab.*") || !strings.Contains(migrated, wantMatch) || !strings.Contains(migrated, "Host myserver") {
		t.Errorf("legacy block migration failed:\n%s", migrated)
	}
	cfgInfo, err := os.Stat(sshCfgPath)
	if err != nil || cfgInfo.Mode().Perm() != 0o600 {
		t.Errorf("ssh config perm = %o (err=%v), want 0600", cfgInfo.Mode().Perm(), err)
	}

	unitPath := filepath.Join(home, ".config", "systemd", "user", "dockmon-clipboard-bridge.service")
	rawUnit, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	unitText := string(rawUnit)
	if !strings.Contains(unitText, "PartOf=graphical-session.target") || !strings.Contains(unitText, "WantedBy=graphical-session.target") {
		t.Errorf("unit missing graphical-session.target:\n%s", unitText)
	}

	// daemon-reload -> disable -> enable -> restart 순서 확인
	if len(ranCmds) < 4 ||
		!strings.Contains(ranCmds[0], "daemon-reload") ||
		!strings.Contains(ranCmds[1], "disable") ||
		!strings.Contains(ranCmds[2], "enable") ||
		!strings.Contains(ranCmds[3], "restart") {
		t.Errorf("unexpected systemctl sequence: %v", ranCmds)
	}
	if !strings.Contains(stdout.String(), "ssh-clip-bridge setup --migrate") {
		t.Errorf("expected migration hint in stdout:\n%s", stdout.String())
	}
}

func TestSetupLocalSSHBridgeSkipsWhenSharedBridgeRunning(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	var ranCmds []string

	err := SetupLocalSSHBridge(context.Background(), SetupOptions{
		BinPath:       "/usr/local/bin/dockmon",
		Port:          24891,
		HomeDir:       home,
		EnableSystemd: true,
		GOOS:          "linux",
		Stdout:        &stdout,
		Stderr:        &stderr,
		LookupEnv: func(k string) string {
			if k == "DISPLAY" {
				return ":0"
			}
			return ""
		},
		ProbeBridge: func(context.Context, string, int) bool { return true },
		RunCommand: func(_ context.Context, name string, args ...string) error {
			ranCmds = append(ranCmds, name+" "+strings.Join(args, " "))
			return nil
		},
	})
	if err != nil {
		t.Fatalf("SetupLocalSSHBridge returned error: %v", err)
	}
	if len(ranCmds) != 0 {
		t.Errorf("should not execute systemctl when bridge is already running, got %v", ranCmds)
	}
	if !strings.Contains(stdout.String(), "중복 설정을 건너뜁니다") || !strings.Contains(stdout.String(), "ssh-clip-bridge setup --migrate") {
		t.Errorf("expected skip and migration hint in stdout:\n%s", stdout.String())
	}
}
