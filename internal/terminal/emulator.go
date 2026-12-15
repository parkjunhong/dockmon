// =======================================
// @author : parkjunhong77@gmail.com
// @title : 네이티브 VT100/ANSI 터미널 에뮬레이터(TrueColor·전각·대체 화면·스크롤백)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package terminal은 dockmon 내부 분할 터미널([5] TERMINAL)을 위한 네이티브 VT100/ANSI
// 에뮬레이터, PTY 세션 관리 및 Terminator 스타일 BSP 분할 트리를 제공합니다.
package terminal

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.15.1"

// 기본 스크롤백 및 최소 에뮬레이터 크기 상수입니다.
const (
	DefaultMaxScrollback = 1000
	MinEmulatorRows      = 2
	MinEmulatorCols      = 10
)

// Cell은 터미널 화면 격자 한 칸의 문자, 표시 폭 및 TrueColor 스타일을 나타냅니다.
// 전각 문자의 후속 칸은 Width == 0, Rune == 0으로 표기합니다.
type Cell struct {
	Rune      rune
	Width     int
	FG        tcell.Color
	BG        tcell.Color
	Bold      bool
	Dim       bool
	Italic    bool
	Underline bool
	Reverse   bool
}

// Style은 Cell의 색·속성을 tcell.Style로 변환합니다.
func (c Cell) Style() tcell.Style {
	st := tcell.StyleDefault
	if c.FG != tcell.ColorDefault {
		st = st.Foreground(c.FG)
	}
	if c.BG != tcell.ColorDefault {
		st = st.Background(c.BG)
	}
	if c.Bold {
		st = st.Bold(true)
	}
	if c.Dim {
		st = st.Dim(true)
	}
	if c.Italic {
		st = st.Italic(true)
	}
	if c.Underline {
		st = st.Underline(true)
	}
	if c.Reverse {
		st = st.Reverse(true)
	}
	return st
}

func blankCell(fg, bg tcell.Color) Cell {
	return Cell{
		Rune:  ' ',
		Width: 1,
		FG:    fg,
		BG:    bg,
	}
}

// Snapshot은 TUI 렌더러가 락 없이 안전하게 읽을 수 있는 터미널 화면 불변 스냅샷입니다.
type Snapshot struct {
	Rows           int
	Cols           int
	Cells          [][]Cell
	CursorX        int
	CursorY        int
	CursorVisible  bool
	ScrollOffset   int
	ScrollbackLen  int
	AltActive      bool
	AppCursorKeys  bool
	BracketedPaste bool
	Title          string
}

type parseState int

const (
	stateNormal parseState = iota
	stateEsc
	stateEscCharset
	stateCSI
	stateOSC
	stateOSCEsc
	stateDCS
	stateDCSEsc
)

type savedScreen struct {
	grid        [][]Cell
	cx          int
	cy          int
	scrollTop   int
	scrollBot   int
	pendingWrap bool
	savedCX     int
	savedCY     int
}

// Emulator는 16/256/24-bit TrueColor, 한글 전각 폭, 대체 화면 버퍼(vim/htop),
// 스크롤 영역(DECSTBM) 및 링 버퍼 스크롤백을 지원하는 스레드 안전 VT100/ANSI 에뮬레이터입니다.
type Emulator struct {
	mu            sync.Mutex
	rows          int
	cols          int
	maxScrollback int
	onReply       func([]byte)

	grid         [][]Cell
	scrollback   [][]Cell
	scrollOffset int

	cx          int
	cy          int
	pendingWrap bool
	lastRune    rune
	scrollTop   int
	scrollBot   int

	cursorVisible  bool
	appCursorKeys  bool
	autoWrap       bool
	bracketedPaste bool
	savedCX        int
	savedCY        int

	altActive  bool
	mainBackup *savedScreen
	title      string

	curFG        tcell.Color
	curBG        tcell.Color
	curBold      bool
	curDim       bool
	curItalic    bool
	curUnderline bool
	curReverse   bool

	state   parseState
	csiBuf  strings.Builder
	oscBuf  strings.Builder
	utf8Buf []byte
}

// NewEmulator는 지정 크기의 새 VT100/ANSI 에뮬레이터를 생성합니다.
func NewEmulator(rows, cols, maxScrollback int, onReply func([]byte)) *Emulator {
	if rows < MinEmulatorRows {
		rows = MinEmulatorRows
	}
	if cols < MinEmulatorCols {
		cols = MinEmulatorCols
	}
	if maxScrollback <= 0 {
		maxScrollback = DefaultMaxScrollback
	}
	e := &Emulator{
		rows:          rows,
		cols:          cols,
		maxScrollback: maxScrollback,
		onReply:       onReply,
		lastRune:      ' ',
		scrollTop:     0,
		scrollBot:     rows - 1,
		cursorVisible: true,
		autoWrap:      true,
		curFG:         tcell.ColorDefault,
		curBG:         tcell.ColorDefault,
	}
	e.grid = e.makeGrid(rows, cols)
	return e
}

func (e *Emulator) makeRow(cols int) []Cell {
	row := make([]Cell, cols)
	blank := blankCell(tcell.ColorDefault, tcell.ColorDefault)
	for i := range row {
		row[i] = blank
	}
	return row
}

func (e *Emulator) makeRowWithBG(cols int) []Cell {
	row := make([]Cell, cols)
	blank := blankCell(tcell.ColorDefault, e.curBG)
	for i := range row {
		row[i] = blank
	}
	return row
}

func (e *Emulator) makeGrid(rows, cols int) [][]Cell {
	g := make([][]Cell, rows)
	for r := 0; r < rows; r++ {
		g[r] = e.makeRow(cols)
	}
	return g
}

// Resize는 에뮬레이터 화면 크기를 변경하고 기존 출력 및 커서 위치를 안전하게 보정합니다.
func (e *Emulator) Resize(rows, cols int) {
	if rows < MinEmulatorRows {
		rows = MinEmulatorRows
	}
	if cols < MinEmulatorCols {
		cols = MinEmulatorCols
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	if rows == e.rows && cols == e.cols {
		return
	}
	newGrid := e.makeGrid(rows, cols)
	copyRows := minInt(e.rows, rows)
	srcStart := 0
	if e.cy >= rows {
		srcStart = e.rows - rows
		if srcStart < 0 {
			srcStart = 0
		}
	}
	for r := 0; r < copyRows; r++ {
		oldRow := e.grid[srcStart+r]
		lim := minInt(len(oldRow), cols)
		copy(newGrid[r][:lim], oldRow[:lim])
		if lim > 0 && lim < len(oldRow) && newGrid[r][lim-1].Width == 2 {
			newGrid[r][lim-1] = blankCell(tcell.ColorDefault, tcell.ColorDefault)
		}
	}
	e.grid = newGrid
	e.rows = rows
	e.cols = cols
	e.cy = clampInt(e.cy-srcStart, 0, rows-1)
	e.cx = clampInt(e.cx, 0, cols-1)
	e.pendingWrap = false
	e.scrollTop = 0
	e.scrollBot = rows - 1
	if e.scrollOffset > len(e.scrollback) {
		e.scrollOffset = len(e.scrollback)
	}
}

// AppCursorKeys는 현재 DECCKM(Application Cursor Keys) 활성 여부를 반환합니다.
func (e *Emulator) AppCursorKeys() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.appCursorKeys
}

// ScrollView는 스크롤백 오프셋을 delta(음수=과거로 위로, 양수=최신으로 아래로)만큼 이동합니다.
func (e *Emulator) ScrollView(delta int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.altActive {
		e.scrollOffset = 0
		return
	}
	next := e.scrollOffset - delta
	if next < 0 {
		next = 0
	}
	if next > len(e.scrollback) {
		next = len(e.scrollback)
	}
	e.scrollOffset = next
}

// ResetScroll은 스크롤백 보기를 최신 출력 하단으로 복귀시킵니다.
func (e *Emulator) ResetScroll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scrollOffset = 0
}

// Feed는 UTF-8 문자열을 에뮬레이터에 공급합니다.
func (e *Emulator) Feed(text string) {
	e.FeedBytes([]byte(text))
}

// FeedBytes는 PTY로부터 읽은 바이트 청크를 UTF-8 증분 디코딩하여 VT100 상태 머신에 반영합니다.
func (e *Emulator) FeedBytes(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	var replies [][]byte

	e.mu.Lock()
	data := chunk
	if len(e.utf8Buf) > 0 {
		data = append(e.utf8Buf, chunk...)
		e.utf8Buf = nil
	}

	for len(data) > 0 {
		if data[0] < utf8.RuneSelf {
			e.processRune(rune(data[0]), &replies)
			data = data[1:]
			continue
		}
		if !utf8.FullRune(data) {
			if len(data) < utf8.UTFMax {
				e.utf8Buf = append(e.utf8Buf[:0], data...)
				break
			}
		}
		r, size := utf8.DecodeRune(data)
		e.processRune(r, &replies)
		data = data[size:]
	}
	replyFn := e.onReply
	e.mu.Unlock()

	if replyFn != nil {
		for _, rep := range replies {
			replyFn(rep)
		}
	}
}

// Snapshot은 현재 스크롤백 오프셋이 반영된 화면 셀 격자의 불변 복사본을 반환합니다.
func (e *Emulator) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()

	out := make([][]Cell, e.rows)
	sbLen := len(e.scrollback)
	offset := e.scrollOffset
	if e.altActive {
		offset = 0
	}
	if offset > sbLen {
		offset = sbLen
	}

	for r := 0; r < e.rows; r++ {
		dst := make([]Cell, e.cols)
		src := e.viewRowLocked(r, offset)
		copy(dst, src)
		out[r] = dst
	}

	return Snapshot{
		Rows:           e.rows,
		Cols:           e.cols,
		Cells:          out,
		CursorX:        e.cx,
		CursorY:        e.cy,
		CursorVisible:  e.cursorVisible && offset == 0,
		ScrollOffset:   offset,
		ScrollbackLen:  sbLen,
		AltActive:      e.altActive,
		AppCursorKeys:  e.appCursorKeys,
		BracketedPaste: e.bracketedPaste,
		Title:          e.title,
	}
}

func (e *Emulator) viewRowLocked(viewRow, offset int) []Cell {
	sbLen := len(e.scrollback)
	if offset == 0 {
		return e.grid[viewRow]
	}
	// 전체 가상 라인 인덱스: [0..sbLen-1] = scrollback, [sbLen..sbLen+rows-1] = grid
	virtualIdx := sbLen - offset + viewRow
	if virtualIdx >= 0 && virtualIdx < sbLen {
		src := e.scrollback[virtualIdx]
		if len(src) == e.cols {
			return src
		}
		row := e.makeRow(e.cols)
		lim := minInt(len(src), e.cols)
		copy(row[:lim], src[:lim])
		return row
	}
	gridIdx := virtualIdx - sbLen
	if gridIdx >= 0 && gridIdx < e.rows {
		return e.grid[gridIdx]
	}
	return e.makeRow(e.cols)
}

// GetSelectedText는 현재 뷰포트 좌표 (r1, c1) ~ (r2, c2) 범위의 텍스트를 추출합니다.
func (e *Emulator) GetSelectedText(r1, c1, r2, c2 int) string {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.rows <= 0 || e.cols <= 0 {
		return ""
	}
	r1 = clampInt(r1, 0, e.rows-1)
	r2 = clampInt(r2, 0, e.rows-1)
	c1 = clampInt(c1, 0, e.cols-1)
	c2 = clampInt(c2, 0, e.cols-1)
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, r2 = r2, r1
		c1, c2 = c2, c1
	}

	offset := e.scrollOffset
	if e.altActive {
		offset = 0
	}

	lines := make([]string, 0, r2-r1+1)
	for r := r1; r <= r2; r++ {
		row := e.viewRowLocked(r, offset)
		startC := 0
		endC := e.cols - 1
		if r == r1 {
			startC = c1
		}
		if r == r2 {
			endC = c2
		}
		if startC > 0 && row[startC].Width == 0 {
			startC--
		}
		var sb strings.Builder
		for c := startC; c <= endC && c < len(row); c++ {
			cell := row[c]
			if cell.Width == 0 {
				continue
			}
			ch := cell.Rune
			if ch == 0 {
				ch = ' '
			}
			sb.WriteRune(ch)
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (e *Emulator) processRune(r rune, replies *[][]byte) {
	switch e.state {
	case stateNormal:
		e.handleNormal(r)
	case stateEsc:
		e.handleEsc(r)
	case stateEscCharset:
		e.state = stateNormal
	case stateCSI:
		e.handleCSI(r, replies)
	case stateOSC:
		if r == '\x07' {
			e.finishOSC()
			e.state = stateNormal
		} else if r == '\x1b' {
			e.state = stateOSCEsc
		} else if e.oscBuf.Len() < 512 {
			e.oscBuf.WriteRune(r)
		}
	case stateOSCEsc:
		if r == '\\' {
			e.finishOSC()
		}
		e.state = stateNormal
	case stateDCS:
		if r == '\x1b' {
			e.state = stateDCSEsc
		} else if r == '\x07' {
			e.state = stateNormal
		}
	case stateDCSEsc:
		if r == '\\' {
			e.state = stateNormal
		} else {
			e.state = stateDCS
		}
	}
}

func (e *Emulator) handleNormal(r rune) {
	switch r {
	case '\x1b':
		e.state = stateEsc
	case '\r':
		e.cx = 0
		e.pendingWrap = false
	case '\n', '\v', '\f':
		e.lineFeed()
	case '\b':
		e.pendingWrap = false
		if e.cx > 0 {
			e.cx--
		}
	case '\t':
		e.pendingWrap = false
		nextTab := ((e.cx / 8) + 1) * 8
		if nextTab >= e.cols {
			nextTab = e.cols - 1
		}
		e.cx = nextTab
	case '\x07', '\x00', '\x0e', '\x0f':
		// BEL, NUL, SO/SI 무시
	default:
		if r < 0x20 || r == 0x7f {
			return
		}
		e.putRune(r)
	}
}

func (e *Emulator) handleEsc(r rune) {
	switch r {
	case '[':
		e.csiBuf.Reset()
		e.state = stateCSI
	case ']':
		e.oscBuf.Reset()
		e.state = stateOSC
	case 'P', '_', '^':
		e.state = stateDCS
	case '(', ')', '*', '+':
		e.state = stateEscCharset
	case '7':
		e.savedCX = e.cx
		e.savedCY = e.cy
		e.state = stateNormal
	case '8':
		e.cx = clampInt(e.savedCX, 0, e.cols-1)
		e.cy = clampInt(e.savedCY, 0, e.rows-1)
		e.pendingWrap = false
		e.state = stateNormal
	case 'D':
		e.lineFeed()
		e.state = stateNormal
	case 'E':
		e.cx = 0
		e.lineFeed()
		e.state = stateNormal
	case 'M':
		e.reverseIndex()
		e.state = stateNormal
	case 'c':
		e.resetFull()
		e.state = stateNormal
	default:
		e.state = stateNormal
	}
}

func (e *Emulator) finishOSC() {
	raw := e.oscBuf.String()
	e.oscBuf.Reset()
	idx := strings.IndexByte(raw, ';')
	if idx < 0 {
		return
	}
	code := raw[:idx]
	if code == "0" || code == "2" {
		e.title = strings.TrimSpace(raw[idx+1:])
	}
}

func (e *Emulator) handleCSI(r rune, replies *[][]byte) {
	if r >= 0x40 && r <= 0x7e {
		seq := e.csiBuf.String()
		e.csiBuf.Reset()
		e.state = stateNormal
		e.dispatchCSI(seq, r, replies)
		return
	}
	if r == '\x1b' {
		e.csiBuf.Reset()
		e.state = stateEsc
		return
	}
	if e.csiBuf.Len() < 128 {
		e.csiBuf.WriteRune(r)
	}
}

func (e *Emulator) dispatchCSI(rawParams string, cmd rune, replies *[][]byte) {
	privatePrefix := byte(0)
	if len(rawParams) > 0 && (rawParams[0] == '?' || rawParams[0] == '>' || rawParams[0] == '!') {
		privatePrefix = rawParams[0]
		rawParams = rawParams[1:]
	}
	// 중간 바이트(예: 공백, $) 제거
	cleanParams := strings.TrimRight(rawParams, " !\"#$%&'()*+,-./")
	params := parseCSIParams(cleanParams)
	param := func(idx, def int) int {
		if idx < len(params) && params[idx] > 0 {
			return params[idx]
		}
		return def
	}
	paramZero := func(idx, def int) int {
		if idx < len(params) {
			return params[idx]
		}
		return def
	}

	if privatePrefix == '?' {
		switch cmd {
		case 'h':
			for _, p := range params {
				e.setPrivateMode(p, true)
			}
		case 'l':
			for _, p := range params {
				e.setPrivateMode(p, false)
			}
		}
		return
	}
	if privatePrefix != 0 {
		if privatePrefix == '>' && cmd == 'c' {
			*replies = append(*replies, []byte("\x1b[>0;276;0c"))
		}
		return
	}

	switch cmd {
	case 'A':
		e.pendingWrap = false
		e.cy = maxInt(e.scrollTop, e.cy-param(0, 1))
	case 'B':
		e.pendingWrap = false
		e.cy = minInt(e.scrollBot, e.cy+param(0, 1))
	case 'C':
		e.pendingWrap = false
		e.cx = minInt(e.cols-1, e.cx+param(0, 1))
	case 'D':
		e.pendingWrap = false
		e.cx = maxInt(0, e.cx-param(0, 1))
	case 'E':
		e.pendingWrap = false
		e.cx = 0
		e.cy = minInt(e.scrollBot, e.cy+param(0, 1))
	case 'F':
		e.pendingWrap = false
		e.cx = 0
		e.cy = maxInt(e.scrollTop, e.cy-param(0, 1))
	case 'G', '`':
		e.pendingWrap = false
		e.cx = clampInt(param(0, 1)-1, 0, e.cols-1)
	case 'd':
		e.pendingWrap = false
		e.cy = clampInt(param(0, 1)-1, 0, e.rows-1)
	case 'H', 'f':
		e.pendingWrap = false
		row := param(0, 1) - 1
		col := param(1, 1) - 1
		e.cy = clampInt(row, 0, e.rows-1)
		e.cx = clampInt(col, 0, e.cols-1)
	case 'J':
		e.eraseDisplay(paramZero(0, 0))
	case 'K':
		e.eraseLine(paramZero(0, 0))
	case 'L':
		e.insertLines(param(0, 1))
	case 'M':
		e.deleteLines(param(0, 1))
	case '@':
		e.insertChars(param(0, 1))
	case 'P':
		e.deleteChars(param(0, 1))
	case 'X':
		e.eraseChars(param(0, 1))
	case 'S':
		e.scrollUpRegion(param(0, 1))
	case 'T':
		e.scrollDownRegion(param(0, 1))
	case 'b':
		n := param(0, 1)
		if n > e.cols*e.rows {
			n = e.cols * e.rows
		}
		for i := 0; i < n; i++ {
			e.putRune(e.lastRune)
		}
	case 'r':
		top := param(0, 1) - 1
		bot := param(1, e.rows) - 1
		if top < 0 {
			top = 0
		}
		if bot >= e.rows {
			bot = e.rows - 1
		}
		if top < bot {
			e.scrollTop = top
			e.scrollBot = bot
		} else {
			e.scrollTop = 0
			e.scrollBot = e.rows - 1
		}
		e.cx = 0
		e.cy = 0
		e.pendingWrap = false
	case 's':
		e.savedCX = e.cx
		e.savedCY = e.cy
	case 'u':
		e.cx = clampInt(e.savedCX, 0, e.cols-1)
		e.cy = clampInt(e.savedCY, 0, e.rows-1)
		e.pendingWrap = false
	case 'm':
		e.applySGR(params)
	case 'n':
		switch paramZero(0, 0) {
		case 5:
			*replies = append(*replies, []byte("\x1b[0n"))
		case 6:
			*replies = append(*replies, []byte(fmt.Sprintf("\x1b[%d;%dR", e.cy+1, e.cx+1)))
		}
	case 'c':
		*replies = append(*replies, []byte("\x1b[?62;c"))
	}
}

func (e *Emulator) setPrivateMode(mode int, enable bool) {
	switch mode {
	case 1:
		e.appCursorKeys = enable
	case 7:
		e.autoWrap = enable
	case 25:
		e.cursorVisible = enable
	case 47, 1047, 1049:
		if enable {
			e.enterAltScreen(mode == 1049)
		} else {
			e.leaveAltScreen(mode == 1049)
		}
	case 2004:
		e.bracketedPaste = enable
	}
}

func (e *Emulator) enterAltScreen(saveCursor bool) {
	if e.altActive {
		return
	}
	backup := make([][]Cell, e.rows)
	for r := 0; r < e.rows; r++ {
		backup[r] = make([]Cell, e.cols)
		copy(backup[r], e.grid[r])
	}
	e.mainBackup = &savedScreen{
		grid:        backup,
		cx:          e.cx,
		cy:          e.cy,
		scrollTop:   e.scrollTop,
		scrollBot:   e.scrollBot,
		pendingWrap: e.pendingWrap,
		savedCX:     e.savedCX,
		savedCY:     e.savedCY,
	}
	if saveCursor {
		e.savedCX = e.cx
		e.savedCY = e.cy
	}
	e.altActive = true
	e.scrollOffset = 0
	e.grid = e.makeGrid(e.rows, e.cols)
	e.cx = 0
	e.cy = 0
	e.pendingWrap = false
	e.scrollTop = 0
	e.scrollBot = e.rows - 1
}

func (e *Emulator) leaveAltScreen(restoreCursor bool) {
	if !e.altActive {
		return
	}
	e.altActive = false
	if e.mainBackup != nil {
		b := e.mainBackup
		e.mainBackup = nil
		restored := e.makeGrid(e.rows, e.cols)
		copyRows := minInt(len(b.grid), e.rows)
		for r := 0; r < copyRows; r++ {
			lim := minInt(len(b.grid[r]), e.cols)
			copy(restored[r][:lim], b.grid[r][:lim])
		}
		e.grid = restored
		if restoreCursor {
			e.cx = clampInt(b.cx, 0, e.cols-1)
			e.cy = clampInt(b.cy, 0, e.rows-1)
		}
		e.savedCX = b.savedCX
		e.savedCY = b.savedCY
		e.pendingWrap = false
		e.scrollTop = 0
		e.scrollBot = e.rows - 1
	}
}

func (e *Emulator) resetFull() {
	e.altActive = false
	e.mainBackup = nil
	e.grid = e.makeGrid(e.rows, e.cols)
	e.scrollOffset = 0
	e.cx = 0
	e.cy = 0
	e.pendingWrap = false
	e.scrollTop = 0
	e.scrollBot = e.rows - 1
	e.cursorVisible = true
	e.appCursorKeys = false
	e.autoWrap = true
	e.bracketedPaste = false
	e.resetSGR()
}

func (e *Emulator) resetSGR() {
	e.curFG = tcell.ColorDefault
	e.curBG = tcell.ColorDefault
	e.curBold = false
	e.curDim = false
	e.curItalic = false
	e.curUnderline = false
	e.curReverse = false
}

func (e *Emulator) applySGR(params []int) {
	if len(params) == 0 {
		e.resetSGR()
		return
	}
	for i := 0; i < len(params); i++ {
		code := params[i]
		switch {
		case code == 0:
			e.resetSGR()
		case code == 1:
			e.curBold = true
		case code == 2:
			e.curDim = true
		case code == 3:
			e.curItalic = true
		case code == 4:
			e.curUnderline = true
		case code == 7:
			e.curReverse = true
		case code == 22:
			e.curBold = false
			e.curDim = false
		case code == 23:
			e.curItalic = false
		case code == 24:
			e.curUnderline = false
		case code == 27:
			e.curReverse = false
		case code >= 30 && code <= 37:
			e.curFG = tcell.PaletteColor(code - 30)
		case code == 39:
			e.curFG = tcell.ColorDefault
		case code >= 40 && code <= 47:
			e.curBG = tcell.PaletteColor(code - 40)
		case code == 49:
			e.curBG = tcell.ColorDefault
		case code >= 90 && code <= 97:
			e.curFG = tcell.PaletteColor(8 + (code - 90))
		case code >= 100 && code <= 107:
			e.curBG = tcell.PaletteColor(8 + (code - 100))
		case code == 38 || code == 48:
			if i+1 < len(params) {
				mode := params[i+1]
				if mode == 5 && i+2 < len(params) {
					col := tcell.PaletteColor(clampInt(params[i+2], 0, 255))
					if code == 38 {
						e.curFG = col
					} else {
						e.curBG = col
					}
					i += 2
				} else if mode == 2 && i+4 < len(params) {
					col := tcell.NewRGBColor(
						int32(clampInt(params[i+2], 0, 255)),
						int32(clampInt(params[i+3], 0, 255)),
						int32(clampInt(params[i+4], 0, 255)),
					)
					if code == 38 {
						e.curFG = col
					} else {
						e.curBG = col
					}
					i += 4
				}
			}
		}
	}
}

func (e *Emulator) putRune(r rune) {
	w := runeDisplayWidth(r)
	if w <= 0 {
		return
	}
	e.lastRune = r

	if e.pendingWrap {
		if e.autoWrap {
			e.cx = 0
			e.lineFeed()
		}
		e.pendingWrap = false
	}
	if w == 2 && e.cx == e.cols-1 {
		if e.autoWrap {
			e.grid[e.cy][e.cx] = blankCell(tcell.ColorDefault, e.curBG)
			e.cx = 0
			e.lineFeed()
		} else {
			w = 1
		}
	}

	row := e.grid[e.cy]
	// 덮어쓸 위치가 기존 전각 문자의 후속 칸이면 선행 칸 정리
	if row[e.cx].Width == 0 && e.cx > 0 {
		row[e.cx-1] = blankCell(tcell.ColorDefault, e.curBG)
	}
	// 기존 전각 문자의 선행 칸을 1칸 문자로 덮어쓸 때 후속 칸 정리
	if row[e.cx].Width == 2 && e.cx+1 < e.cols {
		row[e.cx+1] = blankCell(tcell.ColorDefault, e.curBG)
	}

	cell := Cell{
		Rune:      r,
		Width:     w,
		FG:        e.curFG,
		BG:        e.curBG,
		Bold:      e.curBold,
		Dim:       e.curDim,
		Italic:    e.curItalic,
		Underline: e.curUnderline,
		Reverse:   e.curReverse,
	}
	row[e.cx] = cell

	if w == 2 && e.cx+1 < e.cols {
		if row[e.cx+1].Width == 2 && e.cx+2 < e.cols {
			row[e.cx+2] = blankCell(tcell.ColorDefault, e.curBG)
		}
		row[e.cx+1] = Cell{
			Rune:      0,
			Width:     0,
			FG:        e.curFG,
			BG:        e.curBG,
			Bold:      e.curBold,
			Dim:       e.curDim,
			Italic:    e.curItalic,
			Underline: e.curUnderline,
			Reverse:   e.curReverse,
		}
	}

	if e.cx+w >= e.cols {
		if e.autoWrap {
			e.cx = e.cols - 1
			e.pendingWrap = true
		} else {
			e.cx = e.cols - 1
		}
	} else {
		e.cx += w
	}
}

func (e *Emulator) lineFeed() {
	e.pendingWrap = false
	if e.cy == e.scrollBot {
		e.scrollUpRegion(1)
	} else if e.cy < e.rows-1 {
		e.cy++
	}
}

func (e *Emulator) reverseIndex() {
	e.pendingWrap = false
	if e.cy == e.scrollTop {
		e.scrollDownRegion(1)
	} else if e.cy > 0 {
		e.cy--
	}
}

func (e *Emulator) scrollUpRegion(count int) {
	top, bot := e.scrollTop, e.scrollBot
	if top < 0 || bot >= e.rows || top > bot {
		top, bot = 0, e.rows-1
	}
	if count < 1 {
		count = 1
	}
	for n := 0; n < count; n++ {
		popped := e.grid[top]
		if top == 0 && bot == e.rows-1 && !e.altActive {
			if len(e.scrollback) >= e.maxScrollback {
				copy(e.scrollback, e.scrollback[1:])
				e.scrollback[len(e.scrollback)-1] = popped
			} else {
				e.scrollback = append(e.scrollback, popped)
			}
			if e.scrollOffset > 0 && e.scrollOffset < len(e.scrollback) {
				e.scrollOffset++
			}
		}
		copy(e.grid[top:bot], e.grid[top+1:bot+1])
		e.grid[bot] = e.makeRowWithBG(e.cols)
	}
}

func (e *Emulator) scrollDownRegion(count int) {
	top, bot := e.scrollTop, e.scrollBot
	if top < 0 || bot >= e.rows || top > bot {
		top, bot = 0, e.rows-1
	}
	if count < 1 {
		count = 1
	}
	for n := 0; n < count; n++ {
		copy(e.grid[top+1:bot+1], e.grid[top:bot])
		e.grid[top] = e.makeRowWithBG(e.cols)
	}
}

func (e *Emulator) eraseDisplay(mode int) {
	e.pendingWrap = false
	blank := blankCell(tcell.ColorDefault, e.curBG)
	switch mode {
	case 0:
		for c := e.cx; c < e.cols; c++ {
			e.grid[e.cy][c] = blank
		}
		for r := e.cy + 1; r < e.rows; r++ {
			e.grid[r] = e.makeRowWithBG(e.cols)
		}
	case 1:
		for r := 0; r < e.cy; r++ {
			e.grid[r] = e.makeRowWithBG(e.cols)
		}
		for c := 0; c <= e.cx && c < e.cols; c++ {
			e.grid[e.cy][c] = blank
		}
	case 2:
		for r := 0; r < e.rows; r++ {
			e.grid[r] = e.makeRowWithBG(e.cols)
		}
	case 3:
		e.scrollback = nil
		e.scrollOffset = 0
		for r := 0; r < e.rows; r++ {
			e.grid[r] = e.makeRowWithBG(e.cols)
		}
	}
}

func (e *Emulator) eraseLine(mode int) {
	e.pendingWrap = false
	blank := blankCell(tcell.ColorDefault, e.curBG)
	row := e.grid[e.cy]
	switch mode {
	case 0:
		if e.cx > 0 && row[e.cx].Width == 0 {
			row[e.cx-1] = blank
		}
		for c := e.cx; c < e.cols; c++ {
			row[c] = blank
		}
	case 1:
		for c := 0; c <= e.cx && c < e.cols; c++ {
			row[c] = blank
		}
		if e.cx+1 < e.cols && row[e.cx+1].Width == 0 {
			row[e.cx+1] = blank
		}
	case 2:
		e.grid[e.cy] = e.makeRowWithBG(e.cols)
	}
}

func (e *Emulator) insertLines(count int) {
	if e.cy < e.scrollTop || e.cy > e.scrollBot {
		return
	}
	e.pendingWrap = false
	if count > e.scrollBot-e.cy+1 {
		count = e.scrollBot - e.cy + 1
	}
	for n := 0; n < count; n++ {
		copy(e.grid[e.cy+1:e.scrollBot+1], e.grid[e.cy:e.scrollBot])
		e.grid[e.cy] = e.makeRowWithBG(e.cols)
	}
}

func (e *Emulator) deleteLines(count int) {
	if e.cy < e.scrollTop || e.cy > e.scrollBot {
		return
	}
	e.pendingWrap = false
	if count > e.scrollBot-e.cy+1 {
		count = e.scrollBot - e.cy + 1
	}
	for n := 0; n < count; n++ {
		copy(e.grid[e.cy:e.scrollBot], e.grid[e.cy+1:e.scrollBot+1])
		e.grid[e.scrollBot] = e.makeRowWithBG(e.cols)
	}
}

func (e *Emulator) insertChars(count int) {
	e.pendingWrap = false
	row := e.grid[e.cy]
	if count > e.cols-e.cx {
		count = e.cols - e.cx
	}
	copy(row[e.cx+count:], row[e.cx:e.cols-count])
	blank := blankCell(tcell.ColorDefault, e.curBG)
	for c := e.cx; c < e.cx+count; c++ {
		row[c] = blank
	}
}

func (e *Emulator) deleteChars(count int) {
	e.pendingWrap = false
	row := e.grid[e.cy]
	if count > e.cols-e.cx {
		count = e.cols - e.cx
	}
	copy(row[e.cx:], row[e.cx+count:])
	blank := blankCell(tcell.ColorDefault, e.curBG)
	for c := e.cols - count; c < e.cols; c++ {
		row[c] = blank
	}
}

func (e *Emulator) eraseChars(count int) {
	e.pendingWrap = false
	row := e.grid[e.cy]
	blank := blankCell(tcell.ColorDefault, e.curBG)
	lim := minInt(e.cols, e.cx+count)
	for c := e.cx; c < lim; c++ {
		row[c] = blank
	}
}

func parseCSIParams(raw string) []int {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			out = append(out, 0)
			continue
		}
		if colon := strings.IndexByte(p, ':'); colon >= 0 {
			p = p[:colon]
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, v)
	}
	return out
}

func runeDisplayWidth(r rune) int {
	if r < 0x20 || r == 0x7f {
		return 0
	}
	if r < utf8.RuneSelf {
		return 1
	}
	w := uniseg.StringWidth(string(r))
	if w < 0 {
		return 0
	}
	if w > 2 {
		return 2
	}
	return w
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
