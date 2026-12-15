// =======================================
// @author : parkjunhong77@gmail.com
// @title : Terminator 스타일 BSP 이진 분할 트리 및 도킹·공간 포커스 워크스페이스
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package terminal

import (
	"fmt"
	"math"
	"sort"
)

// BSP 리프 패인의 최소 허용 크기 상수입니다.
const (
	MinLeafHeight = 5
	MinLeafWidth  = 24
)

// Orientation은 BSP 분할 방향을 나타냅니다.
type Orientation string

// 지원되는 BSP 분할 방향 상수입니다.
const (
	OrientationH Orientation = "H" // 상/하 가로 분할
	OrientationV Orientation = "V" // 좌/우 세로 분할
)

// DropZone은 터미널 타이틀 바 드래그 시 도킹 구역을 나타냅니다.
type DropZone string

// 지원되는 5영역 도킹 구역 상수입니다.
const (
	ZoneNone   DropZone = ""
	ZoneCenter DropZone = "center"
	ZoneTop    DropZone = "top"
	ZoneBottom DropZone = "bottom"
	ZoneLeft   DropZone = "left"
	ZoneRight  DropZone = "right"
)

// Rect는 화면 좌표계 상의 사각형 영역(Y, X, H, W)입니다.
type Rect struct {
	Y int
	X int
	H int
	W int
}

// Contains는 화면 좌표 (x, y)가 사각형 내부에 포함되는지 반환합니다.
func (r Rect) Contains(x, y int) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Span은 단일 행 상의 수평 클릭 영역 [StartX, EndX)입니다.
type Span struct {
	StartX int
	EndX   int
}

// Contains는 x 좌표가 Span 구간 안에 포함되는지 반환합니다.
func (s Span) Contains(x int) bool {
	return s.StartX >= 0 && x >= s.StartX && x < s.EndX
}

// TermNode는 BSP 트리 내부 노드(TermLeaf 또는 TermSplit)를 구분하는 마커 인터페이스입니다.
type TermNode interface {
	isTermNode()
}

// TermLeaf는 단일 PTY 패인을 보유하는 BSP 리프 노드입니다.
type TermLeaf struct {
	PaneID    int
	Pane      *Pane
	LastRect  Rect
	HasRect   bool
	TitleSpan Span
	BtnHSpan  Span
	BtnVSpan  Span
}

func (*TermLeaf) isTermNode() {}

// TermSplit은 두 자식 서브트리를 상하(H) 또는 좌우(V)로 분할하는 BSP 내부 노드입니다.
type TermSplit struct {
	SplitID     int
	Orientation Orientation
	Ratio       float64
	First       TermNode
	Second      TermNode
	LastRect    Rect
	HasRect     bool
	DividerPos  int
}

func (*TermSplit) isTermNode() {}

// PaneFactory는 새 터미널 리프 생성 시 호출되는 패인 생성 함수 타입입니다.
type PaneFactory func(rows, cols int) (*Pane, error)

// Workspace는 다중 내부 터미널을 이진 분할 트리(BSP)로 관리하는 워크스페이스입니다.
type Workspace struct {
	shellCmd     string
	onUpdate     func()
	factory      PaneFactory
	root         TermNode
	activePaneID int
	nextPaneID   int
	nextSplitID  int
}

// NewWorkspace는 기본 creack/pty 팩토리로 새 Terminal Workspace를 생성합니다.
func NewWorkspace(shellCmd string, onUpdate func()) *Workspace {
	ws := &Workspace{
		shellCmd:    shellCmd,
		onUpdate:    onUpdate,
		nextPaneID:  1,
		nextSplitID: 1,
	}
	ws.factory = func(rows, cols int) (*Pane, error) {
		p := NewPane(ws.shellCmd, rows, cols, ws.onUpdate)
		if err := p.Start(); err != nil {
			return p, err
		}
		return p, nil
	}
	return ws
}

// NewWorkspaceWithFactory는 테스트 또는 커스텀 패인 생성을 위한 팩토리 주입 생성자입니다.
func NewWorkspaceWithFactory(factory PaneFactory, onUpdate func()) *Workspace {
	return &Workspace{
		factory:     factory,
		onUpdate:    onUpdate,
		nextPaneID:  1,
		nextSplitID: 1,
	}
}

func (w *Workspace) newLeaf(rows, cols int) (*TermLeaf, error) {
	pid := w.nextPaneID
	w.nextPaneID++
	p, err := w.factory(rows, cols)
	if p == nil {
		return nil, err
	}
	return &TermLeaf{
		PaneID:    pid,
		Pane:      p,
		TitleSpan: Span{StartX: -1, EndX: -1},
		BtnHSpan:  Span{StartX: -1, EndX: -1},
		BtnVSpan:  Span{StartX: -1, EndX: -1},
	}, err
}

// EnsureOpen은 열린 리프가 없으면 첫 번째 패인을 기동하고 활성 상태를 보장합니다.
func (w *Workspace) EnsureOpen() (bool, error) {
	if w.root == nil {
		leaf, err := w.newLeaf(24, 80)
		if leaf == nil {
			return false, err
		}
		w.root = leaf
		w.activePaneID = leaf.PaneID
		return leaf.Pane.IsAlive(), err
	}
	if w.ActiveLeaf() == nil {
		leaves := w.AllLeaves()
		if len(leaves) > 0 {
			w.activePaneID = leaves[0].PaneID
		}
	}
	return w.root != nil, nil
}

// HasLeaves는 현재 워크스페이스에 1개 이상의 리프가 존재하는지 반환합니다.
func (w *Workspace) HasLeaves() bool {
	return w.root != nil
}

// ActivePaneID는 현재 활성 터미널 리프의 식별자를 반환합니다(없으면 0).
func (w *Workspace) ActivePaneID() int {
	return w.activePaneID
}

// SetActive는 지정한 paneID가 존재할 때 활성 포커스로 설정합니다.
func (w *Workspace) SetActive(paneID int) bool {
	if w.FindLeaf(paneID) == nil {
		return false
	}
	w.activePaneID = paneID
	return true
}

// AllLeaves는 트리 중위 순회 순서대로 모든 리프 노드를 반환합니다.
func (w *Workspace) AllLeaves() []*TermLeaf {
	var out []*TermLeaf
	var walk func(TermNode)
	walk = func(n TermNode) {
		switch v := n.(type) {
		case *TermLeaf:
			out = append(out, v)
		case *TermSplit:
			walk(v.First)
			walk(v.Second)
		}
	}
	walk(w.root)
	return out
}

// AllSplits는 트리 전위 순회 순서대로 모든 분할 노드를 반환합니다.
func (w *Workspace) AllSplits() []*TermSplit {
	var out []*TermSplit
	var walk func(TermNode)
	walk = func(n TermNode) {
		if sp, ok := n.(*TermSplit); ok {
			out = append(out, sp)
			walk(sp.First)
			walk(sp.Second)
		}
	}
	walk(w.root)
	return out
}

// FindLeaf는 paneID에 해당하는 리프를 찾아 반환합니다.
func (w *Workspace) FindLeaf(paneID int) *TermLeaf {
	if paneID <= 0 {
		return nil
	}
	for _, leaf := range w.AllLeaves() {
		if leaf.PaneID == paneID {
			return leaf
		}
	}
	return nil
}

// ActiveLeaf는 현재 활성 리프를 반환하며, 유실된 경우 첫 리프로 자동 보정합니다.
func (w *Workspace) ActiveLeaf() *TermLeaf {
	if leaf := w.FindLeaf(w.activePaneID); leaf != nil {
		return leaf
	}
	leaves := w.AllLeaves()
	if len(leaves) > 0 {
		w.activePaneID = leaves[0].PaneID
		return leaves[0]
	}
	w.activePaneID = 0
	return nil
}

func replaceNode(node TermNode, targetID int, replacement TermNode) TermNode {
	switch v := node.(type) {
	case *TermLeaf:
		if v.PaneID == targetID {
			return replacement
		}
		return v
	case *TermSplit:
		v.First = replaceNode(v.First, targetID, replacement)
		v.Second = replaceNode(v.Second, targetID, replacement)
		return v
	default:
		return node
	}
}

func detachLeaf(node TermNode, targetID int) (TermNode, *TermLeaf) {
	switch v := node.(type) {
	case *TermLeaf:
		if v.PaneID == targetID {
			return nil, v
		}
		return v, nil
	case *TermSplit:
		if fl, ok := v.First.(*TermLeaf); ok && fl.PaneID == targetID {
			return v.Second, fl
		}
		if sl, ok := v.Second.(*TermLeaf); ok && sl.PaneID == targetID {
			return v.First, sl
		}
		newFirst, detached := detachLeaf(v.First, targetID)
		if detached != nil {
			v.First = newFirst
			return v, detached
		}
		newSecond, detached := detachLeaf(v.Second, targetID)
		if detached != nil {
			v.Second = newSecond
			return v, detached
		}
		return v, nil
	default:
		return node, nil
	}
}

// SplitActive는 활성 터미널 리프를 상하(H) 또는 좌우(V)로 이진 분할합니다.
func (w *Workspace) SplitActive(ori Orientation) (int, string, error) {
	active := w.ActiveLeaf()
	if active == nil {
		return 0, "분할할 활성 터미널이 없습니다.", nil
	}
	if active.HasRect {
		r := active.LastRect
		if ori == OrientationH && r.H < MinLeafHeight*2 {
			return 0, fmt.Sprintf("현재 터미널 높이(%d)가 부족하여 상/하 분할할 수 없습니다 (최소 %d줄).", r.H, MinLeafHeight*2), nil
		}
		if ori == OrientationV && r.W < MinLeafWidth*2 {
			return 0, fmt.Sprintf("현재 터미널 폭(%d)이 부족하여 좌/우 분할할 수 없습니다 (최소 %d칸).", r.W, MinLeafWidth*2), nil
		}
	}

	initRows, initCols := 24, 80
	if active.HasRect {
		if ori == OrientationH {
			initRows = maxInt(MinEmulatorRows, active.LastRect.H/2-2)
			initCols = maxInt(MinEmulatorCols, active.LastRect.W-2)
		} else {
			initRows = maxInt(MinEmulatorRows, active.LastRect.H-2)
			initCols = maxInt(MinEmulatorCols, active.LastRect.W/2-2)
		}
	}

	newLeaf, err := w.newLeaf(initRows, initCols)
	if newLeaf == nil {
		return 0, fmt.Sprintf("새 터미널 생성 실패: %v", err), err
	}

	sid := w.nextSplitID
	w.nextSplitID++
	splitNode := &TermSplit{
		SplitID:     sid,
		Orientation: ori,
		Ratio:       0.5,
		First:       active,
		Second:      newLeaf,
		DividerPos:  -1,
	}
	w.root = replaceNode(w.root, active.PaneID, splitNode)
	w.activePaneID = newLeaf.PaneID

	label := "상/하 가로분할"
	if ori == OrientationV {
		label = "좌/우 세로분할"
	}
	return newLeaf.PaneID, fmt.Sprintf("내부 터미널 %s 완료 (#%d)", label, newLeaf.PaneID), err
}

// PruneExited는 exit로 종료된 쉘 패인을 즉시 닫고 BSP 트리를 축소합니다.
// 반환값은 (닫힌 패인 존재 여부, 모든 패인이 비었는지 여부)입니다.
func (w *Workspace) PruneExited() (closedAny bool, empty bool) {
	leaves := w.AllLeaves()
	var exitedIDs []int
	for _, leaf := range leaves {
		if !leaf.Pane.IsAlive() {
			exitedIDs = append(exitedIDs, leaf.PaneID)
		}
	}
	if len(exitedIDs) == 0 {
		return false, w.root == nil
	}
	for _, pid := range exitedIDs {
		newRoot, detached := detachLeaf(w.root, pid)
		w.root = newRoot
		if detached != nil {
			detached.Pane.Close()
		}
	}
	remain := w.AllLeaves()
	if len(remain) == 0 {
		w.root = nil
		w.activePaneID = 0
		return true, true
	}
	if w.FindLeaf(w.activePaneID) == nil {
		w.activePaneID = remain[0].PaneID
	}
	return true, false
}

// Layout은 지정된 전체 [5] 영역(rect)에 맞추어 모든 리프/분할 노드의 좌표를 계산하고
// 살아있는 PTY 패인의 크기를 동기화합니다.
func (w *Workspace) Layout(rect Rect) {
	var apply func(TermNode, Rect)
	apply = func(n TermNode, r Rect) {
		switch v := n.(type) {
		case *TermLeaf:
			v.LastRect = r
			v.HasRect = true
			innerH := maxInt(MinEmulatorRows, r.H-2)
			innerW := maxInt(MinEmulatorCols, r.W-2)
			if v.Pane != nil {
				v.Pane.Resize(innerH, innerW)
			}
		case *TermSplit:
			v.LastRect = r
			v.HasRect = true
			if v.Orientation == OrientationH {
				minH := minInt(MinLeafHeight, maxInt(3, r.H/2))
				h1 := clampInt(int(math.Round(float64(r.H)*v.Ratio)), minH, maxInt(minH, r.H-minH))
				h2 := maxInt(1, r.H-h1)
				v.DividerPos = r.Y + h1
				apply(v.First, Rect{Y: r.Y, X: r.X, H: h1, W: r.W})
				apply(v.Second, Rect{Y: r.Y + h1, X: r.X, H: h2, W: r.W})
			} else {
				minW := minInt(MinLeafWidth, maxInt(12, r.W/2))
				w1 := clampInt(int(math.Round(float64(r.W)*v.Ratio)), minW, maxInt(minW, r.W-minW))
				w2 := maxInt(1, r.W-w1)
				v.DividerPos = r.X + w1
				apply(v.First, Rect{Y: r.Y, X: r.X, H: r.H, W: w1})
				apply(v.Second, Rect{Y: r.Y, X: r.X + w1, H: r.H, W: w2})
			}
		}
	}
	if w.root != nil {
		apply(w.root, rect)
	}
}

// FindLeafAt은 화면 좌표 (x, y)를 포함하는 터미널 리프를 반환합니다.
func (w *Workspace) FindLeafAt(x, y int) *TermLeaf {
	for _, leaf := range w.AllLeaves() {
		if leaf.HasRect && leaf.LastRect.Contains(x, y) {
			return leaf
		}
	}
	return nil
}

// FindSplit은 splitID에 해당하는 분할 노드를 반환합니다.
func (w *Workspace) FindSplit(splitID int) *TermSplit {
	for _, sp := range w.AllSplits() {
		if sp.SplitID == splitID {
			return sp
		}
	}
	return nil
}

// FindDividerAt은 화면 좌표 (x, y)가 BSP 내부 분할선 위에 있으면 해당 분할 노드를 반환합니다.
func (w *Workspace) FindDividerAt(x, y int) *TermSplit {
	splits := w.AllSplits()
	for i := len(splits) - 1; i >= 0; i-- {
		sp := splits[i]
		if !sp.HasRect || sp.DividerPos < 0 || !sp.LastRect.Contains(x, y) {
			continue
		}
		if sp.Orientation == OrientationH && (y == sp.DividerPos-1 || y == sp.DividerPos) {
			return sp
		}
		if sp.Orientation == OrientationV && (x == sp.DividerPos-1 || x == sp.DividerPos) {
			return sp
		}
	}
	return nil
}

// ResizeSplit은 드래그 좌표 (x, y)에 따라 지정 분할 노드의 비율을 [0.15, 0.85] 범위로 갱신합니다.
func (w *Workspace) ResizeSplit(sp *TermSplit, x, y int) {
	if sp == nil || !sp.HasRect {
		return
	}
	r := sp.LastRect
	if sp.Orientation == OrientationH && r.H > 0 {
		ratio := float64(y-r.Y) / float64(r.H)
		sp.Ratio = math.Round(clampFloat(ratio, 0.15, 0.85)*100) / 100
	} else if sp.Orientation == OrientationV && r.W > 0 {
		ratio := float64(x-r.X) / float64(r.W)
		sp.Ratio = math.Round(clampFloat(ratio, 0.15, 0.85)*100) / 100
	}
}

// DetectDropZone은 타겟 리프 내 마우스 좌표로부터 5영역 도킹 구역(top/bottom/left/right/center)을 판별합니다.
func DetectDropZone(target *TermLeaf, x, y int) DropZone {
	if target == nil || !target.HasRect || target.LastRect.W <= 0 || target.LastRect.H <= 0 {
		return ZoneCenter
	}
	r := target.LastRect
	relX := float64(x-r.X) / float64(r.W)
	relY := float64(y-r.Y) / float64(r.H)
	const edge = 0.25

	type distZone struct {
		dist float64
		zone DropZone
	}
	var cands []distZone
	if relY < edge {
		cands = append(cands, distZone{relY, ZoneTop})
	}
	if relY > 1.0-edge {
		cands = append(cands, distZone{1.0 - relY, ZoneBottom})
	}
	if relX < edge {
		cands = append(cands, distZone{relX, ZoneLeft})
	}
	if relX > 1.0-edge {
		cands = append(cands, distZone{1.0 - relX, ZoneRight})
	}
	if len(cands) > 0 {
		sort.Slice(cands, func(i, j int) bool {
			return cands[i].dist < cands[j].dist
		})
		return cands[0].zone
	}
	return ZoneCenter
}

// MoveLeaf는 srcID 리프를 dstID 리프의 지정 구역(center=교환, 상하좌우=재분할 도킹)으로 이동합니다.
func (w *Workspace) MoveLeaf(srcID, dstID int, zone DropZone) bool {
	if srcID == dstID || srcID <= 0 || dstID <= 0 {
		return false
	}
	src := w.FindLeaf(srcID)
	dst := w.FindLeaf(dstID)
	if src == nil || dst == nil {
		return false
	}

	if zone == ZoneCenter {
		src.PaneID, dst.PaneID = dst.PaneID, src.PaneID
		src.Pane, dst.Pane = dst.Pane, src.Pane
		w.activePaneID = srcID
		return true
	}

	if zone != ZoneTop && zone != ZoneBottom && zone != ZoneLeft && zone != ZoneRight {
		return false
	}

	newRoot, detached := detachLeaf(w.root, srcID)
	if detached == nil || newRoot == nil {
		return false
	}

	ori := OrientationV
	if zone == ZoneTop || zone == ZoneBottom {
		ori = OrientationH
	}
	sid := w.nextSplitID
	w.nextSplitID++

	var splitNode *TermSplit
	if zone == ZoneTop || zone == ZoneLeft {
		splitNode = &TermSplit{
			SplitID:     sid,
			Orientation: ori,
			Ratio:       0.5,
			First:       detached,
			Second:      dst,
			DividerPos:  -1,
		}
	} else {
		splitNode = &TermSplit{
			SplitID:     sid,
			Orientation: ori,
			Ratio:       0.5,
			First:       dst,
			Second:      detached,
			DividerPos:  -1,
		}
	}

	w.root = replaceNode(newRoot, dstID, splitNode)
	w.activePaneID = detached.PaneID
	return true
}

// MoveFocus는 활성 패인에서 지정 방향("up"|"down"|"left"|"right")의 인접 패인으로 공간 포커스를 이동합니다.
func (w *Workspace) MoveFocus(direction string) int {
	cur := w.ActiveLeaf()
	if cur == nil || !cur.HasRect {
		return 0
	}
	cr := cur.LastRect
	curCX := float64(cr.X) + float64(cr.W)/2.0
	curCY := float64(cr.Y) + float64(cr.H)/2.0

	type candidate struct {
		overlapRank int
		gap         int
		sec         float64
		paneID      int
	}
	var cands []candidate

	for _, leaf := range w.AllLeaves() {
		if leaf.PaneID == cur.PaneID || !leaf.HasRect {
			continue
		}
		lr := leaf.LastRect
		lcx := float64(lr.X) + float64(lr.W)/2.0
		lcy := float64(lr.Y) + float64(lr.H)/2.0

		var gap, overlap int
		var sec float64
		switch direction {
		case "up":
			if lr.Y+lr.H > cr.Y {
				continue
			}
			gap = cr.Y - (lr.Y + lr.H)
			overlap = minInt(cr.X+cr.W, lr.X+lr.W) - maxInt(cr.X, lr.X)
			sec = math.Abs(lcx - curCX)
		case "down":
			if lr.Y < cr.Y+cr.H {
				continue
			}
			gap = lr.Y - (cr.Y + cr.H)
			overlap = minInt(cr.X+cr.W, lr.X+lr.W) - maxInt(cr.X, lr.X)
			sec = math.Abs(lcx - curCX)
		case "left":
			if lr.X+lr.W > cr.X {
				continue
			}
			gap = cr.X - (lr.X + lr.W)
			overlap = minInt(cr.Y+cr.H, lr.Y+lr.H) - maxInt(cr.Y, lr.Y)
			sec = math.Abs(lcy - curCY)
		case "right":
			if lr.X < cr.X+cr.W {
				continue
			}
			gap = lr.X - (cr.X + cr.W)
			overlap = minInt(cr.Y+cr.H, lr.Y+lr.H) - maxInt(cr.Y, lr.Y)
			sec = math.Abs(lcy - curCY)
		default:
			return 0
		}
		rank := 1
		if overlap > 0 {
			rank = 0
		}
		cands = append(cands, candidate{
			overlapRank: rank,
			gap:         gap,
			sec:         sec,
			paneID:      leaf.PaneID,
		})
	}

	if len(cands) == 0 {
		return 0
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].overlapRank != cands[j].overlapRank {
			return cands[i].overlapRank < cands[j].overlapRank
		}
		if cands[i].gap != cands[j].gap {
			return cands[i].gap < cands[j].gap
		}
		if cands[i].sec != cands[j].sec {
			return cands[i].sec < cands[j].sec
		}
		return cands[i].paneID < cands[j].paneID
	})
	w.activePaneID = cands[0].paneID
	return w.activePaneID
}

// CycleFocus는 분할된 터미널 패인 포커스를 step만큼 순환 이동합니다.
func (w *Workspace) CycleFocus(step int) int {
	leaves := w.AllLeaves()
	if len(leaves) <= 1 {
		return 0
	}
	curIdx := 0
	for i, leaf := range leaves {
		if leaf.PaneID == w.activePaneID {
			curIdx = i
			break
		}
	}
	nextIdx := (curIdx + step) % len(leaves)
	if nextIdx < 0 {
		nextIdx += len(leaves)
	}
	w.activePaneID = leaves[nextIdx].PaneID
	return w.activePaneID
}

// CloseAll은 모든 터미널 패인 프로세스를 종료하고 트리를 초기화합니다.
func (w *Workspace) CloseAll() {
	for _, leaf := range w.AllLeaves() {
		if leaf.Pane != nil {
			leaf.Pane.Close()
		}
	}
	w.root = nil
	w.activePaneID = 0
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
