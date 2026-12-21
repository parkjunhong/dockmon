// =======================================
// @author : parkjunhong77@gmail.com
// @title : UI 테마, 레이아웃, 정렬, 이미지 트리 및 4패널 렌더링 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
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

func TestHeaderHostnameFormatAndResponsiveShrink(t *testing.T) {
	t.Parallel()

	if got := FormatShortHostname("prod-web-01.internal.corp"); got != "prod-web-01" {
		t.Errorf("FormatShortHostname(FQDN) = %q, want prod-web-01", got)
	}
	if got := FormatShortHostname("192.168.10.25"); got != "192.168.10.25" {
		t.Errorf("FormatShortHostname(IPv4) = %q, want 192.168.10.25", got)
	}
	if got := FormatShortHostname("   "); got != "" {
		t.Errorf("FormatShortHostname(blank) = %q, want empty", got)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()

	renderer := NewRenderer(config.ThemeTokyoNight)
	baseRS := RenderState{
		VersionTitle: "dockmon v2.0.5 (2026.12.17, 70b5935)",
		ShortTitle:   "dockmon v2.0.5",
		Hostname:     "prod-web-01.internal.corp",
		Config:       config.DefaultGeneralConfig(),
		Snapshot: docker.MonitorSnapshot{
			Timestamp: "2026-12-17 16:55:00",
			ModeLabel: "Rootful",
			DockerOK:  true,
		},
		EventsLive:  true,
		IntervalSec: 1.0,
		ActiveFocus: "containers",
	}

	// 1) 넓은 폭(150): 전체 버전 타이틀 + @prod-web-01 + Issues 모두 표시
	sim.SetSize(150, 28)
	resWide := renderer.Render(sim, baseRS)
	sim.Show()
	hdrWide := readSimRow(t, sim, 0)
	if !strings.Contains(hdrWide, "dockmon v2.0.5 (2026.12.17, 70b5935) | @prod-web-01 | Mode: Rootful") || !strings.Contains(hdrWide, "Issues") {
		t.Errorf("wide header unexpected: %q", hdrWide)
	}
	if resWide.HitAreas.TitleSpan.EndX <= resWide.HitAreas.TitleSpan.StartX || resWide.HitAreas.IssuesSpan.StartX < 0 {
		t.Errorf("wide header hit spans invalid: %+v", resWide.HitAreas)
	}

	// 2) 중간 폭(125): 전체 버전 메타 대신 ShortTitle로 축약하여 @prod-web-01과 Issues를 모두 보존
	sim.SetSize(125, 28)
	renderer.Render(sim, baseRS)
	sim.Show()
	hdrMid := readSimRow(t, sim, 0)
	if !strings.Contains(hdrMid, "dockmon v2.0.5 | @prod-web-01 | Mode: Rootful") || !strings.Contains(hdrMid, "Issues") {
		t.Errorf("mid-width header should shrink version meta and keep @hostname & Issues: %q", hdrMid)
	}

	// 3) Hostname이 비어 있으면 기존처럼 '|' 중복 없이 렌더링
	emptyRS := baseRS
	emptyRS.Hostname = ""
	sim.SetSize(150, 28)
	renderer.Render(sim, emptyRS)
	sim.Show()
	hdrEmpty := readSimRow(t, sim, 0)
	if strings.Contains(hdrEmpty, "| @") || strings.Contains(hdrEmpty, "|  |") {
		t.Errorf("empty hostname header has stray separator: %q", hdrEmpty)
	}
}

func TestComputeColumnWidthsForContentAndPanelRedistribution(t *testing.T) {
	t.Parallel()

	// [NAMES(min18,max0), STATUS(min16,max26), IMAGE(min24,max0), PORTS(min20,max0), ID(min12,max14), COMMAND(min16,max0)]
	allCols := config.DefaultContainerColumns()
	cols := []config.ColumnSpec{allCols[0], allCols[1], allCols[2], allCols[3], allCols[4], allCols[5]}

	// 1) 짧은 컬럼(NAMES=12, STATUS=19, IMAGE=28)은 잘리지 않는 폭에서 멈추고,
	//    남은 폭이 긴 컬럼(PORTS=70, COMMAND=80)에 우선 할애되어야 함
	contentW := []int{12, 19, 28, 70, 12, 80}
	widths := ComputeColumnWidthsForContent(cols, 200, 2, contentW)
	if widths[0] != 18 {
		t.Errorf("NAMES width = %d, want 18 (MinWidth, content=12)", widths[0])
	}
	if widths[1] != 19 {
		t.Errorf("STATUS width = %d, want 19 (stopped at content < MaxWidth=26)", widths[1])
	}
	if widths[2] != 28 {
		t.Errorf("IMAGE width = %d, want 28 (stopped at content)", widths[2])
	}
	if widths[4] != 12 {
		t.Errorf("ID width = %d, want 12 (fixed weight=0)", widths[4])
	}
	// 여유 폭(200 - 10(gaps) - (18+19+28+12) = 123)이 PORTS(70)와 COMMAND(80)에 분배되어 둘 다 크게 확장되어야 함
	if widths[3] < 60 || widths[5] < 45 {
		t.Errorf("long columns PORTS/COMMAND did not receive redistributed width: widths=%v", widths)
	}

	// 2) MaxWidth 상한 엄수: STATUS 콘텐츠가 40자여도 MaxWidth(26) 초과 금지
	overMaxW := ComputeColumnWidthsForContent(cols, 240, 2, []int{12, 40, 28, 70, 12, 80})
	if overMaxW[1] != 26 {
		t.Errorf("STATUS width = %d, want 26 (MaxWidth cap)", overMaxW[1])
	}

	// 3) 패널 폭이 모든 콘텐츠 합보다 훨씬 넓어도 각 컬럼은 필요 폭 이상 불필요하게 늘어나지 않음
	veryWide := ComputeColumnWidthsForContent(cols, 400, 2, contentW)
	wantExact := []int{18, 19, 28, 70, 12, 80}
	for i, want := range wantExact {
		if veryWide[i] != want {
			t.Errorf("veryWide[%d] = %d, want %d (all=%v)", i, veryWide[i], want, veryWide)
		}
	}

	// 4) 실제 Renderer.Render에서 짧은 컬럼이 여유 폭을 양보해 긴 PORTS와 COMMAND가 모두 잘리지 않고 표출되는지 검증
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(210, 28)

	longPorts := "0.0.0.0:8080->80/tcp, 0.0.0.0:8443->443/tcp, [::]:8080->80/tcp"
	longCmd := "/usr/local/bin/server --config /etc/app/prod.yaml --workers 8"
	snap := docker.MonitorSnapshot{
		Timestamp: "2026-12-21 15:45:00",
		ModeLabel: "Rootful",
		DockerOK:  true,
		Containers: []docker.ContainerRecord{
			{
				IDShort: "abc123456789",
				Names:   "api",
				Status:  "Up 2 hours",
				State:   "running",
				Image:   "nginx:1.27",
				Ports:   longPorts,
				Command: longCmd,
			},
		},
		Images: []docker.ImageRecord{
			{IDShort: "img123456789", Repository: "nginx", Tag: "1.27", DiskUsage: "180MB", Extra: "U"},
		},
		Networks: []network.BridgeNetworkRecord{
			{NetID: "net1", IDShort: "net123456789", Name: "br-very-long-service-network-name", Gateway: "172.30.0.1", RxBPS: 1024, TxBPS: 2048},
		},
	}

	renderer := NewRenderer(config.ThemeTokyoNight)
	rs := RenderState{
		VersionTitle:     "dockmon v2.0.7",
		ShortTitle:       "dockmon v2.0.7",
		Config:           config.DefaultGeneralConfig(),
		Snapshot:         snap,
		EventsLive:       true,
		IntervalSec:      1.0,
		ActiveFocus:      "containers",
		TopActiveTab:     "containers",
		ContainerColumns: cols,
		ImageColumns:     config.DefaultImageColumns(),
		BridgeColumns:    config.DefaultBridgeColumns()[:3],
		Containers:       snap.Containers,
		ImageRows:        BuildImageDisplayRows(snap.Images, true, nil, "", true),
		Bridges:          snap.Networks,
	}
	renderer.Render(sim, rs)
	sim.Show()

	rowLine := readSimRow(t, sim, 3)
	if !strings.Contains(rowLine, longPorts) {
		t.Errorf("expected full PORTS without truncation on wide panel, got row: %q", rowLine)
	}
	if !strings.Contains(rowLine, longCmd) {
		t.Errorf("expected full COMMAND without truncation after redistributing spare width, got row: %q", rowLine)
	}
}
