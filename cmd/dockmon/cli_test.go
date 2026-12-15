// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon Long Option 전용 CLI 파서 및 실행 분기 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/parkjunhong/dockmon/internal/config"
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

func TestRunVerboseAndPhaseStubs(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"version":1,"general":{"theme":"classic","refresh_interval_sec":2.0}}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cases := []struct {
		name     string
		argv     []string
		tty      bool
		wantCode int
		wantErr  string
	}{
		{"once verbose", []string{"--config", cfgPath, "--once", "--verbose"}, false, exitNotImplemented, "theme=classic"},
		{"clipboard-bridge", []string{"--config", cfgPath, "--clipboard-bridge", "--verbose"}, false, exitNotImplemented, "Phase 5"},
		{"setup-ssh-bridge", []string{"--config", cfgPath, "--setup-ssh-bridge", "--verbose"}, false, exitNotImplemented, "Phase 5"},
		{"tui with tty", []string{"--config", cfgPath}, true, exitNotImplemented, "Phase 2"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errBuf bytes.Buffer
			err := run(context.Background(), tc.argv, &out, &errBuf, func() bool { return tc.tty })
			if exitCode(err) != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode(err), tc.wantCode, errBuf.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout should stay clean, got %q", out.String())
			}
			if !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}
