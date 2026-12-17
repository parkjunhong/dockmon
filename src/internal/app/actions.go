// =======================================
// @author : parkjunhong77@gmail.com
// @title : 모달 실행기 및 비동기 Docker(컨테이너·이미지·브릿지·로그·Pull) 제어 액션
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
	"github.com/parkjunhong/dockmon/src/internal/ui"
)

type actionResultMsg struct {
	status         string
	triggerRefresh bool
}

func (a *App) postActionResult(status string, triggerRefresh bool) {
	select {
	case a.actionCh <- actionResultMsg{status: status, triggerRefresh: triggerRefresh}:
	case <-a.runCtx.Done():
	}
}

func (a *App) notifyRender() {
	select {
	case a.notifyCh <- struct{}{}:
	default:
	}
}

func (a *App) openQuitModal() {
	a.state.Modal.CloseAll()
	a.state.Modal.Confirm = ui.NewConfirmQuitModal(func() {
		a.quitRequested = true
	})
}

func (a *App) openIssuesModal() {
	a.state.Modal.CloseAll()
	snap := a.store.Snapshot()
	fields := ui.BuildIssueReportFields(a.versionTitle, snap.ModeLabel)
	a.state.Modal.Inspect = ui.NewInspectModal("ISSUES / BUG REPORT", fields, true)
}

func (a *App) openHelpModal() {
	a.state.Modal.CloseAll()
	fields := ui.BuildHelpFields(a.versionTitle)
	a.state.Modal.Inspect = ui.NewInspectModal("DOCKMON HELP & SHORTCUTS", fields, true)
}

func (a *App) openInspectSelected() {
	a.state.Modal.CloseAll()
	switch a.state.ActiveFocus {
	case PanelContainers:
		if a.state.Containers.Selected < 0 || a.state.Containers.Selected >= len(a.containers) {
			a.state.SetStatus("상세 보기할 컨테이너가 없습니다.", 2*time.Second)
			return
		}
		c := a.containers[a.state.Containers.Selected]
		fields := []ui.InspectField{
			{Label: "NAMES", Value: c.Names},
			{Label: "CONTAINER ID", Value: c.IDFull},
			{Label: "STATUS", Value: c.Status},
			{Label: "STATE", Value: c.State},
			{Label: "LAUNCH", Value: c.Launch.Summary()},
			{Label: "IMAGE", Value: c.Image},
			{Label: "COMMAND", Value: c.Command},
			{Label: "CREATED", Value: c.Created},
			{Label: "PORTS", Value: c.Ports},
			{Label: "NETWORKS", Value: c.Networks},
			{Label: "MOUNTS", Value: c.Mounts},
			{Label: "SIZE", Value: c.Size},
			{Label: "LABELS", Value: c.Labels},
		}
		a.state.Modal.Inspect = ui.NewInspectModal("INSPECT CONTAINER: "+c.Names, fields, true)

	case PanelImages:
		if a.state.Images.Selected < 0 || a.state.Images.Selected >= len(a.imageRows) {
			a.state.SetStatus("상세 보기할 이미지가 없습니다.", 2*time.Second)
			return
		}
		row := a.imageRows[a.state.Images.Selected]
		if row.IsGroupHeader {
			fields := []ui.InspectField{
				{Label: "REPOSITORY", Value: row.GroupRepo},
				{Label: "TAG COUNT", Value: fmt.Sprintf("%d", row.TagCount)},
				{Label: "TOTAL DISK USAGE (UNIQUE ID)", Value: row.SummarySize},
				{Label: "IN USE", Value: row.SummaryExtra},
				{Label: "CREATED", Value: row.SummaryCreated},
			}
			a.state.Modal.Inspect = ui.NewInspectModal("INSPECT IMAGE GROUP: "+row.GroupRepo, fields, true)
			return
		}
		if row.Image == nil {
			return
		}
		img := row.Image
		fields := []ui.InspectField{
			{Label: "REPOSITORY", Value: img.Repository},
			{Label: "TAG", Value: img.Tag},
			{Label: "IMAGE ID", Value: img.IDFull},
			{Label: "DIGEST", Value: img.Digest},
			{Label: "CREATED", Value: img.Created},
			{Label: "DISK USAGE", Value: img.GetField("DISK_USAGE")},
			{Label: "EXTRA (IN USE)", Value: img.Extra},
		}
		a.state.Modal.Inspect = ui.NewInspectModal(fmt.Sprintf("INSPECT IMAGE: %s:%s", img.Repository, img.Tag), fields, true)

	case PanelBridges, PanelDetail:
		if a.state.Bridges.Selected < 0 || a.state.Bridges.Selected >= len(a.bridges) {
			a.state.SetStatus("상세 보기할 브릿지 네트워크가 없습니다.", 2*time.Second)
			return
		}
		br := a.bridges[a.state.Bridges.Selected]
		var eps []string
		for _, ep := range br.Containers {
			eps = append(eps, fmt.Sprintf("%s (%s) IPv4=%s MAC=%s", ep.Name, ep.ContainerID, ep.IPv4Address, ep.MACAddress))
		}
		fields := []ui.InspectField{
			{Label: "NAME", Value: br.Name},
			{Label: "NETWORK ID", Value: br.NetID},
			{Label: "DRIVER / SCOPE", Value: fmt.Sprintf("%s / %s", br.Driver, br.Scope)},
			{Label: "BRIDGE DEV", Value: br.BridgeDev},
			{Label: "SUBNET", Value: br.Subnet},
			{Label: "GATEWAY", Value: br.Gateway},
			{Label: "TRAFFIC RATE", Value: fmt.Sprintf("↓ %s/s  ↑ %s/s", network.FormatRate(br.RxBPS), network.FormatRate(br.TxBPS))},
			{Label: "TOTAL TRAFFIC", Value: fmt.Sprintf("RX %s / TX %s", network.FormatRate(float64(br.RxTotal)), network.FormatRate(float64(br.TxTotal)))},
			{Label: "CONTAINERS", Value: strings.Join(eps, "\n")},
		}
		a.state.Modal.Inspect = ui.NewInspectModal("INSPECT BRIDGE: "+br.Name, fields, true)
	}
}

func (a *App) openColumnConfigModal() {
	a.state.Modal.CloseAll()
	tableName := config.TableContainers
	switch a.state.ActiveFocus {
	case PanelImages:
		tableName = config.TableImages
	case PanelBridges, PanelDetail:
		tableName = config.TableBridges
	default:
		if a.state.TopActiveTab == PanelImages {
			tableName = config.TableImages
		}
	}
	a.state.Modal.Columns = ui.NewColumnConfigModal(
		tableName,
		a.cfgMgr.AllColumns(tableName),
		a.cfgMgr.ConfigPath(),
	)
}

func (a *App) openGeneralSettingsModal() {
	a.state.Modal.CloseAll()
	a.state.Modal.Settings = ui.NewGeneralSettingsModal(
		a.cfgMgr.General(),
		a.cfgMgr.ConfigPath(),
	)
}

func (a *App) handleContainerAction(action string) {
	if a.state.Containers.Selected < 0 || a.state.Containers.Selected >= len(a.containers) {
		a.state.SetStatus("선택된 컨테이너가 없습니다.", 2*time.Second)
		return
	}
	rec := a.containers[a.state.Containers.Selected]

	// virtual down 항목의 [D/d]는 레지스트리에서 영구 제거(Forget)
	if action == "down" && rec.IsVirtualDown {
		a.state.Modal.CloseAll()
		a.state.Modal.Confirm = ui.NewConfirmActionModal(
			"CONFIRM FORGET CONTAINER",
			[]string{
				fmt.Sprintf("down 상태 항목 '%s'을(를) 목록에서 제거하시겠습니까?", rec.Names),
				fmt.Sprintf("Launch: %s", rec.Launch.Summary()),
			},
			"제거",
			"취소",
			true,
			func() {
				if reg := a.store.Collector().Registry(); reg != nil && rec.RegistryKey != "" {
					reg.RemoveKey(rec.RegistryKey)
					a.store.TriggerRefresh()
					a.state.SetStatus(fmt.Sprintf("'%s' 항목을 레지스트리에서 제거했습니다.", rec.Names), 3*time.Second)
				}
			},
		)
		return
	}

	spec, err := docker.BuildContainerActionCommand(rec, action)
	if err != nil {
		a.state.SetStatus(err.Error(), 3*time.Second)
		return
	}

	execute := func() {
		a.launchActionSpec(spec, fmt.Sprintf("%s %s", strings.ToUpper(action), rec.Names))
	}

	if action == "start" {
		execute()
		return
	}

	danger := action == "down" || action == "stop"
	a.state.Modal.CloseAll()
	a.state.Modal.Confirm = ui.NewConfirmActionModal(
		fmt.Sprintf("CONFIRM %s", strings.ToUpper(action)),
		[]string{
			fmt.Sprintf("대상 컨테이너: %s", rec.Names),
			fmt.Sprintf("실행 방식: %s", rec.Launch.Summary()),
			fmt.Sprintf("명령어: %s", strings.Join(spec.Args, " ")),
		},
		strings.ToUpper(action),
		"취소",
		danger,
		execute,
	)
}

func (a *App) launchActionSpec(spec docker.ActionSpec, label string) {
	if spec.NeedsSudo && !canRunSudoWithoutPassword(a.runCtx) {
		a.state.Modal.CloseAll()
		a.state.Modal.Sudo = ui.NewSudoPasswordModal(strings.Join(spec.Args, " "), func(password []byte) {
			a.runCommandAsync(spec, label, password)
		})
		return
	}
	a.runCommandAsync(spec, label, nil)
}

func (a *App) runCommandAsync(spec docker.ActionSpec, label string, sudoPassword []byte) {
	a.state.SetStatus(fmt.Sprintf("%s 실행 중...", label), 0)
	a.bgWg.Add(1)
	go func() {
		defer a.bgWg.Done()
		defer zeroBytes(sudoPassword)

		cmdCtx, cancel := context.WithTimeout(a.runCtx, 90*time.Second)
		defer cancel()

		var bin string
		var args []string
		if spec.NeedsSudo {
			bin = "sudo"
			if len(sudoPassword) > 0 {
				args = append([]string{"-S", "-p", ""}, spec.Args...)
			} else {
				args = append([]string{"-n"}, spec.Args...)
			}
		} else {
			if len(spec.Args) == 0 {
				a.postActionResult(fmt.Sprintf("%s 실패: 빈 명령입니다.", label), false)
				return
			}
			bin = spec.Args[0]
			args = spec.Args[1:]
		}

		cmd := exec.CommandContext(cmdCtx, bin, args...)
		if spec.WorkDir != "" {
			cmd.Dir = spec.WorkDir
		}
		if spec.NeedsSudo && len(sudoPassword) > 0 {
			pwInput := make([]byte, 0, len(sudoPassword)+1)
			pwInput = append(pwInput, sudoPassword...)
			pwInput = append(pwInput, '\n')
			cmd.Stdin = bytes.NewReader(pwInput)
			defer zeroBytes(pwInput)
		}

		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := firstNonEmptyLine(string(out))
			if msg == "" {
				msg = err.Error()
			}
			a.postActionResult(fmt.Sprintf("%s 실패: %s", label, msg), true)
			return
		}
		a.postActionResult(fmt.Sprintf("%s 완료", label), true)
	}()
}

func (a *App) openContainerLogs() {
	if a.state.Containers.Selected < 0 || a.state.Containers.Selected >= len(a.containers) {
		a.state.SetStatus("로그를 볼 컨테이너가 없습니다.", 2*time.Second)
		return
	}
	rec := a.containers[a.state.Containers.Selected]
	if rec.IsVirtualDown {
		a.state.SetStatus("down 상태 컨테이너는 로그를 조회할 수 없습니다.", 3*time.Second)
		return
	}

	if a.state.ActiveFocus == PanelTerminal {
		a.state.FocusPanel(a.state.TopActiveTab)
	}
	a.state.Modal.CloseAll()
	streamCtx, cancel := context.WithCancel(a.runCtx)
	sm := ui.NewStreamModal(
		"LOGS: "+rec.Names,
		fmt.Sprintf("Container: %s (%s) — 자동 재연결 활성", rec.Names, rec.IDShort),
		cancel,
		a.notifyRender,
	)
	sm.SetStatusBadge("LIVE")
	a.state.Modal.Stream = sm

	a.bgWg.Add(1)
	go func() {
		defer a.bgWg.Done()
		client := a.store.Collector().Client()
		targetID := rec.IDFull
		if targetID == "" {
			targetID = rec.Names
		}
		tail := "200"

		for {
			if streamCtx.Err() != nil {
				return
			}
			rc, err := client.StreamContainerLogs(streamCtx, targetID, tail, true)
			if err != nil {
				if streamCtx.Err() != nil {
					return
				}
				sm.SetStatusBadge("RECONNECTING")
				sm.AppendLine(fmt.Sprintf("\x1b[33m[dockmon] 로그 연결 대기 중 (%v)...\x1b[0m", err))
				if !sleepContext(streamCtx, 2*time.Second) {
					return
				}
				// 컨테이너 재생성 시 이름으로 최신 ID 재조회
				if newID := a.findContainerIDByName(streamCtx, rec.Names); newID != "" {
					targetID = newID
				}
				tail = "50"
				continue
			}

			sm.SetStatusBadge("LIVE")
			demuxErr := docker.DemuxLogReader(rc, func(line string) {
				sm.AppendLine(line)
			})
			if closeErr := rc.Close(); closeErr != nil && streamCtx.Err() == nil {
				sm.AppendLine(fmt.Sprintf("\x1b[33m[dockmon] 로그 스트림 닫기 경고: %v\x1b[0m", closeErr))
			}
			if streamCtx.Err() != nil {
				return
			}
			sm.SetStatusBadge("RECONNECTING")
			if demuxErr != nil {
				sm.AppendLine(fmt.Sprintf("\x1b[33m[dockmon] 스트림 중단 (%v) — 재연결 대기...\x1b[0m", demuxErr))
			} else {
				sm.AppendLine("\x1b[33m[dockmon] 컨테이너 로그 스트림 종료 — 재기동 감지 시 자동 재연결합니다...\x1b[0m")
			}
			if !sleepContext(streamCtx, 2*time.Second) {
				return
			}
			if newID := a.findContainerIDByName(streamCtx, rec.Names); newID != "" {
				targetID = newID
			}
			tail = "20"
		}
	}()
}

func (a *App) findContainerIDByName(ctx context.Context, name string) string {
	items, err := a.store.Collector().Client().ListContainers(ctx, true)
	if err != nil {
		return ""
	}
	for _, it := range items {
		for _, n := range it.Names {
			if strings.TrimPrefix(n, "/") == name {
				return it.ID
			}
		}
	}
	return ""
}

func (a *App) openImagePullModal() {
	a.state.Modal.CloseAll()
	snap := a.store.Snapshot()
	a.state.Modal.Pull = ui.NewImagePullModal(snap.Images)
}

func (a *App) handleImagePullSubmitted(res ui.ImagePullResult) {
	if res.Suspicious || res.Duplicate != nil {
		var lines []string
		lines = append(lines, fmt.Sprintf("대상 이미지: %s", res.FullRef))
		if res.Suspicious {
			lines = append(lines, "경고: ':sha256-...' 형식은 OCI/Cosign 서명·메타데이터 태그일 가능성이 높습니다.")
		}
		if res.Duplicate != nil {
			lines = append(lines, fmt.Sprintf("중복 알림: 로컬에 동일 태그 이미지(ID: %s, %s)가 이미 존재합니다.", res.Duplicate.IDShort, res.Duplicate.GetField("DISK_USAGE")))
		}
		lines = append(lines, "", "계속 다운로드(Pull)하시겠습니까?")
		a.state.Modal.CloseAll()
		a.state.Modal.Confirm = ui.NewConfirmActionModal(
			"CONFIRM IMAGE PULL",
			lines,
			"Pull 진행",
			"취소",
			res.Suspicious,
			func() {
				a.startImagePull(res.FullRef)
			},
		)
		return
	}
	a.startImagePull(res.FullRef)
}

func (a *App) startImagePull(fullRef string) {
	if a.state.ActiveFocus == PanelTerminal {
		a.state.FocusPanel(a.state.TopActiveTab)
	}
	a.state.Modal.CloseAll()
	streamCtx, cancel := context.WithCancel(a.runCtx)
	sm := ui.NewStreamModal(
		"PULL IMAGE: "+fullRef,
		"Docker Engine API /images/create 실시간 진행률",
		cancel,
		a.notifyRender,
	)
	a.state.Modal.Stream = sm

	a.bgWg.Add(1)
	go func() {
		defer a.bgWg.Done()
		client := a.store.Collector().Client()

		// Pull 실패 시 잔여/더미 이미지 정리를 위한 사전 스냅샷
		beforeIDs := make(map[string]struct{})
		if beforeImgs, err := client.ListImages(streamCtx, true); err == nil {
			for _, img := range beforeImgs {
				beforeIDs[img.ID] = struct{}{}
			}
		}

		rc, err := client.PullImage(streamCtx, fullRef)
		if err != nil {
			sm.MarkDone(false, fmt.Sprintf("\x1b[31m[ERROR] Pull 요청 실패: %v\x1b[0m", err))
			a.postActionResult(fmt.Sprintf("Pull 실패 (%s)", fullRef), true)
			return
		}

		var pullErrMsg string
		scanner := bufio.NewScanner(rc)
		scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		for scanner.Scan() {
			rawLine := bytes.TrimSpace(scanner.Bytes())
			if len(rawLine) == 0 {
				continue
			}
			var msg struct {
				ID       string `json:"id"`
				Status   string `json:"status"`
				Progress string `json:"progress"`
				Error    string `json:"error"`
			}
			if uErr := json.Unmarshal(rawLine, &msg); uErr != nil {
				sm.AppendLine(string(rawLine))
				continue
			}
			if msg.Error != "" {
				pullErrMsg = msg.Error
				sm.AppendLine("\x1b[31m[ERROR] " + msg.Error + "\x1b[0m")
				continue
			}
			line := msg.Status
			if msg.ID != "" {
				line = fmt.Sprintf("%s: %s", msg.ID, msg.Status)
			}
			if msg.Progress != "" {
				line += " " + msg.Progress
			}
			if msg.ID != "" {
				sm.UpsertLayerLine(msg.ID, line)
			} else {
				sm.AppendLine(line)
			}
		}
		scanErr := scanner.Err()
		closeErr := rc.Close()

		if streamCtx.Err() != nil {
			a.cleanupFailedPullArtifacts(beforeIDs)
			return
		}
		if pullErrMsg != "" || scanErr != nil || closeErr != nil {
			if pullErrMsg == "" && scanErr != nil {
				pullErrMsg = scanErr.Error()
			}
			if pullErrMsg == "" && closeErr != nil {
				pullErrMsg = closeErr.Error()
			}
			cleaned := a.cleanupFailedPullArtifacts(beforeIDs)
			summary := fmt.Sprintf("\x1b[31mPull 실패: %s\x1b[0m", pullErrMsg)
			if cleaned > 0 {
				summary += fmt.Sprintf(" (더미 이미지 %d건 자동 정리)", cleaned)
			}
			sm.MarkDone(false, summary)
			a.postActionResult(fmt.Sprintf("Pull 실패: %s", fullRef), true)
			return
		}

		sm.MarkDone(true, fmt.Sprintf("\x1b[32m✓ 이미지 Pull 완료: %s\x1b[0m", fullRef))
		a.postActionResult(fmt.Sprintf("이미지 Pull 완료: %s", fullRef), true)
	}()
}

func (a *App) openImageLoadModal() {
	a.state.Modal.CloseAll()
	snap := a.store.Snapshot()
	a.state.Modal.Load = ui.NewImageLoadModal(snap.Images, a.state.LastImageLoadDir)
}

func (a *App) handleImageLoadSubmitted(res ui.ImageLoadResult) {
	if res.Duplicate != nil && res.TagFullRef != "" {
		lines := []string{
			fmt.Sprintf("아카이브 파일: %s", res.ArchivePath),
			fmt.Sprintf("추가 부여 태그: %s", res.TagFullRef),
			fmt.Sprintf("중복 알림: 로컬에 동일 태그 이미지(ID: %s, %s)가 이미 존재합니다.", res.Duplicate.IDShort, res.Duplicate.GetField("DISK_USAGE")),
			"",
			"계속 등록(Load) 및 태그 덮어쓰기를 진행하시겠습니까?",
		}
		a.state.Modal.CloseAll()
		a.state.Modal.Confirm = ui.NewConfirmActionModal(
			"CONFIRM IMAGE LOAD",
			lines,
			"등록 진행",
			"취소",
			true,
			func() {
				a.startImageLoad(res)
			},
		)
		return
	}
	a.startImageLoad(res)
}

type uploadProgressReader struct {
	r          io.Reader
	total      int64
	sent       int64
	lastReport time.Time
	onProgress func(sent, total int64)
}

func (u *uploadProgressReader) Read(p []byte) (int, error) {
	n, err := u.r.Read(p)
	if n > 0 {
		u.sent += int64(n)
		now := time.Now()
		if u.onProgress != nil && (u.lastReport.IsZero() || now.Sub(u.lastReport) >= 80*time.Millisecond || (u.total > 0 && u.sent >= u.total)) {
			u.lastReport = now
			u.onProgress(u.sent, u.total)
		}
	}
	return n, err
}

func formatTransferMiB(b int64) string {
	const mib = 1024.0 * 1024.0
	if b >= 1024*1024 {
		return fmt.Sprintf("%.1f MiB", float64(b)/mib)
	}
	if b >= 1024 {
		return fmt.Sprintf("%.1f KiB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%d B", b)
}

func (a *App) startImageLoad(res ui.ImageLoadResult) {
	if a.state.ActiveFocus == PanelTerminal {
		a.state.FocusPanel(a.state.TopActiveTab)
	}
	a.state.Modal.CloseAll()
	streamCtx, cancel := context.WithCancel(a.runCtx)
	baseName := filepath.Base(res.ArchivePath)
	sm := ui.NewStreamModal(
		"LOAD IMAGE: "+baseName,
		fmt.Sprintf("Docker Engine API /images/load (%s)", res.ArchivePath),
		cancel,
		a.notifyRender,
	)
	sm.SetStatusBadge("LOADING")
	a.state.Modal.Stream = sm

	a.bgWg.Add(1)
	go func() {
		defer a.bgWg.Done()
		client := a.store.Collector().Client()

		f, err := os.Open(res.ArchivePath)
		if err != nil {
			sm.MarkDone(false, fmt.Sprintf("\x1b[31m[ERROR] 아카이브 파일 열기 실패: %v\x1b[0m", err))
			a.postActionResult(fmt.Sprintf("이미지 등록 실패 (%s)", baseName), false)
			return
		}
		defer func() {
			if closeErr := f.Close(); closeErr != nil {
				sm.AppendLine(fmt.Sprintf("\x1b[33m[WARN] 파일 닫기 경고: %v\x1b[0m", closeErr))
			}
		}()

		beforeIDs := make(map[string]struct{})
		if res.TagRepo != "" {
			if beforeImgs, listErr := client.ListImages(streamCtx, true); listErr == nil {
				for _, img := range beforeImgs {
					beforeIDs[img.ID] = struct{}{}
				}
			}
		}

		pr := &uploadProgressReader{
			r:     f,
			total: res.SizeBytes,
			onProgress: func(sent, total int64) {
				if total > 0 {
					pct := float64(sent) * 100.0 / float64(total)
					if pct > 100.0 {
						pct = 100.0
					}
					sm.UpsertLayerLine(
						"upload",
						fmt.Sprintf("upload: %s / %s (%.1f%%)", formatTransferMiB(sent), formatTransferMiB(total), pct),
					)
				} else {
					sm.UpsertLayerLine("upload", fmt.Sprintf("upload: %s", formatTransferMiB(sent)))
				}
			},
		}

		rc, err := client.LoadImage(streamCtx, pr)
		if err != nil {
			sm.MarkDone(false, fmt.Sprintf("\x1b[31m[ERROR] 이미지 Load 요청 실패: %v\x1b[0m", err))
			a.postActionResult(fmt.Sprintf("이미지 등록 실패 (%s)", baseName), true)
			return
		}

		var loadErrMsg string
		var loadedRefs []string
		scanner := bufio.NewScanner(rc)
		scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		for scanner.Scan() {
			rawLine := bytes.TrimSpace(scanner.Bytes())
			if len(rawLine) == 0 {
				continue
			}
			var msg struct {
				ID          string `json:"id"`
				Status      string `json:"status"`
				Progress    string `json:"progress"`
				Stream      string `json:"stream"`
				Error       string `json:"error"`
				ErrorDetail struct {
					Message string `json:"message"`
				} `json:"errorDetail"`
			}
			if uErr := json.Unmarshal(rawLine, &msg); uErr != nil {
				sm.AppendLine(string(rawLine))
				continue
			}
			errTxt := strings.TrimSpace(msg.Error)
			if errTxt == "" {
				errTxt = strings.TrimSpace(msg.ErrorDetail.Message)
			}
			if errTxt != "" {
				loadErrMsg = errTxt
				sm.AppendLine("\x1b[31m[ERROR] " + errTxt + "\x1b[0m")
				continue
			}
			if msg.Stream != "" {
				for _, ln := range strings.Split(strings.TrimRight(msg.Stream, "\r\n"), "\n") {
					clean := strings.TrimRight(ln, "\r")
					if clean == "" {
						continue
					}
					sm.AppendLine(clean)
					if ref := docker.ParseLoadedImageRef(clean); ref != "" {
						loadedRefs = append(loadedRefs, ref)
					}
				}
				continue
			}
			line := msg.Status
			if msg.ID != "" {
				line = fmt.Sprintf("%s: %s", msg.ID, msg.Status)
			}
			if msg.Progress != "" {
				line += " " + msg.Progress
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			if msg.ID != "" {
				sm.UpsertLayerLine(msg.ID, line)
			} else {
				sm.AppendLine(line)
			}
		}
		scanErr := scanner.Err()
		closeErr := rc.Close()

		if streamCtx.Err() != nil {
			return
		}
		if loadErrMsg != "" || scanErr != nil || closeErr != nil {
			if loadErrMsg == "" && scanErr != nil {
				loadErrMsg = scanErr.Error()
			}
			if loadErrMsg == "" && closeErr != nil {
				loadErrMsg = closeErr.Error()
			}
			sm.MarkDone(false, fmt.Sprintf("\x1b[31m이미지 등록 실패: %s\x1b[0m", loadErrMsg))
			a.postActionResult(fmt.Sprintf("이미지 등록 실패: %s", baseName), true)
			return
		}

		// 선택적 추가 태그 지정이 입력된 경우 로드된 이미지에 자동 태깅
		if res.TagRepo != "" {
			targetSrc := ""
			if len(loadedRefs) > 0 {
				targetSrc = loadedRefs[0]
			} else if afterImgs, listErr := client.ListImages(streamCtx, true); listErr == nil {
				for _, img := range afterImgs {
					if _, existed := beforeIDs[img.ID]; !existed {
						targetSrc = img.ID
						break
					}
				}
			}
			if targetSrc == "" {
				sm.AppendLine("\x1b[33m[WARN] 로드된 이미지 ID를 식별하지 못해 추가 태그를 건너뛰었습니다.\x1b[0m")
			} else if tagErr := client.TagImage(streamCtx, targetSrc, res.TagRepo, res.TagName); tagErr != nil {
				sm.MarkDone(false, fmt.Sprintf("\x1b[31m이미지는 로드되었으나 태그 부여 실패(%s): %v\x1b[0m", res.TagFullRef, tagErr))
				a.postActionResult(fmt.Sprintf("이미지 로드 완료, 태그 부여 실패 (%s)", res.TagFullRef), true)
				return
			} else {
				sm.AppendLine(fmt.Sprintf("\x1b[32m[TAG] %s -> %s\x1b[0m", targetSrc, res.TagFullRef))
				loadedRefs = append(loadedRefs, res.TagFullRef)
			}
		}

		doneLabel := baseName
		if len(loadedRefs) > 0 {
			doneLabel = strings.Join(loadedRefs, ", ")
		}
		sm.MarkDone(true, fmt.Sprintf("\x1b[32m✓ 로컬 이미지 등록 완료: %s\x1b[0m", doneLabel))
		a.postActionResult(fmt.Sprintf("로컬 이미지 등록 완료: %s", doneLabel), true)
	}()
}

func (a *App) cleanupFailedPullArtifacts(beforeIDs map[string]struct{}) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	afterImgs, err := a.store.Collector().Client().ListImages(ctx, true)
	if err != nil {
		return 0
	}
	cleaned := 0
	for _, img := range afterImgs {
		if _, existed := beforeIDs[img.ID]; existed {
			continue
		}
		if len(img.RepoTags) == 0 || (len(img.RepoTags) == 1 && img.RepoTags[0] == "<none>:<none>") {
			rmCmd := exec.CommandContext(ctx, "docker", "image", "rm", "-f", img.ID)
			if rmErr := rmCmd.Run(); rmErr == nil {
				cleaned++
			}
		}
	}
	return cleaned
}

func (a *App) handleImageDelete() {
	if a.state.Images.Selected < 0 || a.state.Images.Selected >= len(a.imageRows) {
		a.state.SetStatus("삭제할 이미지가 선택되지 않았습니다.", 2*time.Second)
		return
	}
	row := a.imageRows[a.state.Images.Selected]
	if row.IsGroupHeader || row.Image == nil {
		a.state.SetStatus("그룹 헤더가 아닌 개별 이미지 태그 행을 선택해 주세요.", 3*time.Second)
		return
	}
	img := *row.Image
	args, err := docker.BuildImageDeleteArgs(img)
	if err != nil {
		a.state.SetStatus(err.Error(), 3*time.Second)
		return
	}

	a.state.Modal.CloseAll()
	a.state.Modal.Confirm = ui.NewConfirmActionModal(
		"CONFIRM IMAGE DELETE",
		[]string{
			fmt.Sprintf("이미지 '%s:%s' (ID: %s)을(를) 삭제하시겠습니까?", img.Repository, img.Tag, img.IDShort),
			fmt.Sprintf("명령어: %s", strings.Join(args, " ")),
		},
		"삭제",
		"취소",
		true,
		func() {
			a.runCommandAsync(docker.ActionSpec{Args: args}, fmt.Sprintf("DELETE %s:%s", img.Repository, img.Tag), nil)
		},
	)
}

func (a *App) openBridgeCreateModal() {
	a.state.Modal.CloseAll()
	env := a.store.Collector().Env()
	routes := network.CollectSystemRouteSubnets(a.runCtx, env.IsRootless, env.RootlesskitPID)
	a.state.Modal.Bridge = ui.NewBridgeFormModal(false, network.BridgeForm{}, "", a.bridges, routes)
}

func (a *App) openBridgeEditModal() {
	if a.state.Bridges.Selected < 0 || a.state.Bridges.Selected >= len(a.bridges) {
		a.state.SetStatus("수정할 브릿지 네트워크가 없습니다.", 2*time.Second)
		return
	}
	br := a.bridges[a.state.Bridges.Selected]
	if br.Name == "bridge" {
		a.state.SetStatus("Docker 기본 'bridge' 네트워크는 수정할 수 없습니다.", 3*time.Second)
		return
	}

	a.state.Modal.CloseAll()
	env := a.store.Collector().Env()
	routes := network.CollectSystemRouteSubnets(a.runCtx, env.IsRootless, env.RootlesskitPID)
	initial := network.BridgeForm{
		Name:      br.Name,
		BridgeDev: br.BridgeDev,
		Subnet:    br.Subnet,
		Gateway:   br.Gateway,
	}
	a.state.Modal.Bridge = ui.NewBridgeFormModal(true, initial, br.NetID, a.bridges, routes)
}

func (a *App) handleBridgeFormSubmitted(isEdit bool, excludeNetID string, form network.BridgeForm) {
	if !isEdit {
		a.state.SetStatus(fmt.Sprintf("브릿지 '%s' 생성 중...", form.Name), 0)
		a.bgWg.Add(1)
		go func() {
			defer a.bgWg.Done()
			ctx, cancel := context.WithTimeout(a.runCtx, 20*time.Second)
			defer cancel()
			if _, err := a.store.Collector().Client().CreateBridgeNetwork(ctx, form.Name, form.BridgeDev, form.Subnet, form.Gateway); err != nil {
				a.postActionResult(fmt.Sprintf("브릿지 생성 실패: %v", err), true)
				return
			}
			a.postActionResult(fmt.Sprintf("브릿지 '%s' (%s) 생성 완료", form.Name, form.Subnet), true)
		}()
		return
	}

	var target *network.BridgeNetworkRecord
	for i := range a.bridges {
		if a.bridges[i].NetID == excludeNetID {
			cp := a.bridges[i]
			target = &cp
			break
		}
	}
	if target == nil {
		a.state.SetStatus("대상 브릿지 네트워크를 찾을 수 없습니다.", 3*time.Second)
		return
	}

	newPrefix, errP := netip.ParsePrefix(form.Subnet)
	newGW, errG := netip.ParseAddr(form.Gateway)
	if errP != nil || errG != nil {
		a.state.SetStatus("Subnet/Gateway 파싱에 실패했습니다.", 3*time.Second)
		return
	}

	endpoints := a.collectBridgeReconnectEndpoints(*target)
	plans := network.PlanReconnectEndpoints(newPrefix, newGW, endpoints)

	lines := []string{
		fmt.Sprintf("브릿지 '%s'을(를) 재생성하여 수정합니다.", target.Name),
		fmt.Sprintf("변경: Name=%s, Dev=%s, Subnet=%s, GW=%s", form.Name, form.BridgeDev, form.Subnet, form.Gateway),
	}
	if len(plans) > 0 {
		lines = append(lines, fmt.Sprintf("연결 컨테이너 %d개를 일시 분리 후 별칭/호환 IP 보존 재연결합니다:", len(plans)))
		for _, p := range plans {
			if p.PreservedIPv4 != "" {
				lines = append(lines, fmt.Sprintf("  - %s: 고정 IP %s 유지 (aliases=%d)", p.Name, p.PreservedIPv4, len(p.Aliases)))
			} else if p.DroppedIPv4 != "" {
				lines = append(lines, fmt.Sprintf("  - %s: 기존 IP %s -> 자동 할당 전환 (aliases=%d)", p.Name, p.DroppedIPv4, len(p.Aliases)))
			} else {
				lines = append(lines, fmt.Sprintf("  - %s: 자동 할당 재연결 (aliases=%d)", p.Name, len(p.Aliases)))
			}
		}
	}

	a.state.Modal.CloseAll()
	a.state.Modal.Confirm = ui.NewConfirmActionModal(
		"CONFIRM BRIDGE MODIFY",
		lines,
		"수정 실행",
		"취소",
		len(plans) > 0,
		func() {
			a.executeBridgeModify(*target, form, plans)
		},
	)
}

func (a *App) collectBridgeReconnectEndpoints(br network.BridgeNetworkRecord) []network.BridgeReconnectEndpoint {
	ctx, cancel := context.WithTimeout(a.runCtx, 10*time.Second)
	defer cancel()

	client := a.store.Collector().Client()
	endpoints := make([]network.BridgeReconnectEndpoint, 0, len(br.Containers))
	for _, ep := range br.Containers {
		rec := network.BridgeReconnectEndpoint{
			ContainerID: ep.ContainerID,
			Name:        ep.Name,
			IPv4Address: ep.IPv4Address,
		}
		insp, err := client.InspectContainer(ctx, ep.ContainerID)
		if err == nil {
			if ns, ok := insp["NetworkSettings"].(map[string]any); ok {
				if nets, ok := ns["Networks"].(map[string]any); ok {
					if netInfo, ok := nets[br.Name].(map[string]any); ok {
						if rawAliases, ok := netInfo["Aliases"].([]any); ok {
							for _, ra := range rawAliases {
								if s, ok := ra.(string); ok && s != "" && s != ep.ContainerID {
									rec.Aliases = append(rec.Aliases, s)
								}
							}
						}
						if ipam, ok := netInfo["IPAMConfig"].(map[string]any); ok {
							if ipStr, ok := ipam["IPv4Address"].(string); ok && ipStr != "" {
								rec.IPv4Address = ipStr
							}
						}
					}
				}
			}
		}
		endpoints = append(endpoints, rec)
	}
	return endpoints
}

func (a *App) executeBridgeModify(oldBr network.BridgeNetworkRecord, form network.BridgeForm, plans []network.ReconnectPlan) {
	a.state.SetStatus(fmt.Sprintf("브릿지 '%s' 수정 및 재연결 중...", form.Name), 0)
	a.bgWg.Add(1)
	go func() {
		defer a.bgWg.Done()
		ctx, cancel := context.WithTimeout(a.runCtx, 30*time.Second)
		defer cancel()

		client := a.store.Collector().Client()
		for _, p := range plans {
			if err := client.DisconnectNetwork(ctx, oldBr.NetID, p.ContainerID, true); err != nil {
				a.postActionResult(fmt.Sprintf("브릿지 수정 중단(분리 실패 %s): %v", p.Name, err), true)
				return
			}
		}
		if err := client.RemoveNetwork(ctx, oldBr.NetID); err != nil {
			a.postActionResult(fmt.Sprintf("기존 브릿지 삭제 실패: %v", err), true)
			return
		}
		newID, err := client.CreateBridgeNetwork(ctx, form.Name, form.BridgeDev, form.Subnet, form.Gateway)
		if err != nil {
			a.postActionResult(fmt.Sprintf("새 브릿지 생성 실패: %v", err), true)
			return
		}
		var failedReconnects []string
		for _, p := range plans {
			if err := client.ConnectNetwork(ctx, newID, p.ContainerID, p.Aliases, p.PreservedIPv4); err != nil {
				failedReconnects = append(failedReconnects, fmt.Sprintf("%s(%v)", p.Name, err))
			}
		}
		if len(failedReconnects) > 0 {
			a.postActionResult(fmt.Sprintf("브릿지 수정 완료, 일부 재연결 실패: %s", strings.Join(failedReconnects, ", ")), true)
			return
		}
		a.postActionResult(fmt.Sprintf("브릿지 '%s' 수정 및 %d개 컨테이너 재연결 완료", form.Name, len(plans)), true)
	}()
}

func (a *App) handleBridgeDelete() {
	if a.state.Bridges.Selected < 0 || a.state.Bridges.Selected >= len(a.bridges) {
		a.state.SetStatus("삭제할 브릿지 네트워크가 없습니다.", 2*time.Second)
		return
	}
	br := a.bridges[a.state.Bridges.Selected]
	if br.Name == "bridge" {
		a.state.SetStatus("Docker 기본 'bridge' 네트워크는 삭제할 수 없습니다.", 3*time.Second)
		return
	}

	lines := []string{
		fmt.Sprintf("브릿지 네트워크 '%s' (ID: %s, Subnet: %s)을(를) 삭제하시겠습니까?", br.Name, br.IDShort, br.Subnet),
	}
	if len(br.Containers) > 0 {
		lines = append(lines, fmt.Sprintf("주의: 현재 %d개의 컨테이너가 연결되어 있어 삭제가 거부될 수 있습니다.", len(br.Containers)))
	}

	a.state.Modal.CloseAll()
	a.state.Modal.Confirm = ui.NewConfirmActionModal(
		"CONFIRM BRIDGE DELETE",
		lines,
		"삭제",
		"취소",
		true,
		func() {
			a.state.SetStatus(fmt.Sprintf("브릿지 '%s' 삭제 중...", br.Name), 0)
			a.bgWg.Add(1)
			go func() {
				defer a.bgWg.Done()
				ctx, cancel := context.WithTimeout(a.runCtx, 20*time.Second)
				defer cancel()
				if err := a.store.Collector().Client().RemoveNetwork(ctx, br.NetID); err != nil {
					a.postActionResult(fmt.Sprintf("브릿지 삭제 실패: %v", err), true)
					return
				}
				a.postActionResult(fmt.Sprintf("브릿지 '%s' 삭제 완료", br.Name), true)
			}()
		},
	)
}

func (a *App) openContextMenu(x, y int) {
	a.state.Modal.CloseAll()
	var title string
	var items []ui.ContextMenuItem

	switch a.state.ActiveFocus {
	case PanelContainers:
		title = "[1] CONTAINERS MENU"
		hasSel := a.state.Containers.Selected >= 0 && a.state.Containers.Selected < len(a.containers)
		var sel docker.ContainerRecord
		if hasSel {
			sel = a.containers[a.state.Containers.Selected]
		}
		items = []ui.ContextMenuItem{
			{Key: 's', Label: "[S] Start", Enabled: hasSel && !sel.IsRunning(), Action: func() { a.handleContainerAction("start") }},
			{Key: 'r', Label: "[R] Restart", Enabled: hasSel && (!sel.IsVirtualDown || sel.Launch.Mode == "systemd"), Action: func() { a.handleContainerAction("restart") }},
			{Key: 'd', Label: "[D] Down / Forget", Enabled: hasSel && (sel.Launch.Mode == "compose" || sel.IsVirtualDown), Danger: true, Action: func() { a.handleContainerAction("down") }},
			{Key: 'x', Label: "[X] Stop", Enabled: hasSel && sel.IsRunning(), Danger: true, Action: func() { a.handleContainerAction("stop") }},
			{Key: 'l', Label: "[L] Logs (Live)", Enabled: hasSel && !sel.IsVirtualDown, Action: func() { a.openContainerLogs() }},
			{Key: 'i', Label: "[Enter] Inspect", Enabled: hasSel, Action: func() { a.openInspectSelected() }},
		}
	case PanelImages:
		title = "[2] IMAGES MENU"
		hasSel := a.state.Images.Selected >= 0 && a.state.Images.Selected < len(a.imageRows)
		canDel := false
		if hasSel {
			row := a.imageRows[a.state.Images.Selected]
			canDel = !row.IsGroupHeader && row.Image != nil && row.Image.Extra != "U"
		}
		items = []ui.ContextMenuItem{
			{Key: 'p', Label: "[P] Pull Image", Enabled: true, Action: func() { a.openImagePullModal() }},
			{Key: 'l', Label: "[L] Load Local Image (.tar)", Enabled: true, Action: func() { a.openImageLoadModal() }},
			{Key: 'd', Label: "[D] Delete Image", Enabled: canDel, Danger: true, Action: func() { a.handleImageDelete() }},
			{Key: 't', Label: "[t] Toggle Tree / Flat", Enabled: true, Action: func() { a.state.ImageTreeMode = !a.state.ImageTreeMode }},
			{Key: 'i', Label: "[Enter] Inspect", Enabled: hasSel, Action: func() { a.openInspectSelected() }},
		}
	case PanelBridges:
		title = "[3] BRIDGE MENU"
		hasSel := a.state.Bridges.Selected >= 0 && a.state.Bridges.Selected < len(a.bridges)
		canMod := hasSel && a.bridges[a.state.Bridges.Selected].Name != "bridge"
		items = []ui.ContextMenuItem{
			{Key: 'n', Label: "[N] New Bridge", Enabled: true, Action: func() { a.openBridgeCreateModal() }},
			{Key: 'e', Label: "[E] Edit Bridge", Enabled: canMod, Action: func() { a.openBridgeEditModal() }},
			{Key: 'd', Label: "[D] Delete Bridge", Enabled: canMod, Danger: true, Action: func() { a.handleBridgeDelete() }},
			{Key: 'i', Label: "[Enter] Inspect", Enabled: hasSel, Action: func() { a.openInspectSelected() }},
		}
	default:
		title = "[4] DETAIL MENU"
		hasSel := a.state.Bridges.Selected >= 0 && a.state.Bridges.Selected < len(a.bridges)
		items = []ui.ContextMenuItem{
			{Key: 'i', Label: "[Enter] Inspect Bridge", Enabled: hasSel, Action: func() { a.openInspectSelected() }},
			{Key: 'o', Label: "[F3/o] General Settings", Enabled: true, Action: func() { a.openGeneralSettingsModal() }},
		}
	}

	a.state.Modal.Context = ui.NewContextMenuModal(title, items, x, y)
}

func canRunSudoWithoutPassword(ctx context.Context) bool {
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return exec.CommandContext(cmdCtx, "sudo", "-n", "true").Run() == nil
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
