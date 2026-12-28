// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 이벤트 루프, 10종 모달 및 제어 액션 E2E 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
	"github.com/parkjunhong/dockmon/src/internal/ui"
	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

func newTestDockerServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/info", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(docker.DaemonInfo{ServerVersion: "29.10.1"}); err != nil {
			t.Errorf("encode info: %v", err)
		}
	})
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		items := []docker.APIContainer{
			{ID: "aaa111222333", Names: []string{"/alpha"}, Image: "nginx:1.27", State: "running", Status: "Up 1 hour"},
			{ID: "bbb111222333", Names: []string{"/beta"}, Image: "alpine:3.20", State: "exited", Status: "Exited (0) 5m ago"},
		}
		if err := json.NewEncoder(w).Encode(items); err != nil {
			t.Errorf("encode containers: %v", err)
		}
	})
	mux.HandleFunc("/containers/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte("live log hello\n")); err != nil {
				t.Errorf("write logs: %v", err)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"Id": "aaa111222333"}); err != nil {
			t.Errorf("encode inspect: %v", err)
		}
	})
	mux.HandleFunc("/images/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		items := []docker.APIImage{
			{ID: "sha256:111122223333", RepoTags: []string{"nginx:1.27", "nginx:latest"}, Size: 180000000},
		}
		if err := json.NewEncoder(w).Encode(items); err != nil {
			t.Errorf("encode images: %v", err)
		}
	})
	mux.HandleFunc("/images/load", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"stream":"Loaded image: internal.local/custom:1.0\n"}` + "\n")); err != nil {
			t.Errorf("write load stream: %v", err)
		}
	})
	mux.HandleFunc("/images/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag") {
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/networks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		netObj := docker.APINetwork{Name: "bridge", ID: "net111222333", Driver: "bridge", Scope: "local"}
		if err := json.NewEncoder(w).Encode([]docker.APINetwork{netObj}); err != nil {
			t.Errorf("encode networks: %v", err)
		}
	})
	mux.HandleFunc("/networks/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/create") {
			if err := json.NewEncoder(w).Encode(map[string]string{"Id": "net-new-999"}); err != nil {
				t.Errorf("encode create: %v", err)
			}
			return
		}
		netObj := docker.APINetwork{Name: "bridge", ID: "net111222333", Driver: "bridge", Scope: "local"}
		if err := json.NewEncoder(w).Encode(netObj); err != nil {
			t.Errorf("encode network detail: %v", err)
		}
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	})
	return httptest.NewServer(mux)
}

func TestNewAppRequiresDependencies(t *testing.T) {
	t.Parallel()
	if _, err := NewApp(Options{}); !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("NewApp(empty) = %v, want ErrMissingDependency", err)
	}
}

func TestAppRunModalsKoreanShortcutsAndConfirmQuit(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector error: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)

	sim := tcell.NewSimulationScreen("UTF-8")
	sim.SetSize(130, 32)

	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.0-dev (test)",
		ShortTitle:    "dockmon v2.0.0-dev",
		Screen:        sim,
	})
	if err != nil {
		t.Fatalf("NewApp error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- application.Run(ctx)
	}()

	time.Sleep(120 * time.Millisecond)

	// 1. Inspect 모달 열기(Enter) -> 닫기(Esc)
	sim.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)

	// 2. GeneralSettings 모달(F3) -> 테마 변경(Right -> catppuccin-mocha) -> Enter 저장
	sim.InjectKey(tcell.KeyF3, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
	time.Sleep(45 * time.Millisecond)

	// 3. 우클릭 컨텍스트 메뉴 -> Esc 닫기
	sim.InjectMouse(10, 4, tcell.ButtonSecondary, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)

	// 4. 컨테이너 로그 모달('l') 열기 -> Esc 닫기
	sim.InjectKey(tcell.KeyRune, 'l', tcell.ModNone)
	time.Sleep(80 * time.Millisecond)
	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)

	// 5. 탭 [2] 전환 -> 한글 자모 'ㅅ'으로 트리/플랫 전환 -> Shift+Down 리사이즈
	sim.InjectKey(tcell.KeyRune, '2', tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'ㅅ', tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyDown, 0, tcell.ModShift)
	time.Sleep(40 * time.Millisecond)

	// 6. 한글 'ㅂ'(q) -> ConfirmQuitModal -> 한글 'ㅛ'(y) 확정 종료
	sim.InjectKey(tcell.KeyRune, 'ㅂ', tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'ㅛ', tcell.ModNone)

	select {
	case runErr := <-doneCh:
		if runErr != nil {
			t.Fatalf("App.Run returned error: %v", runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("App.Run did not exit cleanly after ConfirmQuitModal confirm")
	}

	reloaded := config.NewManager(cfgPath)
	if reloaded.General().Theme != config.ThemeCatppuccinMocha {
		t.Errorf("Theme = %q, want %q saved via GeneralSettingsModal",
			reloaded.General().Theme, config.ThemeCatppuccinMocha)
	}
	if reloaded.General().SplitRatioVertical <= config.DefaultSplitVertical {
		t.Errorf("SplitRatioVertical = %v, expected > default %v after Shift+Down",
			reloaded.General().SplitRatioVertical, config.DefaultSplitVertical)
	}
	if application.state.ImageTreeMode {
		t.Errorf("ImageTreeMode should be toggled to false by Korean 'ㅅ'")
	}
}

func TestAppTerminalBSPSplitCtrlDragAndExitPrune(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector error: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)

	sim := tcell.NewSimulationScreen("UTF-8")
	sim.SetSize(160, 34)

	var createdPanes []*terminal.Pane
	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.0-dev (test)",
		ShortTitle:    "dockmon v2.0.0-dev",
		Screen:        sim,
		TerminalFactory: func(rows, cols int) (*terminal.Pane, error) {
			p := terminal.NewStaticPane("bash", rows, cols)
			createdPanes = append(createdPanes, p)
			return p, nil
		},
	})
	if err != nil {
		t.Fatalf("NewApp error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- application.Run(ctx)
	}()

	time.Sleep(80 * time.Millisecond)
	// SimulationScreen.Init()은 기본 80x24로 초기화하므로 Init 완료 후 160x34로 리사이즈 및 EventResize 통지
	sim.SetSize(160, 34)
	if postErr := sim.PostEvent(tcell.NewEventResize(160, 34)); postErr != nil {
		t.Fatalf("PostEvent(EventResize): %v", postErr)
	}
	time.Sleep(80 * time.Millisecond)

	// 1. F4로 [5] 내부 터미널 오픈 -> F6 가로분할 -> F8 순환 -> Ctrl+C 쉘 전달(앱 미종료 검증!)
	sim.InjectKey(tcell.KeyF4, 0, tcell.ModNone)
	time.Sleep(45 * time.Millisecond)
	sim.InjectKey(tcell.KeyF6, 0, tcell.ModNone)
	time.Sleep(45 * time.Millisecond)
	sim.InjectKey(tcell.KeyF8, 0, tcell.ModNone)
	time.Sleep(45 * time.Millisecond)
	// [5] 포커스 중 Ctrl+C는 앱 종료가 아니라 PTY로 전달되어야 함
	sim.InjectKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)
	time.Sleep(45 * time.Millisecond)

	// 2. Ctrl+]로 대시보드 포커스 복귀
	sim.InjectKey(tcell.KeyCtrlRightSq, 0, tcell.ModCtrl)
	time.Sleep(45 * time.Millisecond)

	// 3. [1] 패널에서 Ctrl + 좌클릭 드래그 선택 -> 릴리즈(미니 선택 메뉴) -> 'p'(Paste to [5.x])
	sim.InjectMouse(2, 3, tcell.Button1, tcell.ModCtrl)
	time.Sleep(30 * time.Millisecond)
	sim.InjectMouse(18, 3, tcell.Button1, tcell.ModCtrl)
	time.Sleep(30 * time.Millisecond)
	sim.InjectMouse(18, 3, tcell.ButtonNone, tcell.ModNone)
	time.Sleep(45 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'p', tcell.ModNone)
	time.Sleep(50 * time.Millisecond)

	// 4. [5] 우클릭 컨텍스트 메뉴 열기 -> Esc 닫기
	sim.InjectMouse(120, 8, tcell.ButtonSecondary, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)
	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	time.Sleep(35 * time.Millisecond)

	// 5. 모든 터미널 쉘 종료(exit 모사) -> PruneExited가 [5] 즉시 닫기
	for _, p := range createdPanes {
		p.MarkExited()
	}
	application.notifyRender()
	time.Sleep(80 * time.Millisecond)

	// 6. 대시보드에서 Ctrl+C -> 종료 확인 모달 오픈 -> 'y' 확정 종료
	sim.InjectKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'y', tcell.ModNone)

	select {
	case runErr := <-doneCh:
		if runErr != nil {
			t.Fatalf("App.Run returned error: %v", runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("App.Run did not exit cleanly")
	}

	if len(createdPanes) < 2 {
		t.Fatalf("expected at least 2 BSP terminal panes created via F4+F6, got %d", len(createdPanes))
	}
	if application.state.TerminalOpen {
		t.Errorf("TerminalOpen should be false after all panes exited")
	}
	// Paste to [5.x]로 선택된 텍스트가 첫 번째 패인 에뮬레이터에 기록되었는지 확인
	pastedTxt := createdPanes[0].Emulator().GetSelectedText(0, 0, 5, 60)
	if strings.TrimSpace(pastedTxt) == "" {
		t.Errorf("expected pasted text in terminal pane #1, got empty")
	}
}

func TestAppCopyOSC52FallbackAndF9CopyView(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector error: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)
	sim := tcell.NewSimulationScreen("UTF-8")

	vteUnsupported := false
	var copiedByFn string
	application, err := NewApp(Options{
		Store:          store,
		ConfigManager:  cfgMgr,
		VersionTitle:   "dockmon v2.0.0-dev (test)",
		ShortTitle:     "dockmon v2.0.0-dev",
		Screen:         sim,
		OSC52Supported: &vteUnsupported,
		CopyFunc: func(_ context.Context, text string) (clipbridge.CopyResult, error) {
			copiedByFn = text
			return clipbridge.CopyResult{Method: "OSC52", Verified: false}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewApp error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- application.Run(ctx)
	}()

	time.Sleep(120 * time.Millisecond)

	// 1. 한글 'ㅛ'(y) 복사 -> OSC52 + VTE 미지원(false) + auto 정책 -> CopyBufferView 자동 오픈
	sim.InjectKey(tcell.KeyRune, 'ㅛ', tcell.ModNone)
	time.Sleep(50 * time.Millisecond)
	// CopyBufferView에서 Esc로 닫기
	sim.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	time.Sleep(40 * time.Millisecond)

	// 2. F9로 직접 CopyBufferView 오픈 -> F9로 닫기
	sim.InjectKey(tcell.KeyF9, 0, tcell.ModNone)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyF9, 0, tcell.ModNone)
	time.Sleep(40 * time.Millisecond)

	// 3. Ctrl+C -> 종료 확인 모달 -> 'y' 확정 종료
	sim.InjectKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'y', tcell.ModNone)

	select {
	case runErr := <-doneCh:
		if runErr != nil {
			t.Fatalf("App.Run returned error: %v", runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("App.Run did not exit cleanly")
	}

	if !strings.Contains(copiedByFn, "NAMES        : alpha") {
		t.Errorf("CopyFunc payload = %q, want container summary containing 'alpha'", copiedByFn)
	}
	if application.state.Modal.CopyView != nil {
		t.Errorf("CopyView should be closed after Esc/F9")
	}
}

func TestAppCtrlCBehaviorAcrossAllStates(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector error: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)

	sim := tcell.NewSimulationScreen("UTF-8")
	var panes []*terminal.Pane
	factory := func(rows, cols int) (*terminal.Pane, error) {
		p := terminal.NewStaticPane("bash", rows, cols)
		panes = append(panes, p)
		return p, nil
	}

	application, err := NewApp(Options{
		Store:           store,
		ConfigManager:   cfgMgr,
		VersionTitle:    "dockmon v2.0.1-dev (test)",
		ShortTitle:      "dockmon v2.0.1-dev",
		Screen:          sim,
		TerminalFactory: factory,
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	// 1) F4로 [5]를 연 직후 첫 프레임 렌더 전(TerminalPane == nil)에도 isTerminalFocused() == true 및 Ctrl+C 미종료 검증
	application.state.LastHits.Layout.Header.W = 160
	application.state.LastHits.Layout.TerminalEligible = true
	application.toggleTerminalPane()
	if !application.isTerminalFocused() {
		t.Fatalf("expected isTerminalFocused() == true immediately after toggleTerminalPane()")
	}
	keep := dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested {
		t.Fatalf("Ctrl+C immediately after opening [5] must not terminate dockmon")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyETX, 0, tcell.ModCtrl))
	if !keep || application.quitRequested {
		t.Fatalf("KeyETX in [5] must not terminate dockmon")
	}
	if len(panes) == 0 {
		t.Fatalf("expected at least 1 terminal pane")
	}

	// 2) [5] 우클릭/선택 모달 활성 중 Ctrl+C -> 앱 종료 없이 모달만 닫기
	application.openTerminalContextMenu(120, 8)
	if application.state.Modal.Context == nil {
		t.Fatalf("expected Context modal open")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.Modal.Active() {
		t.Fatalf("Ctrl+C on Context modal should only cancel modal (keep=%v quit=%v active=%v)", keep, application.quitRequested, application.state.Modal.Active())
	}

	// 3) CopyBufferView 활성 중 Ctrl+C -> 앱 종료 없이 CopyBufferView만 닫기
	application.openCopyView(nil, "Terminal [5.1]", "hello world", false)
	if application.state.Modal.CopyView == nil {
		t.Fatalf("expected CopyView open")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.Modal.CopyView != nil {
		t.Fatalf("Ctrl+C on CopyBufferView should only close CopyView")
	}

	// 4) 대시보드 포커스 복귀 후 ResizeMode에서 Ctrl+C -> 리사이즈 모드 해제 (종료 안 함)
	application.state.FocusPanel(PanelContainers)
	application.state.ResizeMode = true
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.ResizeMode {
		t.Fatalf("Ctrl+C in ResizeMode should only exit ResizeMode")
	}

	// 5) 대시보드 일반 포커스에서 Ctrl+C -> 즉시 종료하지 않고 ConfirmQuitModal 표시
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.Modal.Confirm == nil {
		t.Fatalf("Ctrl+C on dashboard should open ConfirmQuitModal without exiting")
	}

	// 6) ConfirmQuitModal에서 Ctrl+C 연타 -> 취소 닫기 (여전히 종료 안 함)
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.Modal.Active() {
		t.Fatalf("second Ctrl+C on ConfirmQuitModal should cancel modal without exiting")
	}

	// 7) 대시보드 Ctrl+C -> 'y' 확정 시 정상 종료 플래그 설정
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.state.Modal.Confirm == nil {
		t.Fatalf("expected ConfirmQuitModal open")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone))
	if keep || !application.quitRequested {
		t.Fatalf("expected clean quit after confirming modal (keep=%v quit=%v)", keep, application.quitRequested)
	}
}

func dispatchEventKeep(application *App, sim tcell.Screen, ev tcell.Event) bool {
	keep, _ := application.handleEvent(sim, ev)
	return keep
}

func TestAppStreamModalParallelTerminalWorkflow(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector error: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(160, 34)

	var panes []*terminal.Pane
	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.3-dev (test)",
		ShortTitle:    "dockmon v2.0.3-dev",
		Screen:        sim,
		TerminalFactory: func(rows, cols int) (*terminal.Pane, error) {
			p := terminal.NewStaticPane("bash", rows, cols)
			panes = append(panes, p)
			return p, nil
		},
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	application.runCtx = context.Background()
	application.activeScreen = sim

	// 초기 프레임 렌더로 레이아웃 히트영역 확보
	application.renderFrame(sim)

	// 1) F4로 [5] 내부 터미널 열기 + 프레임 렌더
	application.toggleTerminalPane()
	application.renderFrame(sim)
	if !application.isTerminalFocused() || len(panes) == 0 {
		t.Fatalf("expected [5] terminal open and focused")
	}

	// 2) 좌측 컨테이너 로그 스트림 모달 오픈 -> 좌측 로그 뷰로 포커스 이동 확인
	streamCtx, cancel := context.WithCancel(context.Background())
	sm := ui.NewStreamModal("LOGS: alpha", "docker logs -f alpha", cancel, nil)
	sm.AppendLine("alpha line 1")
	sm.AppendLine("alpha line 2")
	application.state.FocusPanel(application.state.TopActiveTab)
	application.state.Modal.Stream = sm
	application.renderFrame(sim)

	if application.isTerminalFocused() {
		t.Fatalf("expected focus on left StreamModal, not terminal")
	}

	// 3) 로그 뷰 포커스 중 '5' 키 -> 로그 뷰 유지한 채 [5] 포커스 전환
	keep := dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyRune, '5', tcell.ModNone))
	if !keep || !application.isTerminalFocused() || application.state.Modal.Stream == nil {
		t.Fatalf("pressing '5' in StreamModal should focus [5] while keeping StreamModal open")
	}

	// 4) [5] 포커스 중 Ctrl+C -> PTY 전달, 로그 뷰·앱 모두 유지
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.quitRequested || application.state.Modal.Stream == nil {
		t.Fatalf("Ctrl+C in [5] must not close StreamModal or quit dockmon")
	}

	// 5) [5] 우클릭 컨텍스트 메뉴 오픈 후 Ctrl+C 취소 -> StreamModal 유지 확인
	tp := application.state.LastHits.Layout.TerminalPane
	if tp == nil {
		t.Fatalf("expected non-nil TerminalPane layout")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventMouse(tp.X+3, tp.Y+3, tcell.ButtonSecondary, tcell.ModNone))
	if !keep || application.state.Modal.Context == nil || application.state.Modal.Stream == nil {
		t.Fatalf("right-click on [5] should open terminal Context menu over StreamModal")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	if !keep || application.state.Modal.Context != nil || application.state.Modal.Stream == nil {
		t.Fatalf("canceling terminal Context menu should preserve StreamModal")
	}

	// 6) Ctrl+] -> 로그 뷰 포커스로 복귀
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyCtrlRightSq, 0, tcell.ModCtrl))
	if !keep || application.isTerminalFocused() || !strings.Contains(application.state.StatusNote, "로그 뷰 포커스로 복귀") {
		t.Fatalf("Ctrl+] should return focus to log view (note=%q)", application.state.StatusNote)
	}

	// 7) 로그 뷰 포커스 중 F9 CopyView -> 로그 텍스트 표시 후 닫기 시 StreamModal 유지
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyF9, 0, tcell.ModNone))
	if !keep || application.state.Modal.CopyView == nil || application.state.Modal.Stream == nil {
		t.Fatalf("F9 in StreamModal should open CopyView while keeping StreamModal")
	}
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if !keep || application.state.Modal.CopyView != nil || application.state.Modal.Stream == nil {
		t.Fatalf("closing CopyView should preserve StreamModal")
	}

	// 8) 우측 [5] 좌클릭 -> [5] 포커스, 좌측 로그 영역 좌클릭 -> 로그 뷰 포커스 복귀
	application.handleEvent(sim, tcell.NewEventMouse(tp.X+4, tp.Y+4, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(tp.X+4, tp.Y+4, tcell.ButtonNone, tcell.ModNone))
	if !application.isTerminalFocused() {
		t.Fatalf("clicking [5] should focus terminal while StreamModal is open")
	}
	application.handleEvent(sim, tcell.NewEventMouse(5, 5, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(5, 5, tcell.ButtonNone, tcell.ModNone))
	if application.isTerminalFocused() {
		t.Fatalf("clicking left area should return focus to StreamModal")
	}

	// 9) 로그 뷰 포커스 중 Esc -> StreamModal만 안전 종료 (컨텍스트 취소 확인)
	keep = dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if !keep || application.state.Modal.Stream != nil || streamCtx.Err() == nil {
		t.Fatalf("Esc on focused StreamModal should close StreamModal and cancel its context")
	}
}

func TestAppImageLoadE2E(t *testing.T) {
	t.Parallel()

	var loadCalled atomic.Int32
	var tagCalled atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.47")
		if _, err := w.Write([]byte("OK")); err != nil {
			t.Errorf("write ping: %v", err)
		}
	})
	mux.HandleFunc("/info", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(docker.DaemonInfo{ServerVersion: "27.4.0"}); err != nil {
			t.Errorf("encode info: %v", err)
		}
	})
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte("[]")); err != nil {
			t.Errorf("write containers: %v", err)
		}
	})
	mux.HandleFunc("/images/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte("[]")); err != nil {
			t.Errorf("write images: %v", err)
		}
	})
	mux.HandleFunc("/images/load", func(w http.ResponseWriter, r *http.Request) {
		loadCalled.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"stream":"Loaded image: internal.local/app:1.0\n"}` + "\n")); err != nil {
			t.Errorf("write load resp: %v", err)
		}
	})
	mux.HandleFunc("/images/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag") {
			tagCalled.Add(1)
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/networks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte("[]")); err != nil {
			t.Errorf("write networks: %v", err)
		}
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmpDir := t.TempDir()
	imagesDir := filepath.Join(tmpDir, "archives")
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		t.Fatalf("mkdir imagesDir: %v", err)
	}
	archivePath := filepath.Join(imagesDir, "internal-app.tar")
	if err := os.WriteFile(archivePath, []byte("mock-docker-save-tar"), 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	cfgMgr := config.NewManager(filepath.Join(tmpDir, "config.json"))
	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(140, 32)

	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.4 (test)",
		ShortTitle:    "dockmon v2.0.4",
		Screen:        sim,
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	application.runCtx = context.Background()
	application.activeScreen = sim
	application.state.LastImageLoadDir = tmpDir

	// 1) [2] IMAGES 포커스 후 'l' 키 -> 파일탐색기형 ImageLoadModal 오픈 (tmpDir에서 시작)
	application.state.FocusPanel(PanelImages)
	dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	if application.state.Modal.Load == nil || application.state.Modal.Load.CurrentDir() != tmpDir {
		t.Fatalf("pressing 'l' in [2] IMAGES should open file explorer at %q", tmpDir)
	}

	// 2) 마우스 휠로 archives/ 선택 -> Enter 진입 -> ↓로 internal-app.tar 선택 -> Enter(확인 단계)
	dispatchEventKeep(application, sim, tcell.NewEventMouse(10, 10, tcell.WheelDown, tcell.ModNone))
	dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if application.state.Modal.Load.CurrentDir() != imagesDir {
		t.Fatalf("expected file explorer to enter %q, got %q", imagesDir, application.state.Modal.Load.CurrentDir())
	}
	dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	// 3) 확인 단계에서 선택 태그 입력 후 Enter -> StreamModal 오픈 및 Load+Tag API 실행
	for _, r := range "myorg/custom:2.0.4" {
		dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	dispatchEventKeep(application, sim, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if application.state.Modal.Load != nil || application.state.Modal.Stream == nil {
		t.Fatalf("submitting ImageLoadModal should open StreamModal")
	}
	if application.state.LastImageLoadDir != imagesDir {
		t.Fatalf("LastImageLoadDir = %q, want %q", application.state.LastImageLoadDir, imagesDir)
	}

	application.bgWg.Wait()
	if loadCalled.Load() != 1 || tagCalled.Load() != 1 {
		t.Fatalf("expected LoadImage=1 and TagImage=1, got load=%d tag=%d", loadCalled.Load(), tagCalled.Load())
	}
	plain := application.state.Modal.Stream.PlainText()
	if !strings.Contains(plain, "로컬 이미지 등록 완료") || !strings.Contains(plain, "myorg/custom:2.0.4") {
		t.Fatalf("unexpected StreamModal output: %q", plain)
	}
	application.state.Modal.CloseAll()
}

func TestAppImagePullProgressDetailAndErrorDetailE2E(t *testing.T) {
	t.Parallel()

	midSent := make(chan struct{}, 1)
	releaseFinal := make(chan struct{})
	var failMode atomic.Bool

	mux := http.NewServeMux()
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.57")
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("/images/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	})
	mux.HandleFunc("/images/create", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		flusher, _ := w.(http.Flusher)

		if failMode.Load() {
			// Docker Engine v29+ errorDetail 전용 오류 응답
			_, _ = w.Write([]byte(`{"errorDetail":{"code":1,"message":"manifest unknown: tag not found"}}` + "\n"))
			if flusher != nil {
				flusher.Flush()
			}
			return
		}

		// Docker Engine v29+ progress 필드 제거, progressDetail만 전달되는 스트림 모사
		chunks := []string{
			`{"status":"Pulling from gitlab/gitlab-ee","id":"19.7.0-ee.0"}`,
			`{"status":"Pulling fs layer","progressDetail":{},"id":"1c14f6d6e602"}`,
			`{"status":"Downloading","progressDetail":{"current":1250000000,"total":2500000000},"id":"1c14f6d6e602"}`,
		}
		for _, ch := range chunks {
			_, _ = w.Write([]byte(ch + "\n"))
		}
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case midSent <- struct{}{}:
		default:
		}
		<-releaseFinal

		finalChunks := []string{
			`{"status":"Download complete","progressDetail":{},"id":"1c14f6d6e602"}`,
			`{"status":"Extracting","progressDetail":{"current":2500000000,"total":2500000000},"id":"1c14f6d6e602"}`,
			`{"status":"Pull complete","progressDetail":{},"id":"1c14f6d6e602"}`,
			`{"status":"Status: Downloaded newer image for gitlab/gitlab-ee:19.7.0-ee.0"}`,
		}
		for _, ch := range finalChunks {
			_, _ = w.Write([]byte(ch + "\n"))
		}
		if flusher != nil {
			flusher.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfgMgr := config.NewManager(filepath.Join(t.TempDir(), "config.json"))
	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(140, 32)

	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.7 (test)",
		ShortTitle:    "dockmon v2.0.7",
		Screen:        sim,
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	application.runCtx = context.Background()
	application.activeScreen = sim

	// 1) 진행 중인 v29+ Pull 스트림 검증 (바, %, GB, 상단 배지)
	application.startImagePull("gitlab/gitlab-ee:19.7.0-ee.0")
	select {
	case <-midSent:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for mid pull chunk")
	}

	deadline := time.Now().Add(2 * time.Second)
	sawMidProgress := false
	for time.Now().Before(deadline) {
		plain := application.state.Modal.Stream.PlainText()
		if strings.Contains(plain, "50.0%") && strings.Contains(plain, "1.25 GB / 2.50 GB") {
			sawMidProgress = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sawMidProgress {
		close(releaseFinal)
		t.Fatalf("expected live progressDetail bar/percent/bytes in StreamModal, got: %q", application.state.Modal.Stream.PlainText())
	}

	// StreamModal 렌더링 후 상단 상태 배지에 PULLING 50% (0/1) 표출 확인
	application.state.Modal.Stream.RenderWithFocus(sim, ui.ResolveTheme(config.ThemeTokyoNight), 140, true, false)
	sim.Show()
	var screenText strings.Builder
	w, h := sim.Size()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := sim.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			screenText.WriteRune(r)
		}
		screenText.WriteByte('\n')
	}
	if !strings.Contains(screenText.String(), "[PULLING 50% (0/1)]") {
		close(releaseFinal)
		t.Fatalf("expected header badge [PULLING 50%% (0/1)] on rendered screen")
	}

	close(releaseFinal)
	application.bgWg.Wait()

	finalPlain := application.state.Modal.Stream.PlainText()
	if !strings.Contains(finalPlain, "1c14f6d6e602: Pull complete") || !strings.Contains(finalPlain, "이미지 Pull 완료") {
		t.Fatalf("unexpected final pull output: %q", finalPlain)
	}
	application.state.Modal.CloseAll()

	// 2) Docker Engine v29+ errorDetail 전용 오류 응답 처리 검증
	failMode.Store(true)
	application.startImagePull("gitlab/gitlab-ee:nonexistent")
	application.bgWg.Wait()

	errPlain := application.state.Modal.Stream.PlainText()
	if !strings.Contains(errPlain, "manifest unknown: tag not found") || !strings.Contains(errPlain, "Pull 실패") {
		t.Fatalf("expected errorDetail message in StreamModal, got: %q", errPlain)
	}
	application.state.Modal.CloseAll()
}

func TestAppUnifiedSplitDragDockAndMonitorResize(t *testing.T) {
	t.Parallel()

	srv := newTestDockerServer(t)
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgMgr := config.NewManager(cfgPath)

	client := docker.NewClientWithHTTP(srv.URL, srv.Client())
	col, err := docker.NewCollector(context.Background(), docker.CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		SystemdIndex:      docker.NewSystemdUnitIndex(time.Minute, time.Second, []docker.ScanTarget{}, nil),
		TrafficMonitor:    network.NewTrafficMonitor(false, 0),
	})
	if err != nil {
		t.Fatalf("NewCollector: %v", err)
	}
	store := docker.NewDataStore(col, 10.0)

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(160, 36)

	var panes []*terminal.Pane
	application, err := NewApp(Options{
		Store:         store,
		ConfigManager: cfgMgr,
		VersionTitle:  "dockmon v2.0.8 (test)",
		ShortTitle:    "dockmon v2.0.8",
		Screen:        sim,
		TerminalFactory: func(rows, cols int) (*terminal.Pane, error) {
			p := terminal.NewStaticPane("bash", rows, cols)
			panes = append(panes, p)
			return p, nil
		},
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	application.runCtx = context.Background()
	application.activeScreen = sim

	// 초기 프레임 렌더 -> F4로 터미널 #1 오픈 -> 통합 분할 프레임 렌더
	application.renderFrame(sim)
	application.toggleTerminalPane()
	application.renderFrame(sim)

	t1 := application.terminalWS.FindLeaf(1)
	mon := application.terminalWS.MonitorLeaf()
	if t1 == nil || mon == nil || !application.isUnifiedSplitActive() {
		t.Fatalf("expected unified split active with monitor and terminal #1")
	}

	// 1) 터미널 #1 타이틀 바를 끌어 모니터링 패널 하단(ZoneBottom)으로 드래그 도킹
	startX := (t1.TitleSpan.StartX + t1.TitleSpan.EndX) / 2
	startY := t1.LastRect.Y
	dropX := mon.LastRect.X + mon.LastRect.W/2
	dropY := mon.LastRect.Y + mon.LastRect.H - 2

	application.handleEvent(sim, tcell.NewEventMouse(startX, startY, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(dropX, dropY, tcell.Button1, tcell.ModNone))
	application.renderFrame(sim)
	application.handleEvent(sim, tcell.NewEventMouse(dropX, dropY, tcell.ButtonNone, tcell.ModNone))
	application.renderFrame(sim)

	mon = application.terminalWS.MonitorLeaf()
	t1 = application.terminalWS.FindLeaf(1)
	if mon.LastRect.Y != 1 || t1.LastRect.Y != mon.LastRect.Y+mon.LastRect.H || mon.LastRect.W != 160 {
		t.Fatalf("expected top monitor / bottom terminal after drag dock, got mon=%+v t1=%+v", mon.LastRect, t1.LastRect)
	}

	// 2) [1] CONTAINERS 탭 단순 클릭 시 이동 없이 탭 포커스만 전환
	tab1 := application.state.LastHits.Tab1Span
	tab1X := (tab1.StartX + tab1.EndX) / 2
	tab1Y := application.state.LastHits.Layout.TopPanel.Y
	application.state.FocusPanel(PanelImages)
	application.handleEvent(sim, tcell.NewEventMouse(tab1X, tab1Y, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(tab1X, tab1Y, tcell.ButtonNone, tcell.ModNone))
	if application.state.ActiveFocus != PanelContainers || application.terminalWS.MonitorLeaf().LastRect.Y != 1 {
		t.Fatalf("plain click on [1] CONTAINERS should switch focus without moving panel: focus=%q", application.state.ActiveFocus)
	}

	// 3) [2] IMAGES 탭 드래그 시 모니터링 패널이 이동하지 않아야 함
	tab2 := application.state.LastHits.Tab2Span
	tab2X := (tab2.StartX + tab2.EndX) / 2
	application.handleEvent(sim, tcell.NewEventMouse(tab2X, tab1Y, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(t1.LastRect.X+20, t1.LastRect.Y+5, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(t1.LastRect.X+20, t1.LastRect.Y+5, tcell.ButtonNone, tcell.ModNone))
	application.renderFrame(sim)
	if application.terminalWS.MonitorLeaf().LastRect.Y != 1 {
		t.Fatalf("dragging [2] IMAGES tab must not move monitor panel")
	}

	// 4) [1] CONTAINERS 탭을 끌어 터미널 #1 중앙(ZoneCenter)에 드롭 -> 상단 터미널 / 하단 모니터링 스왑
	application.handleEvent(sim, tcell.NewEventMouse(tab1X, tab1Y, tcell.Button1, tcell.ModNone))
	swapX := t1.LastRect.X + t1.LastRect.W/2
	swapY := t1.LastRect.Y + t1.LastRect.H/2
	application.handleEvent(sim, tcell.NewEventMouse(swapX, swapY, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(swapX, swapY, tcell.ButtonNone, tcell.ModNone))
	application.renderFrame(sim)

	mon = application.terminalWS.MonitorLeaf()
	t1 = application.terminalWS.FindLeaf(1)
	if t1.LastRect.Y != 1 || mon.LastRect.Y != t1.LastRect.Y+t1.LastRect.H {
		t.Fatalf("expected top terminal / bottom monitor after [1] CONTAINERS drag swap, got t1=%+v mon=%+v", t1.LastRect, mon.LastRect)
	}

	// 5) 하단 모니터링 패널 내부 [1/2]↔[3/4] 가로 경계선(DragDashV) 드래그 리사이즈가 MonitorRect 상대 좌표로 정확히 동작
	dashVY := application.state.LastHits.Layout.BridgeList.Y - 1
	targetY := mon.LastRect.Y + mon.LastRect.H/2
	application.handleEvent(sim, tcell.NewEventMouse(20, dashVY, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(20, targetY, tcell.Button1, tcell.ModNone))
	application.handleEvent(sim, tcell.NewEventMouse(20, targetY, tcell.ButtonNone, tcell.ModNone))
	application.renderFrame(sim)
	gotVRatio := cfgMgr.General().SplitRatioVertical
	if gotVRatio < 0.40 || gotVRatio > 0.60 {
		t.Fatalf("DragDashV inside bottom monitor unexpected SplitRatioVertical = %.2f (want ~0.50)", gotVRatio)
	}

	// 6) 모든 터미널 exit 시 전체 화면 모니터링 패널로 안전 복귀
	for _, p := range panes {
		p.MarkExited()
	}
	application.pruneExitedTerminals()
	application.renderFrame(sim)
	if application.state.TerminalOpen || application.state.LastHits.Layout.TopPanel.W != 160 {
		t.Fatalf("expected full-screen monitor panel after terminal exit: open=%v top=%+v", application.state.TerminalOpen, application.state.LastHits.Layout.TopPanel)
	}
}
