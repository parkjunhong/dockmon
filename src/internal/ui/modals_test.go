// =======================================
// @author : parkjunhong77@gmail.com
// @title : 10종 모달 렌더링, 키/마우스 처리, 좌측 경계 준수 및 ANSI 파서 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

func TestInspectIssuesAndLeftBoundaryClamp(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(160, 34)

	fields := BuildIssueReportFields("dockmon v2.0.0-dev", "Rootful")
	modal := NewInspectModal("ISSUES / BUG REPORT", fields, true)

	// 우측 [5] 터미널이 x=90부터 열려 있다고 가정하고 areaW=90 경계 준수 검증
	modal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 90)
	sim.Show()

	if modal.lastRect.X+modal.lastRect.W > 90 {
		t.Fatalf("modal intruded past areaW=90: rect=%+v", modal.lastRect)
	}
	if !strings.Contains(modal.PlainText(), "https://github.com/parkjunhong/dockmon/issues") {
		t.Errorf("Issues PlainText missing URL")
	}

	keep, wantCopy := modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'ㅛ', tcell.ModNone))
	if !keep || !wantCopy {
		t.Errorf("Korean 'ㅛ' in InspectModal should request copy, got keep=%v copy=%v", keep, wantCopy)
	}
	keep, wantCopy = modal.HandleKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if keep || wantCopy {
		t.Errorf("Esc should close InspectModal without copy, got keep=%v copy=%v", keep, wantCopy)
	}
}

func TestConfirmQuitAndSudoPasswordModal(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)

	quitModal := NewConfirmQuitModal(nil)
	quitModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	// 기본 선택은 안전하게 취소(1)
	if quitModal.Selected != 1 {
		t.Fatalf("default selected = %d, want 1 (cancel)", quitModal.Selected)
	}
	keep, confirmed := quitModal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || confirmed {
		t.Errorf("Enter on default cancel should not confirm: keep=%v confirmed=%v", keep, confirmed)
	}
	keep, confirmed = quitModal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'ㅛ', tcell.ModNone))
	if keep || !confirmed {
		t.Errorf("Korean 'ㅛ'(y) should confirm: keep=%v confirmed=%v", keep, confirmed)
	}

	sudoModal := NewSudoPasswordModal("systemctl restart demo.service", nil)
	for _, r := range "secret" {
		sudoModal.HandleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	sudoModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	sim.Show()
	row5 := readSimRow(t, sim, sudoModal.lastRect.Y+5)
	if !strings.Contains(row5, "******") || strings.Contains(row5, "secret") {
		t.Errorf("sudo password must be masked, got row: %q", row5)
	}
	keep, pw := sudoModal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || string(pw) != "secret" {
		t.Fatalf("sudo submit = (keep=%v, pw=%q)", keep, string(pw))
	}
	if len(sudoModal.password) != 0 {
		t.Errorf("internal password buffer must be cleared immediately after submit")
	}
}

func TestColumnConfigAndGeneralSettingsModals(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)

	cols := config.DefaultContainerColumns()
	colModal := NewColumnConfigModal(config.TableContainers, cols, "/tmp/config.json")
	colModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)

	// 우클릭으로 좌측 첫 번째 ACTIVE 컬럼 해제 테스트
	if !colModal.HandleRightClick(colModal.lastRect.X+4, colModal.listStartY) {
		t.Fatalf("HandleRightClick on active column should return true")
	}
	active, _ := colModal.splitLists()
	if len(active) != 4 {
		t.Fatalf("after disabling 1 active column, len(active) = %d, want 4", len(active))
	}

	// GeneralSettingsModal: 첫 번째 항목이 theme -> Right로 catppuccin-mocha 전환 후 Enter 저장
	setModal := NewGeneralSettingsModal(config.DefaultGeneralConfig(), "/tmp/config.json")
	setModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	setModal.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	keep, saved := setModal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || saved == nil || saved.Theme != config.ThemeCatppuccinMocha {
		t.Fatalf("GeneralSettingsModal saved = %+v, want theme=%s", saved, config.ThemeCatppuccinMocha)
	}
}

func TestBridgeFormImagePullAndContextMenuModals(t *testing.T) {
	t.Parallel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)

	// BridgeFormModal 검증
	brModal := NewBridgeFormModal(false, network.BridgeForm{
		Name:    "app-br",
		Subnet:  "172.31.50.0/24",
		Gateway: "172.31.50.1",
	}, "", nil, nil)
	brModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	keep, form := brModal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || form == nil || form.Name != "app-br" {
		t.Fatalf("BridgeFormModal submit = (keep=%v, form=%+v)", keep, form)
	}

	// ImagePullModal: 중간 커서 편집 + docker pull 접두어 제거 + 중복 탐지
	pullModal := NewImagePullModal([]docker.ImageRecord{
		{IDShort: "aaa111", Repository: "nginx", Tag: "latest"},
	})
	for _, r := range "docker pull ngix" {
		pullModal.HandleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	// 'x' 앞에 커서를 이동해 'n' 삽입 -> "docker pull nginx"
	pullModal.HandleKey(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	pullModal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'n', tcell.ModNone))
	pullModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	keep, res := pullModal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || res == nil || res.FullRef != "nginx:latest" || res.Duplicate == nil {
		t.Fatalf("ImagePullModal result = (keep=%v, res=%+v)", keep, res)
	}

	// ContextMenuModal: 단축키 실행 검증
	triggered := false
	ctxModal := NewContextMenuModal("CONTAINER MENU", []ContextMenuItem{
		{Key: 's', Label: "[S] Start", Enabled: false},
		{Key: 'l', Label: "[L] Logs", Enabled: true, Action: func() { triggered = true }},
	}, 20, 5)
	ctxModal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	keep, act := ctxModal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	if keep || act == nil {
		t.Fatalf("ContextMenuModal shortcut 'l' failed: keep=%v act=%v", keep, act != nil)
	}
	act()
	if !triggered {
		t.Errorf("context menu action callback was not triggered")
	}
}

func TestANSISGRParserAndStreamModalConcurrency(t *testing.T) {
	t.Parallel()

	segs := ParseANSISegments("\x1b[32mOK\x1b[0m \x1b[38;2;255;100;50mRGB\x1b[0m", tcell.StyleDefault)
	if len(segs) < 3 || segs[0].Text != "OK" || segs[2].Text != "RGB" {
		t.Fatalf("ParseANSISegments unexpected: %+v", segs)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)

	ctx, cancel := context.WithCancel(context.Background())
	sm := NewStreamModal("LOGS: web", "docker logs -f web", cancel, nil)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			sm.AppendLine("\x1b[36mlog line\x1b[0m")
			sm.UpsertLayerLine("layer1", "layer1: Downloading [===>  ]")
		}
		sm.MarkDone(true, "완료")
	}()

	for i := 0; i < 10; i++ {
		sm.RenderWithFocus(sim, ResolveTheme(config.ThemeTokyoNight), 100, i%2 == 0, i%2 == 1)
	}
	wg.Wait()
	sm.Close()

	if ctx.Err() == nil {
		t.Errorf("StreamModal.Close() should cancel attached context")
	}
	if !strings.Contains(sm.PlainText(), "layer1: Downloading") {
		t.Errorf("PlainText missing layer line")
	}
}

func TestImageLoadModalFileExplorerAndDirectPath(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "releases")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}
	subArchive := filepath.Join(subDir, "custom-service.tar.gz")
	if err := os.WriteFile(subArchive, []byte("tar-archive-content"), 0o644); err != nil {
		t.Fatalf("write subArchive: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "notes.txt"), []byte("plain"), 0o644); err != nil {
		t.Fatalf("write notes.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".hidden.tar"), []byte("hidden-tar"), 0o644); err != nil {
		t.Fatalf("write .hidden.tar: %v", err)
	}

	existing := []docker.ImageRecord{
		{IDShort: "aaa111", Repository: "myorg/svc", Tag: "1.0"},
	}
	modal := NewImageLoadModal(existing, tmpDir)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(140, 32)

	// 1) 좌측 대시보드 경계(areaW=90) 준수 및 초기 탐색기 렌더링 확인
	modal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 90)
	sim.Show()
	if modal.lastRect.X+modal.lastRect.W > 90 {
		t.Fatalf("ImageLoadModal intruded past areaW=90: rect=%+v", modal.lastRect)
	}
	if modal.CurrentDir() != tmpDir {
		t.Fatalf("CurrentDir = %q, want %q", modal.CurrentDir(), tmpDir)
	}
	// 초기 목록: .., releases/, notes.txt (.hidden.tar 제외)
	if len(modal.Entries) != 3 || modal.Entries[0].Name != ".." || modal.Entries[1].Name != "releases" || modal.Entries[2].Name != "notes.txt" {
		t.Fatalf("initial entries unexpected: %+v", modal.Entries)
	}

	// 2) '.' 숨김 파일 토글 -> .hidden.tar 노출 확인 후 다시 숨김
	modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, '.', tcell.ModNone))
	if !modal.ShowHidden || len(modal.Entries) != 4 {
		t.Fatalf("after '.' toggle: ShowHidden=%v len=%d", modal.ShowHidden, len(modal.Entries))
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, '.', tcell.ModNone))

	// 3) 'a' 아카이브 전용 필터 토글 -> notes.txt 제외 확인 후 해제
	modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	if !modal.ArchiveOnly || len(modal.Entries) != 2 {
		t.Fatalf("after 'a' toggle: ArchiveOnly=%v entries=%+v", modal.ArchiveOnly, modal.Entries)
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))

	// 4) '/' 실시간 필터링 -> 'notes' 입력 후 Esc 초기화
	modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, '/', tcell.ModNone))
	for _, r := range "notes" {
		modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if len(modal.Entries) != 2 || modal.Entries[1].Name != "notes.txt" {
		t.Fatalf("filter 'notes' unexpected: %+v", modal.Entries)
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if modal.FilterEditing || modal.FilterQuery != "" || len(modal.Entries) != 3 {
		t.Fatalf("Esc should clear filter: editing=%v query=%q len=%d", modal.FilterEditing, modal.FilterQuery, len(modal.Entries))
	}

	// 5) 마우스 휠로 releases/ 선택 -> Enter 진입 -> Backspace 복귀 시 releases 커서 자동 복원
	modal.HandleWheel(1)
	if modal.Entries[modal.Selected].Name != "releases" {
		t.Fatalf("wheel down selected = %q, want releases", modal.Entries[modal.Selected].Name)
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if modal.CurrentDir() != subDir {
		t.Fatalf("enter releases dir failed: cur=%q", modal.CurrentDir())
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	if modal.CurrentDir() != tmpDir || modal.Entries[modal.Selected].Name != "releases" {
		t.Fatalf("Backspace should return to parent and restore cursor on releases: cur=%q sel=%q", modal.CurrentDir(), modal.Entries[modal.Selected].Name)
	}

	// 6) releases/ 재진입 -> 마우스 클릭 및 재클릭으로 custom-service.tar.gz 선택 -> 확인 단계 진입
	modal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	modal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	// entries: [0]="..", [1]="custom-service.tar.gz"
	fileRowY := modal.listRect.Y + 1
	fileRowX := modal.listRect.X + 4
	keep, res := modal.HandleClick(fileRowX, fileRowY)
	if !keep || res != nil || modal.mode != loadModeBrowse || modal.Selected != 1 {
		t.Fatalf("first click should select archive row: keep=%v mode=%v sel=%d", keep, modal.mode, modal.Selected)
	}
	keep, res = modal.HandleClick(fileRowX, fileRowY)
	if !keep || res != nil || modal.mode != loadModeConfirm || modal.SelectedPath != subArchive {
		t.Fatalf("re-click should open confirm mode: keep=%v mode=%v path=%q", keep, modal.mode, modal.SelectedPath)
	}

	// 확인 단계에서 Esc로 탐색기 복귀 후 다시 Enter로 확인 단계 진입
	keep, _ = modal.HandleKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if !keep || modal.mode != loadModeBrowse {
		t.Fatalf("Esc in confirm mode should return to browse mode: keep=%v mode=%v", keep, modal.mode)
	}
	modal.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if modal.mode != loadModeConfirm {
		t.Fatalf("Enter on archive should open confirm mode")
	}

	// 선택적 중복 태그 입력 후 [ 등록(Load) ] 버튼 클릭 제출
	for _, r := range "myorg/svc:1.0" {
		modal.HandleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	modal.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)
	keep, res = modal.HandleClick(modal.confirmLoadRect.X+2, modal.confirmLoadRect.Y)
	if keep || res == nil {
		t.Fatalf("confirm load click failed: keep=%v res=%+v err=%q", keep, res, modal.ErrorMsg)
	}
	if res.ArchivePath != subArchive || res.TagFullRef != "myorg/svc:1.0" || res.Duplicate == nil {
		t.Fatalf("unexpected ImageLoadResult from confirm: %+v", res)
	}

	// 7) [p] 직접 경로 입력 모드 + Tab 자동완성 + Enter 제출 검증
	modal2 := NewImageLoadModal(existing, subDir)
	modal2.HandleKey(tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModNone))
	if modal2.mode != loadModeDirectPath {
		t.Fatalf("'p' should switch to direct path mode")
	}
	modal2.PathValue = filepath.Join(subDir, "custom-")
	modal2.PathCursor = len([]rune(modal2.PathValue))
	modal2.Render(sim, ResolveTheme(config.ThemeTokyoNight), 120)

	keep, res = modal2.HandleKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !keep || res != nil || modal2.PathValue != subArchive {
		t.Fatalf("DirectPath Tab autocomplete failed: keep=%v path=%q want=%q", keep, modal2.PathValue, subArchive)
	}
	keep, res = modal2.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if keep || res == nil || res.ArchivePath != subArchive || res.TagFullRef != "" {
		t.Fatalf("DirectPath Enter submit failed: keep=%v res=%+v err=%q", keep, res, modal2.ErrorMsg)
	}
}
