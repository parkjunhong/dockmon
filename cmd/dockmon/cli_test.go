package main

import (
	"bytes"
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
		name string
		argv []string
	}{
		{"short -h", []string{"-h"}},
		{"short -v", []string{"-v"}},
		{"short -i", []string{"-i", "1.0"}},
		{"positional arg", []string{"status"}},
		{"bare double dash", []string{"--"}},
		{"unknown long option", []string{"--unknown"}},
		{"bool flag with value", []string{"--once=true"}},
		{"missing interval value", []string{"--interval"}},
		{"missing interval before next flag", []string{"--interval", "--once"}},
		{"empty eq value", []string{"--config="}},
		{"interval too small", []string{"--interval", "0.1"}},
		{"interval too large", []string{"--interval", "60.5"}},
		{"interval non-numeric", []string{"--interval", "abc"}},
		{"interval NaN", []string{"--interval", "NaN"}},
		{"mouse scroll too small", []string{"--mouse-scroll-lines", "0"}},
		{"mouse scroll too large", []string{"--mouse-scroll-lines", "21"}},
		{"mouse scroll non-int", []string{"--mouse-scroll-lines", "1.5"}},
		{"bridge port privileged", []string{"--bridge-port", "80"}},
		{"bridge port overflow", []string{"--bridge-port", "65536"}},
		{"bridge port negative", []string{"--bridge-port", "-1"}},
		{"invalid format", []string{"--format", "yaml"}},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseArgs(tc.argv); err == nil {
				t.Fatalf("ParseArgs(%v) expected error, got nil", tc.argv)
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
	code := run([]string{"--help"}, &out, &errBuf, func() bool { return false })
	if code != 0 {
		t.Fatalf("--help exit code = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "옵션 (Long Option 전용):") || !strings.Contains(out.String(), "--setup-ssh-bridge") {
		t.Errorf("--help output missing expected sections:\n%s", out.String())
	}
	if errBuf.Len() != 0 {
		t.Errorf("--help wrote unexpected stderr: %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"--version"}, &out, &errBuf, func() bool { return false })
	if code != 0 {
		t.Fatalf("--version exit code = %d, want 0", code)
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
	if got := FormatVersionTitle(); got != "dockmon v2.0.0" {
		t.Errorf("FormatVersionTitle() = %q", got)
	}
}

func TestRunRejectsShortFlagAndNonTTY(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	code := run([]string{"-h"}, &out, &errBuf, func() bool { return true })
	if code != 1 {
		t.Fatalf("-h exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "알 수 없는 옵션입니다") || !strings.Contains(errBuf.String(), "dockmon --help") {
		t.Errorf("-h stderr = %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run(nil, &out, &errBuf, func() bool { return false })
	if code != 1 {
		t.Fatalf("non-TTY exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "--once") {
		t.Errorf("non-TTY stderr = %q, want hint for --once", errBuf.String())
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
			code := run(tc.argv, &out, &errBuf, func() bool { return tc.tty })
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", code, tc.wantCode, errBuf.String())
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
