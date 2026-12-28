// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 메인 이벤트 루프, 모달 라우팅 및 Dirty-flag 렌더러
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/input"
	"github.com/parkjunhong/dockmon/src/internal/network"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
	"github.com/parkjunhong/dockmon/src/internal/ui"
	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

// ErrMissingDependency는 App 초기화에 필수인 Store 또는 ConfigManager가 nil일 때 반환됩니다.
var ErrMissingDependency = errors.New("필수 의존성(Store 또는 ConfigManager)이 누락되었습니다")

// Options는 TUI App 인스턴스 생성 시 전달하는 구성 옵션입니다.
type Options struct {
	Store            *docker.DataStore
	ConfigManager    *config.Manager
	VersionTitle     string
	ShortTitle       string
	Hostname         string
	Screen           tcell.Screen
	ShellCmd         string
	TerminalFactory  terminal.PaneFactory
	PointerWriter    input.PointerWriter
	OSC52Supported   *bool
	BridgePort       int
	BridgeSocketPath string
	CopyFunc         func(ctx context.Context, text string) (clipbridge.CopyResult, error)
}

// App은 tcell 화면 수명주기, DataStore 실시간 구독, 설정 핫리로드, 10종 모달,
// [5] BSP 내부 터미널, 정밀 마우스 UX 및 통합 클립보드 복사를 조율합니다.
type App struct {
	store              *docker.DataStore
	cfgMgr             *config.Manager
	versionTitle       string
	shortTitle         string
	hostname           string
	customScreen       tcell.Screen
	activeScreen       tcell.Screen
	renderer           *ui.Renderer
	state              *State
	terminalWS         *terminal.Workspace
	pointer            input.PointerWriter
	osc52Supported     *bool
	bridgePortOverride int
	bridgeSocketPath   string
	copyFn             func(ctx context.Context, text string) (clipbridge.CopyResult, error)

	runCtx        context.Context
	bgWg          sync.WaitGroup
	notifyCh      chan struct{}
	actionCh      chan actionResultMsg
	quitRequested bool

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
	ptr := opts.PointerWriter
	if ptr == nil {
		if opts.Screen != nil {
			ptr = input.NopPointerWriter{}
		} else {
			ptr = input.NewTTYPointerWriter()
		}
	}
	hostname := strings.TrimSpace(opts.Hostname)
	if hostname == "" {
		if h, err := os.Hostname(); err == nil {
			hostname = strings.TrimSpace(h)
		}
	}
	a := &App{
		store:              opts.Store,
		cfgMgr:             opts.ConfigManager,
		versionTitle:       opts.VersionTitle,
		shortTitle:         opts.ShortTitle,
		hostname:           hostname,
		customScreen:       opts.Screen,
		renderer:           ui.NewRenderer(gen.Theme),
		state:              NewState(),
		pointer:            ptr,
		osc52Supported:     opts.OSC52Supported,
		bridgePortOverride: opts.BridgePort,
		bridgeSocketPath:   opts.BridgeSocketPath,
		copyFn:             opts.CopyFunc,
		notifyCh:           make(chan struct{}, 1),
		actionCh:           make(chan actionResultMsg, 16),
	}
	if opts.TerminalFactory != nil {
		a.terminalWS = terminal.NewWorkspaceWithFactory(opts.TerminalFactory, a.notifyRender)
	} else {
		a.terminalWS = terminal.NewWorkspace(opts.ShellCmd, a.notifyRender)
	}
	a.terminalWS.EnableMonitorLeaf(gen.SplitRatioTerminal)
	return a, nil
}

// Run은 tcell 화면과 DataStore를 초기화하고 ctx 취소 또는 종료 확정까지 메인 이벤트 루프를 실행합니다.
func (a *App) Run(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
	a.runCtx = ctx
	a.quitRequested = false

	screen := a.customScreen
	if screen == nil {
		var err error
		screen, err = tcell.NewScreen()
		if err != nil {
			cancel()
			return fmt.Errorf("터미널 화면 생성 실패: %w", err)
		}
	}
	if err := screen.Init(); err != nil {
		cancel()
		return fmt.Errorf("터미널 화면 초기화 실패: %w", err)
	}

	a.activeScreen = screen
	screen.EnableMouse(tcell.MouseButtonEvents | tcell.MouseMotionEvents | tcell.MouseDragEvents)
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
		a.pointer.SetPointer("default")
		if a.state.Modal.CopyView != nil {
			a.closeCopyView(screen)
		}
		a.state.Modal.CloseAll()
		a.activeScreen = nil
		if a.terminalWS != nil {
			a.terminalWS.CloseAll()
		}
		cancel()
		unsub()
		a.store.Stop()
		// PollEvent 고루틴을 깨우기 위해 Fini 먼저 호출 후 모든 고루틴 종료 대기
		screen.Fini()
		pollWg.Wait()
		a.bgWg.Wait()
	}()

	housekeeping := time.NewTicker(500 * time.Millisecond)
	defer housekeeping.Stop()

	dirty := true
	running := true

	for running && !a.quitRequested {
		if dirty {
			a.renderFrame(screen)
			dirty = false
		}

		select {
		case <-ctx.Done():
			running = false
		case <-subCh:
			dirty = true
		case <-a.notifyCh:
			a.pruneExitedTerminals()
			dirty = true
		case msg := <-a.actionCh:
			a.state.SetStatus(msg.status, 4*time.Second)
			if msg.triggerRefresh {
				a.store.TriggerRefresh()
			}
			dirty = true
		case <-housekeeping.C:
			if a.pruneExitedTerminals() {
				dirty = true
			}
			if reloaded, err := a.cfgMgr.ReloadIfChanged(); err == nil && reloaded {
				gen := a.cfgMgr.General()
				a.renderer.SetTheme(gen.Theme)
				a.store.SetInterval(gen.RefreshIntervalSec)
				a.store.Collector().SetFilters(gen.ShowAllContainers, gen.ShowAllImages)
				dirty = true
			}
			if a.state.ClearExpiredStatus(time.Now()) {
				dirty = true
			}
		case ev := <-evCh:
			batch := make([]tcell.Event, 0, 33)
			batch = append(batch, ev)
			for drained := 0; drained < 32; drained++ {
				select {
				case nextEv := <-evCh:
					batch = append(batch, nextEv)
				default:
					drained = 32
				}
			}
			// 연속 순수 마우스 모션 이벤트 Coalescing(마지막 모션만 적용)
			for i := 0; i < len(batch) && running && !a.quitRequested; i++ {
				curEv := batch[i]
				if isPureMouseMotion(curEv) && i+1 < len(batch) && isPureMouseMotion(batch[i+1]) {
					continue
				}
				keepRunning, changed := a.handleEvent(screen, curEv)
				if changed {
					dirty = true
				}
				if !keepRunning || a.quitRequested {
					running = false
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
		Hostname:         a.hostname,
		Config:           gen,
		Snapshot:         snap,
		EventsLive:       a.store.EventsLive(),
		Paused:           a.store.IsPaused(),
		IntervalSec:      a.store.Interval().Seconds(),
		ActiveFocus:      a.state.ActiveFocus,
		TopActiveTab:     a.state.TopActiveTab,
		ResizeMode:       a.state.ResizeMode,
		StatusNote:       a.state.StatusNote,
		HoverNote:        a.state.Hover.Guide,
		TerminalOpen:     a.state.TerminalOpen && a.terminalWS != nil && a.terminalWS.HasLeaves(),
		Terminal:         a.terminalWS,
		TerminalOpts:     a.buildTerminalRenderOpts(),
		Overlay:          a.buildOverlayState(),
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

	// 활성 모달 오버레이: [5] 우클릭/선택 메뉴를 제외한 모든 모달은 좌측 대시보드 영역(0..TopPanel.W) 경계 엄수
	areaW := res.HitAreas.Layout.TopPanel.W
	if a.state.Modal.Context != nil && a.state.ContextAllowFullScreen {
		fullW, _ := screen.Size()
		areaW = fullW
	}
	a.renderActiveModal(screen, areaW)

	screen.Show()
}

func (a *App) renderActiveModal(screen tcell.Screen, areaW int) {
	th := a.renderer.Theme()
	m := &a.state.Modal
	if m.Stream != nil {
		streamFocused := a.state.ActiveFocus != PanelTerminal && !m.HasBlockingOverTerminal()
		m.Stream.RenderWithFocus(screen, th, areaW, streamFocused, a.isTerminalVisible())
	}
	switch {
	case m.CopyView != nil:
		m.CopyView.Render(screen, th)
	case m.Inspect != nil:
		m.Inspect.Render(screen, th, areaW)
	case m.Confirm != nil:
		m.Confirm.Render(screen, th, areaW)
	case m.Sudo != nil:
		m.Sudo.Render(screen, th, areaW)
	case m.Columns != nil:
		m.Columns.Render(screen, th, areaW)
	case m.Settings != nil:
		m.Settings.Render(screen, th, areaW)
	case m.Bridge != nil:
		m.Bridge.Render(screen, th, areaW)
	case m.Pull != nil:
		m.Pull.Render(screen, th, areaW)
	case m.Load != nil:
		m.Load.Render(screen, th, areaW)
	case m.Context != nil:
		m.Context.Render(screen, th, areaW)
	}
}

func isPureMouseMotion(ev tcell.Event) bool {
	me, ok := ev.(*tcell.EventMouse)
	return ok && me.Buttons() == tcell.ButtonNone
}

func (a *App) handleEvent(screen tcell.Screen, ev tcell.Event) (keepRunning bool, dirty bool) {
	switch e := ev.(type) {
	case *tcell.EventResize:
		screen.Sync()
		return true, true
	case *tcell.EventKey:
		if a.state.Modal.HasBlockingOverTerminal() {
			if input.IsCtrlC(e) {
				a.cancelActiveModal()
				return !a.quitRequested, true
			}
			a.handleModalKey(e)
			return !a.quitRequested, true
		}
		// [5] TERMINAL 포커스 중에는 좌측 로그/스트림 뷰가 열려 있어도 Ctrl+C 포함 모든 키를 [5]로 전달
		if a.isTerminalFocused() {
			return a.handleTerminalKey(screen, e), true
		}
		if a.state.Modal.Stream != nil {
			if input.IsCtrlC(e) {
				a.state.Modal.CloseStream()
				return !a.quitRequested, true
			}
			a.handleStreamModalKey(e)
			return !a.quitRequested, true
		}
		return a.handleKey(screen, e), true
	case *tcell.EventMouse:
		if a.state.Modal.HasBlockingOverTerminal() {
			a.handleModalMouse(e)
			return !a.quitRequested, true
		}
		changed := a.handleMouseEvent(screen, e)
		return true, changed
	default:
		return true, false
	}
}

// cancelActiveModal은 모달 활성 상태에서 Ctrl+C가 눌렸을 때 앱을 종료하지 않고
// Esc와 동일하게 최상위 모달(CopyBufferView 마우스 복원 및 선택 상태 포함)만 안전하게 닫습니다.
func (a *App) cancelActiveModal() {
	if a.state.Modal.CopyView != nil {
		a.closeCopyView(a.activeScreen)
		return
	}
	if a.state.Modal.HasBlockingOverTerminal() {
		if a.state.Modal.Load != nil {
			a.state.LastImageLoadDir = a.state.Modal.Load.CurrentDir()
		}
		a.state.Modal.CloseOverlaysKeepStream()
		a.state.PendingSelection = nil
		a.state.ContextAllowFullScreen = false
		return
	}
	a.state.Modal.CloseStream()
}

// handleStreamModalKey는 좌측 로그/스트림 뷰에 포커스가 있을 때 키 입력을 처리합니다.
// 5/F4 키로 로그 뷰를 유지한 채 우측 [5] TERMINAL과 병행 전환할 수 있습니다.
func (a *App) handleStreamModalKey(ev *tcell.EventKey) {
	sm := a.state.Modal.Stream
	if sm == nil || ev == nil {
		return
	}
	switch ev.Key() {
	case tcell.KeyF4:
		a.toggleTerminalPane()
		return
	case tcell.KeyF9:
		a.openCopyViewForFocusedPanel()
		return
	case tcell.KeyRune:
		if ev.Rune() == '5' && a.isTerminalVisible() {
			a.state.FocusPanel(PanelTerminal)
			a.state.SetStatus("내부 터미널 포커스 전환 (로그 창 유지 · Ctrl+]로 로그 복귀)", 3*time.Second)
			return
		}
	}
	title := sm.Title()
	keep, wantCopy := sm.HandleKey(ev)
	if wantCopy {
		a.copyText(title, sm.PlainText())
		return
	}
	if !keep {
		a.state.Modal.CloseStream()
	}
}

func (a *App) handleModalKey(ev *tcell.EventKey) {
	m := &a.state.Modal
	switch {
	case m.CopyView != nil:
		if !m.CopyView.HandleKey(ev) {
			a.closeCopyView(a.activeScreen)
		}
	case m.Inspect != nil:
		title := m.Inspect.Title
		keep, wantCopy := m.Inspect.HandleKey(ev)
		if wantCopy {
			txt := m.Inspect.PlainText()
			a.copyText(title, txt)
			return
		}
		if !keep {
			m.CloseOverlaysKeepStream()
		}
	case m.Confirm != nil:
		cb := m.Confirm.OnConfirm
		keep, confirmed := m.Confirm.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			if confirmed && cb != nil {
				cb()
			}
		}
	case m.Sudo != nil:
		cb := m.Sudo.OnSubmit
		keep, pw := m.Sudo.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			if len(pw) > 0 && cb != nil {
				cb(pw)
			}
		}
	case m.Columns != nil:
		tblName := m.Columns.TableName
		keep, saved := m.Columns.HandleKey(ev, config.DefaultColumns(tblName))
		if !keep {
			cols := m.Columns.Columns
			m.CloseOverlaysKeepStream()
			if saved {
				a.cfgMgr.SetColumns(tblName, cols)
				if err := a.cfgMgr.Save(); err != nil {
					a.state.SetStatus(fmt.Sprintf("컬럼 설정 저장 실패: %v", err), 4*time.Second)
				} else {
					a.state.SetStatus(fmt.Sprintf("%s 컬럼 구성을 저장했습니다.", tblName), 2*time.Second)
				}
			}
		}
	case m.Settings != nil:
		keep, saved := m.Settings.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			if saved != nil {
				a.cfgMgr.SetGeneral(*saved)
				applied := a.cfgMgr.General()
				a.renderer.SetTheme(applied.Theme)
				a.store.SetInterval(applied.RefreshIntervalSec)
				a.store.Collector().SetFilters(applied.ShowAllContainers, applied.ShowAllImages)
				if err := a.cfgMgr.Save(); err != nil {
					a.state.SetStatus(fmt.Sprintf("설정 저장 실패: %v", err), 4*time.Second)
				} else {
					a.state.SetStatus(fmt.Sprintf("일반 설정을 저장했습니다 (테마: %s).", applied.Theme), 3*time.Second)
				}
				a.store.TriggerRefresh()
			}
		}
	case m.Bridge != nil:
		isEdit := m.Bridge.IsEdit
		excludeID := m.Bridge.ExcludeNetID
		keep, form := m.Bridge.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			if form != nil {
				a.handleBridgeFormSubmitted(isEdit, excludeID, *form)
			}
		}
	case m.Pull != nil:
		keep, res := m.Pull.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			if res != nil {
				a.handleImagePullSubmitted(*res)
			}
		}
	case m.Load != nil:
		keep, res := m.Load.HandleKey(ev)
		if !keep {
			a.state.LastImageLoadDir = m.Load.CurrentDir()
			m.CloseOverlaysKeepStream()
			if res != nil {
				a.handleImageLoadSubmitted(*res)
			}
		}
	case m.Context != nil:
		keep, act := m.Context.HandleKey(ev)
		if !keep {
			m.CloseOverlaysKeepStream()
			a.state.PendingSelection = nil
			a.state.ContextAllowFullScreen = false
			if act != nil {
				act()
			}
		}
	}
}

func (a *App) handleModalMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	btn := ev.Buttons()
	scrollStep := a.cfgMgr.General().MouseScrollLines
	m := &a.state.Modal

	if btn&tcell.WheelUp != 0 {
		switch {
		case m.Inspect != nil:
			m.Inspect.HandleWheel(-scrollStep)
		case m.Columns != nil:
			m.Columns.HandleWheel(x, -1)
		case m.Settings != nil:
			m.Settings.HandleWheel(-1)
		case m.Load != nil:
			m.Load.HandleWheel(-scrollStep)
		case m.Context != nil:
			m.Context.HandleWheel(-1)
		}
		return
	}
	if btn&tcell.WheelDown != 0 {
		switch {
		case m.Inspect != nil:
			m.Inspect.HandleWheel(scrollStep)
		case m.Columns != nil:
			m.Columns.HandleWheel(x, 1)
		case m.Settings != nil:
			m.Settings.HandleWheel(1)
		case m.Load != nil:
			m.Load.HandleWheel(scrollStep)
		case m.Context != nil:
			m.Context.HandleWheel(1)
		}
		return
	}

	if btn&tcell.ButtonSecondary != 0 {
		if m.Columns != nil {
			m.Columns.HandleRightClick(x, y)
		}
		return
	}

	if btn&tcell.Button1 == 0 {
		return
	}

	switch {
	case m.Confirm != nil:
		cb := m.Confirm.OnConfirm
		keep, confirmed := m.Confirm.HandleClick(x, y)
		if !keep {
			m.CloseOverlaysKeepStream()
			if confirmed && cb != nil {
				cb()
			}
		}
	case m.Columns != nil:
		m.Columns.HandleClick(x, y)
	case m.Settings != nil:
		m.Settings.HandleClick(x, y)
	case m.Bridge != nil:
		m.Bridge.HandleClick(x, y)
	case m.Pull != nil:
		m.Pull.HandleClick(x, y)
	case m.Load != nil:
		keep, res := m.Load.HandleClick(x, y)
		if !keep {
			a.state.LastImageLoadDir = m.Load.CurrentDir()
			m.CloseOverlaysKeepStream()
			if res != nil {
				a.handleImageLoadSubmitted(*res)
			}
		}
	case m.Context != nil:
		keep, act := m.Context.HandleClick(x, y)
		if !keep {
			m.CloseOverlaysKeepStream()
			a.state.PendingSelection = nil
			a.state.ContextAllowFullScreen = false
			if act != nil {
				act()
			}
		}
	}
}

func (a *App) handleKey(screen tcell.Screen, ev *tcell.EventKey) bool {
	res := input.TranslateKey(ev)
	if res.Hint != "" {
		a.state.SetStatus(res.Hint, 3*time.Second)
		return true
	}

	if a.state.ResizeMode {
		switch res.Action {
		case input.ActionCancel, input.ActionInterrupt, input.ActionInspect, input.ActionToggleResizeMode:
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
	case input.ActionInterrupt:
		// 습관적 Ctrl+C 입력으로 대시보드가 즉시 종료되지 않도록 종료 확인 모달을 표시합니다.
		a.openQuitModal()
	case input.ActionQuit:
		a.openQuitModal()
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
	case input.ActionFocusPanel5:
		if a.isTerminalVisible() {
			a.state.FocusPanel(PanelTerminal)
		} else {
			a.toggleTerminalPane()
		}
	case input.ActionToggleTerminal:
		a.toggleTerminalPane()
	case input.ActionSplitTermH:
		a.splitTerminal(terminal.OrientationH)
	case input.ActionSplitTermV:
		a.splitTerminal(terminal.OrientationV)
	case input.ActionCycleTerm:
		a.cycleTerminalFocus()
	case input.ActionTermNavUp:
		a.moveTerminalFocus("up")
	case input.ActionTermNavDown:
		a.moveTerminalFocus("down")
	case input.ActionTermNavLeft:
		a.moveTerminalFocus("left")
	case input.ActionTermNavRight:
		a.moveTerminalFocus("right")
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
		screen.Sync()
		a.store.TriggerRefresh()
		a.state.SetStatus("Docker 상태를 즉시 새로고침합니다.", 2*time.Second)
	case input.ActionInspect:
		a.openInspectSelected()
	case input.ActionColumnConfig:
		a.openColumnConfigModal()
	case input.ActionGeneralSettings:
		a.openGeneralSettingsModal()
	case input.ActionStart:
		if a.state.ActiveFocus == PanelContainers {
			a.handleContainerAction("start")
		}
	case input.ActionRestart:
		if a.state.ActiveFocus == PanelContainers {
			a.handleContainerAction("restart")
		} else {
			a.store.TriggerRefresh()
			a.state.SetStatus("Docker 상태를 즉시 새로고침합니다.", 2*time.Second)
		}
	case input.ActionStop:
		if a.state.ActiveFocus == PanelContainers {
			a.handleContainerAction("stop")
		}
	case input.ActionLogs:
		if a.state.ActiveFocus == PanelContainers {
			a.openContainerLogs()
		} else if a.state.ActiveFocus == PanelImages {
			a.openImageLoadModal()
		}
	case input.ActionDeleteOrDown:
		switch a.state.ActiveFocus {
		case PanelContainers:
			a.handleContainerAction("down")
		case PanelImages:
			a.handleImageDelete()
		case PanelBridges:
			a.handleBridgeDelete()
		}
	case input.ActionPull:
		if a.state.ActiveFocus == PanelImages {
			a.openImagePullModal()
		} else {
			a.togglePause()
		}
	case input.ActionNew:
		if a.state.ActiveFocus == PanelBridges {
			a.openBridgeCreateModal()
		}
	case input.ActionEdit:
		if a.state.ActiveFocus == PanelBridges {
			a.openBridgeEditModal()
		}
	case input.ActionCopy:
		a.copyFocusedPanel()
	case input.ActionCopyView:
		a.openCopyViewForFocusedPanel()
	}
	return true
}

func (a *App) handleNormalLeftClick(x, y int) {
	hits := a.state.LastHits

	// 좌측 로그/스트림 뷰 오픈 중: 터미널 리프 클릭 시 터미널 포커스 전환, 모니터링 영역 클릭 시 로그 뷰 포커스 복귀
	if a.state.Modal.Stream != nil {
		if a.isTerminalVisible() && a.terminalWS.FindLeafAt(x, y) != nil {
			a.state.FocusPanel(PanelTerminal)
			if leaf := a.terminalWS.FindLeafAt(x, y); leaf != nil {
				a.terminalWS.SetActive(leaf.PaneID)
			}
		} else if a.state.ActiveFocus == PanelTerminal {
			a.state.FocusPanel(a.state.TopActiveTab)
		}
		return
	}

	// 헤더 타이틀 / Issues 클릭
	if y == hits.Layout.Header.Y {
		if hits.IssuesSpan.Contains(x) {
			a.openIssuesModal()
			return
		}
		if hits.TitleSpan.Contains(x) {
			a.openHelpModal()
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

	// [5] TERMINAL 리프 클릭 -> 해당 리프 포커스 전환
	if a.isTerminalVisible() {
		if leaf := a.terminalWS.FindLeafAt(x, y); leaf != nil {
			a.state.FocusPanel(PanelTerminal)
			a.terminalWS.SetActive(leaf.PaneID)
			return
		}
	}

	a.selectPanelAndRowAt(x, y)
}

func (a *App) selectPanelAndRowAt(x, y int) {
	hits := a.state.LastHits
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
	if a.state.Modal.Stream != nil {
		if a.isTerminalVisible() {
			if leaf := a.terminalWS.FindLeafAt(x, y); leaf != nil {
				leaf.Pane.Emulator().ScrollView(delta)
				return
			}
		}
		a.state.Modal.Stream.HandleWheel(delta)
		return
	}
	if a.isTerminalVisible() {
		if leaf := a.terminalWS.FindLeafAt(x, y); leaf != nil {
			leaf.Pane.Emulator().ScrollView(delta)
			return
		}
	}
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
	a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
		g.SplitRatioVertical += delta
	})
	applied := a.cfgMgr.General().SplitRatioVertical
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
	if a.isUnifiedSplitActive() {
		if sp, isFirst := a.terminalWS.FindParentSplit(terminal.MonitorPaneID); sp != nil && sp.Orientation == terminal.OrientationV {
			next := sp.Ratio + delta
			if !isFirst {
				next = sp.Ratio - delta
			}
			if next < 0.20 {
				next = 0.20
			} else if next > 0.80 {
				next = 0.80
			}
			sp.Ratio = math.Round(next*100) / 100
			a.cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
				if isFirst {
					g.SplitRatioTerminal = sp.Ratio
				} else {
					g.SplitRatioTerminal = math.Round((1.0-sp.Ratio)*100) / 100
				}
			})
			applied := sp.Ratio
			if !isFirst {
				applied = 1.0 - sp.Ratio
			}
			if err := a.cfgMgr.Save(); err != nil {
				a.state.SetStatus(fmt.Sprintf("모니터링 폭 비율 %.0f%% (저장 실패: %v)", applied*100, err), 3*time.Second)
				return
			}
			a.state.SetStatus(fmt.Sprintf("모니터링/터미널 좌우 비율: %.0f%%", applied*100), 2*time.Second)
			return
		}
	}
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
