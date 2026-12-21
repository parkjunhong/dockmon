// =======================================
// @author : parkjunhong77@gmail.com
// @title : 대시보드 4패널([1] CONTAINERS, [2] IMAGES, [3] BRIDGES, [4] DETAIL) 렌더러
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

type actionSegment struct {
	text  string
	style tcell.Style
}

func (r *Renderer) renderTopPanel(screen tcell.Screen, rect PanelRect, rs RenderState, hits *HitAreas) (int, int) {
	focused := rs.ActiveFocus == "containers" || rs.ActiveFocus == "images"
	activeTab := rs.TopActiveTab
	if activeTab != "images" {
		activeTab = "containers"
	}

	borderStyle := r.theme.Border
	if rs.Overlay.DragKind == "move_monitor" {
		borderStyle = r.theme.BorderHover
	} else if focused {
		borderStyle = r.theme.BorderFocus
	}
	FillRect(screen, rect, r.theme.Base)
	DrawBox(screen, rect, borderStyle, "", r.theme.Base)

	t1Style := r.theme.TabInactive
	t2Style := r.theme.TabInactive
	if focused {
		if activeTab == "containers" {
			t1Style = r.theme.TabActive
		} else {
			t2Style = r.theme.TabActive
		}
	} else {
		if activeTab == "containers" {
			t1Style = r.theme.TabUnfocusedActive
		} else {
			t2Style = r.theme.TabUnfocusedActive
		}
	}
	if rs.Overlay.DragKind == "move_monitor" || rs.Overlay.HoverKind == "monitor_tab" {
		t1Style = r.theme.BorderHover
	}

	t1Text := fmt.Sprintf(" [1] CONTAINERS (%d) ", len(rs.Snapshot.Containers))
	if rs.Overlay.DragKind == "move_monitor" {
		t1Text = fmt.Sprintf(" [1] CONTAINERS (%d) [이동 중] ", len(rs.Snapshot.Containers))
	}
	t2Text := fmt.Sprintf(" [2] IMAGES (%d) ", len(rs.Snapshot.Images))
	xCursor := rect.X + 2
	DrawString(screen, xCursor, rect.Y, t1Text, t1Style)
	hits.Tab1Span = Span{StartX: xCursor, EndX: xCursor + DisplayWidth(t1Text)}
	xCursor += DisplayWidth(t1Text) + 1
	DrawString(screen, xCursor, rect.Y, t2Text, t2Style)
	hits.Tab2Span = Span{StartX: xCursor, EndX: xCursor + DisplayWidth(t2Text)}

	hint := "(←/→: View | Header Click: Sort | F2/c: Cols)"
	hintW := DisplayWidth(hint)
	if rect.W-hintW-3 > xCursor+DisplayWidth(t2Text)+2 {
		DrawString(screen, rect.X+rect.W-hintW-2, rect.Y, hint, r.theme.Dim)
	}

	innerW := maxInt(1, rect.W-2)
	innerH := maxInt(1, rect.H-2)
	if innerH < 2 {
		hits.TopRowsY = rect.Y + 2
		hits.TopRowsH = 0
		return rs.TopScrollY, 0
	}

	hasActionBar := innerH >= 3
	rowsAreaH := maxInt(1, innerH-1-boolToInt(hasActionBar))
	hits.TopRowsY = rect.Y + 2
	hits.TopRowsH = rowsAreaH

	columns := rs.ContainerColumns
	if activeTab == "images" {
		columns = rs.ImageColumns
	}
	hdrLabels := make([]string, len(columns))
	for i, col := range columns {
		hdrLabels[i] = formatColHeaderLabel(col, rs.TopSortKey, rs.TopSortAsc)
	}
	var contentWidths []int
	if activeTab == "images" {
		contentWidths = measureColumnContentWidths(columns, hdrLabels, len(rs.ImageRows), func(rIdx int, colKey string) string {
			return rs.ImageRows[rIdx].GetField(colKey)
		})
	} else {
		contentWidths = measureColumnContentWidths(columns, hdrLabels, len(rs.Containers), func(rIdx int, colKey string) string {
			return rs.Containers[rIdx].GetField(colKey)
		})
	}
	tableAvail := maxInt(1, innerW-2)
	colWidths := ComputeColumnWidthsForContent(columns, tableAvail, 2, contentWidths)

	headerFull := joinRowCells(hdrLabels, colWidths)
	maxHOffset := maxInt(0, DisplayWidth(headerFull)-tableAvail)
	effHOffset := minInt(maxInt(0, rs.TopHOffset), maxHOffset)

	hits.TopHeaderY = rect.Y + 1
	hits.TopHeaderSpans = computeHeaderSpans(columns, colWidths, rect.X+3, effHOffset, tableAvail, 2)

	headerVis := "  " + SliceDisplay(headerFull, effHOffset, tableAvail)
	DrawString(screen, rect.X+1, rect.Y+1, PadDisplay(headerVis, innerW), r.theme.ColHeader)

	scrollY := rs.TopScrollY
	rowCount := len(rs.Containers)
	if activeTab == "images" {
		rowCount = len(rs.ImageRows)
	}

	if rowCount == 0 {
		msg := "표시할 컨테이너가 없습니다."
		if activeTab == "images" {
			msg = "표시할 이미지가 없습니다."
		}
		if !rs.Snapshot.DockerOK && rs.Snapshot.Error != "" {
			msg = SanitizeText(rs.Snapshot.Error)
		}
		DrawString(screen, rect.X+3, rect.Y+2, TruncateDisplay(msg, maxInt(1, innerW-4), "…"), r.theme.Dim)
		scrollY = 0
	} else {
		scrollY = clampScroll(rs.TopSelected, scrollY, rowsAreaH, rowCount)
		for offset := 0; offset < rowsAreaH; offset++ {
			idx := scrollY + offset
			if idx >= rowCount {
				break
			}
			isSel := idx == rs.TopSelected
			prefix := "  "
			if isSel {
				prefix = "> "
			}

			vals := make([]string, len(columns))
			var rowStyle tcell.Style
			if activeTab == "containers" {
				rec := rs.Containers[idx]
				for cIdx, col := range columns {
					vals[cIdx] = SanitizeText(rec.GetField(col.Key))
				}
				rowStyle = r.containerRowStyle(rec, isSel, focused)
			} else {
				row := rs.ImageRows[idx]
				for cIdx, col := range columns {
					vals[cIdx] = SanitizeText(row.GetField(col.Key))
				}
				rowStyle = r.imageRowStyle(row, isSel, focused)
			}

			rowFull := joinRowCells(vals, colWidths)
			rowVis := prefix + SliceDisplay(rowFull, effHOffset, tableAvail)
			DrawString(screen, rect.X+1, rect.Y+2+offset, PadDisplay(rowVis, innerW), rowStyle)
		}
	}

	if hasActionBar {
		barY := rect.Y + rect.H - 2
		r.renderTopActionBar(screen, rect.X+1, barY, innerW, activeTab, rs)
	}

	if maxHOffset > 0 {
		ind := fmt.Sprintf(" H:%d/%d ", effHOffset, maxHOffset)
		DrawString(screen, rect.X+rect.W-DisplayWidth(ind)-2, rect.Y+rect.H-1, ind, r.theme.Dim)
	}

	return scrollY, maxHOffset
}

func (r *Renderer) renderTopActionBar(screen tcell.Screen, x, y, innerW int, activeTab string, rs RenderState) {
	DrawString(screen, x, y, strings.Repeat(" ", innerW), r.theme.ActionBar)

	var segs []actionSegment
	if activeTab == "containers" {
		if rs.TopSelected >= 0 && rs.TopSelected < len(rs.Containers) {
			sel := rs.Containers[rs.TopSelected]
			canStart := !sel.IsRunning()
			canRestart := !sel.IsVirtualDown || (sel.Launch.Mode == "systemd" && sel.Launch.SystemdUnit != "")
			canStop := sel.IsRunning()
			canDown := sel.Launch.Mode == "compose" || sel.IsVirtualDown
			canLogs := !sel.IsVirtualDown
			downLbl := " [D/d] Down "
			if sel.IsVirtualDown {
				downLbl = " [D/d] Forget "
			}
			segs = []actionSegment{
				{" [S/s] Start ", pickStyle(canStart, r.theme.ActionOK, r.theme.Dim)},
				{" ", r.theme.ActionBar},
				{" [R/r] Restart ", pickStyle(canRestart, r.theme.ActionWarn, r.theme.Dim)},
				{" ", r.theme.ActionBar},
				{downLbl, pickStyle(canDown, r.theme.ActionWarn, r.theme.Dim)},
				{" ", r.theme.ActionBar},
				{" [X/x] Stop ", pickStyle(canStop, r.theme.ActionErr, r.theme.Dim)},
				{" ", r.theme.ActionBar},
				{" [L/l] Logs ", pickStyle(canLogs, r.theme.ColHeader, r.theme.Dim)},
				{"  | Launch: " + sel.Launch.Summary(), r.theme.Dim},
			}
		} else {
			segs = []actionSegment{
				{" [S/s] Start  [R/r] Restart  [D/d] Down  [X/x] Stop  [L/l] Logs  (컨테이너 선택 필요)", r.theme.Dim},
			}
		}
	} else {
		var selImg *docker.ImageRecord
		isHdr := false
		if rs.TopSelected >= 0 && rs.TopSelected < len(rs.ImageRows) {
			row := rs.ImageRows[rs.TopSelected]
			isHdr = row.IsGroupHeader
			selImg = row.Image
		}
		canDel := selImg != nil && selImg.Extra != "U"
		segs = []actionSegment{
			{" [P/p] Pull ", r.theme.ActionOK},
			{"  ", r.theme.ActionBar},
			{" [L/l] Load ", r.theme.ActionOK},
			{"  ", r.theme.ActionBar},
			{" [D/d] Delete ", pickStyle(canDel, r.theme.ActionErr, r.theme.Dim)},
			{"  ", r.theme.ActionBar},
			{" [t] Tree/Flat ", r.theme.ColHeader},
		}
		if isHdr {
			segs = append(segs,
				actionSegment{"  ", r.theme.ActionBar},
				actionSegment{" [Space] Fold ", r.theme.ActionWarn},
			)
		} else if selImg != nil && selImg.Extra == "U" {
			segs = append(segs, actionSegment{"   | 사용 중(U) 이미지는 삭제 불가", r.theme.Dim})
		}
	}

	cx := x
	limit := x + innerW
	for _, seg := range segs {
		if cx >= limit {
			break
		}
		avail := limit - cx
		clipped := TruncateDisplay(seg.text, avail, "…")
		cx += DrawString(screen, cx, y, clipped, seg.style)
	}
}

func (r *Renderer) renderBridgeList(screen tcell.Screen, rect PanelRect, rs RenderState, hits *HitAreas) (int, int) {
	focused := rs.ActiveFocus == "bridges"
	borderStyle := r.theme.Border
	titleStyle := r.theme.TabInactive
	if focused {
		borderStyle = r.theme.BorderFocus
		titleStyle = r.theme.TabActive
	}

	FillRect(screen, rect, r.theme.Base)
	DrawBox(screen, rect, borderStyle, fmt.Sprintf("[3] BRIDGE NETWORKS (%d)", len(rs.Bridges)), titleStyle)

	innerW := maxInt(1, rect.W-2)
	innerH := maxInt(1, rect.H-2)
	if innerH < 2 {
		hits.BridgeRowsY = rect.Y + 2
		hits.BridgeRowsH = 0
		return rs.BridgeScrollY, 0
	}

	hasActionBar := innerH >= 3
	rowsH := maxInt(1, innerH-1-boolToInt(hasActionBar))
	hits.BridgeRowsY = rect.Y + 2
	hits.BridgeRowsH = rowsH

	columns := rs.BridgeColumns
	hdrLabels := make([]string, len(columns))
	for i, col := range columns {
		hdrLabels[i] = formatColHeaderLabel(col, rs.BridgeSortKey, rs.BridgeSortAsc)
	}
	contentWidths := measureColumnContentWidths(columns, hdrLabels, len(rs.Bridges), func(rIdx int, colKey string) string {
		return rs.Bridges[rIdx].GetField(colKey)
	})
	tableAvail := maxInt(1, innerW-2)
	colWidths := ComputeColumnWidthsForContent(columns, tableAvail, 2, contentWidths)

	headerFull := joinRowCells(hdrLabels, colWidths)
	maxHOffset := maxInt(0, DisplayWidth(headerFull)-tableAvail)
	effHOffset := minInt(maxInt(0, rs.BridgeHOffset), maxHOffset)

	hits.BridgeHeaderY = rect.Y + 1
	hits.BridgeHeaderSpans = computeHeaderSpans(columns, colWidths, rect.X+3, effHOffset, tableAvail, 2)

	hdrVis := "  " + SliceDisplay(headerFull, effHOffset, tableAvail)
	DrawString(screen, rect.X+1, rect.Y+1, PadDisplay(hdrVis, innerW), r.theme.ColHeader)

	scrollY := rs.BridgeScrollY
	if len(rs.Bridges) == 0 {
		DrawString(screen, rect.X+3, rect.Y+2, TruncateDisplay("브릿지 네트워크가 없습니다.", maxInt(1, innerW-4), "…"), r.theme.Dim)
		scrollY = 0
	} else {
		scrollY = clampScroll(rs.BridgeSelected, scrollY, rowsH, len(rs.Bridges))
		for offset := 0; offset < rowsH; offset++ {
			idx := scrollY + offset
			if idx >= len(rs.Bridges) {
				break
			}
			net := rs.Bridges[idx]
			isSel := idx == rs.BridgeSelected
			prefix := "  "
			if isSel {
				prefix = "> "
			}
			vals := make([]string, len(columns))
			for cIdx, col := range columns {
				vals[cIdx] = SanitizeText(net.GetField(col.Key))
			}
			rowFull := joinRowCells(vals, colWidths)
			rowVis := prefix + SliceDisplay(rowFull, effHOffset, tableAvail)

			rowStyle := r.theme.Base
			switch {
			case isSel && focused:
				rowStyle = r.theme.RowSelected
			case isSel:
				rowStyle = r.theme.RowSelectedDim
			case net.RxBPS > 0 || net.TxBPS > 0:
				rowStyle = r.theme.TrafficActive
			}
			DrawString(screen, rect.X+1, rect.Y+2+offset, PadDisplay(rowVis, innerW), rowStyle)
		}
	}

	if hasActionBar {
		barY := rect.Y + rect.H - 2
		DrawString(screen, rect.X+1, barY, strings.Repeat(" ", innerW), r.theme.ActionBar)
		canMod := rs.BridgeSelected >= 0 && rs.BridgeSelected < len(rs.Bridges) && rs.Bridges[rs.BridgeSelected].Name != "bridge"
		segs := []actionSegment{
			{" [N/n] New ", r.theme.ActionOK},
			{"  ", r.theme.ActionBar},
			{" [E/e] Edit ", pickStyle(canMod, r.theme.ActionWarn, r.theme.Dim)},
			{"  ", r.theme.ActionBar},
			{" [D/d] Delete ", pickStyle(canMod, r.theme.ActionErr, r.theme.Dim)},
		}
		cx := rect.X + 1
		limit := rect.X + 1 + innerW
		for _, seg := range segs {
			if cx >= limit {
				break
			}
			clipped := TruncateDisplay(seg.text, limit-cx, "…")
			cx += DrawString(screen, cx, barY, clipped, seg.style)
		}
	}

	if maxHOffset > 0 {
		ind := fmt.Sprintf(" H:%d/%d ", effHOffset, maxHOffset)
		DrawString(screen, rect.X+rect.W-DisplayWidth(ind)-2, rect.Y+rect.H-1, ind, r.theme.Dim)
	}

	return scrollY, maxHOffset
}

func (r *Renderer) renderBridgeDetail(
	screen tcell.Screen,
	rect PanelRect,
	net *network.BridgeNetworkRecord,
	focused bool,
	detailScroll int,
) int {
	borderStyle := r.theme.Border
	titleStyle := r.theme.TabInactive
	if focused {
		borderStyle = r.theme.BorderFocus
		titleStyle = r.theme.TabActive
	}

	FillRect(screen, rect, r.theme.Base)
	if net == nil {
		DrawBox(screen, rect, borderStyle, "[4] NETWORK DETAIL", titleStyle)
		DrawString(screen, rect.X+3, rect.Y+2, TruncateDisplay("선택된 브릿지 네트워크가 없습니다.", maxInt(1, rect.W-5), "…"), r.theme.Dim)
		return 0
	}

	title := fmt.Sprintf("[4] NETWORK: %s (%s)", SanitizeText(net.Name), SanitizeText(net.IDShort))
	DrawBox(screen, rect, borderStyle, title, titleStyle)

	innerW := maxInt(1, rect.W-2)
	innerH := maxInt(1, rect.H-2)
	if innerH < 1 {
		return 0
	}

	trafficStyle := r.theme.Base
	if net.RxBPS > 0 || net.TxBPS > 0 {
		trafficStyle = r.theme.TrafficActive
	}

	type styledLine struct {
		text  string
		style tcell.Style
	}
	lines := []styledLine{
		{fmt.Sprintf(" - Driver     : %s", SanitizeText(net.Driver)), r.theme.Base},
		{fmt.Sprintf(" - Scope      : %s", SanitizeText(net.Scope)), r.theme.Base},
		{fmt.Sprintf(" - Subnet     : %s", SanitizeText(net.Subnet)), r.theme.Base},
		{fmt.Sprintf(" - Gateway    : %s", SanitizeText(net.Gateway)), r.theme.Base},
		{fmt.Sprintf(" - Bridge Dev : %s", SanitizeText(net.BridgeDev)), r.theme.Base},
		{
			fmt.Sprintf(" - Traffic    : ↓ %s/s   ↑ %s/s  (Total: RX %s / TX %s)",
				network.FormatRate(net.RxBPS), network.FormatRate(net.TxBPS),
				network.FormatRate(float64(net.RxTotal)), network.FormatRate(float64(net.TxTotal))),
			trafficStyle,
		},
		{fmt.Sprintf(" - Containers (%d) :", len(net.Containers)), r.theme.ColHeader},
	}

	if len(net.Containers) == 0 {
		lines = append(lines, styledLine{"   (연결된 컨테이너 없음)", r.theme.Dim})
	} else {
		for _, ep := range net.Containers {
			lines = append(lines,
				styledLine{fmt.Sprintf("   * [%s] (ID: %s)", SanitizeText(ep.Name), SanitizeText(ep.ContainerID)), r.theme.StatusUp},
				styledLine{fmt.Sprintf("     - IPv4 Address: %s", SanitizeText(ep.IPv4Address)), r.theme.Base},
				styledLine{fmt.Sprintf("     - MAC Address : %s", SanitizeText(ep.MACAddress)), r.theme.Base},
			)
		}
	}

	maxScroll := maxInt(0, len(lines)-innerH)
	if detailScroll < 0 {
		detailScroll = 0
	}
	if detailScroll > maxScroll {
		detailScroll = maxScroll
	}

	for rowIdx := 0; rowIdx < innerH; rowIdx++ {
		lineIdx := detailScroll + rowIdx
		if lineIdx >= len(lines) {
			break
		}
		DrawString(screen, rect.X+1, rect.Y+1+rowIdx, PadDisplay(lines[lineIdx].text, innerW), lines[lineIdx].style)
	}

	if maxScroll > 0 {
		ind := fmt.Sprintf(" %d/%d ", detailScroll+1, len(lines))
		DrawString(screen, rect.X+rect.W-DisplayWidth(ind)-2, rect.Y+rect.H-1, ind, r.theme.Dim)
	}

	return detailScroll
}

func (r *Renderer) containerRowStyle(rec docker.ContainerRecord, isSel, focused bool) tcell.Style {
	if isSel && focused {
		return r.theme.RowSelected
	}
	if isSel {
		return r.theme.RowSelectedDim
	}
	stLower := strings.ToLower(strings.TrimSpace(rec.Status))
	if rec.IsVirtualDown || stLower == "down" {
		return r.theme.StatusDown
	}
	if strings.HasPrefix(stLower, "up") {
		return r.theme.StatusUp
	}
	if strings.HasPrefix(stLower, "exited") || strings.HasPrefix(stLower, "dead") {
		return r.theme.StatusDown
	}
	return r.theme.StatusWarn
}

func (r *Renderer) imageRowStyle(row ImageDisplayRow, isSel, focused bool) tcell.Style {
	if isSel && focused {
		return r.theme.RowSelected
	}
	if isSel {
		return r.theme.RowSelectedDim
	}
	if row.IsGroupHeader {
		return r.theme.ColHeader
	}
	if row.Image != nil && row.Image.Extra == "U" {
		return r.theme.StatusUp
	}
	return r.theme.Base
}

func formatColHeaderLabel(col config.ColumnSpec, sortKey string, sortAsc bool) string {
	if sortKey == col.Key {
		if sortAsc {
			return col.Label + " ▲"
		}
		return col.Label + " ▼"
	}
	return col.Label
}

func measureColumnContentWidths(
	columns []config.ColumnSpec,
	hdrLabels []string,
	rowCount int,
	cellAt func(rowIdx int, colKey string) string,
) []int {
	widths := make([]int, len(columns))
	for i := range columns {
		if i < len(hdrLabels) {
			widths[i] = DisplayWidth(hdrLabels[i])
		}
	}
	for rIdx := 0; rIdx < rowCount; rIdx++ {
		for cIdx, col := range columns {
			if w := DisplayWidth(SanitizeText(cellAt(rIdx, col.Key))); w > widths[cIdx] {
				widths[cIdx] = w
			}
		}
	}
	return widths
}

func joinRowCells(values []string, widths []int) string {
	parts := make([]string, len(widths))
	for i, w := range widths {
		val := ""
		if i < len(values) {
			val = values[i]
		}
		parts[i] = PadDisplay(val, w)
	}
	return strings.Join(parts, "  ")
}

func computeHeaderSpans(
	columns []config.ColumnSpec,
	widths []int,
	baseX int,
	hOffset int,
	availW int,
	gap int,
) []HeaderColSpan {
	spans := make([]HeaderColSpan, 0, len(columns))
	cur := 0
	for i, col := range columns {
		if i >= len(widths) {
			break
		}
		colStart := cur
		colEnd := cur + widths[i]
		visStart := maxInt(colStart, hOffset)
		visEnd := minInt(colEnd, hOffset+availW)
		if visEnd > visStart {
			spans = append(spans, HeaderColSpan{
				StartX: baseX + (visStart - hOffset),
				EndX:   baseX + (visEnd - hOffset),
				Key:    col.Key,
				Label:  col.Label,
			})
		}
		cur = colEnd + gap
	}
	return spans
}

func clampScroll(selectedIdx, scrollY, rowsH, total int) int {
	if total <= 0 || rowsH <= 0 {
		return 0
	}
	if selectedIdx < scrollY {
		scrollY = selectedIdx
	} else if selectedIdx >= scrollY+rowsH {
		scrollY = selectedIdx - rowsH + 1
	}
	maxScroll := maxInt(0, total-rowsH)
	if scrollY < 0 {
		return 0
	}
	if scrollY > maxScroll {
		return maxScroll
	}
	return scrollY
}

func pickStyle(cond bool, active, inactive tcell.Style) tcell.Style {
	if cond {
		return active
	}
	return inactive
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
