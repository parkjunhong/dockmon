// =======================================
// @author : parkjunhong77@gmail.com
// @title : --once 비대화형 스냅샷 출력기(table / json 포맷)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode"

	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

type onceJSONPayload struct {
	Version        string                        `json:"version"`
	Timestamp      string                        `json:"timestamp"`
	Mode           string                        `json:"mode"`
	IsRootless     bool                          `json:"is_rootless"`
	RootlesskitPID *int                          `json:"rootlesskit_pid"`
	DockerOK       bool                          `json:"docker_ok"`
	Error          string                        `json:"error"`
	Containers     []docker.ContainerRecord      `json:"containers"`
	Images         []docker.ImageRecord          `json:"images"`
	Networks       []network.BridgeNetworkRecord `json:"networks"`
}

// RenderOnceOutput은 MonitorSnapshot을 table 또는 json 형식으로 stdout에 출력하고 종료 코드를 반환합니다.
// Docker 수집 실패(DockerOK == false) 시 종료 코드 1을 반환합니다.
func RenderOnceOutput(
	stdout io.Writer,
	stderr io.Writer,
	snap docker.MonitorSnapshot,
	cfgMgr *config.Manager,
	outputFormat string,
	versionTitle string,
	fileVersion string,
) int {
	if snap.Containers == nil {
		snap.Containers = []docker.ContainerRecord{}
	}
	if snap.Images == nil {
		snap.Images = []docker.ImageRecord{}
	}
	if snap.Networks == nil {
		snap.Networks = []network.BridgeNetworkRecord{}
	}

	if outputFormat == "json" {
		payload := onceJSONPayload{
			Version:        fileVersion,
			Timestamp:      snap.Timestamp,
			Mode:           snap.ModeLabel,
			IsRootless:     snap.IsRootless,
			RootlesskitPID: snap.RootlesskitPID,
			DockerOK:       snap.DockerOK,
			Error:          snap.Error,
			Containers:     snap.Containers,
			Images:         snap.Images,
			Networks:       snap.Networks,
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintf(stderr, "[ERROR] JSON 출력 직렬화 실패: %v\n", err)
			return 1
		}
		fmt.Fprint(stdout, buf.String())
		if !snap.DockerOK {
			return 1
		}
		return 0
	}

	fmt.Fprintf(
		stdout,
		"%s | Mode: %s | Time: %s\n",
		versionTitle,
		sanitizeTerminalText(snap.ModeLabel),
		sanitizeTerminalText(snap.Timestamp),
	)
	if snap.Error != "" {
		fmt.Fprintf(stderr, "[ERROR] %s\n", sanitizeTerminalText(snap.Error))
		if !snap.DockerOK {
			return 1
		}
	}

	const defaultWidth = 110

	fmt.Fprintf(stdout, "\n[1] CONTAINERS (%d)\n", len(snap.Containers))
	cCols := cfgMgr.VisibleColumns(config.TableContainers)
	cWidths := computeTableWidths(cCols, defaultWidth-2, 2)
	printTableRow(stdout, columnLabels(cCols), cWidths)
	if len(snap.Containers) == 0 {
		fmt.Fprintln(stdout, "  (컨테이너 없음)")
	}
	for _, rec := range snap.Containers {
		cells := make([]string, len(cCols))
		for i, col := range cCols {
			cells[i] = sanitizeTerminalText(rec.GetField(col.Key))
		}
		printTableRow(stdout, cells, cWidths)
	}

	fmt.Fprintf(stdout, "\n[2] IMAGES (%d)\n", len(snap.Images))
	iCols := cfgMgr.VisibleColumns(config.TableImages)
	iWidths := computeTableWidths(iCols, defaultWidth-2, 2)
	printTableRow(stdout, columnLabels(iCols), iWidths)
	if len(snap.Images) == 0 {
		fmt.Fprintln(stdout, "  (이미지 없음)")
	}
	for _, rec := range snap.Images {
		cells := make([]string, len(iCols))
		for i, col := range iCols {
			cells[i] = sanitizeTerminalText(rec.GetField(col.Key))
		}
		printTableRow(stdout, cells, iWidths)
	}

	fmt.Fprintf(stdout, "\n[3] BRIDGE NETWORKS (%d)\n", len(snap.Networks))
	if len(snap.Networks) == 0 {
		fmt.Fprintln(stdout, "  (브릿지 네트워크 없음)")
	}
	for _, net := range snap.Networks {
		fmt.Fprintf(
			stdout,
			"  - %s (ID: %s, Dev: %s, Subnet: %s, Gateway: %s, Traffic: ↓ %s/s  ↑ %s/s)\n",
			sanitizeTerminalText(net.Name),
			sanitizeTerminalText(net.IDShort),
			sanitizeTerminalText(net.BridgeDev),
			sanitizeTerminalText(net.Subnet),
			sanitizeTerminalText(net.Gateway),
			network.FormatRate(net.RxBPS),
			network.FormatRate(net.TxBPS),
		)
		for _, ep := range net.Containers {
			fmt.Fprintf(
				stdout,
				"      * [%s] (ID: %s) IPv4=%s MAC=%s\n",
				sanitizeTerminalText(ep.Name),
				sanitizeTerminalText(ep.ContainerID),
				sanitizeTerminalText(ep.IPv4Address),
				sanitizeTerminalText(ep.MACAddress),
			)
		}
	}

	return 0
}

func columnLabels(cols []config.ColumnSpec) []string {
	labels := make([]string, len(cols))
	for i, c := range cols {
		labels[i] = c.Label
	}
	return labels
}

func computeTableWidths(cols []config.ColumnSpec, totalWidth, gap int) []int {
	if len(cols) == 0 {
		return nil
	}
	avail := totalWidth - gap*(len(cols)-1)
	if avail < len(cols)*4 {
		avail = len(cols) * 4
	}

	widths := make([]int, len(cols))
	used := 0
	var totalWeight float64
	for i, c := range cols {
		w := c.MinWidth
		if w < 4 {
			w = 4
		}
		widths[i] = w
		used += w
		if c.Weight > 0 {
			totalWeight += c.Weight
		}
	}

	if extra := avail - used; extra > 0 && totalWeight > 0 {
		for i, c := range cols {
			if c.Weight <= 0 {
				continue
			}
			add := int(math.Floor(float64(extra) * (c.Weight / totalWeight)))
			w := widths[i] + add
			if c.MaxWidth > 0 && w > c.MaxWidth {
				w = c.MaxWidth
			}
			widths[i] = w
		}
	}
	return widths
}

func printTableRow(w io.Writer, cells []string, widths []int) {
	parts := make([]string, len(cells))
	for i, cell := range cells {
		width := 10
		if i < len(widths) {
			width = widths[i]
		}
		parts[i] = padDisplayWidth(cell, width)
	}
	fmt.Fprintf(w, "  %s\n", strings.Join(parts, "  "))
}

func sanitizeTerminalText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func padDisplayWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	curW := displayWidth(s)
	if curW == width {
		return s
	}
	if curW < width {
		return s + strings.Repeat(" ", width-curW)
	}
	if width <= 2 {
		return truncateDisplayWidth(s, width)
	}
	return truncateDisplayWidth(s, width-1) + "…"
}

func truncateDisplayWidth(s string, maxW int) string {
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runeDisplayWidth(r)
		if w+rw > maxW {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	if w < maxW {
		b.WriteString(strings.Repeat(" ", maxW-w))
	}
	return b.String()
}

func displayWidth(s string) int {
	total := 0
	for _, r := range s {
		total += runeDisplayWidth(r)
	}
	return total
}

func runeDisplayWidth(r rune) int {
	if r < 32 || r == 127 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	if (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) {
		return 2
	}
	return 1
}
