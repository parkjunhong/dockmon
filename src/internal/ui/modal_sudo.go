// =======================================
// @author : parkjunhong77@gmail.com
// @title : TUI 내 마스킹(*) 입력 기반 sudo 보안 인증 모달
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
	"os/user"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// SudoPasswordModal은 TUI를 이탈하지 않고 마스킹(*) 입력으로 sudo 비밀번호를 입력받는 보안 모달입니다.
// 제출 또는 취소 시 내부 비밀번호 버퍼를 즉시 0으로 소거합니다.
type SudoPasswordModal struct {
	CommandLine string
	Username    string
	ErrorMsg    string
	OnSubmit    func(password []byte)

	password []byte
	lastRect PanelRect
}

// NewSudoPasswordModal은 실행할 명령어 표시 문자열과 제출 콜백으로 SudoPasswordModal을 생성합니다.
func NewSudoPasswordModal(commandLine string, onSubmit func(password []byte)) *SudoPasswordModal {
	uname := os.Getenv("USER")
	if u, err := user.Current(); err == nil && u.Username != "" {
		uname = u.Username
	}
	if uname == "" {
		uname = "user"
	}
	return &SudoPasswordModal{
		CommandLine: commandLine,
		Username:    uname,
		OnSubmit:    onSubmit,
	}
}

// ClearPassword는 메모리에 남아 있는 비밀번호 바이트 슬라이스를 0으로 덮어쓰고 해제합니다.
func (m *SudoPasswordModal) ClearPassword() {
	for i := range m.password {
		m.password[i] = 0
	}
	m.password = nil
}

// Render는 좌측 대시보드 영역(areaW) 내부에 SudoPasswordModal을 렌더링합니다.
func (m *SudoPasswordModal) Render(screen tcell.Screen, theme Theme, areaW int) {
	rect := computeModalRect(screen, areaW, 78, 12)
	m.lastRect = rect

	FillRect(screen, rect, theme.ModalBg)
	DrawBox(screen, rect, theme.ActionWarn, "SUDO AUTHENTICATION REQUIRED", theme.ActionWarn)

	innerW := maxInt(1, rect.W-2)
	DrawString(screen, rect.X+2, rect.Y+2, PadDisplay(fmt.Sprintf("사용자 : %s", m.Username), maxInt(1, innerW-2)), theme.ModalBg)
	DrawString(screen, rect.X+2, rect.Y+3, PadDisplay(fmt.Sprintf("명령어 : sudo %s", SanitizeText(m.CommandLine)), maxInt(1, innerW-2)), theme.Dim)

	fieldW := maxInt(18, innerW-16)
	masked := strings.Repeat("*", len(m.password)) + "_"
	DrawString(screen, rect.X+2, rect.Y+5, "비밀번호 : ", theme.ColHeader)
	DrawString(screen, rect.X+13, rect.Y+5, PadDisplay(masked, fieldW), theme.RowSelected)

	if m.ErrorMsg != "" {
		DrawString(screen, rect.X+2, rect.Y+7, PadDisplay("! "+SanitizeText(m.ErrorMsg), maxInt(1, innerW-2)), theme.StatusDown)
	} else {
		DrawString(screen, rect.X+2, rect.Y+7, PadDisplay("※ 비밀번호는 화면에 마스킹되며 인증 완료 후 메모리에서 즉시 소거합니다.", maxInt(1, innerW-2)), theme.Dim)
	}

	footer := " [Enter] 인증 및 실행   [Backspace] 삭제   [Ctrl+U] 지우기   [Esc] 취소 "
	DrawString(screen, rect.X+1, rect.Y+rect.H-2, PadDisplay(footer, innerW), theme.Footer)
}

// HandleKey는 키 입력을 처리하고 (모달 유지 여부, 제출된 비밀번호 복사본)을 반환합니다.
func (m *SudoPasswordModal) HandleKey(ev *tcell.EventKey) (keepOpen bool, submitted []byte) {
	if ev == nil {
		return true, nil
	}
	switch ev.Key() {
	case tcell.KeyEscape:
		m.ClearPassword()
		return false, nil
	case tcell.KeyEnter:
		if len(m.password) == 0 {
			m.ErrorMsg = "비밀번호를 입력하세요."
			return true, nil
		}
		out := make([]byte, len(m.password))
		copy(out, m.password)
		m.ClearPassword()
		m.ErrorMsg = ""
		return false, out
	case tcell.KeyCtrlU:
		m.ClearPassword()
		m.ErrorMsg = ""
		return true, nil
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(m.password) > 0 {
			m.password[len(m.password)-1] = 0
			m.password = m.password[:len(m.password)-1]
		}
		m.ErrorMsg = ""
		return true, nil
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= 32 && r != 127 {
			m.password = append(m.password, []byte(string(r))...)
			m.ErrorMsg = ""
		}
		return true, nil
	}
	return true, nil
}
