// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon 설정 매니저(v1 호환 로드, 0600 원자적 저장, mtime 핫리로드)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// FileSignature는 파일 변경 감지를 위한 (수정시각 ns, 크기, inode) 스냅샷입니다.
type FileSignature struct {
	MtimeNS int64
	Size    int64
	Inode   uint64
}

// ReadFileSignature는 path의 현재 FileSignature를 조회하여 반환합니다.
// 파일이 존재하지 않거나 stat에 실패하면 nil을 반환합니다.
func ReadFileSignature(path string) *FileSignature {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &FileSignature{
		MtimeNS: fi.ModTime().UnixNano(),
		Size:    fi.Size(),
		Inode:   fileInode(fi),
	}
}

// SignaturesEqual은 두 FileSignature 포인터가 동일한 파일 상태를 가리키는지 비교합니다.
func SignaturesEqual(a, b *FileSignature) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// Manager는 config.json의 로드, v1 마이그레이션, 0600 권한 원자적 저장,
// 다중 인스턴스 mtime 핫리로드를 관리합니다.
// 불변식: 모든 테이블은 항상 최소 1개 이상의 표시 컬럼을 유지하며,
// 내부 상태는 sync.RWMutex로 보호되고 저장 시 프로세스 간 flock을 사용해 goroutine-safe 합니다.
type Manager struct {
	mu          sync.RWMutex
	configPath  string
	general     GeneralConfig
	tables      map[string][]ColumnSpec
	lastSig     *FileSignature
	lastLoadErr error
}

// NewManager는 지정한 configPath(비어 있으면 XDG 기본 경로)로 Manager를 생성하고 초기 로드를 수행합니다.
// 설정 파일이 없거나 손상된 경우에도 기본값으로 안전하게 초기화되며, 초기 로드 실패 원인은 LastLoadError로 조회할 수 있습니다.
func NewManager(configPath string) *Manager {
	resolved := ExpandPath(configPath)
	if resolved == "" {
		resolved = ResolveDefaultConfigPath()
	}
	m := &Manager{
		configPath: resolved,
		general:    DefaultGeneralConfig(),
		tables: map[string][]ColumnSpec{
			TableContainers: DefaultContainerColumns(),
			TableImages:     DefaultImageColumns(),
			TableBridges:    DefaultBridgeColumns(),
		},
	}
	m.lastLoadErr = m.Load()
	return m
}

// ConfigPath는 Manager가 관리하는 config.json의 절대 또는 확장된 경로를 반환합니다.
func (m *Manager) ConfigPath() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configPath
}

// LastLoadError는 가장 최근 Load 호출에서 발생한 오류를 반환합니다(정상 로드 또는 미존재 시 nil).
func (m *Manager) LastLoadError() error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastLoadErr
}

// General은 현재 일반 설정의 값 복사본을 반환합니다.
func (m *Manager) General() GeneralConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.general
}

// SetGeneral은 전달된 cfg를 허용 범위로 정규화하여 일반 설정에 반영합니다.
func (m *Manager) SetGeneral(cfg GeneralConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.general = sanitizeGeneralConfig(cfg)
}

// UpdateGeneral은 락 보호 하에 fn으로 일반 설정을 수정한 뒤 허용 범위로 정규화합니다.
// fn이 nil이면 아무 작업도 수행하지 않습니다.
func (m *Manager) UpdateGeneral(fn func(*GeneralConfig)) {
	if fn == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.general
	fn(&cfg)
	m.general = sanitizeGeneralConfig(cfg)
}

// Load는 디스크의 config.json을 읽어 메모리 상태를 갱신합니다.
// 파일이 존재하지 않으면 오류 없이 기본 상태를 유지하고 nil을 반환합니다.
// 파일 읽기 실패, JSON 구문 오류, 또는 최상위 구조가 객체가 아닐 때(ErrInvalidConfigFormat) 오류를 반환합니다.
func (m *Manager) Load() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.loadLocked()
	m.lastLoadErr = err
	return err
}

func (m *Manager) loadLocked() error {
	sig := ReadFileSignature(m.configPath)
	if sig == nil {
		m.lastSig = nil
		return nil
	}

	rawBytes, err := os.ReadFile(m.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.lastSig = nil
			return nil
		}
		return fmt.Errorf("설정 파일 읽기 실패 (%s): %w", m.configPath, err)
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &root); err != nil {
		return fmt.Errorf("설정 파일 JSON 파싱 실패 (%s): %w", m.configPath, err)
	}
	if root == nil {
		return fmt.Errorf("설정 파일 형식 오류 (%s): %w", m.configPath, ErrInvalidConfigFormat)
	}

	m.lastSig = sig

	if rawGen, ok := root["general"]; ok {
		var genMap map[string]json.RawMessage
		if err := json.Unmarshal(rawGen, &genMap); err == nil && genMap != nil {
			applyGeneralFromMap(&m.general, genMap)
		}
	}

	if rawTables, ok := root["tables"]; ok {
		var tablesMap map[string]json.RawMessage
		if err := json.Unmarshal(rawTables, &tablesMap); err == nil && tablesMap != nil {
			applyTableColumns(m.tables, tablesMap, TableContainers, DefaultContainerColumns(), nil)
			applyTableColumns(m.tables, tablesMap, TableImages, DefaultImageColumns(), map[string]string{"SIZE": "DISK_USAGE"})
			applyTableColumns(m.tables, tablesMap, TableBridges, DefaultBridgeColumns(), nil)
		}
	}

	return nil
}

// ReloadIfChanged는 디스크의 config.json 시그니처(mtime, 크기, inode)가 변경되었을 때만 재로드합니다.
// 재로드가 수행되었으면 true를 반환하며, 파일 미변경 또는 삭제 시 (false, nil)을 반환합니다.
func (m *Manager) ReloadIfChanged() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sig := ReadFileSignature(m.configPath)
	if SignaturesEqual(sig, m.lastSig) {
		return false, nil
	}
	if sig == nil {
		m.lastSig = nil
		return false, nil
	}
	if err := m.loadLocked(); err != nil {
		m.lastLoadErr = err
		return false, err
	}
	m.lastLoadErr = nil
	return true, nil
}

type persistedTable struct {
	Columns []ColumnSpec `json:"columns"`
}

type persistedConfig struct {
	Version int                       `json:"version"`
	General GeneralConfig             `json:"general"`
	Tables  map[string]persistedTable `json:"tables"`
}

// Save는 현재 설정을 프로세스 간 flock 보호 하에 0600 임시 파일로 작성한 뒤 원자적으로 교체 저장합니다.
// JSON 인코딩, 디렉토리 생성, 파일 쓰기 또는 원자적 교체 중 실패 시 래핑된 오류를 반환합니다.
func (m *Manager) Save() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.general = sanitizeGeneralConfig(m.general)
	payload := persistedConfig{
		Version: SchemaVersion,
		General: m.general,
		Tables: map[string]persistedTable{
			TableContainers: {Columns: cloneColumns(m.tables[TableContainers])},
			TableImages:     {Columns: cloneColumns(m.tables[TableImages])},
			TableBridges:    {Columns: cloneColumns(m.tables[TableBridges])},
		},
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		return fmt.Errorf("설정 JSON 직렬화 실패: %w", err)
	}

	return WithFileLock(m.configPath, func() error {
		if err := AtomicWriteFile0600(m.configPath, buf.Bytes()); err != nil {
			return err
		}
		m.lastSig = ReadFileSignature(m.configPath)
		return nil
	})
}

// VisibleColumns는 지정한 tableName에서 표시 활성화된 컬럼의 복사본을 Order 순으로 반환합니다.
// 모든 컬럼이 숨김 상태인 경우 첫 번째 컬럼을 표시로 보정하여 반환합니다.
func (m *Manager) VisibleColumns(tableName string) []ColumnSpec {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cols := cloneColumns(m.tables[tableName])
	sort.SliceStable(cols, func(i, j int) bool {
		return cols[i].Order < cols[j].Order
	})
	visible := make([]ColumnSpec, 0, len(cols))
	for _, c := range cols {
		if c.Visible {
			visible = append(visible, c)
		}
	}
	if len(visible) == 0 && len(cols) > 0 {
		cols[0].Visible = true
		return []ColumnSpec{cols[0]}
	}
	return visible
}

// AllColumns는 지정한 tableName의 전체 컬럼 정의 복사본을 반환합니다.
func (m *Manager) AllColumns(tableName string) []ColumnSpec {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneColumns(m.tables[tableName])
}

// SetColumns는 지정한 tableName의 컬럼 구성을 복사하고 최소 1개 표시 및 순서(1..N)를 정규화하여 교체합니다.
func (m *Manager) SetColumns(tableName string, columns []ColumnSpec) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cloned := cloneColumns(columns)
	ensureAtLeastOneVisible(cloned)
	normalizeColumnOrders(cloned)
	m.tables[tableName] = cloned
}

// ResetTable은 지정한 tableName의 컬럼 구성을 기본값으로 초기화하고 새 복사본을 반환합니다.
func (m *Manager) ResetTable(tableName string) []ColumnSpec {
	m.mu.Lock()
	defer m.mu.Unlock()

	defaults := DefaultColumns(tableName)
	m.tables[tableName] = defaults
	return cloneColumns(defaults)
}

func applyGeneralFromMap(dst *GeneralConfig, m map[string]json.RawMessage) {
	if v, ok := decodeFloat(m, "refresh_interval_sec"); ok {
		dst.RefreshIntervalSec = clampFloat(v, MinRefreshInterval, MaxRefreshInterval)
	}
	if v, ok := decodeBool(m, "show_all_containers"); ok {
		dst.ShowAllContainers = v
	}
	if v, ok := decodeBool(m, "show_all_images"); ok {
		dst.ShowAllImages = v
	}
	if v, ok := decodeFloat(m, "split_ratio_vertical"); ok {
		dst.SplitRatioVertical = round2(clampFloat(v, MinSplitVertical, MaxSplitVertical))
	}
	if v, ok := decodeFloat(m, "split_ratio_horizontal"); ok {
		dst.SplitRatioHorizontal = round2(clampFloat(v, MinSplitHorizontal, MaxSplitHorizontal))
	}
	if v, ok := decodeInt(m, "mouse_scroll_lines"); ok {
		dst.MouseScrollLines = clampInt(v, MinMouseScrollLines, MaxMouseScrollLines)
	}
	if v, ok := decodeInt(m, "terminal_min_cols"); ok {
		if v <= 0 {
			dst.TerminalMinCols = 0
		} else {
			dst.TerminalMinCols = clampInt(v, MinTerminalSafeCols, MaxTerminalMinCols)
		}
	}
	if v, ok := decodeFloat(m, "split_ratio_terminal"); ok {
		dst.SplitRatioTerminal = round2(clampFloat(v, MinSplitTerminal, MaxSplitTerminal))
	}
	if v, ok := decodeString(m, "osc52_copy_popup"); ok {
		mode := strings.ToLower(strings.TrimSpace(v))
		if IsValidOSC52Mode(mode) {
			dst.OSC52CopyPopup = mode
		}
	} else if legacyBool, ok := decodeBool(m, "osc52_show_copy_popup"); ok {
		if legacyBool {
			dst.OSC52CopyPopup = OSC52PopupAuto
		} else {
			dst.OSC52CopyPopup = OSC52PopupOff
		}
	}
	if v, ok := decodeInt(m, "clipboard_bridge_port"); ok && IsValidBridgePort(v) {
		dst.ClipboardBridgePort = v
	}
	if v, ok := decodeString(m, "drag_select_action"); ok {
		act := strings.ToLower(strings.TrimSpace(v))
		if IsValidDragSelectAction(act) {
			dst.DragSelectAction = act
		}
	}
	if v, ok := decodeString(m, "theme"); ok {
		theme := strings.ToLower(strings.TrimSpace(v))
		if IsValidTheme(theme) {
			dst.Theme = theme
		}
	}
}

func sanitizeGeneralConfig(cfg GeneralConfig) GeneralConfig {
	cfg.RefreshIntervalSec = clampFloat(cfg.RefreshIntervalSec, MinRefreshInterval, MaxRefreshInterval)
	cfg.SplitRatioVertical = round2(clampFloat(cfg.SplitRatioVertical, MinSplitVertical, MaxSplitVertical))
	cfg.SplitRatioHorizontal = round2(clampFloat(cfg.SplitRatioHorizontal, MinSplitHorizontal, MaxSplitHorizontal))
	cfg.MouseScrollLines = clampInt(cfg.MouseScrollLines, MinMouseScrollLines, MaxMouseScrollLines)
	if cfg.TerminalMinCols <= 0 {
		cfg.TerminalMinCols = 0
	} else {
		cfg.TerminalMinCols = clampInt(cfg.TerminalMinCols, MinTerminalSafeCols, MaxTerminalMinCols)
	}
	cfg.SplitRatioTerminal = round2(clampFloat(cfg.SplitRatioTerminal, MinSplitTerminal, MaxSplitTerminal))

	mode := strings.ToLower(strings.TrimSpace(cfg.OSC52CopyPopup))
	if IsValidOSC52Mode(mode) {
		cfg.OSC52CopyPopup = mode
	} else {
		cfg.OSC52CopyPopup = OSC52PopupAuto
	}

	if !IsValidBridgePort(cfg.ClipboardBridgePort) {
		cfg.ClipboardBridgePort = DefaultClipboardBridgePort
	}

	act := strings.ToLower(strings.TrimSpace(cfg.DragSelectAction))
	if IsValidDragSelectAction(act) {
		cfg.DragSelectAction = act
	} else {
		cfg.DragSelectAction = DragSelectMenu
	}

	theme := strings.ToLower(strings.TrimSpace(cfg.Theme))
	if IsValidTheme(theme) {
		cfg.Theme = theme
	} else {
		cfg.Theme = DefaultTheme
	}

	return cfg
}

func applyTableColumns(
	tables map[string][]ColumnSpec,
	rawTables map[string]json.RawMessage,
	tableName string,
	defaults []ColumnSpec,
	aliases map[string]string,
) {
	rawTable, ok := rawTables[tableName]
	if !ok {
		return
	}
	var tableObj map[string]json.RawMessage
	if err := json.Unmarshal(rawTable, &tableObj); err != nil || tableObj == nil {
		return
	}
	rawCols, ok := tableObj["columns"]
	if !ok {
		return
	}
	tables[tableName] = mergeColumns(rawCols, defaults, aliases)
}

func mergeColumns(rawCols json.RawMessage, defaults []ColumnSpec, aliases map[string]string) []ColumnSpec {
	var rawList []json.RawMessage
	if err := json.Unmarshal(rawCols, &rawList); err != nil {
		return cloneColumns(defaults)
	}

	defaultMap := make(map[string]ColumnSpec, len(defaults))
	for _, c := range defaults {
		defaultMap[c.Key] = c
	}

	parsed := make(map[string]ColumnSpec, len(defaults))
	for idx, rawItem := range rawList {
		var item map[string]json.RawMessage
		if err := json.Unmarshal(rawItem, &item); err != nil || item == nil {
			continue
		}
		rawKeyStr, _ := decodeString(item, "key")
		rawKey := strings.ToUpper(strings.TrimSpace(rawKeyStr))
		key := rawKey
		aliased := false
		if aliases != nil {
			if mapped, exists := aliases[rawKey]; exists {
				key = mapped
				aliased = true
			}
		}
		base, valid := defaultMap[key]
		if !valid {
			continue
		}
		if _, dup := parsed[key]; dup {
			continue
		}

		order := idx + 1
		if v, ok := decodeInt(item, "order"); ok {
			order = v
		}

		minW := base.MinWidth
		if v, ok := decodeInt(item, "min_width"); ok {
			if v < 4 {
				v = 4
			}
			minW = v
		}

		maxW := base.MaxWidth
		weight := base.Weight
		if _, hasMaxW := item["max_width"]; hasMaxW {
			if v, ok := decodeInt(item, "max_width"); ok {
				if v < 0 {
					v = 0
				}
				maxW = v
			}
			if v, ok := decodeFloat(item, "weight"); ok {
				if v < 0 {
					v = 0
				}
				weight = v
			}
		}
		if maxW > 0 && maxW < minW {
			maxW = minW
		}

		label := base.Label
		if !aliased {
			if v, ok := decodeString(item, "label"); ok {
				label = v
			}
		}

		visible := base.Visible
		if v, ok := decodeBool(item, "visible"); ok {
			visible = v
		}

		parsed[key] = ColumnSpec{
			Key:      key,
			Label:    label,
			Visible:  visible,
			Order:    order,
			MinWidth: minW,
			Weight:   weight,
			MaxWidth: maxW,
		}
	}

	maxOrder := 0
	for _, c := range parsed {
		if c.Order > maxOrder {
			maxOrder = c.Order
		}
	}
	for _, base := range defaults {
		if _, exists := parsed[base.Key]; !exists {
			maxOrder++
			cloned := base
			cloned.Order = maxOrder
			parsed[base.Key] = cloned
		}
	}

	cols := make([]ColumnSpec, 0, len(parsed))
	for _, c := range parsed {
		cols = append(cols, c)
	}
	sort.SliceStable(cols, func(i, j int) bool {
		if cols[i].Order != cols[j].Order {
			return cols[i].Order < cols[j].Order
		}
		return cols[i].Key < cols[j].Key
	})

	ensureAtLeastOneVisible(cols)
	normalizeColumnOrders(cols)
	return cols
}

func ensureAtLeastOneVisible(cols []ColumnSpec) {
	if len(cols) == 0 {
		return
	}
	for _, c := range cols {
		if c.Visible {
			return
		}
	}
	cols[0].Visible = true
}

func normalizeColumnOrders(cols []ColumnSpec) {
	sort.SliceStable(cols, func(i, j int) bool {
		return cols[i].Order < cols[j].Order
	})
	visible := make([]ColumnSpec, 0, len(cols))
	hidden := make([]ColumnSpec, 0, len(cols))
	for _, c := range cols {
		if c.Visible {
			visible = append(visible, c)
		} else {
			hidden = append(hidden, c)
		}
	}
	ordered := append(visible, hidden...)
	for i := range ordered {
		ordered[i].Order = i + 1
	}
	copy(cols, ordered)
}

func cloneColumns(src []ColumnSpec) []ColumnSpec {
	if len(src) == 0 {
		return nil
	}
	dst := make([]ColumnSpec, len(src))
	copy(dst, src)
	return dst
}

// AtomicWriteFile0600은 targetPath와 같은 디렉토리에 0600 권한 임시 파일을 작성·동기화한 뒤
// os.Rename으로 원자 교체합니다. 실패 시 생성된 임시 파일을 안전하게 정리합니다.
func AtomicWriteFile0600(targetPath string, content []byte) (retErr error) {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("설정 디렉토리 생성 실패 (%s): %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, fmt.Sprintf(".%s.*.tmp", filepath.Base(targetPath)))
	if err != nil {
		return fmt.Errorf("임시 설정 파일 생성 실패 (%s): %w", dir, err)
	}
	tmpPath := tmp.Name()
	closed := false
	committed := false
	defer func() {
		if !closed {
			if closeErr := tmp.Close(); closeErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("임시 설정 파일 닫기 실패 (%s): %w", tmpPath, closeErr))
			}
		}
		if !committed {
			if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf("임시 설정 파일 정리 실패 (%s): %w", tmpPath, rmErr))
			}
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("임시 설정 파일 권한(0600) 설정 실패 (%s): %w", tmpPath, err)
	}
	if _, err := tmp.Write(content); err != nil {
		return fmt.Errorf("임시 설정 파일 쓰기 실패 (%s): %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("임시 설정 파일 동기화 실패 (%s): %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		closed = true
		return fmt.Errorf("임시 설정 파일 닫기 실패 (%s): %w", tmpPath, err)
	}
	closed = true

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("설정 파일 원자적 교체 실패 (%s): %w", targetPath, err)
	}
	committed = true
	return nil
}

func decodeFloat(m map[string]json.RawMessage, key string) (float64, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func decodeInt(m map[string]json.RawMessage, key string) (int, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	var v int
	if err := json.Unmarshal(raw, &v); err == nil {
		return v, true
	}
	var fv float64
	if err := json.Unmarshal(raw, &fv); err == nil && !math.IsNaN(fv) && !math.IsInf(fv, 0) && fv == math.Trunc(fv) {
		return int(fv), true
	}
	return 0, false
}

func decodeBool(m map[string]json.RawMessage, key string) (bool, bool) {
	raw, ok := m[key]
	if !ok {
		return false, false
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, false
	}
	return v, true
}

func decodeString(m map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := m[key]
	if !ok {
		return "", false
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", false
	}
	return v, true
}

func clampFloat(v, minVal, maxVal float64) float64 {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func clampInt(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
