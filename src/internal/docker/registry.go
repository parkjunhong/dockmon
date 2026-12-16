// =======================================
// @author : parkjunhong77@gmail.com
// @title : compose/systemd 관리 컨테이너 영속 레지스트리(containers.json) 및 다중 인스턴스 동기화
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
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/config"
)

type registryEntry struct {
	Names    string     `json:"names"`
	Image    string     `json:"image"`
	Command  string     `json:"command"`
	Ports    string     `json:"ports"`
	Networks string     `json:"networks"`
	Mounts   string     `json:"mounts"`
	Launch   LaunchInfo `json:"launch"`
}

type persistedRegistry struct {
	Version    int                      `json:"version"`
	Containers map[string]registryEntry `json:"containers"`
}

// MakeRegistryKey는 compose 또는 systemd 관리 컨테이너의 고유 영속 레지스트리 키를 생성합니다.
// 일반 단독 docker 컨테이너는 빈 문자열을 반환합니다.
func MakeRegistryKey(rec ContainerRecord) string {
	launch := rec.Launch
	if launch.Mode == "systemd" && launch.SystemdUnit != "" {
		scope := launch.SystemdScope
		if scope == "" {
			scope = "system"
		}
		return fmt.Sprintf("systemd:%s:%s:%s", scope, launch.SystemdUnit, rec.Names)
	}
	if launch.Mode == "compose" {
		proj := launch.ComposeProject
		if proj == "" {
			proj = rec.Names
		}
		svc := launch.ComposeService
		if svc == "" {
			svc = rec.Names
		}
		return fmt.Sprintf("compose:%s:%s:%s", proj, svc, rec.Names)
	}
	return ""
}

// ContainerRegistry는 compose/systemd 관리 컨테이너의 실행 정보를 containers.json에 영속 보존하고,
// 다중 dockmon 인스턴스 간 flock + mtime 시그니처 기반 동기화를 수행합니다.
// 내부 상태는 sync.Mutex로 보호되어 goroutine-safe 합니다.
type ContainerRegistry struct {
	mu                sync.Mutex
	registryPath      string
	reconcileInterval time.Duration
	entries           map[string]registryEntry
	lastSig           *config.FileSignature
	lastReconcile     time.Time
	lastError         error
	unitExistsFn      func(ctx context.Context, unitName, scope string) bool
}

// NewContainerRegistry는 지정한 registryPath(비어 있으면 기본 containers.json 경로)로 레지스트리를 생성합니다.
func NewContainerRegistry(registryPath string, reconcileInterval time.Duration) *ContainerRegistry {
	resolved := config.ExpandPath(registryPath)
	if resolved == "" {
		resolved = config.ResolveRegistryPath("")
	}
	if reconcileInterval <= 0 {
		reconcileInterval = 60 * time.Second
	}
	r := &ContainerRegistry{
		registryPath:      resolved,
		reconcileInterval: reconcileInterval,
		entries:           make(map[string]registryEntry),
		unitExistsFn:      isSystemdUnitRegistered,
	}
	r.lastError = r.Load()
	return r
}

// Path는 관리 중인 containers.json 파일 경로를 반환합니다.
func (r *ContainerRegistry) Path() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registryPath
}

// LastError는 최근 로드·저장 시 발생한 오류를 반환합니다(정상 시 nil).
func (r *ContainerRegistry) LastError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastError
}

// Load는 디스크의 containers.json을 강제 재로드합니다.
func (r *ContainerRegistry) Load() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.loadLocked(true)
	r.lastError = err
	return err
}

// Save는 현재 레지스트리 상태를 flock 보호 및 0600 원자적 교체로 디스크에 저장합니다.
func (r *ContainerRegistry) Save() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return config.WithFileLock(r.registryPath, func() error {
		return r.saveLocked()
	})
}

// Reconcile은 등록된 compose 파일 또는 systemd 유닛이 여전히 존재하는지 검사해 소멸 항목을 제거합니다.
func (r *ContainerRegistry) Reconcile(ctx context.Context, force bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !force && !r.lastReconcile.IsZero() && time.Since(r.lastReconcile) < r.reconcileInterval {
		return 0
	}
	r.lastReconcile = time.Now()

	if _, err := r.loadLocked(false); err != nil {
		r.lastError = err
	}

	hasStale := false
	for _, entry := range r.entries {
		if !r.isEntryStillValid(ctx, entry) {
			hasStale = true
			break
		}
	}
	if !hasStale {
		return 0
	}

	removed := 0
	lockErr := config.WithFileLock(r.registryPath, func() error {
		if _, err := r.loadLocked(true); err != nil {
			return err
		}
		for k, entry := range r.entries {
			if !r.isEntryStillValid(ctx, entry) {
				delete(r.entries, k)
				removed++
			}
		}
		if removed > 0 {
			return r.saveLocked()
		}
		return nil
	})
	if lockErr != nil {
		r.lastError = lockErr
	}
	return removed
}

// RemoveKey는 지정된 레지스트리 키를 디스크에서 안전하게 삭제하고 삭제 여부를 반환합니다.
func (r *ContainerRegistry) RemoveKey(key string) bool {
	if key == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	removed := false
	err := config.WithFileLock(r.registryPath, func() error {
		if _, err := r.loadLocked(true); err != nil {
			return err
		}
		if _, exists := r.entries[key]; !exists {
			return nil
		}
		delete(r.entries, key)
		removed = true
		return r.saveLocked()
	})
	if err != nil {
		r.lastError = err
	}
	return removed
}

// LastLaunchMode는 컨테이너 이름으로 레지스트리에 기록된 직전 실행 방식("systemd" 또는 "compose")을 조회합니다.
func (r *ContainerRegistry) LastLaunchMode(containerName string) string {
	if containerName == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.loadLocked(false); err != nil {
		r.lastError = err
	}
	for _, entry := range r.entries {
		if entry.Names == containerName {
			return entry.Launch.Mode
		}
	}
	return ""
}

// SyncAndMerge는 실시간 컨테이너 목록으로 레지스트리를 갱신하고,
// includeVirtualDown이 true이면 사라진 관리 컨테이너를 down 상태 가상 항목으로 병합하여 반환합니다.
func (r *ContainerRegistry) SyncAndMerge(
	ctx context.Context,
	live []ContainerRecord,
	includeVirtualDown bool,
) []ContainerRecord {
	r.Reconcile(ctx, false)

	type liveUpdate struct {
		key   string
		rec   ContainerRecord
		entry registryEntry
	}

	merged := make([]ContainerRecord, len(live))
	copy(merged, live)

	liveKeys := make(map[string]struct{}, len(merged))
	liveNames := make(map[string]struct{}, len(merged))
	updates := make([]liveUpdate, 0, len(merged))

	for i := range merged {
		rec := &merged[i]
		liveNames[rec.Names] = struct{}{}
		rkey := MakeRegistryKey(*rec)
		if rkey == "" {
			continue
		}
		rec.RegistryKey = rkey
		liveKeys[rkey] = struct{}{}
		updates = append(updates, liveUpdate{
			key:   rkey,
			rec:   *rec,
			entry: buildRegistryEntry(*rec),
		})
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.loadLocked(false); err != nil {
		r.lastError = err
	}

	needsWrite := false
	for _, u := range updates {
		prev, exists := r.entries[u.key]
		if !exists || !reflect.DeepEqual(prev, u.entry) {
			needsWrite = true
			break
		}
		if u.rec.Names != "" {
			for oldK, oldV := range r.entries {
				if oldK != u.key && oldV.Names == u.rec.Names {
					needsWrite = true
					break
				}
			}
			if needsWrite {
				break
			}
		}
	}

	if needsWrite {
		err := config.WithFileLock(r.registryPath, func() error {
			if _, err := r.loadLocked(true); err != nil {
				return err
			}
			changed := false
			for _, u := range updates {
				if u.rec.Names != "" {
					for oldK, oldV := range r.entries {
						if oldK != u.key && oldV.Names == u.rec.Names {
							delete(r.entries, oldK)
							changed = true
						}
					}
				}
				prev, exists := r.entries[u.key]
				if !exists || !reflect.DeepEqual(prev, u.entry) {
					r.entries[u.key] = u.entry
					changed = true
				}
			}
			if changed {
				return r.saveLocked()
			}
			return nil
		})
		if err != nil {
			r.lastError = err
		}
	}

	if !includeVirtualDown {
		return merged
	}

	type kv struct {
		key   string
		entry registryEntry
	}
	ordered := make([]kv, 0, len(r.entries))
	for k, v := range r.entries {
		ordered = append(ordered, kv{key: k, entry: v})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].entry.Names != ordered[j].entry.Names {
			return ordered[i].entry.Names < ordered[j].entry.Names
		}
		return ordered[i].key < ordered[j].key
	})

	for _, item := range ordered {
		if _, ok := liveKeys[item.key]; ok {
			continue
		}
		if item.entry.Names != "" {
			if _, ok := liveNames[item.entry.Names]; ok {
				continue
			}
		}
		name := item.entry.Names
		if name == "" {
			name = item.key
		}
		merged = append(merged, ContainerRecord{
			IDShort:       "-",
			IDFull:        "-",
			Names:         name,
			Image:         item.entry.Image,
			Command:       item.entry.Command,
			Created:       "-",
			Status:        "down",
			State:         "down",
			Ports:         item.entry.Ports,
			Networks:      item.entry.Networks,
			Mounts:        item.entry.Mounts,
			Size:          "-",
			Launch:        cloneLaunchInfo(item.entry.Launch),
			IsVirtualDown: true,
			RegistryKey:   item.key,
		})
	}

	return merged
}

func (r *ContainerRegistry) loadLocked(force bool) (bool, error) {
	sig := config.ReadFileSignature(r.registryPath)
	if !force && config.SignaturesEqual(sig, r.lastSig) {
		return false, nil
	}
	if sig == nil {
		r.entries = make(map[string]registryEntry)
		r.lastSig = nil
		return true, nil
	}

	raw, err := os.ReadFile(r.registryPath)
	if err != nil {
		return false, fmt.Errorf("레지스트리 읽기 실패 (%s): %w", r.registryPath, err)
	}
	var payload persistedRegistry
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false, fmt.Errorf("레지스트리 JSON 파싱 실패 (%s): %w", r.registryPath, err)
	}
	if payload.Containers == nil {
		r.entries = make(map[string]registryEntry)
	} else {
		r.entries = payload.Containers
	}
	r.lastSig = sig
	return true, nil
}

func (r *ContainerRegistry) saveLocked() error {
	payload := persistedRegistry{
		Version:    1,
		Containers: r.entries,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		return fmt.Errorf("레지스트리 직렬화 실패: %w", err)
	}
	if err := config.AtomicWriteFile0600(r.registryPath, buf.Bytes()); err != nil {
		r.lastError = err
		return err
	}
	r.lastSig = config.ReadFileSignature(r.registryPath)
	r.lastError = nil
	return nil
}

func (r *ContainerRegistry) isEntryStillValid(ctx context.Context, entry registryEntry) bool {
	switch entry.Launch.Mode {
	case "systemd":
		if r.unitExistsFn == nil {
			return false
		}
		return r.unitExistsFn(ctx, entry.Launch.SystemdUnit, entry.Launch.SystemdScope)
	case "compose":
		return isComposeSourceValid(entry.Launch)
	default:
		return false
	}
}

func buildRegistryEntry(rec ContainerRecord) registryEntry {
	return registryEntry{
		Names:    rec.Names,
		Image:    rec.Image,
		Command:  rec.Command,
		Ports:    rec.Ports,
		Networks: rec.Networks,
		Mounts:   rec.Mounts,
		Launch:   cloneLaunchInfo(rec.Launch),
	}
}

func cloneLaunchInfo(src LaunchInfo) LaunchInfo {
	dst := src
	if len(src.ComposeFiles) > 0 {
		dst.ComposeFiles = make([]string, len(src.ComposeFiles))
		copy(dst.ComposeFiles, src.ComposeFiles)
	} else {
		dst.ComposeFiles = nil
	}
	return dst
}

func isComposeSourceValid(launch LaunchInfo) bool {
	for _, cf := range launch.ComposeFiles {
		if cf == "" {
			continue
		}
		if fi, err := os.Stat(cf); err == nil && !fi.IsDir() {
			return true
		}
	}
	if launch.ComposeWorkdir != "" {
		candidates := []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}
		for _, fname := range candidates {
			if fi, err := os.Stat(filepath.Join(launch.ComposeWorkdir, fname)); err == nil && !fi.IsDir() {
				return true
			}
		}
	}
	return false
}

func isSystemdUnitRegistered(ctx context.Context, unitName, scope string) bool {
	if unitName == "" {
		return false
	}
	if scope == "user" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if fi, err := os.Stat(filepath.Join(home, ".config", "systemd", "user", unitName)); err == nil && !fi.IsDir() {
				return true
			}
		}
		if bin, err := exec.LookPath("systemctl"); err == nil {
			cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			out, cmdErr := exec.CommandContext(cmdCtx, bin, "--user", "list-unit-files", unitName, "--no-legend").Output()
			return cmdErr == nil && strings.Contains(string(out), unitName)
		}
		return false
	}

	for _, base := range []string{"/etc/systemd/system", "/lib/systemd/system", "/usr/lib/systemd/system"} {
		if fi, err := os.Stat(filepath.Join(base, unitName)); err == nil && !fi.IsDir() {
			return true
		}
	}
	if bin, err := exec.LookPath("systemctl"); err == nil {
		cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, cmdErr := exec.CommandContext(cmdCtx, bin, "list-unit-files", unitName, "--no-legend").Output()
		return cmdErr == nil && strings.Contains(string(out), unitName)
	}
	return false
}
