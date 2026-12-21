// =======================================
// @author : parkjunhong77@gmail.com
// @title : 정밀 마우스 호버·경계선 리사이즈·타이틀 드래그 도킹·영역 한정 선택 상태 머신
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package input

import (
	"fmt"
	"io"
	"os"
)

// Rect는 마우스 히트테스트 및 선택 영역 클램핑에 사용하는 순수 좌표 사각형입니다.
type Rect struct {
	Y int
	X int
	H int
	W int
}

// Contains는 화면 좌표 (x, y)가 Rect 내부에 포함되는지 반환합니다.
func (r Rect) Contains(x, y int) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// InnerRect는 1칸 테두리를 제외한 패널 콘텐츠 영역을 반환합니다.
func (r Rect) InnerRect() Rect {
	if r.W <= 2 || r.H <= 2 {
		return Rect{}
	}
	return Rect{
		Y: r.Y + 1,
		X: r.X + 1,
		H: r.H - 2,
		W: r.W - 2,
	}
}

// Clamp는 화면 좌표 (x, y)를 Rect 경계 안쪽으로 엄격히 제한합니다.
func (r Rect) Clamp(x, y int) (int, int) {
	if r.W <= 0 || r.H <= 0 {
		return x, y
	}
	if x < r.X {
		x = r.X
	} else if x >= r.X+r.W {
		x = r.X + r.W - 1
	}
	if y < r.Y {
		y = r.Y
	} else if y >= r.Y+r.H {
		y = r.Y + r.H - 1
	}
	return x, y
}

// Span은 단일 행 상의 수평 클릭 범위 [StartX, EndX)입니다.
type Span struct {
	StartX int
	EndX   int
}

// Contains는 x 좌표가 Span 내부에 포함되는지 반환합니다.
func (s Span) Contains(x int) bool {
	return s.StartX >= 0 && x >= s.StartX && x < s.EndX
}

// TermLeafHit는 [5.x] 내부 터미널 리프의 화면 좌표 및 타이틀/버튼 히트 영역입니다.
type TermLeafHit struct {
	PaneID    int
	Rect      Rect
	TitleSpan Span
	BtnHSpan  Span
	BtnVSpan  Span
}

// TermSplitHit는 [5] 내부 BSP 분할선의 화면 좌표 및 방향 메타데이터입니다.
type TermSplitHit struct {
	SplitID     int
	Orientation string // "H" | "V"
	Rect        Rect
	DividerPos  int
}

// MouseGeometry는 한 프레임의 패널 및 터미널 분할선 배치 정보입니다.
type MouseGeometry struct {
	FooterY         int
	TooSmall        bool
	LogModalOpen    bool
	UnifiedSplit    bool
	MonitorRect     Rect
	MonitorTab1Span Span
	MonitorTab2Span Span
	TopPanel        Rect
	BridgeList      Rect
	BridgeDetail    Rect
	HasTerminal     bool
	TerminalPane    Rect
	TermLeaves      []TermLeafHit
	TermSplits      []TermSplitHit
}

// HoverKind는 마우스 커서가 올라간 상호작용 경계·핸들의 종류입니다.
type HoverKind string

// 지원되는 마우스 호버 대상 상수입니다.
const (
	HoverNone       HoverKind = ""
	HoverTermBtnH   HoverKind = "term_btn_h"
	HoverTermBtnV   HoverKind = "term_btn_v"
	HoverTermTitle  HoverKind = "term_title"
	HoverMonitorTab HoverKind = "monitor_tab"
	HoverTermNode   HoverKind = "term_node"
	HoverTermSplit  HoverKind = "term_split"
	HoverDashV      HoverKind = "dash_v"
	HoverDashH      HoverKind = "dash_h"
)

// HoverTarget은 현재 마우스 호버 판정 결과와 권장 OSC 22 포인터·상태바 안내 문구입니다.
type HoverTarget struct {
	Kind        HoverKind
	ID          int
	Orientation string
	Pointer     string
	Guide       string
}

// DragKind는 진행 중인 좌클릭 드래그 작업의 종류입니다.
type DragKind string

// 지원되는 드래그 작업 상수입니다.
const (
	DragNone        DragKind = ""
	DragDashV       DragKind = "dash_v"
	DragDashH       DragKind = "dash_h"
	DragTermSplit   DragKind = "term_split"
	DragTermNode    DragKind = "term_node"
	DragMoveTerm    DragKind = "move_term"
	DragMoveMonitor DragKind = "move_monitor"
	DragTermSelect  DragKind = "term_select"
	DragPanelSelect DragKind = "panel_select"
)

// SelectionRange는 패널([1]~[5]) 영역 한정 Ctrl+좌클릭 드래그 선택 범위입니다.
type SelectionRange struct {
	Active     bool
	Kind       DragKind // DragPanelSelect | DragTermSelect
	PaneID     int
	PanelLabel string
	InnerRect  Rect
	StartX     int
	StartY     int
	EndX       int
	EndY       int
}

// Normalized는 시작·종료 좌표를 읽기 순서((y1,x1) <= (y2,x2))로 정렬하여 반환합니다.
func (s SelectionRange) Normalized() (x1, y1, x2, y2 int) {
	x1, y1, x2, y2 = s.StartX, s.StartY, s.EndX, s.EndY
	if y1 > y2 || (y1 == y2 && x1 > x2) {
		x1, x2 = x2, x1
		y1, y2 = y2, y1
	}
	return x1, y1, x2, y2
}

// DragState는 현재 진행 중인 드래그(리사이즈, 타이틀 도킹 이동, 영역 한정 선택)의 스냅샷입니다.
type DragState struct {
	Kind         DragKind
	SplitID      int
	Orientation  string
	SrcPaneID    int
	PreviewPane  int
	PreviewZone  string // "center" | "top" | "bottom" | "left" | "right" | ""
	CurX         int
	CurY         int
	ClickX       int
	ClickY       int
	Moved        bool
	Selection    SelectionRange
	RatioPercent int
}

// PointerWriter는 터미널 포인터 커서 모양(OSC 22)을 출력하는 추상화 인터페이스입니다.
type PointerWriter interface {
	SetPointer(shape string)
}

// NopPointerWriter는 테스트 및 비-TTY 환경에서 사용하는 무동작 포인터 작성기입니다.
type NopPointerWriter struct{}

// SetPointer는 아무 작업도 수행하지 않습니다.
func (NopPointerWriter) SetPointer(string) {}

// OSC22PointerWriter는 실제 TTY에 OSC 22 포인터 커서 변경 시퀀스(\x1b]22;<shape>\x07)를 중복 없이 기록합니다.
type OSC22PointerWriter struct {
	w         io.Writer
	lastShape string
}

// NewOSC22PointerWriter는 지정 Writer에 OSC 22 시퀀스를 기록하는 작성기를 반환합니다.
func NewOSC22PointerWriter(w io.Writer) *OSC22PointerWriter {
	return &OSC22PointerWriter{w: w, lastShape: "default"}
}

// NewTTYPointerWriter는 os.Stdout이 문자 디바이스(TTY)일 때만 OSC 22 작성기를 반환하고,
// 파이프/테스트 환경이면 NopPointerWriter를 반환합니다.
func NewTTYPointerWriter() PointerWriter {
	fi, err := os.Stdout.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		return NopPointerWriter{}
	}
	return NewOSC22PointerWriter(os.Stdout)
}

// SetPointer는 이전 커서와 달라진 경우에만 OSC 22 시퀀스를 출력합니다.
func (p *OSC22PointerWriter) SetPointer(shape string) {
	if p == nil || p.w == nil {
		return
	}
	if shape == "" {
		shape = "default"
	}
	if shape == p.lastShape {
		return
	}
	p.lastShape = shape
	if _, err := fmt.Fprintf(p.w, "\x1b]22;%s\x07", shape); err != nil {
		return
	}
}

// DetectHover는 고정된 우선순위에 따라 (x, y) 좌표의 호버/드래그 핸들을 판정합니다.
// 우선순위:
//  1. [5.x] 분할 버튼([─], [│])
//  2. [5.x] 타이틀 바 이동(term_title) — 가로 분할 하단 패인 타이틀 클릭이 분할선(term_node)보다 최우선
//  3. 통합 BSP 모드: 모니터링 패널 [1] CONTAINERS 탭(monitor_tab) 및 [2] IMAGES 탭 클릭 우선 보호
//  4. BSP 분할선(term_node) — 통합 모드에서는 모니터링↔터미널 외곽 분할선 포함
//  5. (비통합 모드) [1~4] <-> [5] 대시보드/터미널 경계선(term_split)
//  6. [1/2] <-> [3/4] 상하 경계선(dash_v)
//  7. [3] <-> [4] 좌우 경계선(dash_h)
func DetectHover(geo MouseGeometry, x, y int) HoverTarget {
	if geo.TooSmall {
		return HoverTarget{Pointer: "default"}
	}

	if geo.HasTerminal {
		multi := len(geo.TermLeaves) > 1 || geo.UnifiedSplit
		// 1) [5.x] 분할 버튼 & 2) 타이틀 바 최우선 판정
		for _, leaf := range geo.TermLeaves {
			if y != leaf.Rect.Y || !leaf.Rect.Contains(x, y) {
				continue
			}
			if leaf.BtnHSpan.Contains(x) {
				return HoverTarget{
					Kind:    HoverTermBtnH,
					ID:      leaf.PaneID,
					Pointer: "pointer",
					Guide:   fmt.Sprintf("[클릭] 터미널 #%d 상/하 가로분할 (F6)", leaf.PaneID),
				}
			}
			if leaf.BtnVSpan.Contains(x) {
				return HoverTarget{
					Kind:    HoverTermBtnV,
					ID:      leaf.PaneID,
					Pointer: "pointer",
					Guide:   fmt.Sprintf("[클릭] 터미널 #%d 좌/우 세로분할 (F7)", leaf.PaneID),
				}
			}
			if leaf.TitleSpan.Contains(x) {
				ptr := "default"
				guide := fmt.Sprintf("[5] 터미널 #%d (클릭하여 포커스)", leaf.PaneID)
				if multi {
					ptr = "grab"
					guide = fmt.Sprintf("[드래그] 터미널 #%d 타이틀을 끌어 위치 교환·도킹 이동", leaf.PaneID)
				}
				return HoverTarget{
					Kind:    HoverTermTitle,
					ID:      leaf.PaneID,
					Pointer: ptr,
					Guide:   guide,
				}
			}
		}

		// 3) 통합 BSP 모드: 모니터링 패널 [1] CONTAINERS 탭 드래그 핸들 및 [2] IMAGES 탭 클릭 보호
		if geo.UnifiedSplit && !geo.LogModalOpen && y == geo.TopPanel.Y {
			if geo.MonitorTab1Span.Contains(x) {
				return HoverTarget{
					Kind:    HoverMonitorTab,
					ID:      -1,
					Pointer: "grab",
					Guide:   "[드래그] [1] CONTAINERS 탭을 끌어 모니터링 패널 위치 이동 · [클릭] 탭 전환",
				}
			}
			if geo.MonitorTab2Span.Contains(x) {
				return HoverTarget{Pointer: "default"}
			}
		}

		// 4) BSP 분할선 (통합 모드에서는 모니터링↔터미널 외곽 분할선 포함)
		allowGlobalSplits := geo.UnifiedSplit && !geo.LogModalOpen
		if allowGlobalSplits || geo.TerminalPane.Contains(x, y) {
			for i := len(geo.TermSplits) - 1; i >= 0; i-- {
				sp := geo.TermSplits[i]
				if sp.DividerPos < 0 || !sp.Rect.Contains(x, y) {
					continue
				}
				if sp.Orientation == "H" && (y == sp.DividerPos-1 || y == sp.DividerPos) {
					return HoverTarget{
						Kind:        HoverTermNode,
						ID:          sp.SplitID,
						Orientation: "H",
						Pointer:     "ns-resize",
						Guide:       "[드래그] 패널 상/하 높이 비율 조절",
					}
				}
				if sp.Orientation == "V" && (x == sp.DividerPos-1 || x == sp.DividerPos) {
					return HoverTarget{
						Kind:        HoverTermNode,
						ID:          sp.SplitID,
						Orientation: "V",
						Pointer:     "ew-resize",
						Guide:       "[드래그] 패널 좌/우 폭 비율 조절",
					}
				}
			}
		}
	}

	// 5) 비통합 모드 전용: 대시보드 <-> [5] 터미널 세로 경계선
	if geo.HasTerminal && !geo.UnifiedSplit && y >= 1 && y < geo.FooterY {
		if x == geo.TerminalPane.X-1 || x == geo.TerminalPane.X {
			return HoverTarget{
				Kind:        HoverTermSplit,
				Orientation: "V",
				Pointer:     "ew-resize",
				Guide:       "[드래그] 대시보드 ↔ 내부 터미널 폭 비율 조절",
			}
		}
	}

	// 6~7) 모니터링 패널 내부 경계선 (좌측 로그/스트림 모달이 덮고 있으면 비활성)
	if !geo.LogModalOpen {
		// 6) 상단 [1/2] <-> 하단 [3/4] 가로 경계선
		if x >= geo.TopPanel.X && x < geo.TopPanel.X+geo.TopPanel.W {
			if y == geo.BridgeList.Y-1 || y == geo.BridgeList.Y {
				return HoverTarget{
					Kind:        HoverDashV,
					Orientation: "H",
					Pointer:     "ns-resize",
					Guide:       "[드래그] 상단([1/2]) ↔ 하단([3/4]) 높이 비율 조절",
				}
			}
		}

		// 7) 하단 [3] <-> [4] 세로 경계선
		if y >= geo.BridgeDetail.Y && y < geo.BridgeDetail.Y+geo.BridgeDetail.H {
			if x == geo.BridgeDetail.X-1 || x == geo.BridgeDetail.X {
				return HoverTarget{
					Kind:        HoverDashH,
					Orientation: "V",
					Pointer:     "ew-resize",
					Guide:       "[드래그] 브릿지 목록([3]) ↔ 상세([4]) 폭 비율 조절",
				}
			}
		}
	}

	return HoverTarget{Pointer: "default"}
}

// SelectionDragStatusNote는 drag_select_action 설정과 100% 일치하는 드래그 중 하단 안내 문구를 반환합니다.
func SelectionDragStatusNote(panelLabel, dragSelectAction string) string {
	suffix := "— 놓으면 선택 메뉴"
	if dragSelectAction == "auto_copy" {
		suffix = "— 놓으면 복사"
	}
	return fmt.Sprintf("[텍스트 선택] %s 영역 드래그 중 %s", panelLabel, suffix)
}
