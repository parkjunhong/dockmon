// =======================================
// @author : parkjunhong77@gmail.com
// @title : 대시보드 통합 렌더러(헤더·푸터·히트테스트 영역·최소 화면 안내)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"fmt"
	"net"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
	"github.com/parkjunhong/dockmon/src/internal/terminal"
)

// Span은 단일 행 내부의 수평 히트테스트 구간 [StartX, EndX)을 나타냅니다.
type Span struct {
	StartX int
	EndX   int
}

// Contains는 x 좌표가 Span 범위 [StartX, EndX) 안에 포함되는지 반환합니다.
func (s Span) Contains(x int) bool {
	return s.StartX >= 0 && x >= s.StartX && x < s.EndX
}

// HeaderColSpan은 클릭 정렬 대상 컬럼 헤더의 화면 수평 구간과 메타데이터를 담습니다.
type HeaderColSpan struct {
	StartX int
	EndX   int
	Key    string
	Label  string
}

// HitAreas는 렌더링 직후 마우스 클릭·휠 라우팅에 사용되는 화면 좌표 맵입니다.
type HitAreas struct {
	Layout            DashboardLayout
	TitleSpan         Span
	IssuesSpan        Span
	Tab1Span          Span
	Tab2Span          Span
	TopHeaderY        int
	TopHeaderSpans    []HeaderColSpan
	TopRowsY          int
	TopRowsH          int
	BridgeHeaderY     int
	BridgeHeaderSpans []HeaderColSpan
	BridgeRowsY       int
	BridgeRowsH       int
}

// RenderState는 Renderer가 한 프레임을 순수하게 그리기 위해 필요한 불변 입력 상태입니다.
type RenderState struct {
	VersionTitle     string
	ShortTitle       string
	Hostname         string
	Config           config.GeneralConfig
	Snapshot         docker.MonitorSnapshot
	EventsLive       bool
	Paused           bool
	IntervalSec      float64
	ActiveFocus      string // "containers" | "images" | "bridges" | "detail" | "terminal"
	TopActiveTab     string // "containers" | "images"
	ResizeMode       bool
	StatusNote       string
	HoverNote        string
	TerminalOpen     bool
	Terminal         *terminal.Workspace
	TerminalOpts     TerminalRenderOpts
	Overlay          OverlayState
	ContainerColumns []config.ColumnSpec
	ImageColumns     []config.ColumnSpec
	BridgeColumns    []config.ColumnSpec
	Containers       []docker.ContainerRecord
	ImageRows        []ImageDisplayRow
	Bridges          []network.BridgeNetworkRecord
	TopSelected      int
	TopScrollY       int
	TopHOffset       int
	TopSortKey       string
	TopSortAsc       bool
	BridgeSelected   int
	BridgeScrollY    int
	BridgeHOffset    int
	BridgeSortKey    string
	BridgeSortAsc    bool
	DetailScrollY    int
}

// RenderResult는 렌더링 완료 후 스크롤 보정값과 마우스 히트테스트 좌표 영역을 반환합니다.
type RenderResult struct {
	HitAreas         HitAreas
	TopScrollY       int
	TopMaxHOffset    int
	BridgeScrollY    int
	BridgeMaxHOffset int
	DetailScrollY    int
}

// Renderer는 tcell.Screen에 4패널 대시보드와 헤더/푸터를 렌더링하는 순수 뷰 계층입니다.
// 상태 변경(Docker 실행·파일 저장)을 직접 수행하지 않습니다.
type Renderer struct {
	theme Theme
}

// NewRenderer는 지정한 테마 이름(예: "tokyo-night")으로 Renderer를 생성합니다.
func NewRenderer(themeName string) *Renderer {
	return &Renderer{
		theme: ResolveTheme(themeName),
	}
}

// SetTheme는 런타임에 활성 테마 프리셋을 전환합니다.
func (r *Renderer) SetTheme(themeName string) {
	if r.theme.Name != themeName {
		r.theme = ResolveTheme(themeName)
	}
}

// Theme는 현재 적용 중인 Theme를 반환합니다.
func (r *Renderer) Theme() Theme {
	return r.theme
}

// Render는 screen에 전체 대시보드 프레임을 그리고 보정된 스크롤·히트테스트 영역을 반환합니다.
func (r *Renderer) Render(screen tcell.Screen, rs RenderState) RenderResult {
	w, h := screen.Size()
	layout := ComputeDashboardWithWorkspace(h, w, rs.Config, rs.TerminalOpen, rs.Terminal)

	hits := HitAreas{
		Layout:        layout,
		TitleSpan:     Span{StartX: -1, EndX: -1},
		IssuesSpan:    Span{StartX: -1, EndX: -1},
		Tab1Span:      Span{StartX: -1, EndX: -1},
		Tab2Span:      Span{StartX: -1, EndX: -1},
		TopHeaderY:    -1,
		BridgeHeaderY: -1,
	}

	r.renderHeader(screen, layout.Header, rs, &hits)
	if layout.TooSmall {
		r.renderTooSmall(screen, layout.TopPanel, w, h)
		r.renderFooter(screen, layout.Footer, rs, layout)
		return RenderResult{HitAreas: hits}
	}

	topScroll, topMaxH := r.renderTopPanel(screen, layout.TopPanel, rs, &hits)
	brScroll, brMaxH := r.renderBridgeList(screen, layout.BridgeList, rs, &hits)

	var selectedBridge *network.BridgeNetworkRecord
	if rs.BridgeSelected >= 0 && rs.BridgeSelected < len(rs.Bridges) {
		b := rs.Bridges[rs.BridgeSelected]
		selectedBridge = &b
	}
	detailScroll := r.renderBridgeDetail(
		screen,
		layout.BridgeDetail,
		selectedBridge,
		rs.ActiveFocus == "detail",
		rs.DetailScrollY,
	)

	if layout.TerminalPane != nil && rs.Terminal != nil {
		termOpts := rs.TerminalOpts
		if rs.Terminal.IsMonitorEnabled() && rs.Terminal.HasLeaves() {
			termOpts.SkipLayout = true
			termOpts.AllowSingleDrag = true
		}
		RenderTerminalWorkspace(screen, *layout.TerminalPane, r.theme, rs.Terminal, termOpts)
	}

	// 터미널 -> 모니터링 패널 드래그 도킹 반투명 프리뷰 오버레이
	if rs.TerminalOpts.DropPreviewPaneID == terminal.MonitorPaneID && rs.TerminalOpts.DropPreviewZone != terminal.ZoneNone {
		renderDropPreviewOverlay(screen, layout.MonitorRect, r.theme, rs.TerminalOpts.DropPreviewZone)
	}

	if rs.Overlay.PanelSelection != nil {
		RenderPanelSelectionOverlay(screen, *rs.Overlay.PanelSelection)
	}
	RenderResizeOverlays(screen, layout, rs.Terminal, r.theme, rs.Overlay)

	r.renderFooter(screen, layout.Footer, rs, layout)

	return RenderResult{
		HitAreas:         hits,
		TopScrollY:       topScroll,
		TopMaxHOffset:    topMaxH,
		BridgeScrollY:    brScroll,
		BridgeMaxHOffset: brMaxH,
		DetailScrollY:    detailScroll,
	}
}

// FormatShortHostname은 상단 헤더 표기를 위해 호스트명을 정제하고 FQDN인 경우 짧은 호스트명만 추출합니다.
func FormatShortHostname(raw string) string {
	clean := SanitizeText(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	if net.ParseIP(clean) != nil {
		return clean
	}
	if dot := strings.IndexByte(clean, '.'); dot > 0 {
		return clean[:dot]
	}
	return clean
}

func (r *Renderer) renderHeader(screen tcell.Screen, rect PanelRect, rs RenderState, hits *HitAreas) {
	runState := "RUN"
	if rs.Paused {
		runState = "PAUSED"
	}
	eventsState := "POLL"
	if rs.EventsLive {
		eventsState = "LIVE"
	}
	rkSuffix := ""
	if rs.Snapshot.IsRootless && rs.Snapshot.RootlesskitPID != nil && *rs.Snapshot.RootlesskitPID > 0 {
		rkSuffix = fmt.Sprintf(" (rk:%d)", *rs.Snapshot.RootlesskitPID)
	}

	fullTitle := rs.VersionTitle
	if fullTitle == "" {
		fullTitle = config.AppName
	}
	shortTitle := rs.ShortTitle
	if shortTitle == "" {
		shortTitle = fullTitle
	}

	shortHost := FormatShortHostname(rs.Hostname)
	hostToken := ""
	hostSeg := ""
	if shortHost != "" {
		hostToken = "@" + shortHost
		hostSeg = " | " + hostToken
	}

	rightTS := SanitizeText(rs.Snapshot.Timestamp) + " "
	issuesLbl := " Issues "
	issuesPrefix := issuesLbl + " | "

	modeLabel := rs.Snapshot.ModeLabel
	if modeLabel == "" {
		modeLabel = "Rootful"
	}
	rest := fmt.Sprintf(" | Mode: %s%s | Events: %s | Refresh: %.1fs [%s]",
		SanitizeText(modeLabel), rkSuffix, eventsState, rs.IntervalSec, runState)

	// 폭이 충분할 때만 전체 버전 메타를 사용하고, 부족하면 ShortTitle로 우선 축약해 @hostname과 Issues를 보존합니다.
	titleStr := shortTitle
	if DisplayWidth(" "+fullTitle+hostSeg+rest)+1+DisplayWidth(issuesPrefix)+DisplayWidth(rightTS) <= rect.W {
		titleStr = fullTitle
	}

	leftPrefix := " " + titleStr
	left := leftPrefix + hostSeg + rest
	if rs.Snapshot.Error != "" {
		errTag := " | ERR: " + SanitizeText(rs.Snapshot.Error)
		left = TruncateDisplay(left+errTag, maxInt(10, rect.W-DisplayWidth(rightTS)-1), "…")
	}

	showIssues := DisplayWidth(left)+1+DisplayWidth(issuesPrefix)+DisplayWidth(rightTS) <= rect.W
	right := rightTS
	if showIssues {
		right = issuesPrefix + rightTS
	}
	gap := maxInt(1, rect.W-DisplayWidth(left)-DisplayWidth(right))
	line := left + strings.Repeat(" ", gap) + right

	hdrStyle := r.theme.Header
	hostStyle := r.theme.HeaderHost
	if !rs.Snapshot.DockerOK {
		hdrStyle = r.theme.HeaderErr
		hostStyle = r.theme.HeaderHostErr
	}
	DrawString(screen, rect.X, rect.Y, PadDisplay(line, rect.W), hdrStyle)
	DrawString(screen, rect.X+1, rect.Y, titleStr, hdrStyle.Underline(true))
	hits.TitleSpan = Span{StartX: rect.X + 1, EndX: rect.X + 1 + DisplayWidth(titleStr)}

	if hostToken != "" {
		hostX := rect.X + DisplayWidth(leftPrefix) + DisplayWidth(" | ")
		availHostW := maxInt(0, rect.X+minInt(rect.W, DisplayWidth(left))-hostX)
		if availHostW > 0 {
			DrawString(screen, hostX, rect.Y, TruncateDisplay(hostToken, availHostW, "…"), hostStyle)
		}
	}

	if showIssues {
		issuesX := rect.X + DisplayWidth(left) + gap
		issuesStyle := r.theme.HeaderIssues
		if !rs.Snapshot.DockerOK {
			issuesStyle = r.theme.HeaderIssuesErr
		}
		DrawString(screen, issuesX, rect.Y, issuesLbl, issuesStyle.Underline(true))
		hits.IssuesSpan = Span{StartX: issuesX, EndX: issuesX + DisplayWidth(issuesLbl)}
	}
}

func (r *Renderer) renderFooter(screen tcell.Screen, rect PanelRect, rs RenderState, layout DashboardLayout) {
	var text string
	switch {
	case rs.ResizeMode:
		text = " [RESIZE MODE] [↑/↓] Height  [←/→] Width / Panel [1↔2]  [Enter/Esc/w] Done"
		if rs.StatusNote != "" {
			text += " | " + SanitizeText(rs.StatusNote)
		}
	case rs.StatusNote != "":
		text = " " + SanitizeText(rs.StatusNote)
	case rs.HoverNote != "":
		text = " " + SanitizeText(rs.HoverNote)
	case rs.ActiveFocus == "terminal" && layout.TerminalPane != nil:
		text = " [TERMINAL] [Ctrl+]] Dashboard  [F6] Split-H  [F7] Split-V  [F8] Cycle  [Shift+Alt+Arrows] Move  [F4] Hide"
	default:
		termHint := ""
		if layout.TerminalAutoHidden {
			termHint = "  [F4] Term(숨김:세션유지)"
		} else if rs.TerminalOpen {
			termHint = "  [5/F4] Term"
		} else if layout.TerminalEligible {
			termHint = "  [F4] Term"
		}
		selHint := ""
		if rect.W >= 150 {
			selHint = " [F9] Sel"
		}
		text = fmt.Sprintf(
			" [Tab|1-4] Panel [Enter] Inspect [y] Copy [F2/c] Cols [F3/o] Set%s%s [q] Quit",
			termHint, selHint,
		)
	}

	usableW := maxInt(0, rect.W)
	capTxt := "◀"
	prefixTxt := " ✦ "
	suffixTxt := " "
	capW := DisplayWidth(capTxt)
	prefixW := DisplayWidth(prefixTxt)
	suffixW := DisplayWidth(suffixTxt)
	fullBody := prefixTxt + config.AuthorEmail + suffixTxt
	fullBadgeW := capW + DisplayWidth(fullBody)
	minBadgeW := capW + prefixW + 3 + suffixW // 최소: "◀ ✦ p.. "

	leftNeedW := DisplayWidth(text) + 1
	remainW := usableW - leftNeedW

	if remainW >= minBadgeW {
		badgeBody := fullBody
		if remainW < fullBadgeW {
			emailMaxW := remainW - capW - prefixW - suffixW
			shortEmail := TruncateDisplay(config.AuthorEmail, emailMaxW, "..")
			badgeBody = prefixTxt + shortEmail + suffixTxt
		}
		badgeW := capW + DisplayWidth(badgeBody)
		leftW := maxInt(0, usableW-badgeW)
		DrawString(screen, rect.X, rect.Y, PadDisplay(text, leftW), r.theme.Footer)
		badgeX := rect.X + leftW
		DrawString(screen, badgeX, rect.Y, capTxt, r.theme.FooterAuthorCap)
		DrawString(screen, badgeX+capW, rect.Y, badgeBody, r.theme.FooterAuthor)
		return
	}

	DrawString(screen, rect.X, rect.Y, PadDisplay(text, rect.W), r.theme.Footer)
}

func (r *Renderer) renderTooSmall(screen tcell.Screen, rect PanelRect, w, h int) {
	FillRect(screen, rect, r.theme.Base)
	msg := fmt.Sprintf(
		"터미널 크기가 너무 작습니다 (%dx%d). 최소 %dx%d 이상으로 키워 주세요.",
		w, h, MinDashboardWidth, MinDashboardHeight,
	)
	y := rect.Y + rect.H/2
	DrawString(screen, rect.X+2, y, TruncateDisplay(msg, maxInt(1, rect.W-4), "…"), r.theme.StatusWarn)
}
