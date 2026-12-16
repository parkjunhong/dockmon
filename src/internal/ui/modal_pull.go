// =======================================
// @author : parkjunhong77@gmail.com
// @title : [2] IMAGES 이미지 Pull 입력·중간 커서 편집 및 중복 검증 모달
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
	"github.com/parkjunhong/dockmon/src/internal/docker"
)

// ImagePullResult는 ImagePullModal에서 검증을 통과한 Pull 요청 결과입니다.
type ImagePullResult struct {
	FullRef    string
	Repository string
	Tag        string
	Duplicate  *docker.ImageRecord
	Suspicious bool
}

// ImagePullModal은 중간 커서 편집(마우스 클릭/화살표/Home/End/Del/BS/Ctrl+U/Ctrl+K)과
// 'docker pull ' 접두어 자동 제거·중복·:sha256- 검증을 제공하는 Pull 입력 모달입니다.
type ImagePullModal struct {
	ExistingImages []docker.ImageRecord
	Value          string
	Cursor         int
	ViewOffset     int
	ErrorMsg       string

	fieldRect PanelRect
	lastRect  PanelRect
}

// NewImagePullModal은 중복 검사용 기존 로컬 이미지 목록으로 ImagePullModal을 생성합니다.
func NewImagePullModal(existing []docker.ImageRecord) *ImagePullModal {
	copied := make([]docker.ImageRecord, len(existing))
	copy(copied, existing)
	return &ImagePullModal{
		ExistingImages: copied,
	}
}

func (m *ImagePullModal) syncViewport(fieldW int) {
	runes := []rune(m.Value)
	if m.Cursor < 0 {
		m.Cursor = 0
	}
	if m.Cursor > len(runes) {
		m.Cursor = len(runes)
	}
	if fieldW <= 1 {
		m.ViewOffset = 0
		return
	}
	if m.Cursor < m.ViewOffset {
		m.ViewOffset = m.Cursor
	} else if m.Cursor >= m.ViewOffset+fieldW {
		m.ViewOffset = m.Cursor - fieldW + 1
	}
	if m.ViewOffset < 0 {
		m.ViewOffset = 0
	}
}

// Render는 좌측 대시보드 영역(areaW) 내부에 ImagePullModal을 렌더링합니다.
func (m *ImagePullModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 86, 10)
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.BorderFocus, "PULL DOCKER IMAGE", theme.TabActive)

	innerW := maxInt(1, rect.W-2)
	DrawString(
		screen,
		rect.X+2,
		rect.Y+1,
		TruncateDisplay("예시: nginx:latest, ghcr.io/org/app:1.0 ('docker pull ...' 그대로 붙여넣기 가능)", maxInt(1, innerW-2), "…"),
		theme.Dim,
	)

	fieldY := rect.Y + 3
	fieldX := rect.X + 13
	fieldW := maxInt(20, innerW-15)
	m.fieldRect = PanelRect{Y: fieldY, X: fieldX, H: 1, W: fieldW}
	m.syncViewport(fieldW)

	DrawString(screen, rect.X+2, fieldY, "Image Ref: ", theme.ColHeader)

	runes := []rune(m.Value)
	end := minInt(len(runes), m.ViewOffset+fieldW)
	vis := ""
	if m.ViewOffset < end {
		vis = string(runes[m.ViewOffset:end])
	}
	DrawString(screen, fieldX, fieldY, vis+strings.Repeat(" ", maxInt(0, fieldW-DisplayWidth(vis))), theme.RowSelected)

	curRel := m.Cursor - m.ViewOffset
	if curRel >= 0 && curRel < fieldW {
		curCh := " "
		if m.Cursor < len(runes) {
			curCh = string(runes[m.Cursor])
		}
		DrawString(screen, fieldX+curRel, fieldY, curCh, theme.TabActive)
	}

	if m.ErrorMsg != "" {
		DrawString(screen, rect.X+2, rect.Y+5, PadDisplay("! "+SanitizeText(m.ErrorMsg), maxInt(1, innerW-2)), theme.StatusDown)
	}

	footer := " [←/→/Home/End/Click] 커서   [BS/Del/Ctrl+U/K] 편집   [Enter] 다운로드   [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleClick은 입력 필드 내부 좌클릭 시 해당 문자 위치로 커서를 이동합니다.
func (m *ImagePullModal) HandleClick(x, y int) bool {
	if !m.fieldRect.Contains(x, y) {
		return m.lastRect.Contains(x, y)
	}
	target := m.ViewOffset + (x - m.fieldRect.X)
	runes := []rune(m.Value)
	if target < 0 {
		target = 0
	}
	if target > len(runes) {
		target = len(runes)
	}
	m.Cursor = target
	return true
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 검증 통과된 ImagePullResult 포인터)를 반환합니다.
func (m *ImagePullModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, result *ImagePullResult) {
	if ev == nil {
		return true, nil
	}
	runes := []rune(m.Value)
	m.Cursor = clampIndex(m.Cursor, len(runes)+1)

	switch ev.Key() {
	case tcell.KeyEscape:
		return false, nil
	case tcell.KeyEnter:
		fullRef, repo, tag, err := docker.ValidateImagePullRef(m.Value)
		if err != nil {
			m.ErrorMsg = err.Error()
			return true, nil
		}
		dup := docker.FindExistingImage(m.ExistingImages, repo, tag)
		return false, &ImagePullResult{
			FullRef:    fullRef,
			Repository: repo,
			Tag:        tag,
			Duplicate:  dup,
			Suspicious: docker.IsSuspiciousSHA256Tag(tag),
		}
	case tcell.KeyLeft:
		if m.Cursor > 0 {
			m.Cursor--
		}
	case tcell.KeyRight:
		if m.Cursor < len(runes) {
			m.Cursor++
		}
	case tcell.KeyHome, tcell.KeyCtrlA:
		m.Cursor = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		m.Cursor = len(runes)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if m.Cursor > 0 {
			runes = append(runes[:m.Cursor-1], runes[m.Cursor:]...)
			m.Value = string(runes)
			m.Cursor--
			m.ErrorMsg = ""
		}
	case tcell.KeyDelete:
		if m.Cursor < len(runes) {
			runes = append(runes[:m.Cursor], runes[m.Cursor+1:]...)
			m.Value = string(runes)
			m.ErrorMsg = ""
		}
	case tcell.KeyCtrlU:
		if m.Cursor > 0 {
			m.Value = string(runes[m.Cursor:])
			m.Cursor = 0
			m.ErrorMsg = ""
		}
	case tcell.KeyCtrlK:
		if m.Cursor < len(runes) {
			m.Value = string(runes[:m.Cursor])
			m.ErrorMsg = ""
		}
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= 32 && r != 127 {
			updated := make([]rune, 0, len(runes)+1)
			updated = append(updated, runes[:m.Cursor]...)
			updated = append(updated, r)
			updated = append(updated, runes[m.Cursor:]...)
			m.Value = string(updated)
			m.Cursor++
			m.ErrorMsg = ""
		}
	}
	return true, nil
}
