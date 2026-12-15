// =======================================
// @author : parkjunhong77@gmail.com
// @title : systemd 서비스 유닛·drop-in·래퍼 스크립트 색인 및 실행 방식 역추적기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package docker

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	systemdAbsPathRe = regexp.MustCompile(`(/[^\s'"` + "`" + `;&|<>()]+)`)
	ignoredUnits     = map[string]struct{}{
		"docker.service":     {},
		"dockerd.service":    {},
		"containerd.service": {},
	}
	stdInterpreters = map[string]struct{}{
		"/bin/sh":                       {},
		"/usr/bin/sh":                   {},
		"/bin/bash":                     {},
		"/usr/bin/bash":                 {},
		"/bin/dash":                     {},
		"/usr/bin/dash":                 {},
		"/usr/bin/env":                  {},
		"/bin/env":                      {},
		"/usr/bin/sudo":                 {},
		"/bin/sudo":                     {},
		"/usr/bin/docker":               {},
		"/bin/docker":                   {},
		"/usr/local/bin/docker":         {},
		"/usr/bin/docker-compose":       {},
		"/usr/local/bin/docker-compose": {},
	}
)

// ScanTarget은 systemd 유닛 파일을 스캔할 디렉토리와 스코프("system" 또는 "user") 쌍입니다.
type ScanTarget struct {
	Dir   string
	Scope string
}

// ActiveUnitsProbe는 지정 scope("system" 또는 "user")의 활성 서비스 유닛 이름 집합을 조회하는 함수 시그니처입니다.
type ActiveUnitsProbe func(ctx context.Context, scope string) (map[string]struct{}, bool)

// SystemdUnitMeta는 파싱된 단일 systemd 서비스 유닛(drop-in 및 래퍼 스크립트 포함)의 메타데이터입니다.
type SystemdUnitMeta struct {
	UnitName       string
	Scope          string
	WorkingDir     string
	ExecStart      string
	ExecStop       string
	ExecPaths      []string
	ExecParentDirs []string
	ScriptText     string
	MentionsDocker bool
}

// SystemdUnitIndex는 로컬 system/user systemd 서비스 유닛을 색인하고 실시간 활성 상태와 대조합니다.
// 내부 캐시는 sync.RWMutex로 보호되어 여러 고루틴에서 안전하게 사용할 수 있습니다(goroutine-safe).
type SystemdUnitIndex struct {
	mu              sync.RWMutex
	ttl             time.Duration
	activeTTL       time.Duration
	scanTargets     []ScanTarget
	customTargets   bool
	activeProbe     ActiveUnitsProbe
	lastScan        time.Time
	units           []SystemdUnitMeta
	activeUnits     map[string]map[string]struct{}
	activeKnown     map[string]bool
	activeLastCheck map[string]time.Time
}

// NewSystemdUnitIndex는 지정된 스캔 TTL, 활성 캐시 TTL, 스캔 대상 및 활성 조회 훅으로 인덱스를 생성합니다.
// scanTargets가 nil이면 표준 user/system systemd 디렉토리를 자동 스캔합니다.
func NewSystemdUnitIndex(
	ttl time.Duration,
	activeTTL time.Duration,
	scanTargets []ScanTarget,
	probe ActiveUnitsProbe,
) *SystemdUnitIndex {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if activeTTL <= 0 {
		activeTTL = 2 * time.Second
	}
	var copied []ScanTarget
	custom := scanTargets != nil
	if custom {
		copied = make([]ScanTarget, len(scanTargets))
		copy(copied, scanTargets)
	}
	return &SystemdUnitIndex{
		ttl:             ttl,
		activeTTL:       activeTTL,
		scanTargets:     copied,
		customTargets:   custom,
		activeProbe:     probe,
		activeUnits:     make(map[string]map[string]struct{}),
		activeKnown:     make(map[string]bool),
		activeLastCheck: make(map[string]time.Time),
	}
}

// InvalidateActiveCache는 활성 systemd 유닛 배치 캐시를 즉시 무효화합니다.
func (idx *SystemdUnitIndex) InvalidateActiveCache() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.activeLastCheck = make(map[string]time.Time)
}

// IsUnitActive는 지정한 unitName이 해당 scope에서 현재 active/activating/reloading 상태인지 반환합니다.
// systemctl 조회가 불가능하거나 지원되지 않는 환경에서는 (false, false)를 반환합니다.
func (idx *SystemdUnitIndex) IsUnitActive(ctx context.Context, unitName, scope string) (active bool, known bool) {
	if unitName == "" {
		return false, false
	}
	idx.mu.RLock()
	if idx.customTargets && idx.activeProbe == nil {
		idx.mu.RUnlock()
		return false, false
	}
	last, hasLast := idx.activeLastCheck[scope]
	probe := idx.activeProbe
	activeTTL := idx.activeTTL
	if hasLast && time.Since(last) < activeTTL {
		if !idx.activeKnown[scope] {
			idx.mu.RUnlock()
			return false, false
		}
		_, ok := idx.activeUnits[scope][unitName]
		idx.mu.RUnlock()
		return ok, true
	}
	idx.mu.RUnlock()

	var queried map[string]struct{}
	var ok bool
	if probe != nil {
		queried, ok = probe(ctx, scope)
	} else {
		queried, ok = queryActiveUnitsViaSystemctl(ctx, scope)
	}

	idx.mu.Lock()
	idx.activeUnits[scope] = queried
	idx.activeKnown[scope] = ok
	idx.activeLastCheck[scope] = time.Now()
	idx.mu.Unlock()

	if !ok {
		return false, false
	}
	_, isAct := queried[unitName]
	return isAct, true
}

// Match는 컨테이너명·compose 작업 디렉토리·compose 파일·프로젝트명 기준으로
// 가장 우선순위가 높은 매칭 SystemdUnitMeta 복사본을 반환합니다(미매칭 시 nil).
func (idx *SystemdUnitIndex) Match(
	containerName string,
	composeWorkdir string,
	composeFiles []string,
	composeProject string,
	preferUser bool,
) *SystemdUnitMeta {
	idx.refreshIfNeeded()

	idx.mu.RLock()
	ordered := make([]SystemdUnitMeta, len(idx.units))
	copy(ordered, idx.units)
	idx.mu.RUnlock()

	preferredScope := "system"
	if preferUser {
		preferredScope = "user"
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		pi := 1
		if ordered[i].Scope == preferredScope {
			pi = 0
		}
		pj := 1
		if ordered[j].Scope == preferredScope {
			pj = 0
		}
		return pi < pj
	})

	normWD := strings.TrimRight(composeWorkdir, "/")

	// 1순위: 작업 디렉토리 / 래퍼 스크립트 부모 디렉토리 / compose 파일 직접 일치
	for i := range ordered {
		u := &ordered[i]
		uWD := strings.TrimRight(u.WorkingDir, "/")
		if normWD != "" && uWD != "" && uWD == normWD {
			res := *u
			return &res
		}
		if normWD != "" {
			for _, pd := range u.ExecParentDirs {
				if pd == normWD {
					res := *u
					return &res
				}
			}
		}
		for _, cf := range composeFiles {
			if cf != "" && (strings.Contains(u.ExecStart, cf) || strings.Contains(u.ScriptText, cf)) {
				res := *u
				return &res
			}
		}
		if normWD != "" && pathBoundaryIn(normWD, u.ExecStart) {
			res := *u
			return &res
		}
		if normWD != "" && u.MentionsDocker && pathBoundaryIn(normWD, u.ScriptText) {
			res := *u
			return &res
		}
	}

	// 2순위: Docker 연관성이 확인된 유닛에 한해 프로젝트명·컨테이너명·유닛명 매칭
	for i := range ordered {
		u := &ordered[i]
		if !u.MentionsDocker {
			continue
		}
		combinedExec := u.ExecStart + "\n" + u.ScriptText
		if composeProject != "" && (strings.Contains(combinedExec, "-p "+composeProject) ||
			strings.Contains(combinedExec, "--project-name "+composeProject) ||
			strings.Contains(combinedExec, "--project-name="+composeProject)) {
			res := *u
			return &res
		}
		if containerName != "" && tokenBoundaryIn(containerName, combinedExec) {
			res := *u
			return &res
		}
		unitStem := strings.TrimSuffix(u.UnitName, ".service")
		if unitStem != "" && ((containerName != "" && unitStem == containerName) ||
			(composeProject != "" && unitStem == composeProject)) {
			res := *u
			return &res
		}
	}

	return nil
}

func (idx *SystemdUnitIndex) refreshIfNeeded() {
	idx.mu.RLock()
	if len(idx.units) > 0 && time.Since(idx.lastScan) < idx.ttl {
		idx.mu.RUnlock()
		return
	}
	var targets []ScanTarget
	if idx.customTargets {
		targets = make([]ScanTarget, len(idx.scanTargets))
		copy(targets, idx.scanTargets)
	} else {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			targets = append(targets, ScanTarget{
				Dir:   filepath.Join(home, ".config", "systemd", "user"),
				Scope: "user",
			})
		}
		targets = append(targets,
			ScanTarget{Dir: "/etc/systemd/system", Scope: "system"},
			ScanTarget{Dir: "/usr/local/lib/systemd/system", Scope: "system"},
		)
	}
	idx.mu.RUnlock()

	var units []SystemdUnitMeta
	seen := make(map[string]struct{})
	for _, target := range targets {
		for _, meta := range scanSystemdDir(target.Dir, target.Scope) {
			key := target.Scope + ":" + meta.UnitName
			if _, exists := seen[key]; !exists {
				seen[key] = struct{}{}
				units = append(units, meta)
			}
		}
	}

	idx.mu.Lock()
	idx.units = units
	idx.lastScan = time.Now()
	idx.mu.Unlock()
}

// DetectContainerLaunchInfo는 컨테이너 라벨과 systemd 유닛 색인(실시간 활성 대조 포함)으로
// 최종 실행 방식(systemd / compose / docker)을 판별합니다.
func DetectContainerLaunchInfo(
	ctx context.Context,
	containerName string,
	labels map[string]string,
	systemdIndex *SystemdUnitIndex,
	isRootless bool,
	isRunning *bool,
	priorLaunchMode string,
) LaunchInfo {
	proj := strings.TrimSpace(labels["com.docker.compose.project"])
	svc := strings.TrimSpace(labels["com.docker.compose.service"])
	workdir := strings.TrimSpace(labels["com.docker.compose.project.working_dir"])
	cfgRaw := strings.TrimSpace(labels["com.docker.compose.project.config_files"])

	var cfgFiles []string
	if cfgRaw != "" {
		for _, part := range strings.Split(cfgRaw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				cfgFiles = append(cfgFiles, trimmed)
			}
		}
	}
	hasCompose := proj != "" || svc != "" || len(cfgFiles) > 0

	if systemdIndex != nil {
		if unit := systemdIndex.Match(containerName, workdir, cfgFiles, proj, isRootless); unit != nil {
			useSystemd := true
			if isRunning != nil && *isRunning {
				if active, known := systemdIndex.IsUnitActive(ctx, unit.UnitName, unit.Scope); known && !active {
					useSystemd = false
				}
			} else if isRunning != nil && !*isRunning {
				if priorLaunchMode == "compose" && hasCompose {
					useSystemd = false
				}
			}
			if useSystemd {
				return LaunchInfo{
					Mode:           "systemd",
					ComposeProject: proj,
					ComposeService: svc,
					ComposeWorkdir: workdir,
					ComposeFiles:   cfgFiles,
					SystemdUnit:    unit.UnitName,
					SystemdScope:   unit.Scope,
				}
			}
		}
	}

	if hasCompose {
		return LaunchInfo{
			Mode:           "compose",
			ComposeProject: proj,
			ComposeService: svc,
			ComposeWorkdir: workdir,
			ComposeFiles:   cfgFiles,
		}
	}

	return LaunchInfo{Mode: "docker"}
}

func queryActiveUnitsViaSystemctl(ctx context.Context, scope string) (map[string]struct{}, bool) {
	bin, err := exec.LookPath("systemctl")
	if err != nil {
		return nil, false
	}
	args := make([]string, 0, 7)
	if scope == "user" {
		args = append(args, "--user")
	}
	args = append(args,
		"list-units",
		"--type=service",
		"--state=active,activating,reloading",
		"--no-legend",
		"--plain",
	)
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(cmdCtx, bin, args...).Output()
	if err != nil {
		return nil, false
	}
	active := make(map[string]struct{})
	for _, line := range strings.Split(string(out), "\n") {
		cleaned := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "●* "))
		fields := strings.Fields(cleaned)
		if len(fields) == 0 {
			continue
		}
		if strings.HasSuffix(fields[0], ".service") {
			active[fields[0]] = struct{}{}
		}
	}
	return active, true
}

func scanSystemdDir(dir, scope string) []SystemdUnitMeta {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var found []SystemdUnitMeta
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".service") || strings.HasSuffix(name, "@.service") {
			continue
		}
		if _, ignored := ignoredUnits[name]; ignored {
			continue
		}
		unitPath := filepath.Join(dir, name)
		fi, err := os.Stat(unitPath)
		if err != nil || fi.IsDir() {
			continue
		}
		rawBytes, err := os.ReadFile(unitPath)
		if err != nil {
			continue
		}

		text := string(rawBytes)
		var workdir string
		var execStarts []string
		var execStops []string
		rawTexts := []string{text}
		workdir = parseSystemdDirectives(text, workdir, &execStarts, &execStops)

		// drop-in 오버라이드(<unit>.service.d/*.conf) 병합
		dropinDir := filepath.Join(dir, name+".d")
		if dropEntries, dErr := os.ReadDir(dropinDir); dErr == nil {
			sort.Slice(dropEntries, func(i, j int) bool {
				return dropEntries[i].Name() < dropEntries[j].Name()
			})
			for _, conf := range dropEntries {
				if filepath.Ext(conf.Name()) != ".conf" || conf.IsDir() {
					continue
				}
				cBytes, cErr := os.ReadFile(filepath.Join(dropinDir, conf.Name()))
				if cErr != nil {
					continue
				}
				cText := string(cBytes)
				rawTexts = append(rawTexts, cText)
				workdir = parseSystemdDirectives(cText, workdir, &execStarts, &execStops)
			}
		}

		execAll := make([]string, 0, len(execStarts)+len(execStops))
		execAll = append(execAll, execStarts...)
		execAll = append(execAll, execStops...)
		execPaths := extractExecPaths(execAll, workdir)
		scriptText := readWrapperScriptText(execPaths, 65536)
		combinedLower := strings.ToLower(strings.Join(rawTexts, "\n") + "\n" + scriptText)
		mentionsDocker := strings.Contains(combinedLower, "docker") || strings.Contains(combinedLower, "compose")

		parentDirs := make([]string, 0, len(execPaths))
		seenParents := make(map[string]struct{}, len(execPaths))
		for _, ep := range execPaths {
			parent := strings.TrimRight(filepath.Dir(ep), "/")
			if parent != "" {
				if _, ok := seenParents[parent]; !ok {
					seenParents[parent] = struct{}{}
					parentDirs = append(parentDirs, parent)
				}
			}
		}

		found = append(found, SystemdUnitMeta{
			UnitName:       name,
			Scope:          scope,
			WorkingDir:     workdir,
			ExecStart:      strings.Join(execStarts, " ; "),
			ExecStop:       strings.Join(execStops, " ; "),
			ExecPaths:      execPaths,
			ExecParentDirs: parentDirs,
			ScriptText:     scriptText,
			MentionsDocker: mentionsDocker,
		})
	}
	return found
}

func parseSystemdDirectives(text, workdir string, execStarts, execStops *[]string) string {
	for _, line := range strings.Split(text, "\n") {
		stripped := strings.TrimSpace(line)
		if stripped == "" || strings.HasPrefix(stripped, "#") || strings.HasPrefix(stripped, ";") {
			continue
		}
		eqIdx := strings.IndexByte(stripped, '=')
		if eqIdx < 0 {
			continue
		}
		k := strings.TrimSpace(stripped[:eqIdx])
		v := strings.TrimSpace(stripped[eqIdx+1:])
		switch k {
		case "WorkingDirectory":
			workdir = v
		case "ExecStart":
			if v == "" {
				*execStarts = (*execStarts)[:0]
			} else {
				*execStarts = append(*execStarts, v)
			}
		case "ExecStop":
			if v == "" {
				*execStops = (*execStops)[:0]
			} else {
				*execStops = append(*execStops, v)
			}
		}
	}
	return workdir
}

func extractExecPaths(execLines []string, workingDir string) []string {
	var paths []string
	seen := make(map[string]struct{})

	addCandidate := func(rawPath string) {
		cleaned := strings.TrimRight(strings.Trim(strings.TrimSpace(rawPath), "'\"`"), ";,)")
		if cleaned == "" {
			return
		}
		if _, skip := stdInterpreters[cleaned]; skip {
			return
		}
		var cand string
		switch {
		case strings.HasPrefix(cleaned, "/"):
			cand = cleaned
		case (strings.HasPrefix(cleaned, "./") || strings.HasPrefix(cleaned, "../")) && workingDir != "":
			cand = filepath.Join(workingDir, cleaned)
		default:
			return
		}
		norm := filepath.Clean(cand)
		if _, skip := stdInterpreters[norm]; skip {
			return
		}
		if _, dup := seen[norm]; dup {
			return
		}
		seen[norm] = struct{}{}
		paths = append(paths, norm)
	}

	for _, line := range execLines {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		tokens := splitShellTokens(raw)
		if len(tokens) == 0 {
			continue
		}
		tokens[0] = strings.TrimLeft(tokens[0], "-+@!:")
		for _, tok := range tokens {
			if strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") {
				addCandidate(tok)
			} else {
				for _, found := range systemdAbsPathRe.FindAllString(tok, -1) {
					addCandidate(found)
				}
			}
		}
	}
	return paths
}

func splitShellTokens(line string) []string {
	var tokens []string
	var cur strings.Builder
	var quote rune
	escaped := false

	for _, r := range line {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case ' ', '\t':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func readWrapperScriptText(paths []string, maxBytes int64) string {
	var chunks []string
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() || fi.Size() <= 0 || fi.Size() > maxBytes {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sampleLen := len(raw)
		if sampleLen > 512 {
			sampleLen = 512
		}
		if bytes.IndexByte(raw[:sampleLen], 0) >= 0 {
			continue
		}
		chunks = append(chunks, string(raw))
	}
	return strings.Join(chunks, "\n")
}

func pathBoundaryIn(needle, haystack string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(needle)
		leftOK := start == 0 || !isPathBoundaryChar(haystack[start-1], true)
		rightOK := end == len(haystack) || !isPathBoundaryChar(haystack[end], false)
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func tokenBoundaryIn(needle, haystack string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(needle)
		leftOK := start == 0 || !isPathBoundaryChar(haystack[start-1], false)
		rightOK := end == len(haystack) || !isPathBoundaryChar(haystack[end], false)
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func isPathBoundaryChar(b byte, includeSlash bool) bool {
	if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
		return true
	}
	if b == '_' || b == '.' || b == '-' {
		return true
	}
	return includeSlash && b == '/'
}
