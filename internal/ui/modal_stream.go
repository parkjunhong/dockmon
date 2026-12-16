// =======================================
// @author : parkjunhong77@gmail.com
// @title : ANSI SGR 컬러 실시간 로그 및 이미지 Pull 진행률 스트리밍 모달
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/gdamore/tcell/v2"
)

const streamMaxLines = 4000

// ANSISegment는 ANSI SGR 이스케이프가 적용된 단일 텍스트 세그먼트입니다.
type ANSISegment struct {
	Text  string
	Style tcell.Style
}

// ParseANSISegments는 ANSI SGR 시퀀스(16색, 256색, 24-bit TrueColor RGB)를 파싱해
// tcell.Style이 적용된 ANSISegment 슬라이스로 변환합니다.
func ParseANSISegments(line string, base tcell.Style) []ANSISegment {
	if !strings.ContainsRune(line, '\x1b') {
		return []ANSISegment{{Text: SanitizeText(line), Style: base}}
	}

	var segs []ANSISegment
	var curBuf strings.Builder
	curStyle := base

	flush := func() {
		if curBuf.Len() > 0 {
			segs = append(segs, ANSISegment{Text: SanitizeText(curBuf.String()), Style: curStyle})
			curBuf.Reset()
		}
	}

	for i := 0; i < len(line); {
		if line[i] == '\x1b' && i+1 < len(line) && line[i+1] == '[' {
			end := i + 2
			for end < len(line) && !(line[end] >= 0x40 && line[end] <= 0x7E) {
				end++
			}
			if end < len(line) {
				if line[end] == 'm' {
					flush()
					curStyle = applySGRCodes(curStyle, base, line[i+2:end])
				}
				i = end + 1
				continue
			}
		}
		curBuf.WriteByte(line[i])
		i++
	}
	flush()
	if len(segs) == 0 {
		return []ANSISegment{{Text: "", Style: base}}
	}
	return segs
}

func applySGRCodes(cur, base tcell.Style, paramStr string) tcell.Style {
	if strings.TrimSpace(paramStr) == "" {
		return base
	}
	parts := strings.Split(paramStr, ";")
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			nums = append(nums, 0)
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		nums = append(nums, v)
	}

	st := cur
	for i := 0; i < len(nums); i++ {
		code := nums[i]
		switch {
		case code == 0:
			st = base
		case code == 1:
			st = st.Bold(true)
		case code == 2:
			st = st.Dim(true)
		case code == 4:
			st = st.Underline(true)
		case code == 7:
			st = st.Reverse(true)
		case code == 22:
			st = st.Bold(false).Dim(false)
		case code == 24:
			st = st.Underline(false)
		case code == 27:
			st = st.Reverse(false)
		case code >= 30 && code <= 37:
			st = st.Foreground(ansi16Color(code - 30))
		case code == 39:
			fg, _, _ := base.Decompose()
			st = st.Foreground(fg)
		case code >= 40 && code <= 47:
			st = st.Background(ansi16Color(code - 40))
		case code == 49:
			_, bg, _ := base.Decompose()
			st = st.Background(bg)
		case code >= 90 && code <= 97:
			st = st.Foreground(ansi16Color(code - 90 + 8))
		case code >= 100 && code <= 107:
			st = st.Background(ansi16Color(code - 100 + 8))
		case code == 38 || code == 48:
			isFG := code == 38
			if i+2 < len(nums) && nums[i+1] == 5 {
				c := tcell.PaletteColor(nums[i+2])
				if isFG {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
				i += 2
			} else if i+4 < len(nums) && nums[i+1] == 2 {
				c := tcell.NewRGBColor(int32(nums[i+2]), int32(nums[i+3]), int32(nums[i+4]))
				if isFG {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
				i += 4
			}
		}
	}
	return st
}

func ansi16Color(idx int) tcell.Color {
	palette := [16]tcell.Color{
		tcell.ColorBlack, tcell.ColorMaroon, tcell.ColorGreen, tcell.ColorOlive,
		tcell.ColorNavy, tcell.ColorPurple, tcell.ColorTeal, tcell.ColorSilver,
		tcell.ColorGray, tcell.ColorRed, tcell.ColorLime, tcell.ColorYellow,
		tcell.ColorBlue, tcell.ColorFuchsia, tcell.ColorAqua, tcell.ColorWhite,
	}
	if idx >= 0 && idx < len(palette) {
		return palette[idx]
	}
	return tcell.ColorDefault
}

// StreamModal은 실시간 컨테이너 로그(ANSI 컬러·자동 재연결)와
// 이미지 Pull 레이어 진행률·제어 명령 출력을 표시하는 스레드 안전(goroutine-safe) 모달입니다.
type StreamModal struct {
	mu            sync.Mutex
	title         string
	subtitle      string
	statusBadge   string
	lines         []string
	layerLineIdx  map[string]int
	scrollY       int
	autoFollow    bool
	done          bool
	doneOK        bool
	lastMaxScroll int
	lastRect      PanelRect
	cancel        context.CancelFunc
	onUpdate      func()
}

// NewStreamModal은 제목, 부제목, 취소 함수 및 갱신 알림 콜백으로 StreamModal을 생성합니다.
func NewStreamModal(title, subtitle string, cancel context.CancelFunc, onUpdate func()) *StreamModal {
	return &StreamModal{
		title:        title,
		subtitle:     subtitle,
		statusBadge:  "RUNNING",
		lines:        make([]string, 0, 128),
		layerLineIdx: make(map[string]int),
		autoFollow:   true,
		cancel:       cancel,
		onUpdate:     onUpdate,
	}
}

// AppendLine은 새 출력 줄을 링 버퍼(최대 4,000줄)에 추가하고 UI 갱신을 통지합니다.
func (m *StreamModal) AppendLine(line string) {
	m.mu.Lock()
	m.lines = append(m.lines, line)
	if len(m.lines) > streamMaxLines {
		drop := len(m.lines) - streamMaxLines
		m.lines = append([]string(nil), m.lines[drop:]...)
		// 레이어 인덱스 오프셋 보정
		for k, idx := range m.layerLineIdx {
			if idx < drop {
				delete(m.layerLineIdx, k)
			} else {
				m.layerLineIdx[k] = idx - drop
			}
		}
		if m.scrollY >= drop {
			m.scrollY -= drop
		} else {
			m.scrollY = 0
		}
	}
	notify := m.onUpdate
	m.mu.Unlock()

	if notify != nil {
		notify()
	}
}

// UpsertLayerLine은 이미지 Pull 등에서 동일 layerID의 진행률 줄을 제자리 갱신합니다.
func (m *StreamModal) UpsertLayerLine(layerID, line string) {
	if layerID == "" {
		m.AppendLine(line)
		return
	}
	m.mu.Lock()
	if idx, exists := m.layerLineIdx[layerID]; exists && idx >= 0 && idx < len(m.lines) {
		m.lines[idx] = line
	} else {
		m.layerLineIdx[layerID] = len(m.lines)
		m.lines = append(m.lines, line)
		if len(m.lines) > streamMaxLines {
			drop := len(m.lines) - streamMaxLines
			m.lines = append([]string(nil), m.lines[drop:]...)
			for k, v := range m.layerLineIdx {
				if v < drop {
					delete(m.layerLineIdx, k)
				} else {
					m.layerLineIdx[k] = v - drop
				}
			}
		}
	}
	notify := m.onUpdate
	m.mu.Unlock()

	if notify != nil {
		notify()
	}
}

// SetStatusBadge는 상단 상태 배지 텍스트(예: "LIVE", "RECONNECTING")를 갱신합니다.
func (m *StreamModal) SetStatusBadge(badge string) {
	m.mu.Lock()
	m.statusBadge = badge
	notify := m.onUpdate
	m.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// MarkDone은 스트림/명령 종료 상태와 요약 메시지를 기록합니다.
func (m *StreamModal) MarkDone(ok bool, summary string) {
	m.mu.Lock()
	m.done = true
	m.doneOK = ok
	if ok {
		m.statusBadge = "DONE"
	} else {
		m.statusBadge = "FAILED"
	}
	if summary != "" {
		m.lines = append(m.lines, summary)
	}
	notify := m.onUpdate
	m.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// Close는 연결된 백그라운드 스트림 컨텍스트를 취소합니다.
func (m *StreamModal) Close() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PlainText는 현재 버퍼에 기록된 모든 줄에서 ANSI 코드를 제거한 순수 문자열을 반환합니다.
func (m *StreamModal) PlainText() string {
	m.mu.Lock()
	copied := make([]string, len(m.lines))
	copy(copied, m.lines)
	m.mu.Unlock()

	out := make([]string, len(copied))
	for i, l := range copied {
		segs := ParseANSISegments(l, tcell.StyleDefault)
		var b strings.Builder
		for _, seg := range segs {
			b.WriteString(seg.Text)
		}
		out[i] = b.String()
	}
	return strings.Join(out, "\n")
}

// Render는 좌측 대시보드 영역(areaW) 내부에 포커스된 ANSI 컬러 스트림 모달을 렌더링합니다.
func (m *StreamModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	m.RenderWithFocus(screen, theme, areaW, true, false)
}

// RenderWithFocus는 좌측 영역(areaW)에 포커스 상태(focused)와 우측 터미널 열림 여부(terminalOpen)를 반영해
// ANSI 컬러 스트림 모달을 렌더링합니다.
func (m *StreamModal) RenderWithFocus(screen tcell.Screen, theme Theme, areaW int, focused bool, terminalOpen bool) {
	sw, sh := screen.Size()
	availW := sw
	if areaW > 0 && areaW < sw {
		availW = areaW
	}
	desiredW := maxInt(50, int(float64(availW)*0.92))
	desiredH := maxInt(12, int(float64(sh)*0.84))
	rect := computeModalRect(screen, areaW, desiredW, desiredH)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.lastRect = rect
	FillRect(screen, rect, theme.ModalBg)

	titleStyle := theme.TabActive
	if m.done && !m.doneOK {
		titleStyle = theme.HeaderErr
	}
	borderStyle := theme.BorderFocus
	if !focused {
		borderStyle = theme.Border
	}
	headerTitle := fmt.Sprintf("%s [%s]", m.title, m.statusBadge)
	DrawBox(screen, rect, borderStyle, headerTitle, titleStyle)

	innerW := maxInt(1, rect.W-2)
	DrawString(screen, rect.X+1, rect.Y+1, PadDisplay(" "+SanitizeText(m.subtitle), innerW), theme.Dim)

	bodyH := maxInt(1, rect.H-4)
	maxScroll := maxInt(0, len(m.lines)-bodyH)
	m.lastMaxScroll = maxScroll
	if m.autoFollow {
		m.scrollY = maxScroll
	} else {
		m.scrollY = clampIndex(m.scrollY, maxScroll+1)
	}

	for i := 0; i < bodyH; i++ {
		idx := m.scrollY + i
		y := rect.Y + 2 + i
		DrawString(screen, rect.X+1, y, strings.Repeat(" ", innerW), theme.ModalBg)
		if idx >= len(m.lines) {
			continue
		}
		segs := ParseANSISegments(m.lines[idx], theme.ModalBg)
		cx := rect.X + 1
		limit := rect.X + 1 + innerW
		for _, seg := range segs {
			if cx >= limit {
				break
			}
			clipped := TruncateDisplay(seg.Text, limit-cx, "…")
			cx += DrawString(screen, cx, y, clipped, seg.Style)
		}
	}

	followLabel := "ON"
	if !m.autoFollow {
		followLabel = "OFF"
	}
	termHint := "   [F4] Term"
	if terminalOpen {
		termHint = "   [5] Term"
	}
	footer := fmt.Sprintf(" [↑/↓/PgUp/PgDn] Scroll   [f] Follow:%s   [y] Copy%s   [Esc/q] Close (%d lines) ",
		followLabel, termHint, len(m.lines))
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 복사 요청 여부)를 반환합니다.
func (m *StreamModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, wantCopy bool) {
	if ev == nil {
		return true, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	switch ev.Key() {
	case tcell.KeyEscape:
		return false, false
	case tcell.KeyUp:
		m.autoFollow = false
		m.scrollY = maxInt(0, m.scrollY-1)
	case tcell.KeyDown:
		m.scrollY = minInt(m.lastMaxScroll, m.scrollY+1)
		if m.scrollY >= m.lastMaxScroll {
			m.autoFollow = true
		}
	case tcell.KeyPgUp:
		m.autoFollow = false
		m.scrollY = maxInt(0, m.scrollY-10)
	case tcell.KeyPgDn:
		m.scrollY = minInt(m.lastMaxScroll, m.scrollY+10)
		if m.scrollY >= m.lastMaxScroll {
			m.autoFollow = true
		}
	case tcell.KeyHome:
		m.autoFollow = false
		m.scrollY = 0
	case tcell.KeyEnd:
		m.scrollY = m.lastMaxScroll
		m.autoFollow = true
	case tcell.KeyRune:
		switch normalizeModalShortcut(ev.Rune()) {
		case 'q', 'Q':
			return false, false
		case 'y', 'Y':
			return true, true
		case 'f', 'F':
			m.autoFollow = !m.autoFollow
			if m.autoFollow {
				m.scrollY = m.lastMaxScroll
			}
		case 'k', 'K':
			m.autoFollow = false
			m.scrollY = maxInt(0, m.scrollY-1)
		case 'j', 'J':
			m.scrollY = minInt(m.lastMaxScroll, m.scrollY+1)
			if m.scrollY >= m.lastMaxScroll {
				m.autoFollow = true
			}
		}
	}
	return true, false
}

// HandleWheel은 마우스 휠로 로그 버퍼를 스크롤합니다.
func (m *StreamModal) HandleWheel(delta int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if delta < 0 {
		m.autoFollow = false
	}
	m.scrollY = maxInt(0, minInt(m.lastMaxScroll, m.scrollY+delta))
	if m.scrollY >= m.lastMaxScroll {
		m.autoFollow = true
	}
}

// Title은 스트림 모달의 제목 문자열을 스레드 안전하게 반환합니다.
func (m *StreamModal) Title() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.title
}
