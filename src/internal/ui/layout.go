// =======================================
// @author : parkjunhong77@gmail.com
// @title : 5패널 반응형 대시보드 레이아웃 엔진 및 Water-filling 컬럼 폭 계산기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"math"
	"sort"

	"github.com/parkjunhong/dockmon/src/internal/config"
)

// 대시보드 렌더링 최소 터미널 크기 상수입니다.
const (
	MinDashboardHeight = 12
	MinDashboardWidth  = 60
)

// PanelRect는 터미널 화면 내 패널 영역의 좌상단 좌표(Y, X) 및 크기(H, W)를 나타냅니다.
type PanelRect struct {
	Y int
	X int
	H int
	W int
}

// Contains는 화면 좌표 (x, y)가 현재 PanelRect 내부에 포함되는지 반환합니다.
func (r PanelRect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// DashboardLayout은 계산된 헤더, 상단 패널, 브릿지 목록/상세, 푸터 및 선택적 내부 터미널 영역입니다.
type DashboardLayout struct {
	Header             PanelRect
	TopPanel           PanelRect
	BridgeList         PanelRect
	BridgeDetail       PanelRect
	Footer             PanelRect
	TooSmall           bool
	TerminalPane       *PanelRect
	TerminalAutoHidden bool
	TerminalEligible   bool
}

// ComputeDashboard는 현재 터미널 크기와 일반 설정(분할 비율·터미널 최소 폭)을 바탕으로
// 4~5패널 반응형 대시보드 레이아웃을 계산합니다.
func ComputeDashboard(height, width int, cfg config.GeneralConfig, terminalOpen bool) DashboardLayout {
	safeW := maxInt(1, width)
	header := PanelRect{Y: 0, X: 0, H: 1, W: safeW}
	footer := PanelRect{Y: maxInt(0, height-1), X: 0, H: 1, W: safeW}

	if height < MinDashboardHeight || width < MinDashboardWidth {
		empty := PanelRect{Y: 1, X: 0, H: maxInt(1, height-2), W: safeW}
		return DashboardLayout{
			Header:       header,
			TopPanel:     empty,
			BridgeList:   empty,
			BridgeDetail: empty,
			Footer:       footer,
			TooSmall:     true,
		}
	}

	bodyH := height - 2
	effMinCols := config.MinTerminalSafeCols
	if cfg.TerminalMinCols > 0 {
		effMinCols = maxInt(config.MinTerminalSafeCols, cfg.TerminalMinCols)
	}
	eligible := width >= effMinCols

	var termRect *PanelRect
	autoHidden := false
	dashW := width

	if terminalOpen && eligible {
		dashW = maxInt(
			MinDashboardWidth,
			minInt(width-30, int(math.Round(float64(width)*cfg.SplitRatioTerminal))),
		)
		termW := width - dashW
		if termW >= 26 {
			tr := PanelRect{Y: 1, X: dashW, H: bodyH, W: termW}
			termRect = &tr
		} else {
			dashW = width
			autoHidden = true
		}
	} else if terminalOpen && !eligible {
		autoHidden = true
	}

	topH := maxInt(5, minInt(bodyH-5, int(math.Round(float64(bodyH)*cfg.SplitRatioVertical))))
	bottomH := bodyH - topH

	leftW := maxInt(32, minInt(dashW-28, int(math.Round(float64(dashW)*cfg.SplitRatioHorizontal))))
	rightW := dashW - leftW

	return DashboardLayout{
		Header:             header,
		TopPanel:           PanelRect{Y: 1, X: 0, H: topH, W: dashW},
		BridgeList:         PanelRect{Y: 1 + topH, X: 0, H: bottomH, W: leftW},
		BridgeDetail:       PanelRect{Y: 1 + topH, X: leftW, H: bottomH, W: rightW},
		Footer:             footer,
		TooSmall:           false,
		TerminalPane:       termRect,
		TerminalAutoHidden: autoHidden,
		TerminalEligible:   eligible,
	}
}

// ComputeColumnWidths는 최소 폭을 우선 보장하고 남은 가용 폭을 MaxWidth 상한을 지키면서
// Water-filling 가중치 알고리즘으로 배분합니다.
func ComputeColumnWidths(columns []config.ColumnSpec, availableWidth, gap int) []int {
	return ComputeColumnWidthsForContent(columns, availableWidth, gap, nil)
}

// ComputeColumnWidthsForContent는 최소 폭을 우선 보장하고 남은 가용 폭을
// 설정된 MaxWidth 상한과 각 컬럼의 실제 최대 표시 폭(contentWidths) 이내로 제한하여
// Water-filling 가중치 알고리즘으로 배분합니다.
// 데이터가 이미 잘리지 않는 컬럼은 더 이상 확장되지 않으며, 남는 여유 폭은
// PORTS/COMMAND 등 콘텐츠가 긴 컬럼에 자동으로 할애됩니다.
func ComputeColumnWidthsForContent(columns []config.ColumnSpec, availableWidth, gap int, contentWidths []int) []int {
	if len(columns) == 0 {
		return nil
	}
	widths := make([]int, len(columns))
	caps := make([]int, len(columns))
	sumMin := 0
	for i, col := range columns {
		w := col.MinWidth
		if w < 4 {
			w = 4
		}
		widths[i] = w
		sumMin += w
		if col.MaxWidth > 0 {
			caps[i] = maxInt(w, col.MaxWidth)
		}
		if i < len(contentWidths) && contentWidths[i] > 0 {
			need := maxInt(w, contentWidths[i])
			if caps[i] == 0 || need < caps[i] {
				caps[i] = need
			}
		}
	}

	totalGaps := gap * (len(columns) - 1)
	extra := availableWidth - (sumMin + totalGaps)
	if extra <= 0 {
		return widths
	}

	for extra > 0 {
		var active []int
		var totalWeight float64
		for i, col := range columns {
			if col.Weight > 0 && (caps[i] == 0 || widths[i] < caps[i]) {
				active = append(active, i)
				totalWeight += col.Weight
			}
		}
		if len(active) == 0 || totalWeight <= 0 {
			break
		}

		gained := 0
		for _, i := range active {
			share := int(float64(extra) * (columns[i].Weight / totalWeight))
			if share <= 0 {
				continue
			}
			if caps[i] > 0 && share > caps[i]-widths[i] {
				share = caps[i] - widths[i]
			}
			if share > 0 {
				widths[i] += share
				gained += share
			}
		}
		extra -= gained
		if extra <= 0 {
			break
		}

		// 정수 절사 잔여분 1칸씩 가중치가 높은 컬럼 순으로 분배
		sort.SliceStable(active, func(a, b int) bool {
			return columns[active[a]].Weight > columns[active[b]].Weight
		})
		remAdded := 0
		for _, i := range active {
			if extra <= 0 {
				break
			}
			if caps[i] > 0 && widths[i] >= caps[i] {
				continue
			}
			widths[i]++
			extra--
			remAdded++
		}
		if gained == 0 && remAdded == 0 {
			break
		}
	}

	return widths
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
