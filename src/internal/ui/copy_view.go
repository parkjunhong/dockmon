// =======================================
// @author : parkjunhong77@gmail.com
// @title : 전체폭 무테두리 복사 뷰(CopyBufferView — VTE/SSH 네이티브 드래그 복사 지원)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// CopyBufferView는 SSH·libvte<0.78 등 OSC 52 미지원 환경에서도 좌·우 테두리나 공백 오염 없이
// 터미널 네이티브 마우스 드래그 + Ctrl+Shift+C로 원문을 깨끗하게 복사할 수 있는
// 전체폭 무테두리 가로 드로어 뷰입니다.
type CopyBufferView struct {
	Title     string
	Text      string
	OSC52Sent bool
	Lines     []string
	ScrollY   int
	lastRect  PanelRect
}

// NewCopyBufferView는 지정 제목과 텍스트로 CopyBufferView를 생성합니다.
func NewCopyBufferView(title, text string, osc52Sent bool) *CopyBufferView {
	rawLines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		lines = append(lines, strings.TrimRight(ln, " \t"))
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return &CopyBufferView{
		Title:     title,
		Text:      text,
		OSC52Sent: osc52Sent,
		Lines:     lines,
	}
}

// Render는 화면 중앙에 전체폭 무테두리(좌·우 세로 벽 없음, x=0 원문 출력) 가로 드로어를 렌더링합니다.
func (v *CopyBufferView) Render(screen tcell.Screen, theme Theme) {
	maxW, maxH := screen.Size()
	if maxH < 6 || maxW < 24 {
		return
	}

	innerW := maxInt(16, maxW-2)
	displayLines := wrapCopyLines(v.Lines, innerW)
	mw := maxW

	maxBodyH := maxInt(3, minInt(maxH-6, maxInt(12, int(float64(maxH)*0.65))))
	bodyH := maxInt(3, minInt(maxBodyH, len(displayLines)))
	mh := minInt(maxH-2, bodyH+4)
	bodyH = maxInt(1, mh-4)

	my := maxInt(1, (maxH-mh)/2)
	v.lastRect = PanelRect{Y: my, X: 0, H: mh, W: mw}

	// 팝업이 차지하는 행만 비우고 상·하 대시보드 배경은 그대로 유지
	FillRect(screen, v.lastRect, theme.Base)

	// 상단 수평 구분선(━) + 타이틀 배지 (좌·우 세로 │ 벽 없음)
	DrawString(screen, 0, my, strings.Repeat("━", mw), theme.BorderFocus)
	tag := ""
	if v.OSC52Sent {
		tag = "OSC52 · "
	}
	titleBadge := TruncateDisplay(fmt.Sprintf(" COPY: %s (%s드래그 + Ctrl+Shift+C) ", v.Title, tag), maxInt(8, mw-2), "…")
	DrawString(screen, 1, my, titleBadge, theme.TabActive)

	maxScroll := maxInt(0, len(displayLines)-bodyH)
	if v.ScrollY < 0 {
		v.ScrollY = 0
	}
	if v.ScrollY > maxScroll {
		v.ScrollY = maxScroll
	}

	// 열 0(x=0)부터 후행 공백 없이 순수 텍스트만 출력
	for i := 0; i < bodyH; i++ {
		idx := v.ScrollY + i
		if idx >= len(displayLines) {
			break
		}
		lineTxt := strings.TrimRight(TruncateDisplay(displayLines[idx], innerW, ""), " ")
		if lineTxt != "" {
			DrawString(screen, 0, my+1+i, lineTxt, theme.Base)
		}
	}

	scrollInfo := ""
	if maxScroll > 0 {
		scrollInfo = fmt.Sprintf("  |  줄 %d-%d/%d", v.ScrollY+1, minInt(len(displayLines), v.ScrollY+bodyH), len(displayLines))
	}
	bridgeTip := ""
	if v.OSC52Sent && mw >= 120 {
		bridgeTip = "  |  무팝업 복사: 로컬 PC에서 dockmon --setup-ssh-bridge"
	}
	footer := fmt.Sprintf(" 총 %d줄 (%d자)%s  |  [↑/↓] 스크롤  [Esc/Enter/q/F9] 닫기%s ",
		len(v.Lines), len([]rune(v.Text)), scrollInfo, bridgeTip)
	DrawString(screen, 0, my+mh-2, PadDisplay(footer, mw), theme.Footer)
	DrawString(screen, 0, my+mh-1, strings.Repeat("━", mw), theme.BorderFocus)
}

// HandleKey는 CopyBufferView의 스크롤 및 닫기 키 입력을 처리합니다.
// 계속 열어둘 경우 true, 닫아야 할 경우 false를 반환합니다.
func (v *CopyBufferView) HandleKey(ev *tcell.EventKey) bool {
	if ev == nil {
		return true
	}
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyEnter, tcell.KeyF9:
		return false
	case tcell.KeyUp:
		if v.ScrollY > 0 {
			v.ScrollY--
		}
	case tcell.KeyDown:
		v.ScrollY++
	case tcell.KeyPgUp:
		v.ScrollY = maxInt(0, v.ScrollY-12)
	case tcell.KeyPgDn:
		v.ScrollY += 12
	case tcell.KeyHome:
		v.ScrollY = 0
	case tcell.KeyEnd:
		v.ScrollY = maxInt(0, len(v.Lines)-1)
	case tcell.KeyRune:
		r := normalizeModalShortcut(ev.Rune())
		switch r {
		case 'q', 'Q':
			return false
		case 'k':
			if v.ScrollY > 0 {
				v.ScrollY--
			}
		case 'j':
			v.ScrollY++
		}
	}
	return true
}

func wrapCopyLines(lines []string, maxW int) []string {
	if maxW <= 4 {
		return lines
	}
	var out []string
	for _, ln := range lines {
		clean := strings.TrimRight(ln, " \t")
		if clean == "" || DisplayWidth(clean) <= maxW {
			out = append(out, clean)
			continue
		}
		wrapped := WrapDisplayText(clean, maxW)
		for _, w := range wrapped {
			out = append(out, strings.TrimRight(w, " "))
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}
