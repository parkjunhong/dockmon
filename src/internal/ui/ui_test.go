// =======================================
// @author : parkjunhong77@gmail.com
// @title : UI 테마, 레이아웃, 정렬, 이미지 트리 및 4패널 렌더링 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

func readSimRow(t *testing.T, sim tcell.SimulationScreen, y int) string {
	t.Helper()
	cells, w, h := sim.GetContents()
	if y < 0 || y >= h {
		return ""
	}
	var b strings.Builder
	for x := 0; x < w; x++ {
		cell := cells[y*w+x]
		if len(cell.Runes) > 0 && cell.Runes[0] != 0 {
			b.WriteRune(cell.Runes[0])
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func TestResolveThemePresetsAndFallback(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		config.ThemeTokyoNight,
		config.ThemeCatppuccinMocha,
		config.ThemeHighContrast,
		config.ThemeClassic,
	} {
		th := ResolveTheme(name)
		if th.Name != name {
			t.Errorf("ResolveTheme(%q).Name = %q", name, th.Name)
		}
	}
	if th := ResolveTheme("unknown-theme"); th.Name != config.ThemeTokyoNight {
		t.Errorf("fallback theme = %q, want %q", th.Name, config.ThemeTokyoNight)
	}
}

func TestLayoutEngineDashboardAndWaterFilling(t *testing.T) {
	t.Parallel()

	cfg := config.DefaultGeneralConfig()
	small := ComputeDashboard(10, 50, cfg, false)
	if !small.TooSmall {
		t.Fatalf("50x10 should be TooSmall")
	}

	narrow := ComputeDashboard(30, 120, cfg, true)
	if narrow.TooSmall || narrow.TerminalPane != nil || !narrow.TerminalAutoHidden {
		t.Fatalf("120 cols with min=140 should auto-hide terminal: %+v", narrow)
	}

	wide := ComputeDashboard(40, 160, cfg, true)
	if wide.TerminalPane == nil || wide.TerminalAutoHidden || !wide.TerminalEligible {
		t.Fatalf("160 cols should show terminal pane: %+v", wide)
	}
	if wide.TopPanel.W+wide.TerminalPane.W != 160 {
		t.Errorf("dashW(%d) + termW(%d) != 160", wide.TopPanel.W, wide.TerminalPane.W)
	}

	cols := config.DefaultContainerColumns()[:5]
	widths := ComputeColumnWidths(cols, 120, 2)
	if len(widths) != 5 {
		t.Fatalf("widths len = %d, want 5", len(widths))
	}
	// STATUS(MaxWidth=26), ID(MaxWidth=14) 상한 준수 검증
	if widths[1] > 26 || widths[4] > 14 {
		t.Errorf("column max_width cap exceeded: %v", widths)
	}
}

func TestSortingAndImageTreeGrouping(t *testing.T) {
	t.Parallel()

	imgs := []docker.ImageRecord{
		{IDShort: "aaa111", Repository: "nginx", Tag: "1.27", DiskUsage: "180MB", Extra: "U", Created: "2 days ago"},
		{IDShort: "aaa111", Repository: "nginx", Tag: "latest", DiskUsage: "180MB", Extra: "", Created: "2 days ago"},
		{IDShort: "bbb222", Repository: "alpine", Tag: "3.20", DiskUsage: "8MB", Extra: "", Created: "1 week ago"},
		{IDShort: "ccc333", Repository: "<none>", Tag: "<none>", DiskUsage: "50MB", Extra: "", Created: "3 days ago"},
	}

	// 크기 내림차순 정렬 검증
	bySize := SortImages(imgs, "DISK_USAGE", false)
	if bySize[0].Repository != "nginx" || bySize[len(bySize)-1].Repository != "alpine" {
		t.Errorf("SortImages(DISK_USAGE desc) unexpected: %+v", bySize)
	}

	// 트리 모드: nginx 2개 태그가 1개 그룹 헤더(동일 ID 중복 합산 방지 -> 180MB, Extra=U) + 2개 자식 행으로 변환
	rows := BuildImageDisplayRows(imgs, true, nil, "", true)
	if len(rows) != 5 { // alpine(1) + nginx hdr(1) + nginx 2 tags(2) + <none>(1)
		t.Fatalf("expanded tree rows = %d, want 5", len(rows))
	}
	var hdr *ImageDisplayRow
	for i := range rows {
		if rows[i].IsGroupHeader && rows[i].GroupRepo == "nginx" {
			hdr = &rows[i]
			break
		}
	}
	if hdr == nil || hdr.TagCount != 2 || hdr.SummaryExtra != "U" || hdr.SummarySize != "180.0MB" {
		t.Fatalf("nginx group header unexpected: %+v", hdr)
	}

	// 접힌 상태: nginx 자식 2개 숨김 -> 총 3행
	collapsedRows := BuildImageDisplayRows(imgs, true, map[string]bool{"nginx": true}, "", true)
	if len(collapsedRows) != 3 {
		t.Fatalf("collapsed tree rows = %d, want 3", len(collapsedRows))
	}
	if !strings.HasPrefix(collapsedRows[1].GetField("REPOSITORY"), "▸ nginx") {
		t.Errorf("collapsed header label = %q", collapsedRows[1].GetField("REPOSITORY"))
	}

	// 브릿지 IPv4 자연 정렬 검증
	bridges := []network.BridgeNetworkRecord{
		{Name: "b10", Gateway: "172.100.0.1", RxBPS: 100},
		{Name: "b2", Gateway: "172.20.0.1", RxBPS: 500},
	}
	sortedBr := SortBridges(bridges, "IPV4", true)
	if sortedBr[0].Name != "b2" {
		t.Errorf("SortBridges(IPV4 asc) = %q first, want b2", sortedBr[0].Name)
	}
}

func TestRendererFourPanelsAndFooterBadgePriority(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()

	sim.SetSize(130, 32)
	renderer := NewRenderer(config.ThemeTokyoNight)

	snap := docker.MonitorSnapshot{
		Timestamp: "2026-12-15 16:30:00",
		ModeLabel: "Rootful",
		DockerOK:  true,
		Containers: []docker.ContainerRecord{
			{IDShort: "abc123456789", Names: "web-prod", Status: "Up 3 hours", State: "running", Image: "nginx:1.27", Launch: docker.LaunchInfo{Mode: "compose", ComposeProject: "demo", ComposeService: "web"}},
		},
		Images: []docker.ImageRecord{
			{IDShort: "img123456789", Repository: "nginx", Tag: "1.27", DiskUsage: "180MB", Extra: "U"},
		},
		Networks: []network.BridgeNetworkRecord{
			{
				NetID: "net123", IDShort: "net123456789", Name: "bridge", Driver: "bridge", Scope: "local",
				Subnet: "172.17.0.0/16", Gateway: "172.17.0.1", BridgeDev: "docker0", RxBPS: 1024, TxBPS: 2048,
				Containers: []network.BridgeContainerEndpoint{{ContainerID: "abc123456789", Name: "web-prod", IPv4Address: "172.17.0.2/16", MACAddress: "02:42:ac:11:00:02"}},
			},
		},
	}

	rs := RenderState{
		VersionTitle:     "dockmon v2.0.0-dev (2026.12.15.4)",
		ShortTitle:       "dockmon v2.0.0-dev",
		Config:           config.DefaultGeneralConfig(),
		Snapshot:         snap,
		EventsLive:       true,
		IntervalSec:      1.0,
		ActiveFocus:      "containers",
		TopActiveTab:     "containers",
		ContainerColumns: config.DefaultContainerColumns()[:5],
		ImageColumns:     config.DefaultImageColumns(),
		BridgeColumns:    config.DefaultBridgeColumns()[:3],
		Containers:       snap.Containers,
		ImageRows:        BuildImageDisplayRows(snap.Images, true, nil, "", true),
		Bridges:          snap.Networks,
	}

	res := renderer.Render(sim, rs)
	sim.Show()

	hdrLine := readSimRow(t, sim, 0)
	if !strings.Contains(hdrLine, "Events: LIVE") || !strings.Contains(hdrLine, "Issues") {
		t.Errorf("header line missing LIVE/Issues: %q", hdrLine)
	}
	if res.HitAreas.IssuesSpan.StartX < 0 || res.HitAreas.Tab1Span.StartX < 0 {
		t.Errorf("hit areas not populated: %+v", res.HitAreas)
	}

	footerWide := readSimRow(t, sim, 31)
	if !strings.Contains(footerWide, config.AuthorEmail) {
		t.Errorf("wide footer should display author badge: %q", footerWide)
	}

	// 좁은 폭(72 cols)에서는 좌측 단축키를 우선 보존하고 제작자 배지가 축소/생략되어야 함
	sim.SetSize(72, 20)
	renderer.Render(sim, rs)
	sim.Show()
	footerNarrow := readSimRow(t, sim, 19)
	if !strings.Contains(footerNarrow, "[Tab|1-4]") {
		t.Errorf("narrow footer should preserve left shortcuts: %q", footerNarrow)
	}
	if strings.Contains(footerNarrow, config.AuthorEmail) {
		t.Errorf("narrow footer should shrink or hide author email first: %q", footerNarrow)
	}
}
