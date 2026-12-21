// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 이미지 Pull/Delete 검증, 중복 탐지 및 로그 스트림 디멀티플렉서
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	imageRefRegex        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,255}$`)
	dockerPullPrefixRe   = regexp.MustCompile(`(?i)^(?:sudo\s+)?docker\s+(?:image\s+)?pull\s+`)
	dockerLoadPrefixRe   = regexp.MustCompile(`(?i)^(?:sudo\s+)?docker\s+(?:image\s+)?load\s+(?:(?:-i|--input)(?:\s+|=)|<\s*)`)
	badColonSHA256Re     = regexp.MustCompile(`(?i):sha256:[0-9a-f]+$`)
	suspiciousSHA256TagR = regexp.MustCompile(`(?i)^sha256-[0-9a-f]{16,}$`)
)

// ErrInvalidImageRef는 이미지 Pull/Delete/Tag 대상 참조 문자열이 규격에 맞지 않을 때 반환됩니다.
var ErrInvalidImageRef = errors.New("유효하지 않은 이미지 참조입니다")

// ErrInvalidImagePath는 로컬 이미지 아카이브 경로가 존재하지 않거나 읽을 수 없을 때 반환됩니다.
var ErrInvalidImagePath = errors.New("유효하지 않은 이미지 아카이브 경로입니다")

// ErrImageInUse는 컨테이너가 사용 중인(EXTRA=U) 이미지 삭제를 시도할 때 반환됩니다.
var ErrImageInUse = errors.New("사용 중인 이미지(EXTRA=U)는 삭제할 수 없습니다")

// ImageProgressDetail은 Docker Engine API(/images/create, /images/load) 스트림의
// 구조화된 진행률 메타데이터(progressDetail)입니다.
// Docker Engine v29+(API v1.52+)에서 레거시 문자열 필드(progress)가 제거됨에 따라
// 실시간 진행률 바 및 전송량 계산의 기본 소스로 사용됩니다.
type ImageProgressDetail struct {
	Current    int64  `json:"current"`
	Total      int64  `json:"total"`
	Start      int64  `json:"start"`
	HideCounts bool   `json:"hidecounts"`
	Units      string `json:"units"`
}

// ImageErrorDetail은 Docker Engine API 스트림의 구조화된 오류 정보(errorDetail)입니다.
type ImageErrorDetail struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ImageStreamMessage는 POST /images/create 및 POST /images/load NDJSON 스트림의 단일 레코드입니다.
type ImageStreamMessage struct {
	ID             string               `json:"id"`
	Status         string               `json:"status"`
	Stream         string               `json:"stream"`
	Progress       string               `json:"progress"`
	ProgressDetail *ImageProgressDetail `json:"progressDetail"`
	Error          string               `json:"error"`
	ErrorDetail    *ImageErrorDetail    `json:"errorDetail"`
}

// ErrorMessage는 errorDetail.message를 우선 확인하고, 비어 있으면 레거시 error 문자열을 반환합니다.
func (m ImageStreamMessage) ErrorMessage() string {
	if m.ErrorDetail != nil {
		if msg := strings.TrimSpace(m.ErrorDetail.Message); msg != "" {
			return msg
		}
	}
	return strings.TrimSpace(m.Error)
}

const defaultProgressBarWidth = 24

// FormatProgressBytes는 진행률 바 옆에 표기할 전송 바이트 크기를 읽기 쉬운 문자열로 변환합니다.
// 대용량 이미지(GB 이상)에서도 실시간 변화가 드러나도록 소수 둘째 자리까지 표시합니다.
func FormatProgressBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kB = 1000.0
		mB = 1000.0 * kB
		gB = 1000.0 * mB
		tB = 1000.0 * gB
	)
	v := float64(n)
	switch {
	case v >= tB:
		return fmt.Sprintf("%.2f TB", v/tB)
	case v >= gB:
		return fmt.Sprintf("%.2f GB", v/gB)
	case v >= mB:
		return fmt.Sprintf("%.1f MB", v/mB)
	case v >= kB:
		return fmt.Sprintf("%.1f kB", v/kB)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// FormatProgressBar는 current/total 비율을 지정한 폭(width)의 ASCII 진행률 바와 백분율(0~100)로 변환합니다.
func FormatProgressBar(current, total int64, width int) (string, float64) {
	if width <= 0 {
		width = defaultProgressBarWidth
	}
	if total <= 0 {
		return "[" + strings.Repeat(" ", width) + "]", 0
	}
	ratio := float64(current) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	pct := ratio * 100.0
	filled := int(ratio * float64(width))
	switch {
	case filled >= width:
		return "[" + strings.Repeat("=", width) + "]", pct
	case filled <= 0 && current <= 0:
		return "[" + strings.Repeat(" ", width) + "]", pct
	default:
		return "[" + strings.Repeat("=", filled) + ">" + strings.Repeat(" ", width-filled-1) + "]", pct
	}
}

// FormatProgressDetail은 구조화된 progressDetail로부터 진행률 바·백분율·전송량 문자열을 생성합니다.
// progressDetail이 비어 있으면 구버전 Docker Engine 호환을 위해 legacyProgress 문자열로 폴백합니다.
func FormatProgressDetail(detail *ImageProgressDetail, legacyProgress string) string {
	if detail != nil {
		units := strings.TrimSpace(detail.Units)
		isBytes := units == "" || strings.EqualFold(units, "bytes")
		if detail.Total > 0 {
			bar, pct := FormatProgressBar(detail.Current, detail.Total, defaultProgressBarWidth)
			if detail.HideCounts {
				return fmt.Sprintf("%s %5.1f%%", bar, pct)
			}
			if isBytes {
				return fmt.Sprintf("%s %5.1f%%  %s / %s", bar, pct, FormatProgressBytes(detail.Current), FormatProgressBytes(detail.Total))
			}
			cur := detail.Current
			if cur < 0 {
				cur = 0
			}
			return fmt.Sprintf("%s %5.1f%%  %d / %d %s", bar, pct, cur, detail.Total, units)
		}
		if detail.Current > 0 && !detail.HideCounts {
			if isBytes {
				return FormatProgressBytes(detail.Current)
			}
			return fmt.Sprintf("%d %s", detail.Current, units)
		}
	}
	return strings.TrimSpace(legacyProgress)
}

// FormatImageStreamLine은 단일 ImageStreamMessage를 스트림 모달 표시용 한 줄 문자열로 포맷합니다.
func FormatImageStreamLine(msg ImageStreamMessage) string {
	id := strings.TrimSpace(msg.ID)
	status := strings.TrimSpace(msg.Status)
	prog := FormatProgressDetail(msg.ProgressDetail, msg.Progress)

	if id != "" {
		if prog != "" {
			return fmt.Sprintf("%s: %-16s %s", id, status, prog)
		}
		return fmt.Sprintf("%s: %s", id, status)
	}
	if prog != "" {
		if status != "" {
			return fmt.Sprintf("%s %s", status, prog)
		}
		return prog
	}
	return status
}

type pullLayerState struct {
	status    string
	dlCurrent int64
	dlTotal   int64
	exCurrent int64
	exTotal   int64
	done      bool
}

// PullProgressTracker는 이미지 Pull 스트림의 레이어별 진행 상태를 집계하여
// 상단 상태 배지 문자열(예: "PULLING 52% (3/10)")을 생성합니다.
// 단일 스트림 소비 고루틴에서 사용하도록 설계되었습니다.
type PullProgressTracker struct {
	layers    map[string]*pullLayerState
	lastBadge string
}

// NewPullProgressTracker는 빈 PullProgressTracker 인스턴스를 생성합니다.
func NewPullProgressTracker() *PullProgressTracker {
	return &PullProgressTracker{
		layers: make(map[string]*pullLayerState),
	}
}

// Update는 수신한 스트림 메시지로 레이어 상태를 갱신하고,
// 상단 배지 문자열이 이전과 달라진 경우 (badge, true)를 반환합니다.
func (pt *PullProgressTracker) Update(msg ImageStreamMessage) (string, bool) {
	id := strings.TrimSpace(msg.ID)
	if id == "" {
		return pt.lastBadge, false
	}
	status := strings.TrimSpace(msg.Status)
	lowerStatus := strings.ToLower(status)
	if !isTrackedPullLayerStatus(lowerStatus) {
		return pt.lastBadge, false
	}

	st, exists := pt.layers[id]
	if !exists {
		st = &pullLayerState{}
		pt.layers[id] = st
	}
	st.status = lowerStatus

	switch lowerStatus {
	case "downloading":
		if msg.ProgressDetail != nil && msg.ProgressDetail.Total > 0 {
			st.dlTotal = msg.ProgressDetail.Total
			st.dlCurrent = clampInt64Range(msg.ProgressDetail.Current, 0, st.dlTotal)
		}
	case "download complete":
		if st.dlTotal > 0 {
			st.dlCurrent = st.dlTotal
		}
	case "extracting":
		if msg.ProgressDetail != nil && msg.ProgressDetail.Total > 0 {
			st.exTotal = msg.ProgressDetail.Total
			st.exCurrent = clampInt64Range(msg.ProgressDetail.Current, 0, st.exTotal)
		}
	case "pull complete", "already exists":
		st.done = true
		if st.dlTotal > 0 {
			st.dlCurrent = st.dlTotal
		}
		if st.exTotal > 0 {
			st.exCurrent = st.exTotal
		}
	}

	badge := pt.Badge()
	if badge == "" || badge == pt.lastBadge {
		return pt.lastBadge, false
	}
	pt.lastBadge = badge
	return badge, true
}

// Badge는 현재 집계된 레이어 진행률을 반영한 상태 배지 문자열을 반환합니다.
func (pt *PullProgressTracker) Badge() string {
	totalLayers := len(pt.layers)
	if totalLayers == 0 {
		return ""
	}
	var (
		doneLayers     int
		dlCurSum       int64
		dlTotSum       int64
		exCurSum       int64
		exTotSum       int64
		anyDownloading bool
		anyExtracting  bool
	)
	for _, st := range pt.layers {
		if st.done {
			doneLayers++
		}
		if st.dlTotal > 0 {
			dlTotSum += st.dlTotal
			dlCurSum += st.dlCurrent
		}
		if st.exTotal > 0 {
			exTotSum += st.exTotal
			exCurSum += st.exCurrent
		}
		if st.status == "downloading" {
			anyDownloading = true
		} else if st.status == "extracting" {
			anyExtracting = true
		}
	}

	if dlTotSum > 0 && (anyDownloading || dlCurSum < dlTotSum) {
		return fmt.Sprintf("PULLING %.0f%% (%d/%d)", calcClampedPct(dlCurSum, dlTotSum), doneLayers, totalLayers)
	}
	if exTotSum > 0 && anyExtracting {
		return fmt.Sprintf("EXTRACTING %.0f%% (%d/%d)", calcClampedPct(exCurSum, exTotSum), doneLayers, totalLayers)
	}
	return fmt.Sprintf("RUNNING (%d/%d)", doneLayers, totalLayers)
}

func isTrackedPullLayerStatus(lowerStatus string) bool {
	switch lowerStatus {
	case "pulling fs layer", "waiting", "downloading", "verifying checksum",
		"download complete", "extracting", "pull complete", "already exists":
		return true
	default:
		return strings.HasPrefix(lowerStatus, "mounted from ")
	}
}

func clampInt64Range(v, minVal, maxVal int64) int64 {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func calcClampedPct(cur, total int64) float64 {
	if total <= 0 {
		return 0
	}
	pct := float64(cur) * 100.0 / float64(total)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// NormalizeImageRef는 이미지 참조 문자열을 (정규화 전체 ref, repository, tag)로 분리합니다.
// 태그가 생략된 경우 ':latest'를 기본 태그로 부여합니다.
func NormalizeImageRef(rawRef string) (fullRef, repo, tag string) {
	ref := strings.TrimSpace(rawRef)
	if atIdx := strings.IndexByte(ref, '@'); atIdx >= 0 {
		return ref, ref[:atIdx], ref[atIdx:]
	}
	lastSlash := strings.LastIndexByte(ref, '/')
	lastColon := strings.LastIndexByte(ref, ':')
	if lastColon > lastSlash {
		return ref, ref[:lastColon], ref[lastColon+1:]
	}
	return ref + ":latest", ref, "latest"
}

// IsSuspiciousSHA256Tag는 GHCR 등의 OCI/Cosign 메타데이터 태그(':sha256-<hex>') 형태인지 판별합니다.
func IsSuspiciousSHA256Tag(tag string) bool {
	return suspiciousSHA256TagR.MatchString(strings.TrimSpace(tag))
}

// ValidateImagePullRef는 사용자 입력에서 'docker pull ' 접두어를 제거하고 유효성을 검증한 뒤
// (정규화 ref, repository, tag, error)를 반환합니다.
func ValidateImagePullRef(rawRef string) (fullRef, repo, tag string, err error) {
	ref := strings.TrimSpace(dockerPullPrefixRe.ReplaceAllString(strings.TrimSpace(rawRef), ""))
	if ref == "" {
		return "", "", "", fmt.Errorf("다운로드할 이미지 이름(예: nginx:latest)을 입력해 주세요: %w", ErrInvalidImageRef)
	}
	for _, r := range ref {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return "", "", "", fmt.Errorf("이미지 이름에 공백을 포함할 수 없습니다: %w", ErrInvalidImageRef)
		}
	}
	if badColonSHA256Re.MatchString(ref) {
		return "", "", "", fmt.Errorf("다이제스트 참조는 ':' 대신 '@sha256:...' 형식을 사용해야 합니다: %w", ErrInvalidImageRef)
	}
	if !imageRefRegex.MatchString(ref) {
		return "", "", "", fmt.Errorf("유효하지 않은 이미지 참조 형식입니다: %w", ErrInvalidImageRef)
	}
	fullRef, repo, tag = NormalizeImageRef(ref)
	if repo == "" || tag == "" || tag == "@" {
		return "", "", "", fmt.Errorf("Repository 또는 Tag/Digest 형식이 올바르지 않습니다: %w", ErrInvalidImageRef)
	}
	return fullRef, repo, tag, nil
}

// NormalizeLocalFilePath는 'docker load -i ...' 접두어, 따옴표 및 '~/' 홈 경로를 정규화합니다.
func NormalizeLocalFilePath(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSpace(dockerLoadPrefixRe.ReplaceAllString(s, ""))
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			s = strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	if s == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home
		}
	} else if strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, s[2:])
		}
	}
	return s
}

// InspectLocalArchive는 입력 중인 경로가 읽기 가능한 로컬 일반 파일인지 비오류로 미리 확인합니다.
func InspectLocalArchive(rawPath string) (absPath string, sizeBytes int64, ok bool) {
	cleaned := NormalizeLocalFilePath(rawPath)
	if cleaned == "" {
		return "", 0, false
	}
	resolved, err := filepath.Abs(cleaned)
	if err != nil {
		return "", 0, false
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() || info.Size() <= 0 {
		return "", 0, false
	}
	return resolved, info.Size(), true
}

// ValidateImageLoadPath는 로컬 Docker 이미지 아카이브 경로의 존재·정기파일·크기·읽기 권한을 검증합니다.
func ValidateImageLoadPath(rawPath string) (absPath string, sizeBytes int64, err error) {
	cleaned := NormalizeLocalFilePath(rawPath)
	if cleaned == "" {
		return "", 0, fmt.Errorf("등록할 이미지 아카이브 파일 경로(예: ./app.tar.gz)를 입력해 주세요: %w", ErrInvalidImagePath)
	}
	resolved, absErr := filepath.Abs(cleaned)
	if absErr != nil {
		return "", 0, fmt.Errorf("경로를 해석할 수 없습니다(%v): %w", absErr, ErrInvalidImagePath)
	}
	info, statErr := os.Stat(resolved)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return "", 0, fmt.Errorf("파일을 찾을 수 없습니다: %s (%w)", resolved, ErrInvalidImagePath)
		}
		return "", 0, fmt.Errorf("파일 상태 조회 실패: %v (%w)", statErr, ErrInvalidImagePath)
	}
	if info.IsDir() {
		return "", 0, fmt.Errorf("디렉토리가 아닌 아카이브 파일(.tar/.tar.gz 등)을 지정해 주세요: %s (%w)", resolved, ErrInvalidImagePath)
	}
	if info.Size() <= 0 {
		return "", 0, fmt.Errorf("아카이브 파일 크기가 0 바이트입니다: %s (%w)", resolved, ErrInvalidImagePath)
	}
	f, openErr := os.Open(resolved)
	if openErr != nil {
		return "", 0, fmt.Errorf("아카이브 파일을 읽을 수 없습니다(%v): %w", openErr, ErrInvalidImagePath)
	}
	if closeErr := f.Close(); closeErr != nil {
		return "", 0, fmt.Errorf("아카이브 파일 닫기 실패(%v): %w", closeErr, ErrInvalidImagePath)
	}
	return resolved, info.Size(), nil
}

// ValidateImageTagRef는 로드 후 추가 부여할 선택적 'repository[:tag]' 참조 문자열을 검증합니다.
// 빈 문자열이면 태그 추가 없이 아카이브 내부 태그를 그대로 유지하도록 빈 값을 반환합니다.
func ValidateImageTagRef(rawTag string) (fullRef, repo, tag string, err error) {
	trimmed := strings.TrimSpace(rawTag)
	if trimmed == "" {
		return "", "", "", nil
	}
	if strings.Contains(trimmed, "@") {
		return "", "", "", fmt.Errorf("태그 지정에는 '@sha256:...' 다이제스트를 사용할 수 없습니다: %w", ErrInvalidImageRef)
	}
	return ValidateImagePullRef(trimmed)
}

// ParseLoadedImageRef는 Docker Engine /images/load 응답의 stream 줄에서 등록된 이미지 참조/ID를 추출합니다.
func ParseLoadedImageRef(streamLine string) string {
	trimmed := strings.TrimSpace(streamLine)
	for _, prefix := range []string{"Loaded image: ", "Loaded image ID: "} {
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}

// CompleteLocalFilePath는 입력 중인 로컬 파일 경로 접두어를 기준으로 디렉토리 및 아카이브 파일명을 자동완성합니다.
func CompleteLocalFilePath(rawInput string) (completed string, candidates []string) {
	trimmed := strings.TrimSpace(rawInput)
	useTilde := trimmed == "~" || strings.HasPrefix(trimmed, "~/")
	homeDir := ""
	expanded := trimmed
	if useTilde {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			homeDir = h
			if trimmed == "~" {
				expanded = h + "/"
			} else {
				expanded = filepath.Join(h, trimmed[2:])
				if strings.HasSuffix(trimmed, "/") {
					expanded += "/"
				}
			}
		} else {
			useTilde = false
		}
	}

	var dir, prefix string
	if expanded == "" {
		dir = "."
		prefix = ""
	} else if strings.HasSuffix(expanded, "/") {
		dir = expanded
		prefix = ""
	} else {
		dir = filepath.Dir(expanded)
		prefix = filepath.Base(expanded)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return rawInput, nil
	}

	type matchEntry struct {
		name      string
		isDir     bool
		isArchive bool
	}
	var matches []matchEntry
	showHidden := strings.HasPrefix(prefix, ".")
	for _, ent := range entries {
		name := ent.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		isDir := ent.IsDir()
		if !isDir && ent.Type()&os.ModeSymlink != 0 {
			if st, statErr := os.Stat(filepath.Join(dir, name)); statErr == nil && st.IsDir() {
				isDir = true
			}
		}
		display := name
		if isDir {
			display += "/"
		}
		matches = append(matches, matchEntry{
			name:      display,
			isDir:     isDir,
			isArchive: !isDir && IsLikelyImageArchiveName(name),
		})
	}
	if len(matches) == 0 {
		return rawInput, nil
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].isDir != matches[j].isDir {
			return matches[i].isDir
		}
		if matches[i].isArchive != matches[j].isArchive {
			return matches[i].isArchive
		}
		return matches[i].name < matches[j].name
	})

	names := make([]string, len(matches))
	for i, m := range matches {
		names[i] = m.name
	}
	common := longestCommonPrefix(names)
	var joined string
	switch {
	case dir == "." && !strings.HasPrefix(expanded, "./"):
		joined = common
	case dir == "/":
		joined = "/" + common
	default:
		joined = strings.TrimRight(dir, "/") + "/" + common
	}
	if useTilde && homeDir != "" {
		if joined == homeDir {
			joined = "~/"
		} else if strings.HasPrefix(joined, homeDir+"/") {
			joined = "~/" + strings.TrimPrefix(joined, homeDir+"/")
		}
	}

	maxCand := len(names)
	if maxCand > 6 {
		maxCand = 6
	}
	return joined, names[:maxCand]
}

// LocalDirEntry는 로컬 파일탐색기 모달에서 표시하는 단일 디렉토리/파일 항목입니다.
type LocalDirEntry struct {
	Name      string
	FullPath  string
	IsDir     bool
	IsParent  bool
	IsArchive bool
	IsSymlink bool
	SizeBytes int64
}

// IsLikelyImageArchiveName은 파일 확장자가 Docker 이미지 아카이브 형식인지 판별합니다.
func IsLikelyImageArchiveName(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".tar", ".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.bz2", ".tbz2", ".tar.zst", ".oci"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// ResolveBrowseStartDir는 파일탐색기의 초기 시작 디렉토리를 결정합니다.
// preferred가 유효한 디렉토리이면 해당 절대경로를, 아니면 현재 작업 디렉토리 -> 홈 디렉토리 -> "/" 순으로 반환합니다.
func ResolveBrowseStartDir(preferred string) string {
	candidates := make([]string, 0, 3)
	if norm := NormalizeLocalFilePath(preferred); norm != "" {
		candidates = append(candidates, norm)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates, wd)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, home)
	}
	for _, cand := range candidates {
		abs, err := filepath.Abs(cand)
		if err != nil {
			continue
		}
		if st, statErr := os.Stat(abs); statErr == nil && st.IsDir() {
			return abs
		}
	}
	return "/"
}

// ListLocalDirEntries는 지정한 로컬 디렉토리의 항목 목록을 숨김/아카이브 전용/이름 검색 조건에 맞추어 조회·정렬합니다.
// 루트('/')가 아니면 최상단에 상위 디렉토리('..') 항목을 포함하며, 하위 디렉토리를 먼저 배치한 뒤 파일을 알파벳순으로 정렬합니다.
func ListLocalDirEntries(dir string, showHidden, archiveOnly bool, filter string) (absDir string, entries []LocalDirEntry, err error) {
	target := NormalizeLocalFilePath(dir)
	if target == "" {
		target = ResolveBrowseStartDir("")
	}
	absDir, err = filepath.Abs(target)
	if err != nil {
		return "", nil, fmt.Errorf("디렉토리 경로 해석 실패: %w", err)
	}

	dirEntries, err := os.ReadDir(absDir)
	if err != nil {
		return absDir, nil, fmt.Errorf("디렉토리 읽기 실패(%s): %w", absDir, err)
	}

	filterLower := strings.ToLower(strings.TrimSpace(filter))
	items := make([]LocalDirEntry, 0, len(dirEntries))
	for _, ent := range dirEntries {
		name := ent.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(absDir, name)
		isSymlink := ent.Type()&os.ModeSymlink != 0
		isDir := ent.IsDir()
		var sizeBytes int64
		if isSymlink {
			if st, statErr := os.Stat(fullPath); statErr == nil {
				isDir = st.IsDir()
				if !isDir {
					sizeBytes = st.Size()
				}
			}
		} else if !isDir {
			if info, infoErr := ent.Info(); infoErr == nil {
				sizeBytes = info.Size()
			}
		}

		isArchive := !isDir && IsLikelyImageArchiveName(name)
		if archiveOnly && !isDir && !isArchive {
			continue
		}
		if filterLower != "" && !strings.Contains(strings.ToLower(name), filterLower) {
			continue
		}

		items = append(items, LocalDirEntry{
			Name:      name,
			FullPath:  fullPath,
			IsDir:     isDir,
			IsArchive: isArchive,
			IsSymlink: isSymlink,
			SizeBytes: sizeBytes,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		li := strings.ToLower(items[i].Name)
		lj := strings.ToLower(items[j].Name)
		if li != lj {
			return li < lj
		}
		return items[i].Name < items[j].Name
	})

	parent := filepath.Dir(absDir)
	if parent != absDir {
		out := make([]LocalDirEntry, 0, len(items)+1)
		out = append(out, LocalDirEntry{
			Name:     "..",
			FullPath: parent,
			IsDir:    true,
			IsParent: true,
		})
		out = append(out, items...)
		return absDir, out, nil
	}
	return absDir, items, nil
}

func longestCommonPrefix(items []string) string {
	if len(items) == 0 {
		return ""
	}
	prefix := []rune(items[0])
	for _, s := range items[1:] {
		rs := []rune(s)
		limit := len(prefix)
		if len(rs) < limit {
			limit = len(rs)
		}
		idx := 0
		for idx < limit && prefix[idx] == rs[idx] {
			idx++
		}
		prefix = prefix[:idx]
		if len(prefix) == 0 {
			break
		}
	}
	return string(prefix)
}

// FindExistingImage는 로컬 이미지 목록에서 동일한 repository:tag가 이미 존재하는지 확인합니다.
func FindExistingImage(images []ImageRecord, repo, tag string) *ImageRecord {
	normRepo := stripDockerHubPrefix(repo)
	for i := range images {
		if stripDockerHubPrefix(images[i].Repository) == normRepo && images[i].Tag == tag {
			found := images[i]
			return &found
		}
	}
	return nil
}

// BuildImageDeleteArgs는 미사용 이미지 삭제용 docker CLI 인자 슬라이스를 생성합니다.
// 사용 중인 이미지(EXTRA == "U" 또는 Containers > 0)는 ErrImageInUse를 반환하여 보호합니다.
func BuildImageDeleteArgs(img ImageRecord) ([]string, error) {
	if img.Extra == "U" {
		return nil, fmt.Errorf("%w: %s:%s", ErrImageInUse, img.Repository, img.Tag)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(img.Containers)); err == nil && n > 0 {
		return nil, fmt.Errorf("%w: %s:%s", ErrImageInUse, img.Repository, img.Tag)
	}
	if img.Repository != "" && img.Repository != "<none>" && img.Tag != "" && img.Tag != "<none>" {
		return []string{"docker", "image", "rm", fmt.Sprintf("%s:%s", img.Repository, img.Tag)}, nil
	}
	targetID := img.IDShort
	if targetID == "" {
		targetID = img.IDFull
	}
	if targetID == "" {
		return nil, fmt.Errorf("삭제할 이미지 식별자가 유효하지 않습니다: %w", ErrInvalidImageRef)
	}
	return []string{"docker", "image", "rm", targetID}, nil
}

// DemuxLogReader는 Docker Engine /containers/{id}/logs 응답 스트림에서
// 8바이트 멀티플렉스 프레임 헤더가 있으면 자동으로 제거하고 줄 단위로 onLine 콜백을 호출합니다.
// TTY 컨테이너의 원시 텍스트 스트림도 자동으로 감지하여 동일하게 줄 단위로 전달합니다.
func DemuxLogReader(r io.Reader, onLine func(line string)) error {
	if r == nil || onLine == nil {
		return nil
	}
	br := bufio.NewReaderSize(r, 32*1024)
	hdr, err := br.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	if len(hdr) == 8 && isDockerMuxHeader(hdr) {
		return readMuxedLogStream(br, onLine)
	}
	return readRawLogStream(br, onLine)
}

func isDockerMuxHeader(hdr []byte) bool {
	if len(hdr) < 8 {
		return false
	}
	if hdr[0] > 2 || hdr[1] != 0 || hdr[2] != 0 || hdr[3] != 0 {
		return false
	}
	size := binary.BigEndian.Uint32(hdr[4:8])
	return size > 0 && size <= 16*1024*1024
}

func readMuxedLogStream(br *bufio.Reader, onLine func(line string)) error {
	var header [8]byte
	var pending bytes.Buffer

	emitChunk := func(chunk []byte) {
		for _, b := range chunk {
			if b == '\n' {
				line := strings.TrimSuffix(pending.String(), "\r")
				onLine(line)
				pending.Reset()
				continue
			}
			pending.WriteByte(b)
		}
	}

	for {
		if _, err := io.ReadFull(br, header[:]); err != nil {
			if pending.Len() > 0 {
				onLine(strings.TrimSuffix(pending.String(), "\r"))
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		frameLen := binary.BigEndian.Uint32(header[4:8])
		if frameLen == 0 {
			continue
		}
		if frameLen > 16*1024*1024 {
			return fmt.Errorf("비정상 Docker 로그 프레임 크기: %d", frameLen)
		}
		buf := make([]byte, frameLen)
		if _, err := io.ReadFull(br, buf); err != nil {
			if pending.Len() > 0 {
				onLine(strings.TrimSuffix(pending.String(), "\r"))
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		emitChunk(buf)
	}
}

func readRawLogStream(br *bufio.Reader, onLine func(line string)) error {
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for scanner.Scan() {
		onLine(strings.TrimSuffix(scanner.Text(), "\r"))
	}
	return scanner.Err()
}

func stripDockerHubPrefix(repo string) string {
	r := strings.TrimSpace(repo)
	for _, prefix := range []string{
		"docker.io/library/",
		"index.docker.io/library/",
		"library/",
		"docker.io/",
		"index.docker.io/",
	} {
		if strings.HasPrefix(r, prefix) {
			return r[len(prefix):]
		}
	}
	return r
}
