// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 메인 이벤트 루프, Dirty-flag 렌더링 및 입력 디스패처
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/internal/config"
	"github.com/parkjunhong/dockmon/internal/docker"
	"github.com/parkjunhong/dockmon/internal/input"
	"github.com/parkjunhong/dockmon/internal/network"
	"github.com/parkjunhong/dockmon/internal/ui"
)

// ErrMissingDependency는 App 초기화에 필수인 Store 또는 ConfigManager가 nil일 때 반환됩니다.
var ErrMissingDependency = errors.New("필수 의존성(Store 또는 ConfigManager)이 누락되었습니다")

// Options는 TUI App 인스턴스 생성 시 전달하는 구성 옵션입니다.
type Options struct {
	Store         *docker.DataStore
	ConfigManager *config.Manager
	VersionTitle  string
	ShortTitle    string
	Screen        tcell.Screen
}

// App은 tcell 화면 수명주기, DataStore 실시간 구독, 설정 핫리로드 및 사용자 입력 처리를 조율합니다.
// Run은 단일 이벤트 루프 고루틴에서 화면과 상태를 제어하며 context 취소 시 안전하게 종료합니다.
type App struct {
	store        *docker.DataStore
	cfgMgr       *config.Manager
	versionTitle string
	shortTitle   string
	customScreen tcell.Screen
	renderer     *ui.Renderer
	state        *State

	containers []docker.ContainerRecord
	imageRows  []ui.ImageDisplayRow
	bridges    []network.BridgeNetworkRecord
}

// NewApp은 필수 의존성을 검증하고 TUI App 인스턴스를 생성합니다.
func NewApp(opts Options) (*App, error) {
	if opts.Store == nil || opts.ConfigManager == nil {
		return nil, ErrMissingDependency
	}
	gen := opts.ConfigManager.General()
	return &App{
		store:        opts.Store,
		cfgMgr:       opts.ConfigManager,
		versionTitle: opts.VersionTitle,
		shortTitle:   opts.ShortTitle,
		customScreen: opts.Screen,
		renderer:     ui.NewRenderer(gen.Theme),
		state:        NewState(),
	}, nil
}

// Run은 tcell 화면과 DataStore를 초기화하고 ctx 취소 또는 종료 키 입력까지 메인 이벤트 루프를 실행합니다.
func (a *App) Run(ctx context.Context) error {
	screen := a.customScreen
	if screen == nil {
		var err error
		screen, err = tcell.NewScreen()
		if err != nil {
			return fmt.Errorf("터미널 화면 생성 실패: %w", err)
		}
	}
	if err := screen.Init(); err != nil {
		return fmt.Errorf("터미널 화면 초기화 실패: %w", err)
	}

	screen.EnableMouse(tcell.MouseButtonEvents)
	screen.Clear()

	a.store.Start(ctx)
	subCh, unsub := a.store.Subscribe()

	evCh := make(chan tcell.Event, 64)
	var pollWg sync.WaitGroup
	pollWg.Add(1)
	go func() {
		defer pollWg.Done()
		for {
			ev := screen.PollEvent()
			if ev == nil {
				return
			}
			select {
			case evCh <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()

	defer func() {
		unsub()
		a.store.Stop()
		// PollEvent 고루틴을 안전하게 깨우기 위해 Fini를 먼저 호출한 뒤 Wait합니다.
		screen.Fini()
		pollWg.Wait()
	}()

	housekeeping := time.NewTicker(500 * time.Millisecond)
	defer housekeeping.Stop()

	dirty := true
	running := true

	for running {
		if dirty {
			a.renderFrame(screen)
			dirty = false
		}

		select {
		case <-ctx.Done():
			running = false
		case <-subCh:
			dirty = true
		case <-housekeeping.C:
			if reloaded, err := a.cfgMgr.ReloadIfChanged(); err == nil && reloaded {
				gen := a.cfgMgr.General()
				a.renderer.SetTheme(gen.Theme)
				a.store.SetInterval(gen.RefreshIntervalSec)
				dirty = true
			}
			if a.state.ClearExpiredStatus(time.Now()) {
				dirty = true
			}
		case ev := <-evCh:
			if !a.handleEvent(screen, ev) {
				running = false
				break
			}
			dirty = true

			// 연속 입력/리사이즈 이벤트 병합(Coalescing)으로 프레임 낭비 방지
			for drained := 0; drained < 32 && running; drained++ {
				select {
				case nextEv := <-evCh:
					if !a.handleEvent(screen, nextEv) {
						running = false
					}
				default:
					drained = 32
				}
			}
		}
	}

	return nil
}

func (a *App) renderFrame(screen tcell.Screen) {
	snap := a.store.Snapshot()
	gen := a.cfgMgr.General()
	a.renderer.SetTheme(gen.Theme)

	a.containers = ui.SortContainers(snap.Containers, a.state.Containers.SortKey, a.state.Containers.SortAsc)
	a.imageRows = ui.BuildImageDisplayRows(
		snap.Images,
		a.state.ImageTreeMode,
		a.state.CollapsedRepos,
		a.state.Images.SortKey,
		a.state.Images.SortAsc,
	)
	a.bridges = ui.SortBridges(snap.Networks, a.state.Bridges.SortKey, a.state.Bridges.SortAsc)

	a.state.Containers.ClampSelection(len(a.containers))
	a.state.Images.ClampSelection(len(a.imageRows))
	a.state.Bridges.ClampSelection(len(a.bridges))

	topTbl := a.state.ActiveTopTable()
	rs := ui.RenderState{
		VersionTitle:     a.versionTitle,
		ShortTitle:       a.shortTitle,
		Config:           gen,
		Snapshot:         snap,
		EventsLive:       a.store.EventsLive(),
		Paused:           a.store.IsPaused(),
		IntervalSec:      a.store.Interval().Seconds(),
		ActiveFocus:      a.state.ActiveFocus,
		TopActiveTab:     a.state.TopActiveTab,
		ResizeMode:       a.state.ResizeMode,
		StatusNote:       a.state.StatusNote,
		TerminalOpen:     false,
		ContainerColumns: a.cfgMgr.VisibleColumns(config.TableContainers),
		ImageColumns:     a.cfgMgr.VisibleColumns(config.TableImages),
		BridgeColumns:    a.cfgMgr.VisibleColumns(config.TableBridges),
		Containers:       a.containers,
		ImageRows:        a.imageRows,
		Bridges:          a.bridges,
		TopSelected:      topTbl.Selected,
		TopScrollY:       topTbl.ScrollY,
		TopHOffset:       topTbl.HOffset,
		TopSortKey:       topTbl.SortKey,
		TopSortAsc:       topTbl.SortAsc,
		BridgeSelected:   a.state.Bridges.Selected,
		BridgeScrollY:    a.state.Bridges.ScrollY,
		BridgeHOffset:    a.state.Bridges.HOffset,
		BridgeSortKey:    a.state.Bridges.SortKey,
		BridgeSortAsc:    a.state.Bridges.SortAsc,
		DetailScrollY:    a.state.DetailScrollY,
	}

	res := a.renderer.Render(screen, rs)
	a.state.LastHits = res.HitAreas
	topTbl.ScrollY = res.TopScrollY
	topTbl.MaxHOffset = res.TopMaxHOffset
	if topTbl.HOffset > topTbl.MaxHOffset {
		topTbl.HOffset = topTbl.MaxHOffset
	}
	a.state.Bridges.ScrollY = res.BridgeScrollY
	a.state.Bridges.MaxHOffset = res.BridgeMaxHOffset
	if a.state.Bridges.HOffset > a.state.Bridges.MaxHOffset {
		a.state.Bridges.HOffset = a.state.Bridges.MaxHOffset
	}
	a.state.DetailScrollY = res.DetailScrollY

	screen.Show()
}

func (a *App) handleEvent(screen tcell.Screen, ev tcell.Event) bool {
	switch e := ev.(type) {
	case *tcell.EventResize:
		screen.Sync()
		return true
	case *tcell.EventKey:
		return a.handleKey(e)
	case *tcell.EventMouse:
		a.handleMouse(e)
		return true
	default:
		return true
	}
}

func (a *App) handleKey(ev *tcell.EventKey) bool {
	res := input.TranslateKey(ev)
	if res.Hint != "" {
		a.state.SetStatus(res.Hint, 3*time.Second)
		return true
	}

	if a.state.ResizeMode {
		switch res.Action {
		case input.ActionCancel, input.ActionInspect, input.ActionToggleResizeMode:
			a.state.ResizeMode = false
			a.state.SetStatus("리사이즈 모드를 종료했습니다.", 2*time.Second)
			return true
		case input.ActionMoveUp, input.ActionResizeUp:
			a.adjustVerticalRatio(-0.04)
			return true
		case input.ActionMoveDown, input.ActionResizeDown:
			a.adjustVerticalRatio(0.04)
			return true
		case input.ActionMoveLeft, input.ActionResizeLeft:
			a.adjustHorizontalRatio(-0.04)
			return true
		case input.ActionMoveRight, input.ActionResizeRight:
			a.adjustHorizontalRatio(0.04)
			return true
		}
	}

	switch res.Action {
	case input.ActionQuit, input.ActionForceQuit:
		return false
	case input.ActionCancel:
		a.state.ResizeMode = false
		a.state.StatusNote = ""
	case input.ActionFocusNext:
		a.state.FocusNext()
	case input.ActionFocusPrev:
		a.state.FocusPrev()
	case input.ActionFocusPanel1:
		a.state.FocusPanel(PanelContainers)
	case input.ActionFocusPanel2:
		a.state.FocusPanel(PanelImages)
	case input.ActionFocusPanel3:
		a.state.FocusPanel(PanelBridges)
	case input.ActionFocusPanel4:
		a.state.FocusPanel(PanelDetail)
	case input.ActionFocusPanel5, input.ActionToggleTerminal:
		a.state.SetStatus("[5] 내부 터미널은 Phase 4(internal/terminal)에서 구현 예정입니다.", 3*time.Second)
	case input.ActionMoveUp:
		a.moveSelection(-1)
	case input.ActionMoveDown:
		a.moveSelection(1)
	case input.ActionPageUp:
		a.moveSelection(-a.pageStep())
	case input.ActionPageDown:
		a.moveSelection(a.pageStep())
	case input.ActionHome:
		a.jumpSelection(false)
	case input.ActionEnd:
		a.jumpSelection(true)
	case input.ActionMoveLeft:
		switch a.state.ActiveFocus {
		case PanelContainers, PanelImages:
			a.state.FocusPanel(PanelContainers)
		case PanelBridges, PanelDetail:
			a.adjustHorizontalRatio(-0.04)
		}
	case input.ActionMoveRight:
		switch a.state.ActiveFocus {
		case PanelContainers, PanelImages:
			a.state.FocusPanel(PanelImages)
		case PanelBridges, PanelDetail:
			a.adjustHorizontalRatio(0.04)
		}
	case input.ActionResizeUp:
		a.adjustVerticalRatio(-0.04)
	case input.ActionResizeDown:
		a.adjustVerticalRatio(0.04)
	case input.ActionResizeLeft:
		a.adjustHorizontalRatio(-0.04)
	case input.ActionResizeRight:
		a.adjustHorizontalRatio(0.04)
	case input.ActionResizeTermLeft:
		a.adjustTerminalRatio(-0.04)
	case input.ActionResizeTermRight:
		a.adjustTerminalRatio(0.04)
	case input.ActionToggleResizeMode:
		a.state.ResizeMode = !a.state.ResizeMode
	case input.ActionHScrollLeft:
		a.adjustHScroll(-8)
	case input.ActionHScrollRight:
		a.adjustHScroll(8)
	case input.ActionIntervalInc:
		a.adjustInterval(0.5)
	case input.ActionIntervalDec:
		a.adjustInterval(-0.5)
	case input.ActionSpace:
		if a.state.ActiveFocus == PanelImages && a.toggleSelectedImageGroup() {
			return true
		}
		a.togglePause()
	case input.ActionToggleImageTree:
		if a.state.TopActiveTab == PanelImages || a.state.ActiveFocus == PanelImages {
			a.state.ImageTreeMode = !a.state.ImageTreeMode
			mode := "트리"
			if !a.state.ImageTreeMode {
				mode = "플랫"
			}
			a.state.SetStatus(fmt.Sprintf("[2] IMAGES 보기 전환: %s 모드", mode), 2*time.Second)
		}
	case input.ActionRefresh:
		a.store.TriggerRefresh()
		a.state.SetStatus("Docker 상태를 즉시 새로고침합니다.", 2*time.Second)
	case input.ActionRestart:
		if a.state.ActiveFocus != PanelContainers {
			a.store.TriggerRefresh()
			a.state.SetStatus("Docker 상태를 즉시 새로고침합니다.", 2*time.Second)
		} else {
			a.state.SetStatus("컨테이너 제어([R/r] Restart)는 Phase 3에서 구현 예정입니다.", 3*time.Second)
		}
	case input.ActionPull:
		if a.state.ActiveFocus != PanelImages {
			a.togglePause()
		} else {
			a.state.SetStatus("이미지 Pull 모달은 Phase 3에서 구현 예정입니다.", 3*time.Second)
		}
	case input.ActionInspect:
		a.state.SetStatus("Inspect 상세 팝업은 Phase 3에서 구현 예정입니다.", 3*time.Second)
	case input.ActionColumnConfig:
		a.state.SetStatus("컬럼 설정 모달(F2/c)은 Phase 3에서 구현 예정입니다.", 3*time.Second)
	case input.ActionGeneralSettings:
		a.state.SetStatus("일반 설정 모달(F3/o)은 Phase 3에서 구현 예정입니다.", 3*time.Second)
	case input.ActionCopy, input.ActionCopyView:
		a.state.SetStatus("클립보드 복사 및 COPY VIEW는 Phase 5에서 구현 예정입니다.", 3*time.Second)
	case input.ActionStart, input.ActionDeleteOrDown, input.ActionStop, input.ActionLogs, input.ActionNew, input.ActionEdit:
		a.state.SetStatus("제어 액션 및 모달은 Phase 3에서 구현 예정입니다.", 3*time.Second)
	}
	return true
}

func (a *App) handleMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	btn := ev.Buttons()
	hits := a.state.LastHits

	if btn&tcell.WheelUp != 0 {
		a.handleWheel(x, y, -a.cfgMgr.General().MouseScrollLines)
		return
	}
	if btn&tcell.WheelDown != 0 {
		a.handleWheel(x, y, a.cfgMgr.General().MouseScrollLines)
		return
	}
	if btn&tcell.Button1 == 0 {
		return
	}

	// 헤더 타이틀 / Issues 클릭
	if y == hits.Layout.Header.Y {
		if hits.IssuesSpan.Contains(x) {
			a.state.SetStatus("Issues: https://github.com/parkjunhong/dockmon/issues (상세 모달은 Phase 3 예정)", 4*time.Second)
			return
		}
		if hits.TitleSpan.Contains(x) {
			a.state.SetStatus("도움말 모달은 Phase 3에서 구현 예정입니다.", 3*time.Second)
			return
		}
	}

	// 상단 탭 전환 클릭
	if y == hits.Layout.TopPanel.Y {
		if hits.Tab1Span.Contains(x) {
			a.state.FocusPanel(PanelContainers)
			return
		}
		if hits.Tab2Span.Contains(x) {
			a.state.FocusPanel(PanelImages)
			return
		}
	}

	// 상단 컬럼 헤더 클릭 정렬 토글
	if y == hits.TopHeaderY && hits.Layout.TopPanel.Contains(x, y) {
		a.state.FocusPanel(a.state.TopActiveTab)
		for _, span := range hits.TopHeaderSpans {
			if x >= span.StartX && x < span.EndX {
				tbl := a.state.ActiveTopTable()
				tbl.ToggleSort(span.Key)
				a.state.SetStatus(fmt.Sprintf("정렬: %s (%s)", span.Label, sortDirLabel(tbl.SortAsc)), 2*time.Second)
				return
			}
		}
	}

	// 브릿지 컬럼 헤더 클릭 정렬 토글
	if y == hits.BridgeHeaderY && hits.Layout.BridgeList.Contains(x, y) {
		a.state.FocusPanel(PanelBridges)
		for _, span := range hits.BridgeHeaderSpans {
			if x >= span.StartX && x < span.EndX {
				a.state.Bridges.ToggleSort(span.Key)
				a.state.SetStatus(fmt.Sprintf("브릿지 정렬: %s (%s)", span.Label, sortDirLabel(a.state.Bridges.SortAsc)), 2*time.Second)
				return
			}
		}
	}

	// 패널 내부 행 클릭 선택
	if hits.Layout.TopPanel.Contains(x, y) {
		a.state.FocusPanel(a.state.TopActiveTab)
		if hits.TopRowsH > 0 && y >= hits.TopRowsY && y < hits.TopRowsY+hits.TopRowsH {
			tbl := a.state.ActiveTopTable()
			target := tbl.ScrollY + (y - hits.TopRowsY)
			if target >= 0 && target < a.activeTopCount() {
				tbl.Selected = target
			}
		}
		return
	}
	if hits.Layout.BridgeList.Contains(x, y) {
		a.state.FocusPanel(PanelBridges)
		if hits.BridgeRowsH > 0 && y >= hits.BridgeRowsY && y < hits.BridgeRowsY+hits.BridgeRowsH {
			target := a.state.Bridges.ScrollY + (y - hits.BridgeRowsY)
			if target >= 0 && target < len(a.bridges) {
				if a.state.Bridges.Selected != target {
					a.state.DetailScrollY = 0
				}
				a.state.Bridges.Selected = target
			}
		}
		return
	}
	if hits.Layout.BridgeDetail.Contains(x, y) {
		a.state.FocusPanel(PanelDetail)
	}
}

func (a *App) handleWheel(x, y, delta int) {
	hits := a.state.LastHits
	switch {
	case hits.Layout.TopPanel.Contains(x, y):
		tbl := a.state.ActiveTopTable()
		a.moveTable(tbl, a.activeTopCount(), delta)
	case hits.Layout.BridgeList.Contains(x, y):
		prev := a.state.Bridges.Selected
		a.moveTable(&a.state.Bridges, len(a.bridges), delta)
		if a.state.Bridges.Selected != prev {
			a.state.DetailScrollY = 0
		}
	case hits.Layout.BridgeDetail.Contains(x, y):
		a.state.DetailScrollY += delta
		if a.state.DetailScrollY < 0 {
			a.state.DetailScrollY = 0
		}
	}
}

func (a *App) moveSelection(delta int) {
	switch a.state.ActiveFocus {
	case PanelContainers:
		a.moveTable(&a.state.Containers, len(a.containers), delta)
	case PanelImages:
		a.moveTable(&a.state.Images, len(a.imageRows), delta)
	case PanelBridges:
		prev := a.state.Bridges.Selected
		a.moveTable(&a.state.Bridges, len(a.bridges), delta)
		if a.state.Bridges.Selected != prev {
			a.state.DetailScrollY = 0
		}
	case PanelDetail:
		a.state.DetailScrollY += delta
		if a.state.DetailScrollY < 0 {
			a.state.DetailScrollY = 0
		}
	}
}

func (a *App) jumpSelection(toEnd bool) {
	switch a.state.ActiveFocus {
	case PanelContainers:
		a.jumpTable(&a.state.Containers, len(a.containers), toEnd)
	case PanelImages:
		a.jumpTable(&a.state.Images, len(a.imageRows), toEnd)
	case PanelBridges:
		a.jumpTable(&a.state.Bridges, len(a.bridges), toEnd)
		a.state.DetailScrollY = 0
	case PanelDetail:
		if !toEnd {
			a.state.DetailScrollY = 0
		} else {
			a.state.DetailScrollY += 100
		}
	}
}

func (a *App) moveTable(ts *TableState, count, delta int) {
	if count <= 0 {
		ts.Selected = 0
		return
	}
	next := ts.Selected + delta
	if next < 0 {
		next = 0
	}
	if next >= count {
		next = count - 1
	}
	ts.Selected = next
}

func (a *App) jumpTable(ts *TableState, count int, toEnd bool) {
	if count <= 0 || !toEnd {
		ts.Selected = 0
		return
	}
	ts.Selected = count - 1
}

func (a *App) pageStep() int {
	switch a.state.ActiveFocus {
	case PanelContainers, PanelImages:
		if a.state.LastHits.TopRowsH > 1 {
			return a.state.LastHits.TopRowsH
		}
	case PanelBridges:
		if a.state.LastHits.BridgeRowsH > 1 {
			return a.state.LastHits.BridgeRowsH
		}
	}
	return 8
}

func (a *App) activeTopCount() int {
	if a.state.TopActiveTab == PanelImages {
		return len(a.imageRows)
	}
	return len(a.containers)
}

func (a *App) toggleSelectedImageGroup() bool {
	if !a.state.ImageTreeMode || a.state.Images.Selected < 0 || a.state.Images.Selected >= len(a.imageRows) {
		return false
	}
	row := a.imageRows[a.state.Images.Selected]
	if !row.IsGroupHeader || row.GroupRepo == "" {
		return false
	}
	a.state.CollapsedRepos[row.GroupRepo] = !a.state.CollapsedRepos[row.GroupRepo]
	return true
}

func (a *App) togglePause() {
	next := !a.store.IsPaused()
	a.store.SetPaused(next)
	if next {
		a.state.SetStatus("모니터링을 일시정지했습니다.", 2*time.Second)
	} else {
		a.state.SetStatus("모니터링을 재개했습니다.", 2*time.Second)
	}
}

func (a *App) adjustHScroll(delta int) {
	var tbl *TableState
	switch a.state.ActiveFocus {
	case PanelContainers, PanelImages:
		tbl = a.state.ActiveTopTable()
	case PanelBridges:
		tbl = &a.state.Bridges
	default:
		return
	}
	next := tbl.HOffset + delta
	if next < 0 {
		next = 0
	}
	if next > tbl.MaxHOffset {
		next = tbl.MaxHOffset
	}
	tbl.HOffset = next
}

func (a *App) adjustInterval(delta float64) {
	cur := a.store.Interval().Seconds()
	applied := a.store.SetInterval(math.Round((cur+delta)*10) / 10)
	a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
		g.RefreshIntervalSec = applied
	})
	if err := a.cfgMgr.Save(); err != nil {
		a.state.SetStatus(fmt.Sprintf("갱신 주기 %.1fs 적용 (설정 저장 실패: %v)", applied, err), 3*time.Second)
		return
	}
	a.state.SetStatus(fmt.Sprintf("갱신 주기: %.1fs", applied), 2*time.Second)
}

func (a *App) adjustVerticalRatio(delta float64) {
	var applied float64
	a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
		g.SplitRatioVertical += delta
		applied = g.SplitRatioVertical
	})
	applied = a.cfgMgr.General().SplitRatioVertical
	if err := a.cfgMgr.Save(); err != nil {
		a.state.SetStatus(fmt.Sprintf("상하 비율 %.0f%% (저장 실패: %v)", applied*100, err), 3*time.Second)
		return
	}
	a.state.SetStatus(fmt.Sprintf("상하 분할 비율: %.0f%%", applied*100), 2*time.Second)
}

func (a *App) adjustHorizontalRatio(delta float64) {
	a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
		g.SplitRatioHorizontal += delta
	})
	applied := a.cfgMgr.General().SplitRatioHorizontal
	if err := a.cfgMgr.Save(); err != nil {
		a.state.SetStatus(fmt.Sprintf("좌우 비율 %.0f%% (저장 실패: %v)", applied*100, err), 3*time.Second)
		return
	}
	a.state.SetStatus(fmt.Sprintf("하단 좌우 분할 비율: %.0f%%", applied*100), 2*time.Second)
}

func (a *App) adjustTerminalRatio(delta float64) {
	a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
		g.SplitRatioTerminal += delta
	})
	applied := a.cfgMgr.General().SplitRatioTerminal
	if err := a.cfgMgr.Save(); err != nil {
		a.state.SetStatus(fmt.Sprintf("대시보드 비율 %.0f%% (저장 실패: %v)", applied*100, err), 3*time.Second)
		return
	}
	a.state.SetStatus(fmt.Sprintf("좌우 대시보드 비율: %.0f%%", applied*100), 2*time.Second)
}

func sortDirLabel(asc bool) string {
	if asc {
		return "오름차순"
	}
	return "내림차순"
}
