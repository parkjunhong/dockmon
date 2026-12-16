// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon TUI 대시보드 상태 모델, 활성 모달 관리 및 포커스 제어기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package app은 dockmon TUI의 메인 이벤트 루프, 패널 포커스·선택 상태 관리,
// 10종 모달 라우팅, 비동기 Docker 제어 액션 및 시그널 안전 종료를 조율합니다.
package app

import (
	"time"

	"github.com/parkjunhong/dockmon/src/internal/input"
	"github.com/parkjunhong/dockmon/src/internal/ui"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.16.3"

// 대시보드 패널 포커스 식별자 상수입니다.
const (
	PanelContainers = "containers"
	PanelImages     = "images"
	PanelBridges    = "bridges"
	PanelDetail     = "detail"
	PanelTerminal   = "terminal"
)

// TableState는 단일 테이블 패널의 선택 행, 세로/가로 스크롤 및 정렬 상태를 보관합니다.
type TableState struct {
	Selected   int
	ScrollY    int
	HOffset    int
	MaxHOffset int
	SortKey    string
	SortAsc    bool
}

// ToggleSort는 클릭된 컬럼 키에 대해 정렬 방향을 토글합니다(새 키는 오름차순으로 시작).
func (ts *TableState) ToggleSort(key string) {
	if key == "" {
		return
	}
	if ts.SortKey == key {
		ts.SortAsc = !ts.SortAsc
		return
	}
	ts.SortKey = key
	ts.SortAsc = true
}

// ClampSelection은 선택 인덱스를 [0, count-1] 범위로 보정합니다.
func (ts *TableState) ClampSelection(count int) {
	if count <= 0 {
		ts.Selected = 0
		ts.ScrollY = 0
		return
	}
	if ts.Selected < 0 {
		ts.Selected = 0
	}
	if ts.Selected >= count {
		ts.Selected = count - 1
	}
}

// ModalSlot은 현재 화면 위에 표시 중인 단일 활성 모달을 보유합니다.
type ModalSlot struct {
	CopyView *ui.CopyBufferView
	Inspect  *ui.InspectModal
	Confirm  *ui.ConfirmActionModal
	Sudo     *ui.SudoPasswordModal
	Columns  *ui.ColumnConfigModal
	Settings *ui.GeneralSettingsModal
	Bridge   *ui.BridgeFormModal
	Pull     *ui.ImagePullModal
	Context  *ui.ContextMenuModal
	Stream   *ui.StreamModal
}

// Active는 현재 열려 있는 모달이 있는지 반환합니다.
func (m *ModalSlot) Active() bool {
	return m.HasBlockingOverTerminal() || m.Stream != nil
}

// HasBlockingOverTerminal은 우측 [5] TERMINAL 상호작용까지 차단해야 하는 상위 모달이 열려 있는지 반환합니다.
// 좌측 영역 전용 스트림 뷰(Stream)는 [5] TERMINAL과의 병행 작업을 허용하므로 차단 대상으로 보지 않습니다.
func (m *ModalSlot) HasBlockingOverTerminal() bool {
	return m.CopyView != nil ||
		m.Inspect != nil ||
		m.Confirm != nil ||
		m.Sudo != nil ||
		m.Columns != nil ||
		m.Settings != nil ||
		m.Bridge != nil ||
		m.Pull != nil ||
		m.Context != nil
}

// CloseStream은 열려 있는 좌측 스트림 뷰의 리소스만 안전하게 정리하고 닫습니다.
func (m *ModalSlot) CloseStream() {
	if m.Stream != nil {
		m.Stream.Close()
		m.Stream = nil
	}
}

// CloseOverlaysKeepStream은 좌측 스트림 뷰(Stream)를 유지한 채 상위 오버레이 모달만 안전하게 닫습니다.
func (m *ModalSlot) CloseOverlaysKeepStream() {
	if m.Sudo != nil {
		m.Sudo.ClearPassword()
	}
	stream := m.Stream
	*m = ModalSlot{Stream: stream}
}

// CloseAll은 열려 있는 모든 모달의 리소스(스트림 컨텍스트·sudo 비밀번호 버퍼)를 안전하게 정리하고 닫습니다.
func (m *ModalSlot) CloseAll() {
	if m.Stream != nil {
		m.Stream.Close()
	}
	if m.Sudo != nil {
		m.Sudo.ClearPassword()
	}
	*m = ModalSlot{}
}

// State는 TUI 메인 이벤트 루프 단일 고루틴이 소유하는 화면 상호작용 상태입니다.
type State struct {
	ActiveFocus            string
	TopActiveTab           string
	Containers             TableState
	Images                 TableState
	Bridges                TableState
	DetailScrollY          int
	ImageTreeMode          bool
	CollapsedRepos         map[string]bool
	ResizeMode             bool
	StatusNote             string
	StatusExpires          time.Time
	LastHits               ui.HitAreas
	Modal                  ModalSlot
	TerminalOpen           bool
	Hover                  input.HoverTarget
	Drag                   *input.DragState
	PendingSelection       *input.SelectionRange
	ContextAllowFullScreen bool
	PrevLeftMouseDown      bool
	LastCopiedText         string
}

// NewState는 기본 포커스([1] CONTAINERS)와 이미지 트리 모드가 활성화된 초기 상태를 반환합니다.
func NewState() *State {
	return &State{
		ActiveFocus:    PanelContainers,
		TopActiveTab:   PanelContainers,
		ImageTreeMode:  true,
		CollapsedRepos: make(map[string]bool),
	}
}

// SetStatus는 하단 상태바에 일시 안내 메시지를 지정된 ttl 동안 표시하도록 설정합니다.
func (s *State) SetStatus(msg string, ttl time.Duration) {
	s.StatusNote = msg
	if ttl > 0 {
		s.StatusExpires = time.Now().Add(ttl)
	} else {
		s.StatusExpires = time.Time{}
	}
}

// ClearExpiredStatus는 만료된 상태 메시지를 지우고 변경 여부를 반환합니다.
func (s *State) ClearExpiredStatus(now time.Time) bool {
	if s.StatusNote == "" || s.StatusExpires.IsZero() {
		return false
	}
	if now.After(s.StatusExpires) {
		s.StatusNote = ""
		s.StatusExpires = time.Time{}
		return true
	}
	return false
}

// FocusPanel은 지정한 패널로 포커스를 전환하고 상단 탭 상태를 동기화합니다.
func (s *State) FocusPanel(panel string) {
	switch panel {
	case PanelContainers:
		s.ActiveFocus = PanelContainers
		s.TopActiveTab = PanelContainers
	case PanelImages:
		s.ActiveFocus = PanelImages
		s.TopActiveTab = PanelImages
	case PanelBridges:
		s.ActiveFocus = PanelBridges
	case PanelDetail:
		s.ActiveFocus = PanelDetail
	case PanelTerminal:
		s.ActiveFocus = PanelTerminal
	}
}

// FocusNext는 Tab 정방향 순서([1/2] -> [3] -> [4] -> [1/2])로 포커스를 이동합니다.
func (s *State) FocusNext() {
	switch s.ActiveFocus {
	case PanelContainers, PanelImages:
		s.ActiveFocus = PanelBridges
	case PanelBridges:
		s.ActiveFocus = PanelDetail
	default:
		s.ActiveFocus = s.TopActiveTab
	}
}

// FocusPrev는 Shift+Tab 역방향 순서([1/2] -> [4] -> [3] -> [1/2])로 포커스를 이동합니다.
func (s *State) FocusPrev() {
	switch s.ActiveFocus {
	case PanelContainers, PanelImages:
		s.ActiveFocus = PanelDetail
	case PanelDetail:
		s.ActiveFocus = PanelBridges
	default:
		s.ActiveFocus = s.TopActiveTab
	}
}

// ActiveTopTable은 현재 상단 활성 탭([1] 또는 [2])의 TableState 포인터를 반환합니다.
func (s *State) ActiveTopTable() *TableState {
	if s.TopActiveTab == PanelImages {
		return &s.Images
	}
	return &s.Containers
}
