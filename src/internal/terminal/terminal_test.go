// =======================================
// @author : parkjunhong77@gmail.com
// @title : VT100/ANSI 에뮬레이터, PTY 수명주기 및 BSP 분할 트리 단위·통합 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package terminal

import (
	"bytes"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestEmulatorTrueColorWideCharsAndAltScreen(t *testing.T) {
	t.Parallel()

	var replies [][]byte
	emu := NewEmulator(6, 20, 50, func(b []byte) {
		cp := make([]byte, len(b))
		copy(cp, b)
		replies = append(replies, cp)
	})

	// 24-bit TrueColor + 한글 전각 문자(UTF-8 청크 분할 입력 포함)
	payload := []byte("\x1b[1;38;2;122;162;247m안녕\x1b[0m World\x1b[6n")
	emu.FeedBytes(payload[:len("\x1b[1;38;2;122;162;247m")+2]) // '안' 중간 바이트 분할
	emu.FeedBytes(payload[len("\x1b[1;38;2;122;162;247m")+2:])

	snap := emu.Snapshot()
	if snap.Cells[0][0].Rune != '안' || snap.Cells[0][0].Width != 2 {
		t.Fatalf("cell[0][0] = %+v, want '안' width=2", snap.Cells[0][0])
	}
	if snap.Cells[0][1].Width != 0 {
		t.Fatalf("cell[0][1] continuation width = %d, want 0", snap.Cells[0][1].Width)
	}
	wantRGB := tcell.NewRGBColor(122, 162, 247)
	if snap.Cells[0][0].FG != wantRGB || !snap.Cells[0][0].Bold {
		t.Errorf("cell[0][0] color/bold = (%v, %v), want (%v, true)", snap.Cells[0][0].FG, snap.Cells[0][0].Bold, wantRGB)
	}
	if len(replies) != 1 || string(replies[0]) != "\x1b[1;11R" {
		t.Errorf("DSR 6n reply = %q, want %q", replies, "\x1b[1;11R")
	}

	// 대체 화면(?1049h -> vim 출력 -> ?1049l) 복원 검증
	emu.Feed("\x1b[?1049h\x1b[2J\x1b[1;1H~ VIM ALT SCREEN")
	altSnap := emu.Snapshot()
	if !altSnap.AltActive {
		t.Fatalf("expected AltActive=true")
	}
	if got := emu.GetSelectedText(0, 0, 0, 15); got != "~ VIM ALT SCREEN" {
		t.Errorf("alt screen text = %q, want %q", got, "~ VIM ALT SCREEN")
	}

	emu.Feed("\x1b[?1049l")
	restored := emu.Snapshot()
	if restored.AltActive {
		t.Fatalf("expected AltActive=false after ?1049l")
	}
	if got := emu.GetSelectedText(0, 0, 0, 15); got != "안녕 World" {
		t.Errorf("restored main screen text = %q, want %q", got, "안녕 World")
	}
}

func TestEmulatorScrollbackAndSelection(t *testing.T) {
	t.Parallel()

	emu := NewEmulator(4, 20, 10, nil)
	for i := 1; i <= 8; i++ {
		if i < 8 {
			emu.Feed(fmt.Sprintf("line-%02d\r\n", i))
		} else {
			emu.Feed(fmt.Sprintf("line-%02d", i))
		}
	}
	snap := emu.Snapshot()
	if snap.ScrollbackLen != 4 {
		t.Fatalf("ScrollbackLen = %d, want 4", snap.ScrollbackLen)
	}
	if got := emu.GetSelectedText(0, 0, 3, 10); got != "line-05\nline-06\nline-07\nline-08" {
		t.Errorf("bottom viewport = %q", got)
	}

	// 과거로 2줄 스크롤
	emu.ScrollView(-2)
	if got := emu.GetSelectedText(0, 0, 3, 10); got != "line-03\nline-04\nline-05\nline-06" {
		t.Errorf("scrolled viewport = %q", got)
	}
	emu.ResetScroll()
	if emu.Snapshot().ScrollOffset != 0 {
		t.Errorf("ResetScroll did not reset ScrollOffset")
	}
}

func TestKeyToPTYBytesAndPasteFormat(t *testing.T) {
	t.Parallel()

	upNormal := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone), false)
	if string(upNormal) != "\x1b[A" {
		t.Errorf("KeyUp normal = %q, want \\x1b[A", upNormal)
	}
	upApp := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone), true)
	if string(upApp) != "\x1bOA" {
		t.Errorf("KeyUp app = %q, want \\x1bOA", upApp)
	}
	ctrlC := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl), false)
	if !bytes.Equal(ctrlC, []byte{0x03}) {
		t.Errorf("KeyCtrlC = %x, want 03", ctrlC)
	}
	etx := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyETX, 0, tcell.ModCtrl), false)
	if !bytes.Equal(etx, []byte{0x03}) {
		t.Errorf("KeyETX = %x, want 03", etx)
	}
	ctrlRuneC := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModCtrl), false)
	if !bytes.Equal(ctrlRuneC, []byte{0x03}) {
		t.Errorf("KeyRune('c', ModCtrl) = %x, want 03", ctrlRuneC)
	}
	eot := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyEOT, 0, tcell.ModCtrl), false)
	if !bytes.Equal(eot, []byte{0x04}) {
		t.Errorf("KeyEOT = %x, want 04", eot)
	}
	hangul := KeyToPTYBytes(tcell.NewEventKey(tcell.KeyRune, '가', tcell.ModNone), false)
	if string(hangul) != "가" {
		t.Errorf("Hangul rune = %q, want 가", hangul)
	}

	single, lines, runes := FormatPastePayload("docker ps\r\n")
	if string(single) != "docker ps" || lines != 1 || runes != 9 {
		t.Errorf("single paste = (%q, %d, %d)", single, lines, runes)
	}
	multi, lines, _ := FormatPastePayload("echo 1\n\x1b[201~echo 2\n")
	if lines != 2 || !strings.HasPrefix(string(multi), "\x1b[200~") || !strings.HasSuffix(string(multi), "\x1b[201~") {
		t.Errorf("multi paste = %q (lines=%d)", multi, lines)
	}
	if strings.Count(string(multi), "\x1b[201~") != 1 {
		t.Errorf("nested bracketed paste terminator was not sanitized: %q", multi)
	}

	if args := BuildShellArgs("/bin/zsh", "darwin"); len(args) != 2 || args[1] != "-l" {
		t.Errorf("darwin zsh args = %v, want [/bin/zsh -l]", args)
	}
	if args := BuildShellArgs("/bin/bash", "linux"); len(args) != 1 {
		t.Errorf("linux bash args = %v, want [/bin/bash]", args)
	}
}

func TestWorkspaceBSPSplitFocusDockAndPrune(t *testing.T) {
	t.Parallel()

	ws := NewWorkspaceWithFactory(func(rows, cols int) (*Pane, error) {
		return NewStaticPane("bash", rows, cols), nil
	}, nil)

	if ok, err := ws.EnsureOpen(); !ok || err != nil {
		t.Fatalf("EnsureOpen failed: ok=%v err=%v", ok, err)
	}
	rootRect := Rect{Y: 1, X: 80, H: 30, W: 80}
	ws.Layout(rootRect)

	// 가로 분할(H): #1(위), #2(아래)
	id2, _, err := ws.SplitActive(OrientationH)
	if err != nil || id2 != 2 {
		t.Fatalf("SplitActive(H) = (%d, %v)", id2, err)
	}
	ws.Layout(rootRect)

	// 세로 분할(V): #2(좌하), #3(우하)
	id3, _, err := ws.SplitActive(OrientationV)
	if err != nil || id3 != 3 {
		t.Fatalf("SplitActive(V) = (%d, %v)", id3, err)
	}
	ws.Layout(rootRect)

	if got := ws.MoveFocus("left"); got != 2 {
		t.Errorf("MoveFocus(left) from #3 = %d, want 2", got)
	}
	if got := ws.MoveFocus("up"); got != 1 {
		t.Errorf("MoveFocus(up) from #2 = %d, want 1", got)
	}
	if got := ws.CycleFocus(1); got != 2 {
		t.Errorf("CycleFocus(1) from #1 = %d, want 2", got)
	}

	// 도킹 구역 판별 및 교환(center) / 재분할(right)
	leaf1 := ws.FindLeaf(1)
	if z := DetectDropZone(leaf1, leaf1.LastRect.X+leaf1.LastRect.W/2, leaf1.LastRect.Y+leaf1.LastRect.H/2); z != ZoneCenter {
		t.Errorf("center drop zone = %s, want center", z)
	}
	if z := DetectDropZone(leaf1, leaf1.LastRect.X+1, leaf1.LastRect.Y+leaf1.LastRect.H/2); z != ZoneLeft {
		t.Errorf("left drop zone = %s, want left", z)
	}
	if !ws.MoveLeaf(3, 1, ZoneRight) {
		t.Fatalf("MoveLeaf(3 -> 1 right) failed")
	}
	ws.Layout(rootRect)
	if len(ws.AllLeaves()) != 3 {
		t.Fatalf("leaves count after move = %d, want 3", len(ws.AllLeaves()))
	}

	// 종료된 패인 즉시 정리(PruneExited)
	ws.FindLeaf(2).Pane.MarkExited()
	closedAny, empty := ws.PruneExited()
	if !closedAny || empty || len(ws.AllLeaves()) != 2 {
		t.Errorf("PruneExited = (%v, %v), leaves=%d", closedAny, empty, len(ws.AllLeaves()))
	}
	ws.CloseAll()
}

func TestRealPTYPaneEchoAndImmediateExitPrune(t *testing.T) {
	t.Parallel()

	notifyCh := make(chan struct{}, 32)
	ws := NewWorkspace("/bin/sh", func() {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	})
	defer ws.CloseAll()

	ok, err := ws.EnsureOpen()
	if err != nil || !ok {
		t.Fatalf("real PTY EnsureOpen failed: ok=%v err=%v", ok, err)
	}
	ws.Layout(Rect{Y: 1, X: 0, H: 20, W: 80})

	leaf := ws.ActiveLeaf()
	if leaf == nil || !leaf.Pane.SendBytes([]byte("echo DOCKMON_PTY_OK\nexit\n")) {
		t.Fatalf("failed to write command to PTY")
	}

	deadline := time.After(5 * time.Second)
	sawOutput := false
	for {
		txt := leaf.Pane.Emulator().GetSelectedText(0, 0, 19, 79)
		if strings.Contains(txt, "DOCKMON_PTY_OK") {
			sawOutput = true
		}
		if !leaf.Pane.IsAlive() && sawOutput {
			break
		}
		select {
		case <-notifyCh:
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatalf("PTY timeout: alive=%v sawOutput=%v screen=%q", leaf.Pane.IsAlive(), sawOutput, txt)
		}
	}

	closedAny, empty := ws.PruneExited()
	if !closedAny || !empty {
		t.Errorf("after shell exit, PruneExited = (%v, %v), want (true, true)", closedAny, empty)
	}
}

func TestWorkspaceUnifiedMonitorLeafDockSwapResizeAndPrune(t *testing.T) {
	t.Parallel()

	ws := NewWorkspaceWithFactory(func(rows, cols int) (*Pane, error) {
		return NewStaticPane("bash", rows, cols), nil
	}, nil)
	ws.EnableMonitorLeaf(0.55)

	ok, err := ws.EnsureOpen()
	if err != nil || !ok {
		t.Fatalf("EnsureOpen failed: ok=%v err=%v", ok, err)
	}
	if len(ws.AllLeaves()) != 1 || ws.MonitorLeaf() == nil {
		t.Fatalf("expected 1 terminal leaf and 1 monitor leaf")
	}

	body := Rect{Y: 1, X: 0, H: 36, W: 160}
	ws.Layout(body)
	mon := ws.MonitorLeaf()
	t1 := ws.FindLeaf(1)
	if mon.LastRect.X != 0 || t1.LastRect.X <= mon.LastRect.X {
		t.Fatalf("initial layout should place monitor left, terminal right: mon=%+v t1=%+v", mon.LastRect, t1.LastRect)
	}

	// 1) 터미널 #1 -> 모니터링 하단(ZoneBottom) 도킹: 상단 모니터링 / 하단 터미널 상하 분할
	if !ws.MoveLeaf(1, MonitorPaneID, ZoneBottom) {
		t.Fatalf("MoveLeaf(1 -> monitor bottom) failed")
	}
	ws.Layout(body)
	mon = ws.MonitorLeaf()
	t1 = ws.FindLeaf(1)
	if mon.LastRect.Y != 1 || t1.LastRect.Y != mon.LastRect.Y+mon.LastRect.H || mon.LastRect.W != 160 || t1.LastRect.W != 160 {
		t.Fatalf("after bottom dock, expected full-width top monitor / bottom terminal: mon=%+v t1=%+v", mon.LastRect, t1.LastRect)
	}

	// 2) 모니터링 <-> 터미널 #1 중앙(ZoneCenter) 스왑: 상단 터미널 / 하단 모니터링
	if !ws.MoveLeaf(MonitorPaneID, 1, ZoneCenter) {
		t.Fatalf("MoveLeaf(monitor -> 1 center swap) failed")
	}
	ws.Layout(body)
	mon = ws.MonitorLeaf()
	t1 = ws.FindLeaf(1)
	if t1.LastRect.Y != 1 || mon.LastRect.Y != t1.LastRect.Y+t1.LastRect.H {
		t.Fatalf("after center swap, expected top terminal / bottom monitor: t1=%+v mon=%+v", t1.LastRect, mon.LastRect)
	}

	// 3) FindAnyLeafAt vs FindLeafAt 구분 검증
	if got := ws.FindLeafAt(mon.LastRect.X+5, mon.LastRect.Y+3); got != nil {
		t.Fatalf("FindLeafAt inside monitor rect should return nil, got %+v", got)
	}
	if got := ws.FindAnyLeafAt(mon.LastRect.X+5, mon.LastRect.Y+3); got == nil || !got.IsMonitor {
		t.Fatalf("FindAnyLeafAt inside monitor rect should return monitor leaf, got %+v", got)
	}

	// 4) FindParentSplit 조회 검증
	sp, isFirst := ws.FindParentSplit(MonitorPaneID)
	if sp == nil || sp.Orientation != OrientationH || isFirst {
		t.Fatalf("FindParentSplit(MonitorPaneID) = (%+v, %v), want H and isFirst=false", sp, isFirst)
	}

	// 5) 모든 터미널 exit 시 PruneExited가 트리 전체를 비워 모니터링 패널이 전체 화면으로 복귀하도록 함
	t1.Pane.MarkExited()
	closedAny, empty := ws.PruneExited()
	if !closedAny || !empty || ws.HasLeaves() || ws.MonitorLeaf() != nil {
		t.Fatalf("PruneExited after last terminal exit = (%v, %v), hasLeaves=%v mon=%+v", closedAny, empty, ws.HasLeaves(), ws.MonitorLeaf())
	}
}

func TestRealPTYPaneCtrlCInterruptsForegroundCommand(t *testing.T) {
	// TUI와 동일하게 signal.Notify(SIGINT) 핸들러가 등록된 상태에서
	// 내부 터미널의 포그라운드 명령(tail -f)이 Ctrl+C로 즉시 중단되는지 검증합니다.
	ignCh := make(chan os.Signal, 1)
	signal.Notify(ignCh, os.Interrupt)
	defer signal.Stop(ignCh)

	notifyCh := make(chan struct{}, 32)
	ws := NewWorkspace("/bin/sh", func() {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	})
	defer ws.CloseAll()

	ok, err := ws.EnsureOpen()
	if err != nil || !ok {
		t.Fatalf("real PTY EnsureOpen failed: ok=%v err=%v", ok, err)
	}
	ws.Layout(Rect{Y: 1, X: 0, H: 20, W: 80})

	leaf := ws.ActiveLeaf()
	if leaf == nil || !leaf.Pane.SendBytes([]byte("echo START_\"\"MARK; tail -f /dev/null\n")) {
		t.Fatalf("failed to start foreground command in PTY")
	}

	waitForText := func(needle string, timeout time.Duration) string {
		deadline := time.After(timeout)
		for {
			txt := leaf.Pane.Emulator().GetSelectedText(0, 0, 19, 79)
			if strings.Contains(txt, needle) {
				return txt
			}
			select {
			case <-notifyCh:
			case <-time.After(30 * time.Millisecond):
			case <-deadline:
				t.Fatalf("timeout waiting for %q; screen=%q", needle, txt)
			}
		}
	}

	waitForText("START_MARK", 3*time.Second)

	// Ctrl+C 전송으로 tail -f 중단
	if !leaf.Pane.SendKey(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)) {
		t.Fatalf("failed to send Ctrl+C to PTY")
	}
	time.Sleep(150 * time.Millisecond)

	// 쉘이 다시 프롬프트로 복귀해 새 명령을 실행할 수 있어야 함
	if !leaf.Pane.SendBytes([]byte("echo INTERRUPTED_\"\"OK\n")) {
		t.Fatalf("failed to send follow-up command to PTY")
	}
	waitForText("INTERRUPTED_OK", 3*time.Second)
}
