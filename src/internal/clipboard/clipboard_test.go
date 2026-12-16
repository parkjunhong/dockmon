// =======================================
// @author : parkjunhong77@gmail.com
// @title : DOCKMON1 브릿지, DA2(61/65), OSC52 및 --setup-ssh-bridge 단위·통합 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package clipboard

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"golang.org/x/term"
)

func TestDOCKMON1ProtocolEncodeDecodeAndLimits(t *testing.T) {
	t.Parallel()

	sample := "docker ps -a\n한글 클립보드 테스트 ✦"
	frame, err := EncodeFrame(sample)
	if err != nil {
		t.Fatalf("EncodeFrame failed: %v", err)
	}
	got, err := ReadFrame(bytes.NewReader(frame))
	if err != nil || got != sample {
		t.Fatalf("ReadFrame = (%q, %v), want (%q, nil)", got, err, sample)
	}

	if _, err := EncodeFrame(""); !errors.Is(err, ErrEmptyPayload) {
		t.Errorf("EncodeFrame(empty) = %v, want ErrEmptyPayload", err)
	}

	// 2 MiB 초과 거부
	big := strings.Repeat("a", MaxBridgePayloadBytes+1)
	if _, err := EncodeFrame(big); !errors.Is(err, ErrPayloadTooBig) {
		t.Errorf("EncodeFrame(>2MiB) = %v, want ErrPayloadTooBig", err)
	}

	// 잘못된 매직 헤더 거부
	bad := append([]byte("WRONGMAG"), 0, 0, 0, 3, 'a', 'b', 'c')
	if _, err := ReadFrame(bytes.NewReader(bad)); !errors.Is(err, ErrInvalidMagic) {
		t.Errorf("ReadFrame(bad magic) = %v, want ErrInvalidMagic", err)
	}

	// 길이 0 헤더 거부
	var zeroHdr [12]byte
	copy(zeroHdr[:8], BridgeMagic)
	binary.BigEndian.PutUint32(zeroHdr[8:12], 0)
	if _, err := ReadFrame(bytes.NewReader(zeroHdr[:])); !errors.Is(err, ErrEmptyPayload) {
		t.Errorf("ReadFrame(len=0) = %v, want ErrEmptyPayload", err)
	}
}

func TestDA2OSC52SupportParsingAndPolicy(t *testing.T) {
	t.Parallel()

	boolPtr := func(b bool) *bool { return &b }
	cases := []struct {
		name string
		raw  string
		want *bool
	}{
		{"VTE 61 < 7800 (Ubuntu 24.04 GNOME Terminal)", "\x1b[>61;7600;1c", boolPtr(false)},
		{"VTE 65 < 7800 (Terminator 0.76)", "\x1b[>65;7600;1c", boolPtr(false)},
		{"VTE 61 >= 7800 (libvte 0.78+)", "\x1b[>61;7800;1c", boolPtr(true)},
		{"VTE 65 >= 7800", "\x1b[>65;7801;0c", boolPtr(true)},
		{"Konsole", "\x1b[>0;115;0c", boolPtr(true)},
		{"Tabby / xterm.js", "\x1b[>1;95;0c", boolPtr(true)},
		{"Empty / no reply", "", nil},
		{"Garbage", "hello", nil},
	}

	for _, tc := range cases {
		got := ParseDA2OSC52Support(tc.raw)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("ParseDA2OSC52Support(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}

	// osc52_copy_popup 정책 검증
	if !ShouldOpenCopyView(config.OSC52PopupAuto, boolPtr(false)) {
		t.Errorf("auto + VTE<7800 should open CopyView")
	}
	if !ShouldOpenCopyView(config.OSC52PopupAuto, nil) {
		t.Errorf("auto + unknown should open CopyView")
	}
	if ShouldOpenCopyView(config.OSC52PopupAuto, boolPtr(true)) {
		t.Errorf("auto + supported should NOT open CopyView")
	}
	if ShouldOpenCopyView(config.OSC52PopupOff, boolPtr(false)) {
		t.Errorf("off should NOT open CopyView")
	}
	if !ShouldOpenCopyView(config.OSC52PopupOn, boolPtr(true)) {
		t.Errorf("on should always open CopyView")
	}

	// OSC 52 인코딩 및 tmux 패스스루
	plain := FormatOSC52("hello", false)
	if plain != "\x1b]52;c;aGVsbG8=\x07" {
		t.Errorf("FormatOSC52(plain) = %q", plain)
	}
	tmuxSeq := FormatOSC52("hello", true)
	if !strings.HasPrefix(tmuxSeq, "\x1bPtmux;\x1b\x1b]52;c;") || !strings.HasSuffix(tmuxSeq, "\x1b\\") {
		t.Errorf("FormatOSC52(tmux) = %q", tmuxSeq)
	}
}

func TestBridgeServerAndClientTCPAndUnixRoundTrip(t *testing.T) {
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

	// 1) Unix 소켓 경유 전송
	if err := SendToBridge(ctx, "unix-payload-한글", sockPath, 0); err != nil {
		t.Fatalf("SendToBridge(unix) failed: %v", err)
	}

	// 2) 루프백 TCP 경유 Copy 오케스트레이션 검증
	_, portStr, err := net.SplitHostPort(tcpAddr)
	if err != nil {
		t.Fatalf("SplitHostPort(%s): %v", tcpAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("Atoi(%s): %v", portStr, err)
	}
	res := Copy(ctx, "tcp-payload-123", CopyOptions{
		BridgePort:    port,
		AllowLocalCLI: false,
		AllowBridge:   true,
		AllowOSC52:    false,
	})
	if !res.OK || res.Channel != "ssh-bridge" {
		t.Fatalf("Copy via bridge = %+v, want OK channel=ssh-bridge", res)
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

	// ParseSystemdGUIEnv 화이트리스트 검증
	envMap := ParseSystemdGUIEnv("DISPLAY=:1\nSECRET_TOKEN=ignored\nWAYLAND_DISPLAY=wayland-0\nXAUTHORITY=/run/user/1000/gdm/Xauthority\n")
	if len(envMap) != 3 || envMap["DISPLAY"] != ":1" || envMap["WAYLAND_DISPLAY"] != "wayland-0" {
		t.Errorf("ParseSystemdGUIEnv = %v", envMap)
	}
}

func TestReadDA2FromPTYDrainsBufferCompletely(t *testing.T) {
	t.Parallel()

	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("pty.Open failed: %v", err)
	}
	defer func() {
		if closeErr := tty.Close(); closeErr != nil {
			t.Errorf("tty.Close: %v", closeErr)
		}
		if closeErr := ptmx.Close(); closeErr != nil {
			t.Errorf("ptmx.Close: %v", closeErr)
		}
	}()

	oldState, err := term.MakeRaw(int(tty.Fd()))
	if err != nil {
		t.Fatalf("term.MakeRaw failed: %v", err)
	}
	defer func() {
		if rerr := term.Restore(int(tty.Fd()), oldState); rerr != nil {
			t.Errorf("term.Restore: %v", rerr)
		}
	}()

	// 터미널 에뮬레이터가 Ubuntu 24.04 libvte 0.76 응답(\x1b[>61;7600;1c)을 분할 회신하는 상황 모사
	go func() {
		time.Sleep(10 * time.Millisecond)
		if _, werr := ptmx.Write([]byte("\x1b[>61;")); werr != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
		if _, werr := ptmx.Write([]byte("7600;1c")); werr != nil {
			return
		}
	}()

	raw := readDA2FromFD(int(tty.Fd()), 200*time.Millisecond)
	if raw != "\x1b[>61;7600;1c" {
		t.Fatalf("readDA2FromFD() = %q, want %q", raw, "\x1b[>61;7600;1c")
	}
	parsed := ParseDA2OSC52Support(raw)
	if parsed == nil || *parsed {
		t.Fatalf("ParseDA2OSC52Support(%q) = %v, want false (VTE 61;7600)", raw, parsed)
	}

	// 버퍼에 잔류 바이트가 0건인지 재확인 (종료 후 쉘 프롬프트 오염 원천 차단 회귀 테스트)
	leftover := readDA2FromFD(int(tty.Fd()), 25*time.Millisecond)
	if leftover != "" {
		t.Fatalf("expected 0 leftover bytes in PTY buffer, got %q", leftover)
	}
}
