// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 이벤트 루프, 10종 모달 및 제어 액션 E2E 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/internal/clipboard"
	"github.com/parkjunhong/dockmon/internal/config"
	"github.com/parkjunhong/dockmon/internal/docker"
	"github.com/parkjunhong/dockmon/internal/network"
	"github.com/parkjunhong/dockmon/internal/terminal"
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

	// 6. 대시보드에서 Ctrl+C 강제 종료
	sim.InjectKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)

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
		CopyFunc: func(_ context.Context, text string) clipboard.CopyResult {
			copiedByFn = text
			return clipboard.CopyResult{OK: true, Channel: "OSC52"}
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

	// 3. Ctrl+C 종료
	sim.InjectKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)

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
