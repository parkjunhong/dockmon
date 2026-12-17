// =======================================
// @author : parkjunhong77@gmail.com
// @title : [2] IMAGES 로컬 Docker 이미지 아카이브 파일탐색기·등록(Load) 및 선택적 태깅 모달
// @license : Apache License 2.0
// @since : 2026-12-17
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/docker"
)

type imageLoadMode int

const (
	loadModeBrowse imageLoadMode = iota
	loadModeConfirm
	loadModeDirectPath
)

// ImageLoadResult는 ImageLoadModal에서 검증을 통과한 로컬 이미지 등록 요청 결과입니다.
type ImageLoadResult struct {
	ArchivePath string
	SizeBytes   int64
	TagFullRef  string
	TagRepo     string
	TagName     string
	Duplicate   *docker.ImageRecord
}

// ImageLoadModal은 [2] IMAGES에서 로컬 Docker 이미지 아카이브를 직관적으로 탐색·선택하고
// 선택적 Repository:Tag 지정 및 직접 경로 붙여넣기를 지원하는 파일탐색기형 모달입니다.
type ImageLoadModal struct {
	ExistingImages []docker.ImageRecord

	mode imageLoadMode

	// 파일탐색기(Browse) 상태
	CurrentDirPath string
	Entries        []docker.LocalDirEntry
	Selected       int
	ScrollY        int
	ShowHidden     bool
	ArchiveOnly    bool
	FilterEditing  bool
	FilterQuery    string
	FilterCursor   int
	lastVisibleH   int
	lastClickIdx   int
	lastClickAt    time.Time

	// 선택 확인(Confirm) 및 직접 경로 입력(DirectPath) 상태
	SelectedPath   string
	SelectedSize   int64
	ActiveField    int // DirectPath: 0=Archive Path, 1=Optional Tag
	PathValue      string
	PathCursor     int
	PathViewOffset int
	TagValue       string
	TagCursor      int
	TagViewOffset  int

	HintMsg  string
	ErrorMsg string

	listRect          PanelRect
	pathRect          PanelRect
	tagRect           PanelRect
	confirmLoadRect   PanelRect
	confirmBackRect   PanelRect
	confirmCancelRect PanelRect
	lastRect          PanelRect
}

// NewImageLoadModal은 중복 태그 검사용 기존 이미지 목록과 초기 탐색 디렉토리로 ImageLoadModal을 생성합니다.
func NewImageLoadModal(existing []docker.ImageRecord, startDir string) *ImageLoadModal {
	copied := make([]docker.ImageRecord, len(existing))
	copy(copied, existing)

	resolved := docker.ResolveBrowseStartDir(startDir)
	m := &ImageLoadModal{
		ExistingImages: copied,
		mode:           loadModeBrowse,
		CurrentDirPath: resolved,
		lastVisibleH:   14,
		lastClickIdx:   -1,
	}
	m.reloadEntries("")
	return m
}

// CurrentDir은 파일탐색기가 현재 보고 있는 절대 디렉토리 경로를 반환합니다.
func (m *ImageLoadModal) CurrentDir() string {
	return m.CurrentDirPath
}

func (m *ImageLoadModal) reloadEntries(highlightName string) {
	absDir, entries, err := docker.ListLocalDirEntries(m.CurrentDirPath, m.ShowHidden, m.ArchiveOnly, m.FilterQuery)
	if err != nil {
		m.ErrorMsg = err.Error()
		return
	}
	m.CurrentDirPath = absDir
	m.Entries = entries
	m.ErrorMsg = ""

	if len(m.Entries) == 0 {
		m.Selected = 0
		m.ScrollY = 0
		return
	}

	if highlightName != "" {
		found := -1
		for i, ent := range m.Entries {
			if ent.Name == highlightName {
				found = i
				break
			}
		}
		if found >= 0 {
			m.Selected = found
			m.ensureSelectedVisible()
			return
		}
	}

	if m.Selected < 0 {
		m.Selected = 0
	}
	if m.Selected >= len(m.Entries) {
		m.Selected = len(m.Entries) - 1
	}
	m.ensureSelectedVisible()
}

func (m *ImageLoadModal) navigateToDir(targetDir, highlightName string) {
	absDir, entries, err := docker.ListLocalDirEntries(targetDir, m.ShowHidden, m.ArchiveOnly, "")
	if err != nil {
		m.ErrorMsg = err.Error()
		return
	}
	m.CurrentDirPath = absDir
	m.Entries = entries
	m.FilterEditing = false
	m.FilterQuery = ""
	m.FilterCursor = 0
	m.Selected = 0
	m.ScrollY = 0
	m.ErrorMsg = ""
	m.HintMsg = ""
	m.lastClickIdx = -1

	if highlightName != "" {
		for i, ent := range m.Entries {
			if ent.Name == highlightName {
				m.Selected = i
				break
			}
		}
	}
	m.ensureSelectedVisible()
}

func (m *ImageLoadModal) ensureSelectedVisible() {
	visH := m.lastVisibleH
	if visH <= 0 {
		visH = 10
	}
	if m.Selected < m.ScrollY {
		m.ScrollY = m.Selected
	} else if m.Selected >= m.ScrollY+visH {
		m.ScrollY = m.Selected - visH + 1
	}
	maxScroll := maxInt(0, len(m.Entries)-visH)
	if m.ScrollY > maxScroll {
		m.ScrollY = maxScroll
	}
	if m.ScrollY < 0 {
		m.ScrollY = 0
	}
}

func syncSingleLineField(val string, cursor *int, offset *int, fieldW int) {
	runes := []rune(val)
	if *cursor < 0 {
		*cursor = 0
	}
	if *cursor > len(runes) {
		*cursor = len(runes)
	}
	if fieldW <= 1 {
		*offset = 0
		return
	}
	if *cursor < *offset {
		*offset = *cursor
	} else if *cursor >= *offset+fieldW {
		*offset = *cursor - fieldW + 1
	}
	if *offset < 0 {
		*offset = 0
	}
}

func styleWithModalBg(style, modalBg tcell.Style) tcell.Style {
	_, bg, _ := modalBg.Decompose()
	return style.Background(bg)
}

func truncatePathLeft(path string, maxW int) string {
	clean := SanitizeText(path)
	if maxW <= 0 {
		return ""
	}
	if DisplayWidth(clean) <= maxW {
		return clean
	}
	if maxW <= 2 {
		return TruncateDisplay(clean, maxW, "…")
	}
	runes := []rune(clean)
	// 오른쪽 끝부분(현재 디렉토리명)이 보존되도록 왼쪽에서부터 생략
	suffix := make([]rune, 0, len(runes))
	usedW := DisplayWidth("…")
	for i := len(runes) - 1; i >= 0; i-- {
		rw := DisplayWidth(string(runes[i]))
		if usedW+rw > maxW {
			break
		}
		suffix = append(suffix, runes[i])
		usedW += rw
	}
	for i, j := 0, len(suffix)-1; i < j; i, j = i+1, j-1 {
		suffix[i], suffix[j] = suffix[j], suffix[i]
	}
	return "…" + string(suffix)
}

// Render는 좌측 대시보드 영역(areaW) 내부에 현재 모드의 ImageLoadModal을 렌더링합니다.
func (m *ImageLoadModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	switch m.mode {
	case loadModeConfirm:
		m.renderConfirm(screen, theme, areaW)
	case loadModeDirectPath:
		m.renderDirectPath(screen, theme, areaW)
	default:
		m.renderBrowse(screen, theme, areaW)
	}
}

func (m *ImageLoadModal) renderBrowse(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 92, 24)
	m.lastRect = rect
	m.pathRect = PanelRect{}
	m.tagRect = PanelRect{}
	m.confirmLoadRect = PanelRect{}
	m.confirmBackRect = PanelRect{}
	m.confirmCancelRect = PanelRect{}

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "📄 LOAD DOCKER IMAGE · 파일 선택", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	contentW := maxInt(1, innerW-2)

	// 1행: 현재 디렉토리 경로
	pathPrefix := "경로: "
	pathMaxW := maxInt(6, contentW-DisplayWidth(pathPrefix))
	pathText := pathPrefix + truncatePathLeft(m.CurrentDirPath, pathMaxW)
	DrawString(screen, rect.X+2, rect.Y+1, PadDisplay(pathText, contentW), styleWithModalBg(theme.TrafficActive, theme.ModalBg))

	// 2행: 항목 수 · 숨김/아카이브 토글 상태 또는 실시간 필터 입력줄
	statusY := rect.Y + 2
	if m.FilterEditing {
		filterLabel := fmt.Sprintf("필터: %s", m.FilterQuery)
		countHint := fmt.Sprintf("  (항목 %d개 · [Enter] 적용, [Esc] 해제)", len(m.Entries))
		DrawString(screen, rect.X+2, statusY, PadDisplay(TruncateDisplay(filterLabel+"█"+countHint, contentW, "…"), contentW), styleWithModalBg(theme.ColHeader, theme.ModalBg))
	} else {
		hiddenLabel := "숨김"
		if m.ShowHidden {
			hiddenLabel = "표시"
		}
		archLabel := "OFF"
		if m.ArchiveOnly {
			archLabel = "ON"
		}
		summary := fmt.Sprintf("항목 %d개 | 숨김파일: %s | 아카이브만: %s", len(m.Entries), hiddenLabel, archLabel)
		if m.FilterQuery != "" {
			summary += fmt.Sprintf(" | 필터: %q", m.FilterQuery)
		} else {
			summary += " ([.] 토글, [/] 필터, [a] 아카이브)"
		}
		rightPos := ""
		if len(m.Entries) > 0 && len(m.Entries) > maxInt(1, rect.H-6) {
			rightPos = fmt.Sprintf("[%d/%d]", m.Selected+1, len(m.Entries))
		}
		if rightPos != "" && contentW > DisplayWidth(rightPos)+10 {
			leftW := contentW - DisplayWidth(rightPos) - 1
			leftStr := TruncateDisplay(summary, leftW, "…")
			gap := maxInt(1, contentW-DisplayWidth(leftStr)-DisplayWidth(rightPos))
			DrawString(screen, rect.X+2, statusY, leftStr+strings.Repeat(" ", gap)+rightPos, styleWithModalBg(theme.Dim, theme.ModalBg))
		} else {
			DrawString(screen, rect.X+2, statusY, PadDisplay(TruncateDisplay(summary, contentW, "…"), contentW), styleWithModalBg(theme.Dim, theme.ModalBg))
		}
	}

	// 3행 ~ H-4행: 스크롤 가능한 파일/디렉토리 목록
	listStartY := rect.Y + 3
	listH := maxInt(3, rect.H-6)
	m.lastVisibleH = listH
	m.listRect = PanelRect{Y: listStartY, X: rect.X + 1, H: listH, W: innerW}
	m.ensureSelectedVisible()

	if len(m.Entries) == 0 {
		emptyMsg := "(표시할 항목이 없습니다)"
		if m.FilterQuery != "" {
			emptyMsg = fmt.Sprintf("필터 %q에 일치하는 항목이 없습니다 ([Esc]로 초기화)", m.FilterQuery)
		} else if m.ArchiveOnly {
			emptyMsg = "이 디렉토리에 Docker 이미지 아카이브 파일이 없습니다 ([a] 전체 보기)"
		}
		DrawString(screen, rect.X+2, listStartY, PadDisplay(TruncateDisplay(emptyMsg, contentW, "…"), contentW), styleWithModalBg(theme.Dim, theme.ModalBg))
	} else {
		for row := 0; row < listH; row++ {
			idx := m.ScrollY + row
			if idx >= len(m.Entries) {
				break
			}
			ent := m.Entries[idx]
			rowY := listStartY + row

			var leftText, rightText string
			if ent.IsParent {
				leftText = ".. (상위 디렉토리)"
				rightText = "DIR"
			} else if ent.IsDir {
				leftText = "📁 " + SanitizeText(ent.Name) + "/"
				rightText = "DIR"
			} else {
				leftText = "📄 " + SanitizeText(ent.Name)
				rightText = formatCompactBytes(ent.SizeBytes)
			}

			rightW := DisplayWidth(rightText)
			leftMaxW := maxInt(6, innerW-rightW-3)
			leftTrunc := TruncateDisplay(leftText, leftMaxW, "…")
			gap := maxInt(1, innerW-2-DisplayWidth(leftTrunc)-rightW)
			line := " " + leftTrunc + strings.Repeat(" ", gap) + rightText + " "

			var rowStyle tcell.Style
			switch {
			case idx == m.Selected:
				rowStyle = theme.RowSelected
			case ent.IsParent:
				rowStyle = styleWithModalBg(theme.ColHeader, theme.ModalBg)
			case ent.IsDir:
				rowStyle = styleWithModalBg(theme.ColHeader, theme.ModalBg)
			case ent.IsArchive:
				rowStyle = styleWithModalBg(theme.StatusUp, theme.ModalBg)
			default:
				rowStyle = theme.ModalBg
			}
			DrawString(screen, rect.X+1, rowY, PadDisplay(line, innerW), rowStyle)
		}
	}

	// H-3행: 오류 또는 현재 선택 항목 힌트 줄
	infoY := rect.Y + rect.H - 3
	switch {
	case m.ErrorMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("! "+SanitizeText(m.ErrorMsg), contentW, "…"), contentW), styleWithModalBg(theme.StatusDown, theme.ModalBg))
	case m.HintMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("> "+SanitizeText(m.HintMsg), contentW, "…"), contentW), styleWithModalBg(theme.ColHeader, theme.ModalBg))
	default:
		tip := "Tip: [~] 홈 디렉토리 · [p] 경로 직접 입력/붙여넣기 · 마우스 휠/클릭·재클릭 지원"
		if m.Selected >= 0 && m.Selected < len(m.Entries) {
			sel := m.Entries[m.Selected]
			if !sel.IsDir {
				if sel.IsArchive {
					tip = fmt.Sprintf("✓ 이미지 아카이브: %s (%s) · [Enter] 선택 및 등록 확인", sel.Name, formatArchiveBytes(sel.SizeBytes))
					DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay(tip, contentW, "…"), contentW), styleWithModalBg(theme.StatusUp, theme.ModalBg))
				} else {
					tip = fmt.Sprintf("파일: %s (%s) · [Enter] 선택 (Docker tar 아카이브 권장)", sel.Name, formatArchiveBytes(sel.SizeBytes))
					DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay(tip, contentW, "…"), contentW), styleWithModalBg(theme.Dim, theme.ModalBg))
				}
			} else {
				DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay(tip, contentW, "…"), contentW), styleWithModalBg(theme.Dim, theme.ModalBg))
			}
		} else {
			DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay(tip, contentW, "…"), contentW), styleWithModalBg(theme.Dim, theme.ModalBg))
		}
	}

	// H-2행: 하단 푸터 단축키 바
	footer := " [↑/↓] 이동  [Enter] 열기/선택  [Backspace] 상위  [.] 숨김  [/] 필터  [a] 아카이브  [p] 직접입력  [Esc] 취소 "
	if m.FilterEditing {
		footer = " [Enter] 필터 적용   [Backspace] 삭제   [Esc] 필터 초기화 "
	}
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(TruncateDisplay(footer, innerW, "…"), innerW), theme.Footer)
}

func (m *ImageLoadModal) renderConfirm(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 90, 14)
	m.lastRect = rect
	m.listRect = PanelRect{}
	m.pathRect = PanelRect{}

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "LOAD LOCAL DOCKER IMAGE · 등록 확인", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	contentW := maxInt(1, innerW-2)

	// 선택된 아카이브 요약
	filePrefix := "Archive File : "
	fileMaxW := maxInt(10, contentW-DisplayWidth(filePrefix))
	DrawString(screen, rect.X+2, rect.Y+2, filePrefix, styleWithModalBg(theme.ColHeader, theme.ModalBg))
	DrawString(screen, rect.X+2+DisplayWidth(filePrefix), rect.Y+2, PadDisplay(truncatePathLeft(m.SelectedPath, fileMaxW), fileMaxW), styleWithModalBg(theme.StatusUp, theme.ModalBg))

	sizeLine := fmt.Sprintf("File Size    : %s (%s)", formatArchiveBytes(m.SelectedSize), filepath.Base(m.SelectedPath))
	DrawString(screen, rect.X+2, rect.Y+3, PadDisplay(TruncateDisplay(sizeLine, contentW, "…"), contentW), theme.ModalBg)

	// 선택적 태그 입력 필드
	fieldX := rect.X + 17
	fieldW := maxInt(20, innerW-19)
	tagY := rect.Y + 5
	m.tagRect = PanelRect{Y: tagY, X: fieldX, H: 1, W: fieldW}
	syncSingleLineField(m.TagValue, &m.TagCursor, &m.TagViewOffset, fieldW)
	m.renderInputField(screen, theme, rect.X+2, tagY, "Tag (Option) : ", m.TagValue, m.TagCursor, m.TagViewOffset, fieldX, fieldW, true)

	if m.TagValue == "" {
		DrawString(
			screen,
			rect.X+2,
			rect.Y+6,
			PadDisplay(TruncateDisplay("비워두고 [Enter]를 누르면 아카이브 내장 태그를 유지한 채 즉시 등록합니다.", contentW, "…"), contentW),
			styleWithModalBg(theme.Dim, theme.ModalBg),
		)
	} else {
		DrawString(
			screen,
			rect.X+2,
			rect.Y+6,
			PadDisplay(TruncateDisplay("로드 완료 후 지정한 Repository:Tag를 추가로 부여합니다.", contentW, "…"), contentW),
			styleWithModalBg(theme.ColHeader, theme.ModalBg),
		)
	}

	// 오류 또는 확장자 경고 줄
	infoY := rect.Y + 8
	switch {
	case m.ErrorMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("! "+SanitizeText(m.ErrorMsg), contentW, "…"), contentW), styleWithModalBg(theme.StatusDown, theme.ModalBg))
	case !docker.IsLikelyImageArchiveName(filepath.Base(m.SelectedPath)):
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("참고: 일반 확장자 파일입니다. 유효한 Docker tar 아카이브인 경우에만 로드됩니다.", contentW, "…"), contentW), styleWithModalBg(theme.StatusWarn, theme.ModalBg))
	default:
		DrawString(screen, rect.X+2, infoY, PadDisplay("✓ 로컬 아카이브 검증 완료 · [Enter]로 등록(Load) 시작", contentW), styleWithModalBg(theme.StatusUp, theme.ModalBg))
	}

	// 클릭 가능한 액션 버튼
	btnY := rect.Y + 10
	loadLbl := " [ 등록(Load) ] "
	backLbl := " [ 뒤로(탐색) ] "
	cancelLbl := " [ 취소 ] "
	loadW := DisplayWidth(loadLbl)
	backW := DisplayWidth(backLbl)
	cancelW := DisplayWidth(cancelLbl)
	bx := rect.X + 2
	m.confirmLoadRect = PanelRect{Y: btnY, X: bx, H: 1, W: loadW}
	DrawString(screen, bx, btnY, loadLbl, theme.TabActive)
	bx += loadW + 2
	m.confirmBackRect = PanelRect{Y: btnY, X: bx, H: 1, W: backW}
	DrawString(screen, bx, btnY, backLbl, theme.ActionBar)
	bx += backW + 2
	m.confirmCancelRect = PanelRect{Y: btnY, X: bx, H: 1, W: cancelW}
	DrawString(screen, bx, btnY, cancelLbl, theme.ActionBar)

	footer := " [Enter] 등록(Load) 시작   [Esc] 파일탐색기로 돌아가기   [Click] 버튼/태그 편집 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(TruncateDisplay(footer, innerW, "…"), innerW), theme.Footer)
}

func (m *ImageLoadModal) renderDirectPath(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 90, 12)
	m.lastRect = rect
	m.listRect = PanelRect{}
	m.confirmLoadRect = PanelRect{}
	m.confirmBackRect = PanelRect{}
	m.confirmCancelRect = PanelRect{}

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "LOAD LOCAL DOCKER IMAGE · 경로 직접 입력", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	contentW := maxInt(1, innerW-2)
	DrawString(
		screen,
		rect.X+2,
		rect.Y+1,
		TruncateDisplay("아카이브 경로 직접 입력 또는 'docker load -i ...' 붙여넣기 ([Esc]로 파일탐색기 복귀)", contentW, "…"),
		styleWithModalBg(theme.Dim, theme.ModalBg),
	)

	fieldX := rect.X + 17
	fieldW := maxInt(20, innerW-19)

	pathY := rect.Y + 3
	m.pathRect = PanelRect{Y: pathY, X: fieldX, H: 1, W: fieldW}
	syncSingleLineField(m.PathValue, &m.PathCursor, &m.PathViewOffset, fieldW)
	m.renderInputField(screen, theme, rect.X+2, pathY, "Archive Path : ", m.PathValue, m.PathCursor, m.PathViewOffset, fieldX, fieldW, m.ActiveField == 0)

	tagY := rect.Y + 5
	m.tagRect = PanelRect{Y: tagY, X: fieldX, H: 1, W: fieldW}
	syncSingleLineField(m.TagValue, &m.TagCursor, &m.TagViewOffset, fieldW)
	m.renderInputField(screen, theme, rect.X+2, tagY, "Tag (Option) : ", m.TagValue, m.TagCursor, m.TagViewOffset, fieldX, fieldW, m.ActiveField == 1)

	if m.TagValue == "" && m.ActiveField != 1 {
		DrawString(
			screen,
			fieldX,
			tagY,
			TruncateDisplay("(비워두면 아카이브 내장 태그 유지 · 예: myorg/app:1.0)", fieldW, "…"),
			styleWithModalBg(theme.Dim, theme.ModalBg),
		)
	}

	infoY := rect.Y + 7
	switch {
	case m.ErrorMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("! "+SanitizeText(m.ErrorMsg), contentW, "…"), contentW), styleWithModalBg(theme.StatusDown, theme.ModalBg))
	case m.HintMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay(TruncateDisplay("> "+SanitizeText(m.HintMsg), contentW, "…"), contentW), styleWithModalBg(theme.ColHeader, theme.ModalBg))
	default:
		if _, sz, ok := docker.InspectLocalArchive(m.PathValue); ok {
			DrawString(
				screen,
				rect.X+2,
				infoY,
				PadDisplay(fmt.Sprintf("✓ 로컬 아카이브 확인 완료 (%s)", formatArchiveBytes(sz)), contentW),
				styleWithModalBg(theme.StatusUp, theme.ModalBg),
			)
		} else {
			DrawString(
				screen,
				rect.X+2,
				infoY,
				PadDisplay("Tip: [Tab] 경로 자동완성, [↑/↓] 필드 이동, [Esc] 파일탐색기로 돌아가기", contentW),
				styleWithModalBg(theme.Dim, theme.ModalBg),
			)
		}
	}

	footer := " [Tab] 경로 자동완성   [↑/↓/Click] 필드 이동   [Enter] 등록(Load)   [Esc] 파일탐색기로 복귀 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(TruncateDisplay(footer, innerW, "…"), innerW), theme.Footer)
}

func (m *ImageLoadModal) renderInputField(
	screen tcell.Screen,
	theme Theme,
	labelX, y int,
	label, val string,
	cursor, offset, fieldX, fieldW int,
	active bool,
) {
	lblStyle := styleWithModalBg(theme.Dim, theme.ModalBg)
	boxStyle := theme.ModalBg
	if active {
		lblStyle = styleWithModalBg(theme.ColHeader, theme.ModalBg)
		boxStyle = theme.RowSelected
	}
	DrawString(screen, labelX, y, label, lblStyle)

	runes := []rune(val)
	end := minInt(len(runes), offset+fieldW)
	vis := ""
	if offset < end {
		vis = string(runes[offset:end])
	}
	DrawString(screen, fieldX, y, vis+strings.Repeat(" ", maxInt(0, fieldW-DisplayWidth(vis))), boxStyle)

	if active {
		curRel := cursor - offset
		if curRel >= 0 && curRel < fieldW {
			curCh := " "
			if cursor < len(runes) {
				curCh = string(runes[cursor])
			}
			DrawString(screen, fieldX+curRel, y, curCh, theme.TabActive)
		}
	}
}

// HandleWheel은 파일탐색기 목록에서 마우스 휠 스크롤을 처리합니다.
func (m *ImageLoadModal) HandleWheel(delta int) {
	if m.mode != loadModeBrowse || len(m.Entries) == 0 || delta == 0 {
		return
	}
	m.Selected += delta
	if m.Selected < 0 {
		m.Selected = 0
	}
	if m.Selected >= len(m.Entries) {
		m.Selected = len(m.Entries) - 1
	}
	m.ensureSelectedVisible()
}

// HandleClick은 좌클릭 이벤트를 처리하고 (모달 유지 여부, 검증 통과된 ImageLoadResult)를 반환합니다.
func (m *ImageLoadModal) HandleClick(x, y int) (keepOpen bool, result *ImageLoadResult) {
	switch m.mode {
	case loadModeBrowse:
		if m.listRect.Contains(x, y) && len(m.Entries) > 0 {
			idx := m.ScrollY + (y - m.listRect.Y)
			if idx >= 0 && idx < len(m.Entries) {
				now := time.Now()
				reclicked := idx == m.Selected && (m.lastClickIdx == idx || now.Sub(m.lastClickAt) <= 450*time.Millisecond)
				m.Selected = idx
				m.ensureSelectedVisible()
				m.lastClickIdx = idx
				m.lastClickAt = now
				if reclicked {
					m.activateSelectedEntry()
				}
			}
		}
		return true, nil

	case loadModeConfirm:
		if m.confirmLoadRect.Contains(x, y) {
			return m.submitConfirm()
		}
		if m.confirmBackRect.Contains(x, y) {
			m.mode = loadModeBrowse
			m.ErrorMsg = ""
			m.HintMsg = ""
			return true, nil
		}
		if m.confirmCancelRect.Contains(x, y) {
			return false, nil
		}
		if m.tagRect.Contains(x, y) {
			target := m.TagViewOffset + (x - m.tagRect.X)
			m.TagCursor = clampIndex(target, len([]rune(m.TagValue))+1)
		}
		return true, nil

	case loadModeDirectPath:
		if m.pathRect.Contains(x, y) {
			m.ActiveField = 0
			target := m.PathViewOffset + (x - m.pathRect.X)
			m.PathCursor = clampIndex(target, len([]rune(m.PathValue))+1)
		} else if m.tagRect.Contains(x, y) {
			m.ActiveField = 1
			target := m.TagViewOffset + (x - m.tagRect.X)
			m.TagCursor = clampIndex(target, len([]rune(m.TagValue))+1)
		}
		return true, nil
	}
	return true, nil
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 검증 통과된 ImageLoadResult 포인터)를 반환합니다.
func (m *ImageLoadModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, result *ImageLoadResult) {
	if ev == nil {
		return true, nil
	}
	switch m.mode {
	case loadModeConfirm:
		return m.handleConfirmKey(ev)
	case loadModeDirectPath:
		return m.handleDirectPathKey(ev)
	default:
		return m.handleBrowseKey(ev)
	}
}

func (m *ImageLoadModal) handleBrowseKey(ev *tcell.EventKey) (bool, *ImageLoadResult) {
	if m.FilterEditing {
		return m.handleFilterInputKey(ev)
	}

	switch ev.Key() {
	case tcell.KeyEscape:
		if m.FilterQuery != "" {
			m.FilterQuery = ""
			m.FilterCursor = 0
			m.reloadEntries("")
			return true, nil
		}
		return false, nil
	case tcell.KeyUp:
		m.moveSelection(-1)
		return true, nil
	case tcell.KeyDown:
		m.moveSelection(1)
		return true, nil
	case tcell.KeyPgUp:
		m.moveSelection(-maxInt(1, m.lastVisibleH))
		return true, nil
	case tcell.KeyPgDn:
		m.moveSelection(maxInt(1, m.lastVisibleH))
		return true, nil
	case tcell.KeyHome:
		m.Selected = 0
		m.ensureSelectedVisible()
		return true, nil
	case tcell.KeyEnd:
		if len(m.Entries) > 0 {
			m.Selected = len(m.Entries) - 1
			m.ensureSelectedVisible()
		}
		return true, nil
	case tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyLeft:
		m.goParentDir()
		return true, nil
	case tcell.KeyRight:
		if m.Selected >= 0 && m.Selected < len(m.Entries) && m.Entries[m.Selected].IsDir {
			m.activateSelectedEntry()
		}
		return true, nil
	case tcell.KeyEnter:
		m.activateSelectedEntry()
		return true, nil
	case tcell.KeyTab:
		m.enterDirectPathMode()
		return true, nil
	case tcell.KeyRune:
		r := ev.Rune()
		switch r {
		case '.':
			m.ShowHidden = !m.ShowHidden
			m.reloadEntries(m.selectedName())
			return true, nil
		case '/':
			m.FilterEditing = true
			m.FilterCursor = len([]rune(m.FilterQuery))
			m.ErrorMsg = ""
			return true, nil
		case '~':
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				m.navigateToDir(home, "")
			}
			return true, nil
		case 'a', 'A', 'ㅁ':
			m.ArchiveOnly = !m.ArchiveOnly
			m.reloadEntries(m.selectedName())
			return true, nil
		case 'p', 'P', 'ㅔ':
			m.enterDirectPathMode()
			return true, nil
		case 'j', 'ㅓ':
			m.moveSelection(1)
			return true, nil
		case 'k', 'ㅏ':
			m.moveSelection(-1)
			return true, nil
		}
	}
	return true, nil
}

func (m *ImageLoadModal) handleFilterInputKey(ev *tcell.EventKey) (bool, *ImageLoadResult) {
	switch ev.Key() {
	case tcell.KeyEscape:
		m.FilterEditing = false
		m.FilterQuery = ""
		m.FilterCursor = 0
		m.reloadEntries("")
		return true, nil
	case tcell.KeyEnter:
		m.FilterEditing = false
		return true, nil
	case tcell.KeyUp:
		m.moveSelection(-1)
		return true, nil
	case tcell.KeyDown:
		m.moveSelection(1)
		return true, nil
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		runes := []rune(m.FilterQuery)
		if len(runes) > 0 {
			m.FilterQuery = string(runes[:len(runes)-1])
			m.FilterCursor = len(runes) - 1
			m.reloadEntries("")
		}
		return true, nil
	case tcell.KeyCtrlU:
		m.FilterQuery = ""
		m.FilterCursor = 0
		m.reloadEntries("")
		return true, nil
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= 32 && r != 127 {
			m.FilterQuery += string(r)
			m.FilterCursor = len([]rune(m.FilterQuery))
			m.reloadEntries("")
		}
		return true, nil
	}
	return true, nil
}

func (m *ImageLoadModal) selectedName() string {
	if m.Selected >= 0 && m.Selected < len(m.Entries) {
		return m.Entries[m.Selected].Name
	}
	return ""
}

func (m *ImageLoadModal) moveSelection(delta int) {
	if len(m.Entries) == 0 {
		return
	}
	m.Selected += delta
	if m.Selected < 0 {
		m.Selected = 0
	}
	if m.Selected >= len(m.Entries) {
		m.Selected = len(m.Entries) - 1
	}
	m.ErrorMsg = ""
	m.ensureSelectedVisible()
}

func (m *ImageLoadModal) goParentDir() {
	parent := filepath.Dir(m.CurrentDirPath)
	if parent == m.CurrentDirPath {
		return
	}
	prevName := filepath.Base(m.CurrentDirPath)
	m.navigateToDir(parent, prevName)
}

func (m *ImageLoadModal) activateSelectedEntry() {
	if m.Selected < 0 || m.Selected >= len(m.Entries) {
		return
	}
	ent := m.Entries[m.Selected]
	if ent.IsParent {
		m.goParentDir()
		return
	}
	if ent.IsDir {
		m.navigateToDir(ent.FullPath, "")
		return
	}

	absPath, sizeBytes, err := docker.ValidateImageLoadPath(ent.FullPath)
	if err != nil {
		m.ErrorMsg = err.Error()
		return
	}
	m.SelectedPath = absPath
	m.SelectedSize = sizeBytes
	m.ErrorMsg = ""
	m.HintMsg = ""
	m.mode = loadModeConfirm
}

func (m *ImageLoadModal) enterDirectPathMode() {
	m.mode = loadModeDirectPath
	m.ActiveField = 0
	m.ErrorMsg = ""
	m.HintMsg = ""
	if m.PathValue == "" && m.CurrentDirPath != "" {
		base := m.CurrentDirPath
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		m.PathValue = base
		m.PathCursor = len([]rune(m.PathValue))
	}
}

func (m *ImageLoadModal) handleConfirmKey(ev *tcell.EventKey) (bool, *ImageLoadResult) {
	switch ev.Key() {
	case tcell.KeyEscape:
		m.mode = loadModeBrowse
		m.ErrorMsg = ""
		m.HintMsg = ""
		return true, nil
	case tcell.KeyEnter:
		return m.submitConfirm()
	}
	editSingleLineKey(ev, &m.TagValue, &m.TagCursor, func() {
		m.ErrorMsg = ""
		m.HintMsg = ""
	})
	return true, nil
}

func (m *ImageLoadModal) submitConfirm() (bool, *ImageLoadResult) {
	absPath, sizeBytes, err := docker.ValidateImageLoadPath(m.SelectedPath)
	if err != nil {
		m.ErrorMsg = err.Error()
		return true, nil
	}
	return m.buildResultWithTag(absPath, sizeBytes)
}

func (m *ImageLoadModal) handleDirectPathKey(ev *tcell.EventKey) (bool, *ImageLoadResult) {
	switch ev.Key() {
	case tcell.KeyEscape:
		// 직접 입력한 값이 디렉토리이면 탐색기도 해당 위치로 동기화하여 복귀
		if norm := docker.NormalizeLocalFilePath(m.PathValue); norm != "" {
			if st, err := os.Stat(norm); err == nil && st.IsDir() {
				m.navigateToDir(norm, "")
			}
		}
		m.mode = loadModeBrowse
		m.ErrorMsg = ""
		m.HintMsg = ""
		return true, nil
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyBacktab:
		m.ActiveField = (m.ActiveField + 1) % 2
		m.HintMsg = ""
		return true, nil
	case tcell.KeyTab:
		if m.ActiveField == 0 {
			completed, cands := docker.CompleteLocalFilePath(m.PathValue)
			if completed != m.PathValue {
				m.PathValue = completed
				m.PathCursor = len([]rune(m.PathValue))
				m.ErrorMsg = ""
			}
			if len(cands) > 1 {
				m.HintMsg = "후보: " + strings.Join(cands, "  ")
			} else if len(cands) == 0 {
				m.HintMsg = "일치하는 로컬 파일 또는 디렉토리가 없습니다."
			} else {
				m.HintMsg = ""
			}
			return true, nil
		}
		m.ActiveField = 0
		m.HintMsg = ""
		return true, nil
	case tcell.KeyEnter:
		absPath, sizeBytes, err := docker.ValidateImageLoadPath(m.PathValue)
		if err != nil {
			m.ActiveField = 0
			m.ErrorMsg = err.Error()
			return true, nil
		}
		m.CurrentDirPath = filepath.Dir(absPath)
		return m.buildResultWithTag(absPath, sizeBytes)
	}

	valPtr, curPtr := m.activeFieldPointers()
	editSingleLineKey(ev, valPtr, curPtr, func() {
		m.ErrorMsg = ""
		m.HintMsg = ""
	})
	return true, nil
}

func (m *ImageLoadModal) buildResultWithTag(absPath string, sizeBytes int64) (bool, *ImageLoadResult) {
	tagFull, tagRepo, tagName, err := docker.ValidateImageTagRef(m.TagValue)
	if err != nil {
		if m.mode == loadModeDirectPath {
			m.ActiveField = 1
		}
		m.ErrorMsg = err.Error()
		return true, nil
	}
	var dup *docker.ImageRecord
	if tagRepo != "" {
		dup = docker.FindExistingImage(m.ExistingImages, tagRepo, tagName)
	}
	return false, &ImageLoadResult{
		ArchivePath: absPath,
		SizeBytes:   sizeBytes,
		TagFullRef:  tagFull,
		TagRepo:     tagRepo,
		TagName:     tagName,
		Duplicate:   dup,
	}
}

func (m *ImageLoadModal) activeFieldPointers() (*string, *int) {
	if m.ActiveField == 1 {
		return &m.TagValue, &m.TagCursor
	}
	return &m.PathValue, &m.PathCursor
}

func editSingleLineKey(ev *tcell.EventKey, valPtr *string, curPtr *int, onChanged func()) {
	runes := []rune(*valPtr)
	*curPtr = clampIndex(*curPtr, len(runes)+1)

	switch ev.Key() {
	case tcell.KeyLeft:
		if *curPtr > 0 {
			*curPtr--
		}
	case tcell.KeyRight:
		if *curPtr < len(runes) {
			*curPtr++
		}
	case tcell.KeyHome, tcell.KeyCtrlA:
		*curPtr = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		*curPtr = len(runes)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if *curPtr > 0 {
			runes = append(runes[:*curPtr-1], runes[*curPtr:]...)
			*valPtr = string(runes)
			*curPtr--
			if onChanged != nil {
				onChanged()
			}
		}
	case tcell.KeyDelete:
		if *curPtr < len(runes) {
			runes = append(runes[:*curPtr], runes[*curPtr+1:]...)
			*valPtr = string(runes)
			if onChanged != nil {
				onChanged()
			}
		}
	case tcell.KeyCtrlU:
		if *curPtr > 0 {
			*valPtr = string(runes[*curPtr:])
			*curPtr = 0
			if onChanged != nil {
				onChanged()
			}
		}
	case tcell.KeyCtrlK:
		if *curPtr < len(runes) {
			*valPtr = string(runes[:*curPtr])
			if onChanged != nil {
				onChanged()
			}
		}
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= 32 && r != 127 {
			updated := make([]rune, 0, len(runes)+1)
			updated = append(updated, runes[:*curPtr]...)
			updated = append(updated, r)
			updated = append(updated, runes[*curPtr:]...)
			*valPtr = string(updated)
			*curPtr++
			if onChanged != nil {
				onChanged()
			}
		}
	}
}

func formatCompactBytes(b int64) string {
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	fb := float64(b)
	switch {
	case fb >= gb:
		return fmt.Sprintf("%.1fG", fb/gb)
	case fb >= mb:
		return fmt.Sprintf("%.1fM", fb/mb)
	case fb >= kb:
		return fmt.Sprintf("%.1fK", fb/kb)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func formatArchiveBytes(b int64) string {
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	fb := float64(b)
	switch {
	case fb >= gb:
		return fmt.Sprintf("%.2f GiB", fb/gb)
	case fb >= mb:
		return fmt.Sprintf("%.1f MiB", fb/mb)
	case fb >= kb:
		return fmt.Sprintf("%.1f KiB", fb/kb)
	default:
		return fmt.Sprintf("%d B", b)
	}
}
