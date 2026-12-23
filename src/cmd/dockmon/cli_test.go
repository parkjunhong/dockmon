// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon Long Option 전용 CLI 파서 및 실행 분기 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/clipboard"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

func TestParseArgsAllLongOptions(t *testing.T) {
	t.Parallel()

	argv := []string{
		"--interval", "2.5",
		"--mouse-scroll-lines=5",
		"--config", "/tmp/custom-dockmon.json",
		"--running-only",
		"--no-dangling-images",
		"--once",
		"--format=JSON",
		"--clipboard-bridge",
		"--bridge-port", "25000",
		"--bridge-socket=/tmp/clip.sock",
		"--setup-ssh-bridge",
		"--verbose",
	}

	opts, err := ParseArgs(argv)
	if err != nil {
		t.Fatalf("ParseArgs() unexpected error: %v", err)
	}
	if opts.Interval == nil || *opts.Interval != 2.5 {
		t.Errorf("Interval = %v, want 2.5", opts.Interval)
	}
	if opts.MouseScrollLines == nil || *opts.MouseScrollLines != 5 {
		t.Errorf("MouseScrollLines = %v, want 5", opts.MouseScrollLines)
	}
	if opts.ConfigPath != "/tmp/custom-dockmon.json" {
		t.Errorf("ConfigPath = %q", opts.ConfigPath)
	}
	if !opts.RunningOnly || !opts.NoDanglingImages || !opts.Once || !opts.ClipboardBridge || !opts.SetupSSHBridge || !opts.Verbose {
		t.Errorf("boolean flags not parsed properly: %+v", opts)
	}
	if opts.Format != "json" {
		t.Errorf("Format = %q, want json", opts.Format)
	}
	if opts.BridgePort == nil || *opts.BridgePort != 25000 {
		t.Errorf("BridgePort = %v, want 25000", opts.BridgePort)
	}
	if opts.BridgeSocket != "/tmp/clip.sock" {
		t.Errorf("BridgeSocket = %q", opts.BridgeSocket)
	}
}

func TestParseArgsRejectsShortOptionsAndInvalidValues(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		argv    []string
		wantErr error
	}{
		{"short -h", []string{"-h"}, ErrInvalidOption},
		{"short -v", []string{"-v"}, ErrInvalidOption},
		{"short -i", []string{"-i", "1.0"}, ErrInvalidOption},
		{"positional arg", []string{"status"}, ErrInvalidOption},
		{"bare double dash", []string{"--"}, ErrInvalidOption},
		{"unknown long option", []string{"--unknown"}, ErrInvalidOption},
		{"bool flag with value", []string{"--once=true"}, ErrInvalidOptionValue},
		{"missing interval value", []string{"--interval"}, ErrMissingOptionValue},
		{"missing interval before next flag", []string{"--interval", "--once"}, ErrMissingOptionValue},
		{"empty eq value", []string{"--config="}, ErrMissingOptionValue},
		{"interval too small", []string{"--interval", "0.1"}, ErrInvalidOptionValue},
		{"interval too large", []string{"--interval", "60.5"}, ErrInvalidOptionValue},
		{"interval non-numeric", []string{"--interval", "abc"}, ErrInvalidOptionValue},
		{"interval NaN", []string{"--interval", "NaN"}, ErrInvalidOptionValue},
		{"mouse scroll too small", []string{"--mouse-scroll-lines", "0"}, ErrInvalidOptionValue},
		{"mouse scroll too large", []string{"--mouse-scroll-lines", "21"}, ErrInvalidOptionValue},
		{"mouse scroll non-int", []string{"--mouse-scroll-lines", "1.5"}, ErrInvalidOptionValue},
		{"bridge port privileged", []string{"--bridge-port", "80"}, ErrInvalidOptionValue},
		{"bridge port overflow", []string{"--bridge-port", "65536"}, ErrInvalidOptionValue},
		{"bridge port negative", []string{"--bridge-port", "-1"}, ErrInvalidOptionValue},
		{"invalid format", []string{"--format", "yaml"}, ErrInvalidOptionValue},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseArgs(tc.argv)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseArgs(%v) err = %v, want %v", tc.argv, err, tc.wantErr)
			}
		})
	}
}

func TestParseArgsBridgePortZeroAllowed(t *testing.T) {
	t.Parallel()

	opts, err := ParseArgs([]string{"--bridge-port", "0"})
	if err != nil {
		t.Fatalf("ParseArgs(--bridge-port 0) unexpected error: %v", err)
	}
	if opts.BridgePort == nil || *opts.BridgePort != 0 {
		t.Fatalf("BridgePort = %v, want 0", opts.BridgePort)
	}
}

func TestRunHelpAndVersion(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	err := run(context.Background(), []string{"--help"}, &out, &errBuf, func() bool { return false })
	if exitCode(err) != 0 {
		t.Fatalf("--help exit code = %d, want 0 (err=%v)", exitCode(err), err)
	}
	if !strings.Contains(out.String(), "옵션 (Long Option 전용):") || !strings.Contains(out.String(), "--setup-ssh-bridge") {
		t.Errorf("--help output missing expected sections:\n%s", out.String())
	}
	if errBuf.Len() != 0 {
		t.Errorf("--help wrote unexpected stderr: %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	err = run(context.Background(), []string{"--version"}, &out, &errBuf, func() bool { return false })
	if exitCode(err) != 0 {
		t.Fatalf("--version exit code = %d, want 0 (err=%v)", exitCode(err), err)
	}
	if !strings.HasPrefix(out.String(), config.AppName+" "+Version) {
		t.Errorf("--version output = %q, want prefix %q", out.String(), config.AppName+" "+Version)
	}
}

func TestFormatVersionTitleVariants(t *testing.T) {
	origVer, origDate, origCommit := Version, BuildDate, Commit
	t.Cleanup(func() {
		Version, BuildDate, Commit = origVer, origDate, origCommit
	})

	Version, BuildDate, Commit = "v2.0.0", "2026.12.15", "abc1234"
	if got := FormatVersionTitle(); got != "dockmon v2.0.0 (2026.12.15, abc1234)" {
		t.Errorf("FormatVersionTitle() = %q", got)
	}

	Version, BuildDate, Commit = "v2.0.0", "2026.12.15", "unknown"
	if got := FormatVersionTitle(); got != "dockmon v2.0.0 (2026.12.15)" {
		t.Errorf("FormatVersionTitle() = %q", got)
	}

	Version, BuildDate, Commit = "v2.0.0", "", "unknown"
	wantDefault := "dockmon v2.0.0 (" + FileVersion + ")"
	if got := FormatVersionTitle(); got != wantDefault {
		t.Errorf("FormatVersionTitle() = %q, want %q", got, wantDefault)
	}
}

func TestRunRejectsShortFlagNonTTYAndCanceledContext(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	err := run(context.Background(), []string{"-h"}, &out, &errBuf, func() bool { return true })
	if exitCode(err) != 1 || !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("-h err = %v (code=%d), want ErrInvalidOption (code=1)", err, exitCode(err))
	}
	if !strings.Contains(errBuf.String(), "알 수 없는 옵션입니다") || !strings.Contains(errBuf.String(), "dockmon --help") {
		t.Errorf("-h stderr = %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	err = run(context.Background(), nil, &out, &errBuf, func() bool { return false })
	if exitCode(err) != 1 || !errors.Is(err, ErrNotTTY) {
		t.Fatalf("non-TTY err = %v (code=%d), want ErrNotTTY (code=1)", err, exitCode(err))
	}
	if !strings.Contains(errBuf.String(), "--once") {
		t.Errorf("non-TTY stderr = %q, want hint for --once", errBuf.String())
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	err = run(canceledCtx, []string{"--version"}, &out, &errBuf, func() bool { return true })
	if exitCode(err) != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx err = %v (code=%d), want context.Canceled (code=1)", err, exitCode(err))
	}
}

func TestRunVerboseBridgeSetupAndTUIWithDA2(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"version":1,"general":{"theme":"classic","refresh_interval_sec":2.0}}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// 1) --clipboard-bridge 실제 핸들러 연동 검증
	var bridgeCalled bool
	var out, errBuf bytes.Buffer
	err := runWithDeps(
		context.Background(),
		[]string{"--config", cfgPath, "--clipboard-bridge", "--bridge-port", "24999", "--verbose"},
		&out,
		&errBuf,
		runtimeDeps{
			isTTY: func() bool { return false },
			runBridge: func(_ context.Context, opts clipboard.BridgeServerOptions) error {
				bridgeCalled = true
				if opts.TCPPort != 24999 {
					t.Errorf("bridge port = %d, want 24999", opts.TCPPort)
				}
				return nil
			},
		},
	)
	if exitCode(err) != 0 || !bridgeCalled {
		t.Fatalf("--clipboard-bridge exit=%d called=%v err=%v", exitCode(err), bridgeCalled, err)
	}
	if !strings.Contains(errBuf.String(), "theme=classic") {
		t.Errorf("verbose stderr missing theme=classic: %q", errBuf.String())
	}

	// 2) --setup-ssh-bridge 실제 핸들러 연동 검증
	var setupCalled bool
	out.Reset()
	errBuf.Reset()
	err = runWithDeps(
		context.Background(),
		[]string{"--config", cfgPath, "--setup-ssh-bridge", "--bridge-port", "24998", "--verbose"},
		&out,
		&errBuf,
		runtimeDeps{
			isTTY: func() bool { return false },
			setupSSHBridge: func(_ context.Context, opts clipboard.SetupOptions) error {
				setupCalled = true
				if opts.Port != 24998 {
					t.Errorf("setup port = %d, want 24998", opts.Port)
				}
				return nil
			},
		},
	)
	if exitCode(err) != 0 || !setupCalled {
		t.Fatalf("--setup-ssh-bridge exit=%d called=%v err=%v", exitCode(err), setupCalled, err)
	}

	// 3) 대화형 TTY 모드에서는 DA2 1회 판별 및 runTUI가 정상 호출되어 종료 코드 0을 반환해야 함
	var tuiCalled bool
	out.Reset()
	errBuf.Reset()
	vteUnsupported := false
	deps := runtimeDeps{
		isTTY:       func() bool { return true },
		isStderrTTY: func() bool { return false },
		detectDA2:   func(time.Duration) *bool { return &vteUnsupported },
		runTUI: func(_ context.Context, cfgMgr *config.Manager, _ docker.CollectorOptions, intervalSec float64, bridgePort int, _ string, osc52 *bool) error {
			tuiCalled = true
			if cfgMgr.General().Theme != config.ThemeClassic || intervalSec != 2.0 {
				t.Errorf("unexpected TUI config: theme=%q interval=%v", cfgMgr.General().Theme, intervalSec)
			}
			if bridgePort != config.DefaultClipboardBridgePort || osc52 == nil || *osc52 {
				t.Errorf("unexpected bridgePort=%d osc52=%v", bridgePort, osc52)
			}
			return nil
		},
	}
	err = runWithDeps(context.Background(), []string{"--config", cfgPath}, &out, &errBuf, deps)
	if exitCode(err) != 0 || !tuiCalled {
		t.Fatalf("TUI mode exit=%d called=%v err=%v", exitCode(err), tuiCalled, err)
	}
}

func TestRunOnceTableJSONAndFailure(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	mockSnap := docker.MonitorSnapshot{
		Timestamp: "2026-12-15 16:00:00",
		ModeLabel: "Rootful",
		DockerOK:  true,
		Containers: []docker.ContainerRecord{
			{
				IDShort: "abcdef123456",
				Names:   "api-server",
				Status:  "Up 1 hour",
				Image:   "golang:1.23",
				Ports:   "0.0.0.0:8080->8080/tcp",
				Launch:  docker.LaunchInfo{Mode: "compose"},
			},
		},
		Images: []docker.ImageRecord{
			{
				IDShort:    "111122223333",
				Repository: "golang",
				Tag:        "1.23",
				Created:    "2 days ago",
				DiskUsage:  "810MB",
				Extra:      "U",
			},
		},
		Networks: []network.BridgeNetworkRecord{
			{
				IDShort:   "net123456789",
				Name:      "bridge",
				BridgeDev: "docker0",
				Subnet:    "172.17.0.0/16",
				Gateway:   "172.17.0.1",
				RxBPS:     1024,
				TxBPS:     2048,
				Containers: []network.BridgeContainerEndpoint{
					{ContainerID: "abcdef123456", Name: "api-server", IPv4Address: "172.17.0.2/16", MACAddress: "02:42:ac:11:00:02"},
				},
			},
		},
	}

	deps := runtimeDeps{
		isTTY:       func() bool { return false },
		isStderrTTY: func() bool { return false },
		collectOnce: func(_ context.Context, _ docker.CollectorOptions) (docker.MonitorSnapshot, error) {
			return mockSnap, nil
		},
	}

	// 1. table 출력 검증
	var out, errBuf bytes.Buffer
	err := runWithDeps(context.Background(), []string{"--config", cfgPath, "--once", "--verbose"}, &out, &errBuf, deps)
	if exitCode(err) != 0 {
		t.Fatalf("--once table exit code = %d, err = %v", exitCode(err), err)
	}
	if !strings.Contains(out.String(), "[1] CONTAINERS (1)") ||
		!strings.Contains(out.String(), "api-server") ||
		!strings.Contains(out.String(), "[2] IMAGES (1)") ||
		!strings.Contains(out.String(), "[3] BRIDGE NETWORKS (1)") {
		t.Errorf("--once table output missing expected content:\n%s", out.String())
	}
	if !strings.Contains(errBuf.String(), "[DEBUG]") {
		t.Errorf("--verbose should write debug log to stderr")
	}

	// 2. json 출력 검증
	out.Reset()
	errBuf.Reset()
	err = runWithDeps(context.Background(), []string{"--config", cfgPath, "--once", "--format", "json"}, &out, &errBuf, deps)
	if exitCode(err) != 0 {
		t.Fatalf("--once json exit code = %d, err = %v", exitCode(err), err)
	}
	var parsed onceJSONPayload
	if jErr := json.Unmarshal(out.Bytes(), &parsed); jErr != nil {
		t.Fatalf("--once json invalid: %v\n%s", jErr, out.String())
	}
	if !parsed.DockerOK || parsed.Version != FileVersion || len(parsed.Containers) != 1 || len(parsed.Networks) != 1 {
		t.Errorf("parsed JSON unexpected: %+v", parsed)
	}

	// 3. DockerOK=false 오류 종료 코드 1 검증
	failDeps := deps
	failDeps.collectOnce = func(_ context.Context, _ docker.CollectorOptions) (docker.MonitorSnapshot, error) {
		return docker.MonitorSnapshot{
			Timestamp: "2026-12-15 16:00:00",
			ModeLabel: "Rootful",
			DockerOK:  false,
			Error:     "permission denied",
		}, nil
	}
	out.Reset()
	errBuf.Reset()
	err = runWithDeps(context.Background(), []string{"--config", cfgPath, "--once"}, &out, &errBuf, failDeps)
	if exitCode(err) != 1 {
		t.Fatalf("--once failure exit code = %d, want 1", exitCode(err))
	}
	if !strings.Contains(errBuf.String(), "permission denied") {
		t.Errorf("stderr = %q, want permission denied", errBuf.String())
	}
}

func TestStepSpinnerLifecycleAndCancel(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sp := StartStepSpinner(ctx, &buf, true, "테스트 작업")
	time.Sleep(180 * time.Millisecond)
	sp.Stop("완료", true)
	sp.Clear()

	if !strings.Contains(buf.String(), "테스트 작업") || !strings.Contains(buf.String(), "완료") {
		t.Errorf("spinner output unexpected: %q", buf.String())
	}
}

func TestNewTUISignalContextPreservesChildSIGINT(t *testing.T) {
	tuiCtx, stop := newTUISignalContext(context.Background())
	defer stop()

	// 1. OS SIGINT가 유입되어도 tuiCtx는 취소되지 않아야 함 (TUI 즉시 종료 방지)
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("send SIGINT to self: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := tuiCtx.Err(); err != nil {
		t.Fatalf("tuiCtx should ignore SIGINT, got err=%v", err)
	}

	// 2. execve로 기동된 자식 프로세스는 SIG_IGN을 상속받지 않고 SIGINT에 의해 정상 종료되어야 함
	cmd := exec.CommandContext(tuiCtx, "sleep", "10")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		if killErr := cmd.Process.Kill(); killErr != nil {
			t.Logf("cleanup kill error: %v", killErr)
		}
		t.Fatalf("send SIGINT to child: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		if killErr := cmd.Process.Kill(); killErr != nil {
			t.Logf("cleanup kill error: %v", killErr)
		}
		t.Fatal("child process ignored SIGINT (SIG_IGN inherited from parent)")
	}
}
