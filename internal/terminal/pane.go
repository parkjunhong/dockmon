// =======================================
// @author : parkjunhong77@gmail.com
// @title : creack/pty 기반 내부 터미널 세션 수명주기 및 입출력 제어기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gdamore/tcell/v2"
)

// ErrPaneNotStarted는 PTY 세션이 시작되지 않았거나 이미 종료된 상태에서 쓰기 요청 시 반환됩니다.
var ErrPaneNotStarted = errors.New("내부 터미널 PTY 세션이 활성화되어 있지 않습니다")

// Pane은 단일 PTY 쉘 프로세스와 VT100/ANSI 에뮬레이터를 결합한 내부 터미널 패인입니다.
type Pane struct {
	shellCmd  string
	shellName string
	emu       *Emulator
	onUpdate  func()

	mu       sync.Mutex
	ptmx     *os.File
	cmd      *exec.Cmd
	alive    bool
	exited   bool
	exitCode int
	lastRows int
	lastCols int
	closed   bool
	static   bool

	doneCh chan struct{}
	wg     sync.WaitGroup
}

// ResolveShellCommand는 환경변수 $SHELL -> bash -> /bin/sh 순으로 실행 쉘 경로를 결정합니다.
func ResolveShellCommand(override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return s
	}
	if env := strings.TrimSpace(os.Getenv("SHELL")); env != "" {
		return env
	}
	if p, err := exec.LookPath("bash"); err == nil && p != "" {
		return p
	}
	return "/bin/sh"
}

// BuildShellArgs는 실행할 쉘 인자 슬라이스를 구성합니다.
// macOS(darwin)에서는 사용자 로그인 프로필(~/.bash_profile, ~/.zprofile 등)과 프롬프트를
// 그대로 유지하기 위해 로그인 쉘 옵션("-l")을 부여합니다.
func BuildShellArgs(shellCmd, goos string) []string {
	base := filepath.Base(shellCmd)
	if goos == "darwin" {
		switch base {
		case "bash", "zsh", "fish", "ksh", "tcsh":
			return []string{shellCmd, "-l"}
		}
	}
	return []string{shellCmd}
}

// NewPane은 지정한 쉘과 초기 크기로 새 내부 터미널 패인을 생성합니다.
// 실제 쉘 프로세스는 Start 호출 시 기동됩니다.
func NewPane(shellCmd string, rows, cols int, onUpdate func()) *Pane {
	resolved := ResolveShellCommand(shellCmd)
	if rows < MinEmulatorRows {
		rows = 24
	}
	if cols < MinEmulatorCols {
		cols = 80
	}
	p := &Pane{
		shellCmd:  resolved,
		shellName: filepath.Base(resolved),
		onUpdate:  onUpdate,
		lastRows:  rows,
		lastCols:  cols,
	}
	p.emu = NewEmulator(rows, cols, DefaultMaxScrollback, p.writeReply)
	return p
}

// NewStaticPane은 실제 PTY 프로세스 없이 에뮬레이터만 보유한 테스트/프리뷰용 활성 패인을 생성합니다.
func NewStaticPane(name string, rows, cols int) *Pane {
	if rows < MinEmulatorRows {
		rows = 24
	}
	if cols < MinEmulatorCols {
		cols = 80
	}
	if name == "" {
		name = "sh"
	}
	p := &Pane{
		shellCmd:  name,
		shellName: name,
		alive:     true,
		static:    true,
		lastRows:  rows,
		lastCols:  cols,
	}
	p.emu = NewEmulator(rows, cols, DefaultMaxScrollback, nil)
	return p
}

func (p *Pane) writeReply(payload []byte) {
	if len(payload) == 0 {
		return
	}
	p.mu.Lock()
	f := p.ptmx
	alive := p.alive
	p.mu.Unlock()
	if !alive || f == nil {
		return
	}
	if _, err := f.Write(payload); err != nil {
		return
	}
}

func (p *Pane) notify() {
	if p.onUpdate != nil {
		p.onUpdate()
	}
}

// ShellName은 표시용 쉘 실행 파일 이름(예: bash, zsh)을 반환합니다.
func (p *Pane) ShellName() string {
	return p.shellName
}

// Emulator는 내부 VT100/ANSI 에뮬레이터 인스턴스를 반환합니다.
func (p *Pane) Emulator() *Emulator {
	return p.emu
}

// IsAlive는 현재 PTY 쉘 세션이 살아있는지 반환합니다.
func (p *Pane) IsAlive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alive && !p.exited
}

// MarkExited는 정적 테스트 패인의 종료 상태를 모사합니다.
func (p *Pane) MarkExited() {
	p.mu.Lock()
	p.alive = false
	p.exited = true
	p.mu.Unlock()
	p.notify()
}

// Start는 creack/pty를 통해 쉘 프로세스를 기동하고 비동기 읽기 고루틴을 시작합니다.
func (p *Pane) Start() error {
	p.mu.Lock()
	if p.alive || p.static {
		p.mu.Unlock()
		return nil
	}
	rows := p.lastRows
	cols := p.lastCols
	p.emu.Resize(rows, cols)

	argv := BuildShellArgs(p.shellCmd, runtime.GOOS)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = buildTerminalEnv(os.Environ())

	ws := &pty.Winsize{
		Rows: uint16(clampInt(rows, MinEmulatorRows, 65535)),
		Cols: uint16(clampInt(cols, MinEmulatorCols, 65535)),
	}
	ptmx, err := pty.StartWithSize(cmd, ws)
	if err != nil {
		p.exited = true
		p.alive = false
		p.mu.Unlock()
		p.emu.Feed(fmt.Sprintf("[ERROR] 내부 터미널 시작 실패: %v\r\n", err))
		p.notify()
		return fmt.Errorf("내부 터미널 PTY 시작 실패: %w", err)
	}

	p.ptmx = ptmx
	p.cmd = cmd
	p.alive = true
	p.exited = false
	p.closed = false
	p.doneCh = make(chan struct{})
	p.wg.Add(1)
	p.mu.Unlock()

	go p.readLoop(ptmx, cmd, p.doneCh)
	return nil
}

func buildTerminalEnv(base []string) []string {
	overrides := map[string]string{
		"TERM":                      "xterm-256color",
		"COLORTERM":                 "truecolor",
		"DOCKMON_EMBEDDED_TERMINAL": "1",
	}
	out := make([]string, 0, len(base)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, kv := range base {
		idx := strings.IndexByte(kv, '=')
		if idx > 0 {
			k := kv[:idx]
			if v, ok := overrides[k]; ok {
				out = append(out, k+"="+v)
				seen[k] = true
				continue
			}
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func (p *Pane) readLoop(ptmx *os.File, cmd *exec.Cmd, doneCh chan struct{}) {
	defer p.wg.Done()
	defer close(doneCh)

	buf := make([]byte, 4096)
	for {
		n, err := ptmx.Read(buf)
		if n > 0 {
			p.emu.FeedBytes(buf[:n])
			p.notify()
		}
		if err != nil {
			break
		}
	}

	exitCode := 0
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	p.mu.Lock()
	p.alive = false
	p.exited = true
	p.exitCode = exitCode
	if p.ptmx == ptmx {
		p.ptmx = nil
	}
	p.mu.Unlock()

	if err := ptmx.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return
	}
	p.notify()
}

// Resize는 에뮬레이터와 PTY 윈도우 크기(TIOCSWINSZ)를 동시에 갱신합니다.
func (p *Pane) Resize(rows, cols int) {
	rows = maxInt(MinEmulatorRows, rows)
	cols = maxInt(MinEmulatorCols, cols)

	p.mu.Lock()
	if rows == p.lastRows && cols == p.lastCols {
		p.mu.Unlock()
		return
	}
	p.lastRows = rows
	p.lastCols = cols
	ptmx := p.ptmx
	alive := p.alive
	p.mu.Unlock()

	p.emu.Resize(rows, cols)
	if alive && ptmx != nil {
		ws := &pty.Winsize{
			Rows: uint16(clampInt(rows, MinEmulatorRows, 65535)),
			Cols: uint16(clampInt(cols, MinEmulatorCols, 65535)),
		}
		if err := pty.Setsize(ptmx, ws); err != nil {
			return
		}
	}
}

// SendBytes는 원시 바이트 시퀀스를 PTY에 기록하고 스크롤백을 최신 출력으로 복귀합니다.
func (p *Pane) SendBytes(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	p.mu.Lock()
	if !p.alive || p.exited {
		p.mu.Unlock()
		return false
	}
	if p.static {
		p.mu.Unlock()
		p.emu.ResetScroll()
		p.emu.FeedBytes(data)
		p.notify()
		return true
	}
	ptmx := p.ptmx
	p.mu.Unlock()
	if ptmx == nil {
		return false
	}
	p.emu.ResetScroll()
	if _, err := ptmx.Write(data); err != nil {
		return false
	}
	return true
}

// SendKey는 tcell 키 이벤트를 PTY 바이트 시퀀스로 변환하여 쉘에 전송합니다.
func (p *Pane) SendKey(ev *tcell.EventKey) bool {
	data := KeyToPTYBytes(ev, p.emu.AppCursorKeys())
	if len(data) == 0 {
		return false
	}
	return p.SendBytes(data)
}

// FormatPastePayload는 단일행 끝 개행을 제거하고 다중행은 Bracketed Paste로 감싼 안전한 페이로드를 생성합니다.
func FormatPastePayload(text string) (payload []byte, lines int, runes int) {
	clean := strings.ReplaceAll(text, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	clean = strings.TrimRight(clean, "\n")
	if clean == "" {
		return nil, 0, 0
	}
	lines = strings.Count(clean, "\n") + 1
	runes = len([]rune(clean))
	if lines > 1 {
		safeBody := strings.ReplaceAll(clean, "\x1b[201~", "")
		return []byte("\x1b[200~" + safeBody + "\x1b[201~"), lines, runes
	}
	return []byte(clean), lines, runes
}

// PasteText는 선택된 텍스트를 안전하게(단일행 개행 제거, 다중행 Bracketed Paste) 터미널에 붙여넣습니다.
func (p *Pane) PasteText(text string) (lines int, runes int, ok bool) {
	payload, lines, runes := FormatPastePayload(text)
	if len(payload) == 0 {
		return 0, 0, false
	}
	return lines, runes, p.SendBytes(payload)
}

// Close는 PTY 프로세스 그룹과 파일 디스크립터를 안전하게 종료하고 리더 고루틴 종료를 대기합니다.
func (p *Pane) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.alive = false
	p.exited = true
	ptmx := p.ptmx
	cmd := p.cmd
	doneCh := p.doneCh
	p.ptmx = nil
	p.mu.Unlock()

	if ptmx != nil {
		if err := ptmx.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			// 이미 닫힌 경우 무시
		}
	}

	if cmd != nil && cmd.Process != nil {
		pid := cmd.Process.Pid
		if pid > 0 {
			if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
				if killErr := cmd.Process.Signal(syscall.SIGTERM); killErr != nil {
					// 프로세스가 이미 종료된 상태
				}
			}
		}
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-time.After(150 * time.Millisecond):
				if pid > 0 {
					if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
						if killErr := cmd.Process.Kill(); killErr != nil {
							// 프로세스가 이미 종료된 상태
						}
					}
				}
			}
		}
	}

	p.wg.Wait()
}
