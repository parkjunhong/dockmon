// =======================================
// @author : parkjunhong77@gmail.com
// @title : 로컬 PC용 SSH ControlMaster + Match !exec 및 systemd --user 브릿지 자동 구성기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package clipboard

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

// ~/.ssh/config 마커 블록 경계 문자열 상수입니다.
const (
	SSHConfigMarkerStart = "# >>> sciectl:tool:dockmon-ssh-clipboard >>>"
	SSHConfigMarkerEnd   = "# <<< sciectl:tool:dockmon-ssh-clipboard <<<"
)

// SetupOptions는 --setup-ssh-bridge 실행 시 환경·경로·명령 실행기를 주입할 수 있는 옵션입니다.
type SetupOptions struct {
	BinPath           string
	Port              int
	HomeDir           string
	EnableSystemd     bool
	GOOS              string
	Stdout            io.Writer
	Stderr            io.Writer
	LookupEnv         func(string) string
	IsGraphicalActive func(context.Context) bool
	ProbeBridge       func(ctx context.Context, socketPath string, port int) bool
	RunCommand        func(ctx context.Context, name string, args ...string) error
}

// BuildSSHConfigBlock은 다중 탭 무경고 ControlMaster + Match !user git !exec RemoteForward 블록을 생성합니다.
// !gitlab.* 호스트 전면 차단 대신 !user git 기준으로 필터링하여 git@gitlab.* 경고는 0건으로 유지하면서
// 사내 GitLab 서버 관리자 SSH 접속(ymtech@gitlab.example.com 등)에서도 클립보드 브릿지를 지원합니다.
func BuildSSHConfigBlock(port int) []string {
	if port <= 0 {
		port = config.DefaultClipboardBridgePort
	}
	return []string{
		SSHConfigMarkerStart,
		"Match !user git !host github.com,*.github.com,gitlab.com,*.gitlab.com,bitbucket.org",
		"    ControlMaster auto",
		"    ControlPath ~/.ssh/cm-%C",
		"    ControlPersist 60s",
		`Match !user git !host github.com,*.github.com,gitlab.com,*.gitlab.com,bitbucket.org !exec "ssh -F /dev/null -O check -S ~/.ssh/cm-%C %h >/dev/null 2>&1"`,
		fmt.Sprintf("    RemoteForward 127.0.0.1:%d 127.0.0.1:%d", port, port),
		SSHConfigMarkerEnd,
	}
}

// MergeSSHConfigBlock은 기존 ~/.ssh/config 텍스트에 dockmon 마커 블록을 멱등하게 삽입 또는 교체합니다.
func MergeSSHConfigBlock(existing string, port int) string {
	block := BuildSSHConfigBlock(port)
	var lines []string
	if existing != "" {
		lines = strings.Split(strings.TrimRight(existing, "\n"), "\n")
	}
	out := make([]string, 0, len(lines)+len(block)+1)
	inBlock := false
	replaced := false
	for _, ln := range lines {
		s := strings.TrimSpace(ln)
		if !inBlock && s == SSHConfigMarkerStart {
			inBlock = true
			replaced = true
			out = append(out, block...)
			continue
		}
		if inBlock {
			if s == SSHConfigMarkerEnd {
				inBlock = false
			}
			continue
		}
		out = append(out, ln)
	}
	if !replaced {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
		out = append(out, block...)
	}
	return strings.Join(out, "\n") + "\n"
}

// BuildSystemdUserUnit은 graphical-session.target 활성 여부에 맞추어 systemd --user 유닛 본문을 생성합니다.
func BuildSystemdUserUnit(binPath string, port int, graphicalActive bool) string {
	if port <= 0 {
		port = config.DefaultClipboardBridgePort
	}
	partOf := ""
	wanted := "default.target"
	if graphicalActive {
		partOf = "PartOf=graphical-session.target\n"
		wanted = "graphical-session.target"
	}
	return fmt.Sprintf(
		"[Unit]\n"+
			"Description=dockmon SSH Clipboard Bridge (Write-Only Loopback)\n"+
			"%s"+
			"After=graphical-session.target\n\n"+
			"[Service]\n"+
			"Type=simple\n"+
			"ExecStart=%s --clipboard-bridge --bridge-port %d\n"+
			"Restart=on-failure\n"+
			"RestartSec=2\n\n"+
			"[Install]\n"+
			"WantedBy=%s\n",
		partOf, binPath, port, wanted,
	)
}

// SetupLocalSSHBridge는 로컬 데스크톱 PC의 ~/.ssh/config(0600) 및 systemd --user 브릿지 서비스를 구성합니다.
func SetupLocalSSHBridge(ctx context.Context, opts SetupOptions) error {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	lookup := opts.LookupEnv
	if lookup == nil {
		lookup = os.Getenv
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	port := opts.Port
	if port <= 0 {
		port = config.DefaultClipboardBridgePort
	}

	if lookup("SSH_CONNECTION") != "" || lookup("SSH_TTY") != "" {
		fmt.Fprintln(stdout, "[INFO] 원격 SSH 세션입니다. '--setup-ssh-bridge'는 로컬 데스크톱 PC에서 실행해 주세요.")
		return nil
	}
	if goos != "darwin" && lookup("DISPLAY") == "" && lookup("WAYLAND_DISPLAY") == "" {
		fmt.Fprintln(stdout, "[INFO] GUI 디스플레이(DISPLAY/WAYLAND_DISPLAY)가 감지되지 않아 브릿지 설정을 건너뜁니다.")
		return nil
	}

	// 공용 ssh-clip-bridge 또는 기존 브릿지 리스너가 이미 동작 중인 경우 중복 설치하지 않고 기존 상태를 유지합니다.
	probeFn := opts.ProbeBridge
	if probeFn == nil {
		probeFn = clipbridge.ProbeBridge
	}
	if probeFn(ctx, "", port) {
		fmt.Fprintf(stdout, "[INFO] 클립보드 브릿지 리스너(127.0.0.1:%d)가 이미 실행 중이므로 중복 설정을 건너뜁니다.\n", port)
		fmt.Fprintln(stdout, "[INFO] 공용 ssh-clip-bridge로 전환하려면 'ssh-clip-bridge setup --migrate'를 실행하세요.")
		return nil
	}

	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("홈 디렉토리 조회 실패: %w", err)
		}
	}

	binPath := opts.BinPath
	if binPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("실행 파일 경로 조회 실패: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			binPath = resolved
		} else {
			binPath = exe
		}
	}

	// 1) ~/.ssh (0700) 및 ~/.ssh/config (0600 원자적 저장)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		return fmt.Errorf(".ssh 디렉토리 생성 실패: %w", err)
	}
	if err := os.Chmod(sshDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "[WARN] %s 권한(0700) 설정 실패: %v\n", sshDir, err)
	}

	sshCfgPath := filepath.Join(sshDir, "config")
	existing := ""
	if raw, err := os.ReadFile(sshCfgPath); err == nil {
		existing = string(raw)
	}
	merged := MergeSSHConfigBlock(existing, port)
	if err := atomicWriteFileMode(sshCfgPath, []byte(merged), 0o600); err != nil {
		return fmt.Errorf("SSH config 저장 실패(%s): %w", sshCfgPath, err)
	}
	fmt.Fprintf(stdout, "[OK] SSH RemoteForward 설정 완료: %s (127.0.0.1:%d, 0600)\n", sshCfgPath, port)

	// 2) Linux systemd --user 유닛 작성 및 활성화
	if goos != "darwin" {
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			return fmt.Errorf("systemd --user 디렉토리 생성 실패: %w", err)
		}

		isGraphical := opts.IsGraphicalActive
		if isGraphical == nil {
			isGraphical = defaultIsGraphicalSessionActive
		}
		graphicalActive := isGraphical(ctx)
		wanted := "default.target"
		if graphicalActive {
			wanted = "graphical-session.target"
		}

		unitPath := filepath.Join(unitDir, "dockmon-clipboard-bridge.service")
		unitBody := BuildSystemdUserUnit(binPath, port, graphicalActive)
		if err := atomicWriteFileMode(unitPath, []byte(unitBody), 0o644); err != nil {
			return fmt.Errorf("systemd 유닛 저장 실패(%s): %w", unitPath, err)
		}
		fmt.Fprintf(stdout, "[OK] systemd --user 유닛 작성: %s (WantedBy=%s)\n", unitPath, wanted)

		if opts.EnableSystemd {
			runCmd := opts.RunCommand
			if runCmd == nil {
				runCmd = func(c context.Context, name string, args ...string) error {
					return exec.CommandContext(c, name, args...).Run()
				}
			}
			// daemon-reload -> disable(구 심볼릭 링크 정리) -> enable -> restart 순서 엄수
			if err := runCmd(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
				fmt.Fprintf(stderr, "[WARN] systemctl --user daemon-reload 실패: %v\n", err)
			}
			if err := runCmd(ctx, "systemctl", "--user", "disable", "dockmon-clipboard-bridge.service"); err != nil {
				// 최초 설치 시 기존 링크 부재는 정상
			}
			enErr := runCmd(ctx, "systemctl", "--user", "enable", "dockmon-clipboard-bridge.service")
			rsErr := runCmd(ctx, "systemctl", "--user", "restart", "dockmon-clipboard-bridge.service")
			if enErr == nil && rsErr == nil {
				fmt.Fprintln(stdout, "[OK] dockmon-clipboard-bridge.service 활성화 및 실행 완료")
			} else {
				fmt.Fprintf(
					stderr,
					"[WARN] systemctl --user 자동 기동에 실패했습니다. 수동 실행: %s --clipboard-bridge --bridge-port %d &\n",
					binPath, port,
				)
			}
		}
	}

	fmt.Fprintln(stdout, "[INFO] 이미 열려 있던 SSH 세션은 새 SSH 접속부터 즉시 무팝업 원격 복사가 적용됩니다.")
	fmt.Fprintln(stdout, "[INFO] 공용 ssh-clip-bridge(CLIPBOARD+PRIMARY)로 전환하려면: ssh-clip-bridge setup --migrate")
	return nil
}

func defaultIsGraphicalSessionActive(ctx context.Context) bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	return exec.CommandContext(ctx, "systemctl", "--user", "is-active", "--quiet", "graphical-session.target").Run() == nil
}

func atomicWriteFileMode(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".dockmon-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			if rmErr := os.Remove(tmpPath); rmErr != nil {
				return
			}
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			// 무시
		}
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			// 무시
		}
		return err
	}
	if err := tmp.Sync(); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			// 무시
		}
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	ok = true
	return nil
}
