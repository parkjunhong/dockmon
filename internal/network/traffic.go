// =======================================
// @author : parkjunhong77@gmail.com
// @title : /proc/net/dev 기반 Rootful/Rootless 브릿지 RX/TX 실시간 트래픽 계측기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package network

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NetDevStats는 단일 네트워크 인터페이스의 누적 수신(RX) 및 송신(TX) 바이트를 나타냅니다.
type NetDevStats struct {
	RxBytes uint64
	TxBytes uint64
}

// NetDevRate는 단일 네트워크 인터페이스의 초당 수신(RX) 및 송신(TX) 바이트 속도(B/s)를 나타냅니다.
type NetDevRate struct {
	RxBPS float64
	TxBPS float64
}

// ParseProcNetDev는 /proc/net/dev 원시 텍스트에서 인터페이스별 (RxBytes, TxBytes) 맵을 파싱합니다.
func ParseProcNetDev(raw string) map[string]NetDevStats {
	stats := make(map[string]NetDevStats)
	lines := strings.Split(raw, "\n")
	if len(lines) <= 2 {
		return stats
	}
	for _, line := range lines[2:] {
		colonIdx := strings.IndexByte(line, ':')
		if colonIdx < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colonIdx])
		fields := strings.Fields(line[colonIdx+1:])
		if iface == "" || len(fields) < 9 {
			continue
		}
		rx, errRx := strconv.ParseUint(fields[0], 10, 64)
		tx, errTx := strconv.ParseUint(fields[8], 10, 64)
		if errRx != nil || errTx != nil {
			continue
		}
		stats[iface] = NetDevStats{RxBytes: rx, TxBytes: tx}
	}
	return stats
}

// FindRootlessNetNSPIDs는 현재 사용자의 Rootless Docker 네트워크 네임스페이스 후보 PID 목록을 반환합니다.
// Linux 외 OS이거나 /proc 조회가 불가능한 환경에서는 빈 슬라이스를 반환합니다.
func FindRootlessNetNSPIDs() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}

	myUID := os.Getuid()
	var dockerdPIDs []int
	var childPIDs []int
	var rootlessPIDs []int

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if !procOwnedByUID(pid, myUID) {
			continue
		}
		cmdlineBytes, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(cmdlineBytes) == 0 {
			continue
		}
		cmd := strings.ToLower(strings.ReplaceAll(string(cmdlineBytes), "\x00", " "))
		switch {
		case strings.Contains(cmd, "dockerd"):
			dockerdPIDs = append(dockerdPIDs, pid)
		case strings.Contains(cmd, "rootlesskit-docker-proxy") || strings.Contains(cmd, "slirp4netns") || strings.Contains(cmd, "pasta"):
			childPIDs = append(childPIDs, pid)
		case strings.Contains(cmd, "rootlesskit"):
			rootlessPIDs = append(rootlessPIDs, pid)
		}
	}

	sort.Ints(dockerdPIDs)
	sort.Ints(childPIDs)
	sort.Ints(rootlessPIDs)

	seen := make(map[int]struct{}, len(dockerdPIDs)+len(childPIDs)+len(rootlessPIDs))
	result := make([]int, 0, len(dockerdPIDs)+len(childPIDs)+len(rootlessPIDs))
	for _, group := range [][]int{dockerdPIDs, childPIDs, rootlessPIDs} {
		for _, pid := range group {
			if _, ok := seen[pid]; !ok {
				seen[pid] = struct{}{}
				result = append(result, pid)
			}
		}
	}
	return result
}

// FindRootlesskitPID는 Rootless Docker 네트워크 네임스페이스의 대표 PID를 반환합니다(미발견 시 0).
func FindRootlesskitPID() int {
	pids := FindRootlessNetNSPIDs()
	if len(pids) == 0 {
		return 0
	}
	return pids[0]
}

func procOwnedByUID(pid, uid int) bool {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "Uid:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				parsed, err := strconv.Atoi(fields[1])
				return err == nil && parsed == uid
			}
			return false
		}
	}
	return false
}

func readProcNetDevForPID(ctx context.Context, pid int) map[string]NetDevStats {
	procPath := filepath.Join("/proc", strconv.Itoa(pid), "net", "dev")
	if raw, err := os.ReadFile(procPath); err == nil {
		if stats := ParseProcNetDev(string(raw)); len(stats) > 0 {
			return stats
		}
	}

	nsenterBin, err := exec.LookPath("nsenter")
	if err != nil {
		return map[string]NetDevStats{}
	}

	pidStr := strconv.Itoa(pid)
	argSets := [][]string{
		{"-U", "--preserve-credentials", "-n", "-t", pidStr, "cat", "/proc/net/dev"},
		{"-U", "-n", "-t", pidStr, "cat", "/proc/net/dev"},
	}
	for _, args := range argSets {
		cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		out, err := exec.CommandContext(cmdCtx, nsenterBin, args...).Output()
		cancel()
		if err == nil && len(out) > 0 {
			if stats := ParseProcNetDev(string(out)); len(stats) > 0 {
				return stats
			}
		}
	}
	return map[string]NetDevStats{}
}

func matchesBridgeNamespace(stats map[string]NetDevStats, expectedDevs []string) bool {
	if len(stats) == 0 {
		return false
	}
	if len(expectedDevs) > 0 {
		for _, dev := range expectedDevs {
			if _, ok := stats[dev]; ok {
				return true
			}
		}
		return false
	}
	if _, ok := stats["docker0"]; ok {
		return true
	}
	for iface := range stats {
		if strings.HasPrefix(iface, "br-") {
			return true
		}
	}
	return false
}

// ReadNetDevStats는 Rootful 또는 Rootless 환경에 맞는 /proc/net/dev 통계와 확정된 네임스페이스 PID를 반환합니다.
func ReadNetDevStats(
	ctx context.Context,
	isRootless bool,
	rkPID int,
	expectedDevs []string,
) (map[string]NetDevStats, int) {
	if !isRootless {
		raw, err := os.ReadFile("/proc/net/dev")
		if err != nil {
			return map[string]NetDevStats{}, 0
		}
		return ParseProcNetDev(string(raw)), 0
	}

	tried := make(map[int]struct{})
	var fallbackStats map[string]NetDevStats
	fallbackPID := rkPID

	if rkPID > 0 {
		tried[rkPID] = struct{}{}
		stats := readProcNetDevForPID(ctx, rkPID)
		if matchesBridgeNamespace(stats, expectedDevs) {
			return stats, rkPID
		}
		if len(stats) > 0 {
			fallbackStats = stats
			fallbackPID = rkPID
		}
	}

	for _, candPID := range FindRootlessNetNSPIDs() {
		if _, exists := tried[candPID]; exists {
			continue
		}
		tried[candPID] = struct{}{}
		stats := readProcNetDevForPID(ctx, candPID)
		if matchesBridgeNamespace(stats, expectedDevs) {
			return stats, candPID
		}
		if len(stats) > 0 && len(fallbackStats) == 0 {
			fallbackStats = stats
			fallbackPID = candPID
		}
	}

	if fallbackStats == nil {
		fallbackStats = map[string]NetDevStats{}
	}
	return fallbackStats, fallbackPID
}

// TrafficMonitor는 브릿지 인터페이스별 실시간 RX/TX 속도(B/s)와 누적 바이트를 계산합니다.
// 내부 상태는 sync.Mutex로 보호되어 여러 고루틴에서 안전하게 호출할 수 있습니다(goroutine-safe).
type TrafficMonitor struct {
	mu         sync.Mutex
	isRootless bool
	rkPID      int
	prevStats  map[string]NetDevStats
	prevTime   time.Time
}

// NewTrafficMonitor는 지정된 Docker 모드(Rootful/Rootless)용 TrafficMonitor를 생성합니다.
func NewTrafficMonitor(isRootless bool, rkPID int) *TrafficMonitor {
	resolvedPID := 0
	if isRootless {
		resolvedPID = rkPID
		if resolvedPID <= 0 {
			resolvedPID = FindRootlesskitPID()
		}
	}
	return &TrafficMonitor{
		isRootless: isRootless,
		rkPID:      resolvedPID,
		prevStats:  make(map[string]NetDevStats),
	}
}

// UpdateMode는 Docker 실행 모드 또는 Rootless PID가 변경되었을 때 내부 상태를 동기화합니다.
func (tm *TrafficMonitor) UpdateMode(isRootless bool, rkPID int) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if tm.isRootless != isRootless {
		tm.isRootless = isRootless
		tm.prevStats = make(map[string]NetDevStats)
		tm.prevTime = time.Time{}
		if isRootless {
			tm.rkPID = rkPID
		} else {
			tm.rkPID = 0
		}
		return
	}
	if isRootless && tm.rkPID <= 0 && rkPID > 0 {
		tm.rkPID = rkPID
	}
}

// RootlesskitPID는 현재 확정된 Rootless 네임스페이스 PID를 반환합니다(Rootful이거나 미확정 시 0).
func (tm *TrafficMonitor) RootlesskitPID() int {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.rkPID
}

// Sample은 현재 시점의 /proc/net/dev 통계를 읽어 이전 샘플 대비 속도(B/s)와 누적 바이트를 반환합니다.
func (tm *TrafficMonitor) Sample(
	ctx context.Context,
	expectedDevs []string,
) (map[string]NetDevRate, map[string]NetDevStats) {
	tm.mu.Lock()
	isRootless := tm.isRootless
	rkPID := tm.rkPID
	tm.mu.Unlock()

	currStats, resolvedPID := ReadNetDevStats(ctx, isRootless, rkPID, expectedDevs)

	tm.mu.Lock()
	if tm.isRootless && resolvedPID > 0 {
		tm.rkPID = resolvedPID
	}
	rates, totals := tm.computeRatesLocked(time.Now(), currStats)
	tm.mu.Unlock()

	return rates, totals
}

// SampleWithStats는 외부에서 주입한 시각과 원시 통계로 속도(B/s)를 계산합니다(테스트 및 모의 입력용).
func (tm *TrafficMonitor) SampleWithStats(
	now time.Time,
	currStats map[string]NetDevStats,
) (map[string]NetDevRate, map[string]NetDevStats) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.computeRatesLocked(now, currStats)
}

func (tm *TrafficMonitor) computeRatesLocked(
	now time.Time,
	currStats map[string]NetDevStats,
) (map[string]NetDevRate, map[string]NetDevStats) {
	rates := make(map[string]NetDevRate, len(currStats))
	copiedTotals := make(map[string]NetDevStats, len(currStats))

	var dt float64
	if !tm.prevTime.IsZero() {
		dt = now.Sub(tm.prevTime).Seconds()
	}

	for iface, curr := range currStats {
		copiedTotals[iface] = curr
		if dt > 0 {
			if prev, ok := tm.prevStats[iface]; ok {
				var rxBPS, txBPS float64
				if curr.RxBytes >= prev.RxBytes {
					rxBPS = float64(curr.RxBytes-prev.RxBytes) / dt
				}
				if curr.TxBytes >= prev.TxBytes {
					txBPS = float64(curr.TxBytes-prev.TxBytes) / dt
				}
				rates[iface] = NetDevRate{RxBPS: rxBPS, TxBPS: txBPS}
				continue
			}
		}
		rates[iface] = NetDevRate{}
	}

	tm.prevStats = copiedTotals
	tm.prevTime = now

	resultTotals := make(map[string]NetDevStats, len(copiedTotals))
	for k, v := range copiedTotals {
		resultTotals[k] = v
	}
	return rates, resultTotals
}

// FormatPIDLabel은 Rootless PID 표시용 보조 문자열을 반환합니다.
func FormatPIDLabel(pid int) string {
	if pid <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d", pid)
}
