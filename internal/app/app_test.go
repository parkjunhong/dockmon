// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 이벤트 루프, 한글 단축키, 마우스 및 안전 종료 E2E 테스트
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
	"github.com/parkjunhong/dockmon/internal/config"
	"github.com/parkjunhong/dockmon/internal/docker"
	"github.com/parkjunhong/dockmon/internal/network"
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
	mux.HandleFunc("/networks/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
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

func TestAppRunKeyboardKoreanShortcutMouseAndSafeExit(t *testing.T) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- application.Run(ctx)
	}()

	time.Sleep(120 * time.Millisecond)

	// 1. 탭 [2] 전환 -> 한글 자모 'ㅅ'으로 트리/플랫 전환 -> Shift+Down 리사이즈 -> 한글 'ㅂ'(q) 종료
	sim.InjectKey(tcell.KeyRune, '2', tcell.ModNone)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'ㅅ', tcell.ModNone)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyDown, 0, tcell.ModShift)
	time.Sleep(40 * time.Millisecond)
	sim.InjectMouse(5, 1, tcell.Button1, tcell.ModNone)
	time.Sleep(40 * time.Millisecond)
	sim.InjectMouse(5, 4, tcell.WheelDown, tcell.ModNone)
	time.Sleep(40 * time.Millisecond)
	sim.InjectKey(tcell.KeyRune, 'ㅂ', tcell.ModNone)

	select {
	case runErr := <-doneCh:
		if runErr != nil {
			t.Fatalf("App.Run returned error: %v", runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("App.Run did not exit cleanly after quit shortcut")
	}

	// Shift+Down 리사이즈가 config.json에 자동 저장되었는지 검증
	reloaded := config.NewManager(cfgPath)
	if reloaded.General().SplitRatioVertical <= config.DefaultSplitVertical {
		t.Errorf("SplitRatioVertical = %v, expected > default %v after Shift+Down",
			reloaded.General().SplitRatioVertical, config.DefaultSplitVertical)
	}
	if application.state.ImageTreeMode {
		t.Errorf("ImageTreeMode should be toggled to false by Korean 'ㅅ'")
	}
	if !strings.Contains(application.state.TopActiveTab, PanelContainers) {
		t.Errorf("clicking Tab1 should switch TopActiveTab back to containers, got %q", application.state.TopActiveTab)
	}
}
