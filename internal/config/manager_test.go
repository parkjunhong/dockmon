// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon 설정 패키지(v1 호환·원자적 저장·핫리로드·동시성) 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewManagerDefaultsWhenFileMissing(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "nested", "config.json")
	mgr := NewManager(cfgPath)

	if mgr.ConfigPath() != cfgPath {
		t.Fatalf("ConfigPath() = %q, want %q", mgr.ConfigPath(), cfgPath)
	}
	if err := mgr.LastLoadError(); err != nil {
		t.Fatalf("LastLoadError() = %v, want nil when file missing", err)
	}

	got := mgr.General()
	want := DefaultGeneralConfig()
	if got != want {
		t.Fatalf("General() = %+v, want %+v", got, want)
	}

	if n := len(mgr.AllColumns(TableContainers)); n != 11 {
		t.Fatalf("containers column count = %d, want 11", n)
	}
	if n := len(mgr.AllColumns(TableImages)); n != 6 {
		t.Fatalf("images column count = %d, want 6", n)
	}
	if n := len(mgr.AllColumns(TableBridges)); n != 10 {
		t.Fatalf("bridges column count = %d, want 10", n)
	}
	if n := len(mgr.VisibleColumns(TableContainers)); n != 5 {
		t.Fatalf("containers visible count = %d, want 5", n)
	}
}

func TestLoadV1CompatibilityAndMigrations(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	v1JSON := `{
  "version": 1,
  "general": {
    "refresh_interval_sec": 2.5,
    "show_all_containers": false,
    "show_all_images": false,
    "split_ratio_vertical": 0.99,
    "split_ratio_horizontal": 0.10,
    "mouse_scroll_lines": 50,
    "terminal_min_cols": 0,
    "split_ratio_terminal": 0.614,
    "osc52_show_copy_popup": false,
    "clipboard_bridge_port": 0,
    "drag_select_action": "auto_copy"
  },
  "tables": {
    "images": {
      "columns": [
        {"key": "SIZE", "label": "OLD SIZE", "visible": true, "order": 1, "min_width": 2},
        {"key": "REPOSITORY", "label": "REPO", "visible": true, "order": 2, "min_width": 20, "max_width": 10, "weight": 4.0}
      ]
    },
    "containers": {
      "columns": [
        {"key": "NAMES", "label": "NAMES", "visible": false, "order": 1, "min_width": 18, "max_width": 0, "weight": 2.2},
        {"key": "STATUS", "label": "STATUS", "visible": false, "order": 2, "min_width": 16, "max_width": 26, "weight": 0.6}
      ]
    }
  }
}`
	if err := os.WriteFile(cfgPath, []byte(v1JSON), 0o600); err != nil {
		t.Fatalf("write v1 config: %v", err)
	}

	mgr := NewManager(cfgPath)
	gen := mgr.General()

	if gen.RefreshIntervalSec != 2.5 {
		t.Errorf("RefreshIntervalSec = %v, want 2.5", gen.RefreshIntervalSec)
	}
	if gen.ShowAllContainers {
		t.Errorf("ShowAllContainers = true, want false")
	}
	if gen.ShowAllImages {
		t.Errorf("ShowAllImages = true, want false")
	}
	if gen.SplitRatioVertical != MaxSplitVertical {
		t.Errorf("SplitRatioVertical = %v, want %v", gen.SplitRatioVertical, MaxSplitVertical)
	}
	if gen.SplitRatioHorizontal != MinSplitHorizontal {
		t.Errorf("SplitRatioHorizontal = %v, want %v", gen.SplitRatioHorizontal, MinSplitHorizontal)
	}
	if gen.MouseScrollLines != MaxMouseScrollLines {
		t.Errorf("MouseScrollLines = %d, want %d", gen.MouseScrollLines, MaxMouseScrollLines)
	}
	if gen.TerminalMinCols != 0 {
		t.Errorf("TerminalMinCols = %d, want 0", gen.TerminalMinCols)
	}
	if gen.SplitRatioTerminal != 0.61 {
		t.Errorf("SplitRatioTerminal = %v, want 0.61", gen.SplitRatioTerminal)
	}
	if gen.OSC52CopyPopup != OSC52PopupOff {
		t.Errorf("OSC52CopyPopup = %q, want %q (migrated from osc52_show_copy_popup=false)", gen.OSC52CopyPopup, OSC52PopupOff)
	}
	if gen.ClipboardBridgePort != 0 {
		t.Errorf("ClipboardBridgePort = %d, want 0", gen.ClipboardBridgePort)
	}
	if gen.DragSelectAction != DragSelectAutoCopy {
		t.Errorf("DragSelectAction = %q, want %q", gen.DragSelectAction, DragSelectAutoCopy)
	}
	if gen.Theme != DefaultTheme {
		t.Errorf("Theme = %q, want default %q", gen.Theme, DefaultTheme)
	}

	imgCols := mgr.AllColumns(TableImages)
	if len(imgCols) != 6 {
		t.Fatalf("images column count = %d, want 6", len(imgCols))
	}
	if imgCols[0].Key != "DISK_USAGE" {
		t.Fatalf("imgCols[0].Key = %q, want DISK_USAGE", imgCols[0].Key)
	}
	if imgCols[0].Label != "DISK USAGE" {
		t.Errorf("aliased label = %q, want standard 'DISK USAGE'", imgCols[0].Label)
	}
	if imgCols[0].MinWidth != 4 {
		t.Errorf("min_width clamping = %d, want 4", imgCols[0].MinWidth)
	}
	if imgCols[0].MaxWidth != 13 {
		t.Errorf("migrated max_width = %d, want default 13", imgCols[0].MaxWidth)
	}
	if imgCols[1].Key != "REPOSITORY" || imgCols[1].MaxWidth != 20 {
		t.Errorf("imgCols[1] = %+v, want REPOSITORY with MaxWidth=20", imgCols[1])
	}

	cCols := mgr.AllColumns(TableContainers)
	if len(cCols) != 11 {
		t.Fatalf("containers column count = %d, want 11", len(cCols))
	}
	for i, c := range cCols {
		if c.Order != i+1 {
			t.Errorf("cCols[%d].Order = %d, want %d", i, c.Order, i+1)
		}
	}
}

func TestAllHiddenColumnsEnsureFirstVisible(t *testing.T) {
	t.Parallel()

	mgr := NewManager(filepath.Join(t.TempDir(), "config.json"))
	cols := mgr.AllColumns(TableBridges)
	for i := range cols {
		cols[i].Visible = false
	}
	mgr.SetColumns(TableBridges, cols)

	vis := mgr.VisibleColumns(TableBridges)
	if len(vis) != 1 {
		t.Fatalf("VisibleColumns count = %d, want 1", len(vis))
	}
	if vis[0].Order != 1 {
		t.Errorf("vis[0].Order = %d, want 1", vis[0].Order)
	}

	reset := mgr.ResetTable(TableBridges)
	if len(reset) != 10 {
		t.Fatalf("ResetTable count = %d, want 10", len(reset))
	}
}

func TestInvalidFieldTypesFallbackGracefully(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	badFieldsJSON := `{
  "version": 1,
  "general": {
    "refresh_interval_sec": "not-a-number",
    "mouse_scroll_lines": "bad",
    "terminal_min_cols": 50,
    "osc52_copy_popup": "invalid-mode",
    "clipboard_bridge_port": 80,
    "drag_select_action": "unknown",
    "theme": "catppuccin-mocha"
  }
}`
	if err := os.WriteFile(cfgPath, []byte(badFieldsJSON), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mgr := NewManager(cfgPath)
	gen := mgr.General()

	if gen.RefreshIntervalSec != DefaultRefreshInterval {
		t.Errorf("RefreshIntervalSec = %v, want %v", gen.RefreshIntervalSec, DefaultRefreshInterval)
	}
	if gen.MouseScrollLines != DefaultMouseScrollLines {
		t.Errorf("MouseScrollLines = %d, want %d", gen.MouseScrollLines, DefaultMouseScrollLines)
	}
	if gen.TerminalMinCols != MinTerminalSafeCols {
		t.Errorf("TerminalMinCols = %d, want clamped %d", gen.TerminalMinCols, MinTerminalSafeCols)
	}
	if gen.OSC52CopyPopup != OSC52PopupAuto {
		t.Errorf("OSC52CopyPopup = %q, want %q", gen.OSC52CopyPopup, OSC52PopupAuto)
	}
	if gen.ClipboardBridgePort != DefaultClipboardBridgePort {
		t.Errorf("ClipboardBridgePort = %d, want %d", gen.ClipboardBridgePort, DefaultClipboardBridgePort)
	}
	if gen.DragSelectAction != DragSelectMenu {
		t.Errorf("DragSelectAction = %q, want %q", gen.DragSelectAction, DragSelectMenu)
	}
	if gen.Theme != ThemeCatppuccinMocha {
		t.Errorf("Theme = %q, want %q", gen.Theme, ThemeCatppuccinMocha)
	}
}

func TestSavePermissionsRoundTripAndHotReload(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "sub", "config.json")
	mgr1 := NewManager(cfgPath)
	mgr1.UpdateGeneral(func(g *GeneralConfig) {
		g.RefreshIntervalSec = 3.0
		g.Theme = ThemeHighContrast
		g.OSC52CopyPopup = OSC52PopupOn
		g.DragSelectAction = DragSelectAutoCopy
		g.ClipboardBridgePort = 25000
	})

	if err := mgr1.Save(); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	fi, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("file perm = %o, want 0600", fi.Mode().Perm())
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Errorf("saved JSON must end with trailing newline")
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("saved JSON invalid: %v", err)
	}
	if v, ok := parsed["version"].(float64); !ok || int(v) != SchemaVersion {
		t.Errorf("version = %v, want %d", parsed["version"], SchemaVersion)
	}

	mgr2 := NewManager(cfgPath)
	if mgr2.General() != mgr1.General() {
		t.Fatalf("roundtrip mismatch: got %+v, want %+v", mgr2.General(), mgr1.General())
	}
	changed, err := mgr2.ReloadIfChanged()
	if err != nil || changed {
		t.Fatalf("ReloadIfChanged() = (%v, %v), want (false, nil)", changed, err)
	}

	time.Sleep(15 * time.Millisecond)
	mgr1.UpdateGeneral(func(g *GeneralConfig) {
		g.RefreshIntervalSec = 5.0
		g.Theme = ThemeClassic
	})
	if err := mgr1.Save(); err != nil {
		t.Fatalf("second Save() failed: %v", err)
	}

	changed, err = mgr2.ReloadIfChanged()
	if err != nil || !changed {
		t.Fatalf("ReloadIfChanged() after external save = (%v, %v), want (true, nil)", changed, err)
	}
	if mgr2.General().RefreshIntervalSec != 5.0 || mgr2.General().Theme != ThemeClassic {
		t.Errorf("hot-reloaded general = %+v", mgr2.General())
	}
}

func TestCorruptedAndNullConfigErrors(t *testing.T) {
	t.Parallel()

	brokenPath := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(brokenPath, []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("write broken json: %v", err)
	}

	mgr := NewManager(brokenPath)
	if mgr.General() != DefaultGeneralConfig() {
		t.Fatalf("NewManager should keep defaults on broken JSON")
	}
	if mgr.LastLoadError() == nil {
		t.Fatalf("LastLoadError() expected non-nil on broken JSON")
	}
	if err := mgr.Load(); err == nil {
		t.Fatalf("explicit Load() on broken JSON expected error, got nil")
	}

	nullPath := filepath.Join(t.TempDir(), "null.json")
	if err := os.WriteFile(nullPath, []byte("null"), 0o600); err != nil {
		t.Fatalf("write null json: %v", err)
	}
	nullMgr := NewManager(nullPath)
	if !errors.Is(nullMgr.LastLoadError(), ErrInvalidConfigFormat) {
		t.Fatalf("LastLoadError() = %v, want ErrInvalidConfigFormat", nullMgr.LastLoadError())
	}
}

func TestConcurrentSaveAndReloadRace(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "concurrent.json")
	mgr := NewManager(cfgPath)
	if err := mgr.Save(); err != nil {
		t.Fatalf("initial save: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				mgr.UpdateGeneral(func(g *GeneralConfig) {
					g.MouseScrollLines = (id+j)%MaxMouseScrollLines + 1
				})
				if err := mgr.Save(); err != nil {
					t.Errorf("concurrent Save() error: %v", err)
				}
				if _, err := mgr.ReloadIfChanged(); err != nil {
					t.Errorf("concurrent ReloadIfChanged() error: %v", err)
				}
				if len(mgr.VisibleColumns(TableContainers)) == 0 {
					t.Errorf("VisibleColumns returned empty slice")
				}
				if mgr.General().MouseScrollLines < MinMouseScrollLines {
					t.Errorf("MouseScrollLines out of range")
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestPathResolversAndExpandPath(t *testing.T) {
	tmpXDG := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpXDG)
	t.Setenv("XDG_CACHE_HOME", tmpXDG)

	if got, want := ResolveDefaultConfigPath(), filepath.Join(tmpXDG, AppName, "config.json"); got != want {
		t.Errorf("ResolveDefaultConfigPath() = %q, want %q", got, want)
	}
	if got, want := ResolveClipboardBridgeSocketPath(), filepath.Join(tmpXDG, AppName, "clip.sock"); got != want {
		t.Errorf("ResolveClipboardBridgeSocketPath() = %q, want %q", got, want)
	}

	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if got, want := ExpandPath("~/dockmon.json"), filepath.Join(home, "dockmon.json"); got != want {
			t.Errorf("ExpandPath('~/dockmon.json') = %q, want %q", got, want)
		}
		if got := ExpandPath("~"); got != home {
			t.Errorf("ExpandPath('~') = %q, want %q", got, home)
		}

		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("XDG_CACHE_HOME", "")
		if got, want := ResolveDefaultConfigPath(), filepath.Join(home, ".config", AppName, "config.json"); got != want {
			t.Errorf("ResolveDefaultConfigPath() without XDG = %q, want %q", got, want)
		}
		if got, want := ResolveClipboardBridgeSocketPath(), filepath.Join(home, ".cache", AppName, "clip.sock"); got != want {
			t.Errorf("ResolveClipboardBridgeSocketPath() without XDG = %q, want %q", got, want)
		}
	}
}

func TestSetGeneralSanitizesAndDefaultColumns(t *testing.T) {
	t.Parallel()

	mgr := NewManager(filepath.Join(t.TempDir(), "config.json"))
	mgr.SetGeneral(GeneralConfig{
		RefreshIntervalSec:   0.01,
		SplitRatioVertical:   0.10,
		SplitRatioHorizontal: 0.99,
		MouseScrollLines:     0,
		TerminalMinCols:      -5,
		SplitRatioTerminal:   0.99,
		OSC52CopyPopup:       "invalid",
		ClipboardBridgePort:  80,
		DragSelectAction:     "invalid",
		Theme:                "invalid",
	})
	got := mgr.General()
	if got.RefreshIntervalSec != MinRefreshInterval ||
		got.SplitRatioVertical != MinSplitVertical ||
		got.SplitRatioHorizontal != MaxSplitHorizontal ||
		got.MouseScrollLines != MinMouseScrollLines ||
		got.TerminalMinCols != 0 ||
		got.SplitRatioTerminal != MaxSplitTerminal ||
		got.OSC52CopyPopup != OSC52PopupAuto ||
		got.ClipboardBridgePort != DefaultClipboardBridgePort ||
		got.DragSelectAction != DragSelectMenu ||
		got.Theme != DefaultTheme {
		t.Fatalf("SetGeneral sanitized result unexpected: %+v", got)
	}

	if len(DefaultColumns(TableContainers)) != 11 || len(DefaultColumns(TableImages)) != 6 || len(DefaultColumns(TableBridges)) != 10 {
		t.Fatalf("DefaultColumns returned unexpected lengths")
	}
}
