// =======================================
// @author : parkjunhong77@gmail.com
// @title : Unicode 그래핌 셀 폭 계산, 문자열 슬라이싱 및 tcell 박스·셀 드로잉 헬퍼
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// SanitizeText는 터미널 렌더링을 오염시키는 제어문자를 공백으로 치환하거나 제거합니다.
func SanitizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// DisplayWidth는 Unicode UAX #29 그래핌 클러스터 기준으로 문자열의 터미널 셀 폭을 계산합니다.
func DisplayWidth(s string) int {
	return uniseg.StringWidth(s)
}

// TruncateDisplay는 문자열 s가 maxW 셀 폭을 넘지 않도록 자르고 초과 시 ellipsis를 붙입니다.
func TruncateDisplay(s string, maxW int, ellipsis string) string {
	if maxW <= 0 {
		return ""
	}
	if DisplayWidth(s) <= maxW {
		return s
	}
	ellW := DisplayWidth(ellipsis)
	if ellipsis == "" || ellW >= maxW {
		return takeDisplayWidth(s, maxW)
	}
	return takeDisplayWidth(s, maxW-ellW) + ellipsis
}

// PadDisplay는 문자열 s를 정확히 width 셀 폭으로 맞추고(부족 시 우측 공백, 초과 시 말줄임) 반환합니다.
func PadDisplay(s string, width int) string {
	if width <= 0 {
		return ""
	}
	w := DisplayWidth(s)
	if w == width {
		return s
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	truncated := TruncateDisplay(s, width, "…")
	tw := DisplayWidth(truncated)
	if tw < width {
		return truncated + strings.Repeat(" ", width-tw)
	}
	return truncated
}

// SliceDisplay는 문자열 s에서 startCol 셀 위치부터 width 셀 폭만큼 가로 슬라이싱해 반환합니다.
func SliceDisplay(s string, startCol, width int) string {
	if width <= 0 {
		return ""
	}
	if startCol < 0 {
		startCol = 0
	}
	endCol := startCol + width
	var out strings.Builder
	col := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cluster := g.Str()
		cw := g.Width()
		nextCol := col + cw
		if nextCol <= startCol {
			col = nextCol
			continue
		}
		if col >= endCol {
			break
		}
		// 전각 문자가 좌측 경계에 걸친 경우 공백 1칸으로 정렬 보정
		if col < startCol && nextCol > startCol {
			out.WriteByte(' ')
			col = nextCol
			continue
		}
		if nextCol > endCol {
			out.WriteByte(' ')
			break
		}
		out.WriteString(cluster)
		col = nextCol
	}
	return out.String()
}

func takeDisplayWidth(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	var out strings.Builder
	used := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cw := g.Width()
		if used+cw > maxW {
			break
		}
		out.WriteString(g.Str())
		used += cw
	}
	return out.String()
}

// FillRect는 rect 영역의 모든 셀을 공백과 style로 채웁니다.
func FillRect(screen tcell.Screen, rect PanelRect, style tcell.Style) {
	if screen == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	sw, sh := screen.Size()
	for dy := 0; dy < rect.H; dy++ {
		y := rect.Y + dy
		if y < 0 || y >= sh {
			continue
		}
		for dx := 0; dx < rect.W; dx++ {
			x := rect.X + dx
			if x < 0 || x >= sw {
				continue
			}
			screen.SetContent(x, y, ' ', nil, style)
		}
	}
}

// DrawString은 (x, y) 위치부터 그래핌 단위로 문자열을 기록하고 기록된 셀 폭을 반환합니다.
func DrawString(screen tcell.Screen, x, y int, text string, style tcell.Style) int {
	if screen == nil || text == "" {
		return 0
	}
	sw, sh := screen.Size()
	if y < 0 || y >= sh {
		return 0
	}
	curX := x
	written := 0
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		cw := g.Width()
		if cw <= 0 {
			continue
		}
		if curX >= sw {
			break
		}
		runes := g.Runes()
		if len(runes) == 0 {
			continue
		}
		if curX >= 0 && curX+cw <= sw {
			var comb []rune
			if len(runes) > 1 {
				comb = runes[1:]
			}
			screen.SetContent(curX, y, runes[0], comb, style)
		}
		curX += cw
		written += cw
	}
	return written
}

// DrawBox는 rect 외곽에 둥근 모서리(╭─╮╰─╯│) 테두리와 선택적 타이틀을 그립니다.
func DrawBox(screen tcell.Screen, rect PanelRect, borderStyle tcell.Style, title string, titleStyle tcell.Style) {
	if screen == nil || rect.W < 2 || rect.H < 2 {
		return
	}
	sw, sh := screen.Size()
	setCell := func(x, y int, r rune, st tcell.Style) {
		if x >= 0 && x < sw && y >= 0 && y < sh {
			screen.SetContent(x, y, r, nil, st)
		}
	}

	x0, y0 := rect.X, rect.Y
	x1, y1 := rect.X+rect.W-1, rect.Y+rect.H-1

	setCell(x0, y0, '╭', borderStyle)
	setCell(x1, y0, '╮', borderStyle)
	setCell(x0, y1, '╰', borderStyle)
	setCell(x1, y1, '╯', borderStyle)

	for x := x0 + 1; x < x1; x++ {
		setCell(x, y0, '─', borderStyle)
		setCell(x, y1, '─', borderStyle)
	}
	for y := y0 + 1; y < y1; y++ {
		setCell(x0, y, '│', borderStyle)
		setCell(x1, y, '│', borderStyle)
	}

	if title != "" && rect.W > 6 {
		maxTitleW := rect.W - 6
		clipped := TruncateDisplay(" "+title+" ", maxTitleW+2, "…")
		DrawString(screen, x0+2, y0, clipped, titleStyle)
	}
}
