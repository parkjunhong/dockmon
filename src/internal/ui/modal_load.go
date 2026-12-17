// =======================================
// @author : parkjunhong77@gmail.com
// @title : [2] IMAGES 로컬 Docker 이미지 아카이브 등록(Load) 및 선택적 태깅 모달
// @license : Apache License 2.0
// @since : 2026-12-17
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/docker"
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

// ImageLoadModal은 로컬 이미지 아카이브(.tar/.tar.gz/.tgz/.tar.xz/.tar.bz2) 경로 입력,
// Tab 경로 자동완성, 실시간 파일 크기 미리보기 및 선택적 Repository:Tag 부여를 제공합니다.
type ImageLoadModal struct {
	ExistingImages []docker.ImageRecord
	ActiveField    int // 0: Archive Path, 1: Optional Tag
	PathValue      string
	PathCursor     int
	PathViewOffset int
	TagValue       string
	TagCursor      int
	TagViewOffset  int
	HintMsg        string
	ErrorMsg       string

	pathRect PanelRect
	tagRect  PanelRect
	lastRect PanelRect
}

// NewImageLoadModal은 중복 태그 검사용 기존 로컬 이미지 목록으로 ImageLoadModal을 생성합니다.
func NewImageLoadModal(existing []docker.ImageRecord) *ImageLoadModal {
	copied := make([]docker.ImageRecord, len(existing))
	copy(copied, existing)
	return &ImageLoadModal{
		ExistingImages: copied,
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

// Render는 좌측 대시보드 영역(areaW) 내부에 ImageLoadModal을 렌더링합니다.
func (m *ImageLoadModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 90, 12)
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "LOAD LOCAL DOCKER IMAGE", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	DrawString(
		screen,
		rect.X+2,
		rect.Y+1,
		TruncateDisplay("커스텀/내부 이미지 아카이브(.tar/.tar.gz/.tgz/.tar.xz) 등록 ('docker load -i ...' 붙여넣기 가능)", maxInt(1, innerW-2), "…"),
		theme.Dim,
	)

	fieldX := rect.X + 17
	fieldW := maxInt(20, innerW-19)

	// Field 0: Archive Path
	pathY := rect.Y + 3
	m.pathRect = PanelRect{Y: pathY, X: fieldX, H: 1, W: fieldW}
	syncSingleLineField(m.PathValue, &m.PathCursor, &m.PathViewOffset, fieldW)
	m.renderInputField(screen, theme, rect.X+2, pathY, "Archive Path : ", m.PathValue, m.PathCursor, m.PathViewOffset, fieldX, fieldW, m.ActiveField == 0)

	// Field 1: Optional Tag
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
			theme.Dim,
		)
	}

	// 실시간 상태/오류/자동완성 후보 영역
	infoY := rect.Y + 7
	infoW := maxInt(1, innerW-2)
	switch {
	case m.ErrorMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay("! "+SanitizeText(m.ErrorMsg), infoW), theme.StatusDown)
	case m.HintMsg != "":
		DrawString(screen, rect.X+2, infoY, PadDisplay("> "+SanitizeText(m.HintMsg), infoW), theme.ColHeader)
	default:
		if _, sz, ok := docker.InspectLocalArchive(m.PathValue); ok {
			DrawString(
				screen,
				rect.X+2,
				infoY,
				PadDisplay(fmt.Sprintf("✓ 로컬 아카이브 확인 완료 (%s)", formatArchiveBytes(sz)), infoW),
				theme.ActionOK,
			)
		} else {
			DrawString(
				screen,
				rect.X+2,
				infoY,
				PadDisplay("Tip: Archive Path에서 [Tab]으로 로컬 경로/파일 자동완성, [↑/↓]로 필드 전환", infoW),
				theme.Dim,
			)
		}
	}

	footer := " [Tab] 경로 자동완성   [↑/↓/Click] 필드 이동   [Enter] 등록(Load)   [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

func (m *ImageLoadModal) renderInputField(
	screen tcell.Screen,
	theme Theme,
	labelX, y int,
	label, val string,
	cursor, offset, fieldX, fieldW int,
	active bool,
) {
	lblStyle := theme.Dim
	boxStyle := theme.ModalBg
	if active {
		lblStyle = theme.ColHeader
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

// HandleClick은 입력 필드 좌클릭 시 해당 필드로 포커스를 전환하고 클릭 위치로 커서를 이동합니다.
func (m *ImageLoadModal) HandleClick(x, y int) bool {
	if m.pathRect.Contains(x, y) {
		m.ActiveField = 0
		target := m.PathViewOffset + (x - m.pathRect.X)
		m.PathCursor = clampIndex(target, len([]rune(m.PathValue))+1)
		return true
	}
	if m.tagRect.Contains(x, y) {
		m.ActiveField = 1
		target := m.TagViewOffset + (x - m.tagRect.X)
		m.TagCursor = clampIndex(target, len([]rune(m.TagValue))+1)
		return true
	}
	return m.lastRect.Contains(x, y)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 검증 통과된 ImageLoadResult 포인터)를 반환합니다.
func (m *ImageLoadModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, result *ImageLoadResult) {
	if ev == nil {
		return true, nil
	}

	switch ev.Key() {
	case tcell.KeyEscape:
		return false, nil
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
		tagFull, tagRepo, tagName, err := docker.ValidateImageTagRef(m.TagValue)
		if err != nil {
			m.ActiveField = 1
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

	valPtr, curPtr := m.activeFieldPointers()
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
			m.ErrorMsg = ""
			m.HintMsg = ""
		}
	case tcell.KeyDelete:
		if *curPtr < len(runes) {
			runes = append(runes[:*curPtr], runes[*curPtr+1:]...)
			*valPtr = string(runes)
			m.ErrorMsg = ""
			m.HintMsg = ""
		}
	case tcell.KeyCtrlU:
		if *curPtr > 0 {
			*valPtr = string(runes[*curPtr:])
			*curPtr = 0
			m.ErrorMsg = ""
			m.HintMsg = ""
		}
	case tcell.KeyCtrlK:
		if *curPtr < len(runes) {
			*valPtr = string(runes[:*curPtr])
			m.ErrorMsg = ""
			m.HintMsg = ""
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
			m.ErrorMsg = ""
			m.HintMsg = ""
		}
	}
	return true, nil
}

func (m *ImageLoadModal) activeFieldPointers() (*string, *int) {
	if m.ActiveField == 1 {
		return &m.TagValue, &m.TagCursor
	}
	return &m.PathValue, &m.PathCursor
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
