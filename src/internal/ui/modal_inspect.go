// =======================================
// @author : parkjunhong77@gmail.com
// @title : Inspect 상세 보기, 통합 Issues 안내 및 도움말 모달
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// InspectField는 InspectModal에 표시하는 단일 라벨-값 항목입니다.
type InspectField struct {
	Label string
	Value string
}

// InspectModal은 컨테이너·이미지·브릿지 상세 정보, 통합 Issues 안내 및 도움말을
// 줄바꿈과 스크롤이 가능한 팝업으로 표시합니다.
type InspectModal struct {
	Title         string
	Fields        []InspectField
	CanCopy       bool
	ScrollY       int
	lastMaxScroll int
	lastRect      PanelRect
}

// NewInspectModal은 지정된 제목과 필드 목록으로 InspectModal을 생성합니다.
func NewInspectModal(title string, fields []InspectField, canCopy bool) *InspectModal {
	copied := make([]InspectField, len(fields))
	copy(copied, fields)
	return &InspectModal{
		Title:   title,
		Fields:  copied,
		CanCopy: canCopy,
	}
}

// PlainText는 팝업에 표시된 전체 필드 텍스트를 복사 가능한 순수 문자열로 반환합니다.
func (m *InspectModal) PlainText() string {
	parts := make([]string, 0, len(m.Fields))
	for _, f := range m.Fields {
		val := f.Value
		if val == "" {
			val = "-"
		}
		parts = append(parts, fmt.Sprintf("[%s]\n%s", f.Label, val))
	}
	return strings.Join(parts, "\n\n")
}

// Render는 좌측 대시보드 영역(areaW) 내부에 InspectModal을 렌더링합니다.
func (m *InspectModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	sw, sh := screen.Size()
	availW := sw
	if areaW > 0 && areaW < sw {
		availW = areaW
	}
	desiredW := int(float64(availW) * 0.88)
	if desiredW < 48 {
		desiredW = 48
	}
	desiredH := int(float64(sh) * 0.80)
	if desiredH < 10 {
		desiredH = 10
	}

	rect := computeModalRect(screen, areaW, desiredW, desiredH)
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, m.Title, theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	contentH := maxInt(1, rect.H-3)
	wrapped := m.buildWrappedLines(innerW)

	maxScroll := maxInt(0, len(wrapped)-contentH)
	m.lastMaxScroll = maxScroll
	if m.ScrollY < 0 {
		m.ScrollY = 0
	}
	if m.ScrollY > maxScroll {
		m.ScrollY = maxScroll
	}

	for i := 0; i < contentH; i++ {
		idx := m.ScrollY + i
		if idx >= len(wrapped) {
			break
		}
		line := wrapped[idx]
		st := theme.ModalBg
		if line.isLabel {
			st = theme.ColHeader
		}
		DrawString(screen, rect.X+1, rect.Y+1+i, PadDisplay(line.text, innerW), st)
	}

	footerParts := []string{"[↑/↓] Scroll"}
	if m.CanCopy {
		footerParts = append(footerParts, "[y] Copy")
	}
	footerParts = append(footerParts, "[Esc/Enter/q] Close")
	footer := " " + strings.Join(footerParts, "   ") + " "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)

	if maxScroll > 0 {
		ind := fmt.Sprintf(" %d/%d ", m.ScrollY+1, len(wrapped))
		DrawString(screen, rect.X+rect.W-DisplayWidth(ind)-2, rect.Y+rect.H-1, ind, theme.Dim)
	}
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 복사 요청 여부)를 반환합니다.
func (m *InspectModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, wantCopy bool) {
	if ev == nil {
		return true, false
	}
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyEnter:
		return false, false
	case tcell.KeyUp:
		m.ScrollY = maxInt(0, m.ScrollY-1)
		return true, false
	case tcell.KeyDown:
		m.ScrollY = minInt(m.lastMaxScroll, m.ScrollY+1)
		return true, false
	case tcell.KeyPgUp:
		m.ScrollY = maxInt(0, m.ScrollY-8)
		return true, false
	case tcell.KeyPgDn:
		m.ScrollY = minInt(m.lastMaxScroll, m.ScrollY+8)
		return true, false
	case tcell.KeyHome:
		m.ScrollY = 0
		return true, false
	case tcell.KeyEnd:
		m.ScrollY = m.lastMaxScroll
		return true, false
	case tcell.KeyRune:
		r := normalizeModalShortcut(ev.Rune())
		switch r {
		case 'q', 'Q':
			return false, false
		case 'y', 'Y':
			return true, m.CanCopy
		case 'k', 'K':
			m.ScrollY = maxInt(0, m.ScrollY-1)
		case 'j', 'J':
			m.ScrollY = minInt(m.lastMaxScroll, m.ScrollY+1)
		}
	}
	return true, false
}

// HandleWheel은 마우스 휠 스크롤을 반영합니다.
func (m *InspectModal) HandleWheel(delta int) {
	m.ScrollY = maxInt(0, minInt(m.lastMaxScroll, m.ScrollY+delta))
}

// Contains는 화면 좌표 (x, y)가 모달 영역 내부인지 반환합니다.
func (m *InspectModal) Contains(x, y int) bool {
	return m.lastRect.Contains(x, y)
}

type wrappedInspectLine struct {
	text    string
	isLabel bool
}

func (m *InspectModal) buildWrappedLines(innerW int) []wrappedInspectLine {
	wrapW := maxInt(16, innerW-4)
	var lines []wrappedInspectLine
	for _, f := range m.Fields {
		lines = append(lines, wrappedInspectLine{text: "■ " + SanitizeText(f.Label), isLabel: true})
		val := f.Value
		if val == "" {
			val = "-"
		}
		for _, wline := range WrapDisplayText(val, wrapW) {
			lines = append(lines, wrappedInspectLine{text: "  " + wline, isLabel: false})
		}
		lines = append(lines, wrappedInspectLine{text: "", isLabel: false})
	}
	return lines
}

// BuildIssueReportFields는 모든 실행 환경(데스크톱/SSH)에서 통일된 Issues 안내 모달 필드를 생성합니다.
func BuildIssueReportFields(versionTitle, dockerMode string) []InspectField {
	osDesc := fmt.Sprintf("%s (%s/%s)", detectOSPrettyName(), runtime.GOOS, runtime.GOARCH)
	termDesc := detectTerminalEnvSummary()
	if strings.TrimSpace(dockerMode) == "" {
		dockerMode = "확인 필요 (Rootful / Rootless)"
	}

	guide := strings.Join([]string{
		"이슈/버그 리포트 또는 기능 제안 시 아래 정보를 함께 작성해 주시면 빠른 원인 파악에 큰 도움이 됩니다.",
		"",
		"1. 현재 실행 환경 (복사 권장)",
		fmt.Sprintf("   - dockmon  : %s", versionTitle),
		fmt.Sprintf("   - OS       : %s", osDesc),
		fmt.Sprintf("   - Go       : %s", runtime.Version()),
		fmt.Sprintf("   - Docker   : %s", dockerMode),
		fmt.Sprintf("   - Terminal : %s", termDesc),
		"2. 재현 절차 (Steps to Reproduce)",
		"   - 문제 발생 전 수행한 패널 이동·클릭·단축키·실행 명령 순서",
		"3. 기대 동작 vs 실제 동작",
		"   - 예상한 결과와 실제로 발생한 오류·화면 깨짐·오동작 현상",
		"4. 참고 자료 (민감 정보 제외)",
		"   - 화면 캡처 또는 dockmon --verbose / dockmon --once --format json 출력",
	}, "\n")

	return []InspectField{
		{Label: "Issues URL", Value: "https://github.com/parkjunhong/dockmon/issues"},
		{Label: "이슈 / 버그 리포트 작성 안내", Value: guide},
		{Label: "안내", Value: "웹 브라우저에서 위 URL을 열어 이슈를 등록해 주세요. [Esc/Enter/q] 키로 닫을 수 있습니다."},
	}
}

// BuildHelpFields는 최상단 타이틀 클릭 시 표시할 단축키 및 사용 안내 필드를 생성합니다.
func BuildHelpFields(versionTitle string) []InspectField {
	return []InspectField{
		{Label: "버전 및 문서", Value: fmt.Sprintf("%s\nREADME: https://github.com/parkjunhong/dockmon/blob/main/README.md", versionTitle)},
		{Label: "패널 이동 및 리사이즈", Value: "Tab / Shift+Tab : 패널 순환\n1~4 : [1] 컨테이너 / [2] 이미지 / [3] 브릿지 / [4] 상세 이동\nShift+↑↓ / Shift+←→ / w : 패널 분할 비율 조절 (config.json 자동 저장)\n[ / ] : 긴 테이블 가로 스크롤"},
		{Label: "제어 및 모달 단축키", Value: "Enter : 선택 항목 Inspect 상세 팝업\nF2 / c : htop 스타일 컬럼 노출·순서 설정\nF3 / o : 프로그램 전체 설정 (4종 테마 포함)\n[1] S/R/D/X/L : 컨테이너 Start / Restart / Down / Stop / 실시간 로그\n[2] P/D/t/Space : 이미지 Pull / Delete / 트리·플랫 전환 / 그룹 접기\n[3] N/E/D : 브릿지 네트워크 Create / Edit / Delete\n마우스 우클릭 : 패널별 컨텍스트 메뉴\nq : 종료 확인 모달"},
	}
}

func detectOSPrettyName() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				val := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "PRETTY_NAME=")), `"'`)
				if val != "" {
					return val
				}
			}
		}
	}
	return runtime.GOOS
}

func detectTerminalEnvSummary() string {
	term := os.Getenv("TERM")
	if term == "" {
		term = "unknown"
	}
	var extras []string
	if os.Getenv("TERMINATOR_UUID") != "" {
		extras = append(extras, "Terminator")
	}
	if os.Getenv("TMUX") != "" {
		extras = append(extras, "tmux")
	}
	if os.Getenv("STY") != "" {
		extras = append(extras, "screen")
	}
	if prog := strings.TrimSpace(os.Getenv("TERM_PROGRAM")); prog != "" {
		extras = append(extras, prog)
	}
	if len(extras) > 0 {
		return fmt.Sprintf("TERM=%s (%s)", term, strings.Join(extras, ", "))
	}
	return "TERM=" + term
}
