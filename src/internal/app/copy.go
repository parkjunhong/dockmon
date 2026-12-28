// =======================================
// @author : parkjunhong77@gmail.com
// @title : 패널 텍스트 포매터, 통합 클립보드 복사 및 CopyBufferView 마우스 제어
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
	"github.com/parkjunhong/dockmon/src/internal/ui"
	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

func (a *App) openCopyView(screen tcell.Screen, title, text string, osc52Sent bool) {
	a.state.Modal.CloseOverlaysKeepStream()
	a.state.PendingSelection = nil
	a.state.ContextAllowFullScreen = false
	a.clearMouseInteraction()
	if screen != nil {
		// VTE/Terminator 등 네이티브 마우스 드래그 + Ctrl+Shift+C 복사를 위해 마우스 캡처 일시 해제
		screen.DisableMouse()
	}
	a.state.Modal.CopyView = ui.NewCopyBufferView(title, text, osc52Sent)
}

func (a *App) closeCopyView(screen tcell.Screen) {
	a.state.Modal.CopyView = nil
	if screen != nil {
		screen.EnableMouse(tcell.MouseButtonEvents | tcell.MouseMotionEvents | tcell.MouseDragEvents)
	}
}

func (a *App) copyText(label, text string) {
	if strings.TrimSpace(text) == "" {
		a.state.SetStatus("복사할 텍스트가 비어 있습니다.", 2*time.Second)
		return
	}
	a.state.LastCopiedText = text

	gen := a.cfgMgr.General()
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}

	var res clipbridge.CopyResult
	var copyErr error
	if a.copyFn != nil {
		res, copyErr = a.copyFn(ctx, text)
	} else {
		port := gen.ClipboardBridgePort
		if a.bridgePortOverride > 0 {
			port = a.bridgePortOverride
		}
		sockPath := a.bridgeSocketPath
		if sockPath == "" {
			sockPath = config.ResolveClipboardBridgeSocketPath()
		}
		opts := clipbridge.DefaultCopyOptions()
		opts.Bridge = clipbridge.BridgeOptions{
			Port:       port,
			SocketPath: sockPath,
		}
		opts.AllowLocalX11 = false // TUI 단발 프로세스에서는 상주 브릿지 또는 CLI 사용
		res, copyErr = clipbridge.Copy(ctx, text, opts)
	}

	lines := strings.Count(text, "\n") + 1
	runes := len([]rune(text))
	detail := fmt.Sprintf("%d자", runes)
	if lines > 1 {
		detail = fmt.Sprintf("%d줄, %d자", lines, runes)
	}

	if copyErr == nil {
		if res.Method == "OSC52" && clipbridge.ShouldOpenCopyPopup(gen.OSC52CopyPopup, a.osc52Supported) {
			a.openCopyView(a.activeScreen, label, text, true)
			if res.SetupHint != "" {
				a.state.SetStatus(fmt.Sprintf("%s: 브릿지 미연결로 OSC 52 폴백 (공용 ssh-clip-bridge 설치 권장)", label), 5*time.Second)
			}
			return
		}
		note := fmt.Sprintf("%s 복사 완료 [%s] (%s)", label, res.Method, detail)
		if res.SetupHint != "" {
			note = fmt.Sprintf("%s · 브릿지 미연결(ssh-clip-bridge 설치 권장)", note)
		}
		a.state.SetStatus(note, 4*time.Second)
		return
	}

	// 모든 자동 복사 채널 실패 시 전체폭 무테두리 CopyBufferView로 안전 폴백
	a.openCopyView(a.activeScreen, label, text, false)
	a.state.SetStatus(fmt.Sprintf("%s: 직접 드래그 복사 뷰를 열었습니다 (%s)", label, detail), 4*time.Second)
}

func (a *App) copyFocusedPanel() {
	title, text := a.focusedCopyPayload()
	if strings.TrimSpace(text) == "" {
		a.state.SetStatus("현재 포커스 패널에서 복사할 항목이 없습니다.", 2*time.Second)
		return
	}
	a.copyText(title, text)
}

func (a *App) openCopyViewForFocusedPanel() {
	title, text := a.focusedCopyPayload()
	if strings.TrimSpace(text) == "" {
		a.state.SetStatus("현재 포커스 패널에서 COPY VIEW로 표시할 내용이 없습니다.", 2*time.Second)
		return
	}
	a.openCopyView(a.activeScreen, title, text, false)
}

func (a *App) focusedCopyPayload() (string, string) {
	if a.state.Modal.Stream != nil && a.state.ActiveFocus != PanelTerminal {
		return a.state.Modal.Stream.Title(), a.state.Modal.Stream.PlainText()
	}
	switch a.state.ActiveFocus {
	case PanelContainers:
		if a.state.Containers.Selected >= 0 && a.state.Containers.Selected < len(a.containers) {
			rec := a.containers[a.state.Containers.Selected]
			return fmt.Sprintf("Container %s", rec.Names), formatContainerCopyText(rec)
		}
	case PanelImages:
		if a.state.Images.Selected >= 0 && a.state.Images.Selected < len(a.imageRows) {
			row := a.imageRows[a.state.Images.Selected]
			return formatImageCopyTitle(row), formatImageCopyText(row)
		}
	case PanelBridges, PanelDetail:
		if a.state.Bridges.Selected >= 0 && a.state.Bridges.Selected < len(a.bridges) {
			br := a.bridges[a.state.Bridges.Selected]
			return fmt.Sprintf("Bridge %s", br.Name), formatBridgeCopyText(br)
		}
	case PanelTerminal:
		if a.isTerminalVisible() {
			if leaf := a.terminalWS.ActiveLeaf(); leaf != nil {
				snap := leaf.Pane.Emulator().Snapshot()
				txt := leaf.Pane.Emulator().GetSelectedText(0, 0, snap.Rows-1, snap.Cols-1)
				return fmt.Sprintf("Terminal [5.%d]", leaf.PaneID), txt
			}
		}
	}
	return "", ""
}

func formatContainerCopyText(rec docker.ContainerRecord) string {
	lines := []string{
		fmt.Sprintf("NAMES        : %s", rec.Names),
		fmt.Sprintf("CONTAINER ID : %s", rec.IDFull),
		fmt.Sprintf("STATUS       : %s", rec.Status),
		fmt.Sprintf("IMAGE        : %s", rec.Image),
		fmt.Sprintf("LAUNCH       : %s", rec.Launch.Summary()),
		fmt.Sprintf("PORTS        : %s", fallbackDash(rec.Ports)),
		fmt.Sprintf("NETWORKS     : %s", fallbackDash(rec.Networks)),
		fmt.Sprintf("COMMAND      : %s", fallbackDash(rec.Command)),
		fmt.Sprintf("CREATED      : %s", fallbackDash(rec.Created)),
		fmt.Sprintf("MOUNTS       : %s", fallbackDash(rec.Mounts)),
		fmt.Sprintf("SIZE         : %s", fallbackDash(rec.Size)),
	}
	if rec.Launch.ComposeWorkdir != "" {
		lines = append(lines, fmt.Sprintf("WORKDIR      : %s", rec.Launch.ComposeWorkdir))
	}
	if len(rec.Launch.ComposeFiles) > 0 {
		lines = append(lines, fmt.Sprintf("COMPOSE FILES: %s", strings.Join(rec.Launch.ComposeFiles, ", ")))
	}
	if rec.Launch.SystemdUnit != "" {
		scope := rec.Launch.SystemdScope
		if scope == "" {
			scope = "system"
		}
		lines = append(lines, fmt.Sprintf("SYSTEMD UNIT : %s (%s)", rec.Launch.SystemdUnit, scope))
	}
	return strings.Join(lines, "\n")
}

func formatImageCopyTitle(row ui.ImageDisplayRow) string {
	if row.IsGroupHeader {
		return fmt.Sprintf("Image Group %s", row.GroupRepo)
	}
	if row.Image != nil {
		return fmt.Sprintf("Image %s:%s", row.Image.Repository, row.Image.Tag)
	}
	return "Image"
}

func formatImageCopyText(row ui.ImageDisplayRow) string {
	if row.IsGroupHeader || row.Image == nil {
		return fmt.Sprintf("REPOSITORY : %s\nTAGS       : %d\nTOTAL SIZE : %s\nIN USE     : %s",
			row.GroupRepo, row.TagCount, fallbackDash(row.SummarySize), fallbackDash(row.SummaryExtra))
	}
	img := row.Image
	return strings.Join([]string{
		fmt.Sprintf("REPOSITORY : %s", img.Repository),
		fmt.Sprintf("TAG        : %s", img.Tag),
		fmt.Sprintf("IMAGE ID   : %s", img.IDFull),
		fmt.Sprintf("SIZE       : %s", img.Size),
		fmt.Sprintf("CREATED    : %s", fallbackDash(img.Created)),
		fmt.Sprintf("IN USE     : %s", fallbackDash(img.Extra)),
	}, "\n")
}

func formatBridgeCopyText(br network.BridgeNetworkRecord) string {
	lines := []string{
		fmt.Sprintf("NAME      : %s", br.Name),
		fmt.Sprintf("NET ID    : %s", br.NetID),
		fmt.Sprintf("DRIVER    : %s (%s)", br.Driver, br.Scope),
		fmt.Sprintf("BRIDGE IF : %s", fallbackDash(br.BridgeDev)),
		fmt.Sprintf("SUBNET    : %s", fallbackDash(br.Subnet)),
		fmt.Sprintf("GATEWAY   : %s", fallbackDash(br.Gateway)),
		fmt.Sprintf("RX / TX   : %s", br.GetField("RX_TX")),
	}
	for _, ep := range br.Containers {
		lines = append(lines, fmt.Sprintf("CONTAINER : %s (%s / %s)", ep.Name, fallbackDash(ep.IPv4Address), fallbackDash(ep.MACAddress)))
	}
	return strings.Join(lines, "\n")
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
