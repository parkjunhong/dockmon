// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 리소스(컨테이너·이미지·브릿지·트래픽) 통합 수집기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package docker

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/network"
)

// CollectorOptions는 Collector 생성 시 주입하는 옵션 및 테스트 대역 구성입니다.
type CollectorOptions struct {
	Host              string
	ShowAllContainers bool
	ShowAllImages     bool
	Verbose           bool
	Client            *Client
	Registry          *ContainerRegistry
	SystemdIndex      *SystemdUnitIndex
	TrafficMonitor    *network.TrafficMonitor
}

// Collector는 Docker Engine API, systemd 색인, 컨테이너 레지스트리 및 브릿지 트래픽을 결합해
// MonitorSnapshot을 생성합니다. 내부 환경 상태는 sync.Mutex로 보호되어 goroutine-safe 합니다.
type Collector struct {
	mu                sync.Mutex
	showAllContainers bool
	showAllImages     bool
	verbose           bool
	client            *Client
	detector          *EnvDetector
	env               EnvInfo
	lastEnvCheck      time.Time
	trafficMonitor    *network.TrafficMonitor
	systemdIndex      *SystemdUnitIndex
	registry          *ContainerRegistry
}

// NewCollector는 주어진 옵션으로 Collector를 생성하고 초기 Docker 환경(Rootful/Rootless)을 감지합니다.
func NewCollector(ctx context.Context, opts CollectorOptions) (*Collector, error) {
	detector := NewEnvDetector(opts.Host)
	client := opts.Client
	if client == nil {
		var err error
		client, err = NewClient(detector.Host())
		if err != nil {
			return nil, err
		}
	}

	env := detector.Detect(ctx, client)
	tm := opts.TrafficMonitor
	if tm == nil {
		tm = network.NewTrafficMonitor(env.IsRootless, env.RootlesskitPID)
	}
	sysIdx := opts.SystemdIndex
	if sysIdx == nil {
		sysIdx = NewSystemdUnitIndex(30*time.Second, 2*time.Second, nil, nil)
	}

	return &Collector{
		showAllContainers: opts.ShowAllContainers,
		showAllImages:     opts.ShowAllImages,
		verbose:           opts.Verbose,
		client:            client,
		detector:          detector,
		env:               env,
		lastEnvCheck:      time.Now(),
		trafficMonitor:    tm,
		systemdIndex:      sysIdx,
		registry:          opts.Registry,
	}, nil
}

// Client는 내부 Docker Engine API 클라이언트를 반환합니다.
func (c *Collector) Client() *Client {
	return c.client
}

// Env는 최근 감지된 Docker 실행 환경(EnvInfo)의 복사본을 반환합니다.
func (c *Collector) Env() EnvInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.env
}

// SystemdIndex는 내부 SystemdUnitIndex 인스턴스를 반환합니다.
func (c *Collector) SystemdIndex() *SystemdUnitIndex {
	return c.systemdIndex
}

// Registry는 내부 영속 ContainerRegistry 인스턴스를 반환합니다(미설정 시 nil).
func (c *Collector) Registry() *ContainerRegistry {
	return c.registry
}

// SetFilters는 컨테이너 및 이미지 전체 표시 필터를 런타임에 변경합니다.
func (c *Collector) SetFilters(showAllContainers, showAllImages bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.showAllContainers = showAllContainers
	c.showAllImages = showAllImages
}

// CollectOnce는 현재 시점의 컨테이너, 이미지, 브릿지 네트워크 및 RX/TX 트래픽을 1회 통합 수집합니다.
func (c *Collector) CollectOnce(ctx context.Context) MonitorSnapshot {
	now := time.Now()
	tsStr := now.Format("2006-01-02 15:04:05")

	c.mu.Lock()
	needEnvRefresh := time.Since(c.lastEnvCheck) > 15*time.Second || !c.env.Available
	showAllContainers := c.showAllContainers
	showAllImages := c.showAllImages
	env := c.env
	c.mu.Unlock()

	if needEnvRefresh {
		updated := c.detector.Detect(ctx, c.client)
		c.trafficMonitor.UpdateMode(updated.IsRootless, updated.RootlesskitPID)
		c.mu.Lock()
		c.env = updated
		c.lastEnvCheck = time.Now()
		env = updated
		c.mu.Unlock()
	}

	rawContainers, cErr := c.client.ListContainers(ctx, showAllContainers)
	if cErr != nil {
		return MonitorSnapshot{
			Timestamp:      tsStr,
			IsRootless:     env.IsRootless,
			ModeLabel:      env.ModeLabel,
			RootlesskitPID: intPtrIfPositive(c.trafficMonitor.RootlesskitPID()),
			Containers:     []ContainerRecord{},
			Images:         []ImageRecord{},
			Networks:       []network.BridgeNetworkRecord{},
			Error:          cErr.Error(),
			DockerOK:       false,
		}
	}

	containers := make([]ContainerRecord, 0, len(rawContainers))
	usedRefs := make(map[string]struct{}, len(rawContainers)*2)

	for _, rc := range rawContainers {
		name := formatContainerNames(rc.Names)
		isRunning := isStateRunning(rc.State, rc.Status)
		priorMode := ""
		if c.registry != nil {
			priorMode = c.registry.LastLaunchMode(name)
		}
		launch := DetectContainerLaunchInfo(
			ctx,
			name,
			rc.Labels,
			c.systemdIndex,
			env.IsRootless,
			&isRunning,
			priorMode,
		)

		if rc.Image != "" {
			usedRefs[rc.Image] = struct{}{}
			if stripped := StripImageDigest(rc.Image); stripped != "" {
				usedRefs[stripped] = struct{}{}
			}
		}
		if rc.ImageID != "" {
			usedRefs[rc.ImageID] = struct{}{}
		}

		sizeStr := ""
		if rc.SizeRw > 0 || rc.SizeRootFs > 0 {
			sizeStr = fmt.Sprintf("%s (virtual %s)", FormatHumanBytes(rc.SizeRw), FormatHumanBytes(rc.SizeRootFs))
		}

		containers = append(containers, ContainerRecord{
			IDShort:  shortID(rc.ID),
			IDFull:   rc.ID,
			Names:    name,
			Image:    rc.Image,
			Command:  rc.Command,
			Created:  FormatHumanDuration(rc.Created, now),
			Status:   rc.Status,
			State:    rc.State,
			Ports:    formatContainerPorts(rc.Ports),
			Networks: formatContainerNetworks(rc),
			Mounts:   formatContainerMounts(rc.Mounts),
			Size:     sizeStr,
			Labels:   FormatDockerLabels(rc.Labels),
			Launch:   launch,
		})
	}

	if c.registry != nil {
		containers = c.registry.SyncAndMerge(ctx, containers, showAllContainers)
	}

	images, iErr := c.collectImages(ctx, showAllImages, usedRefs, now)
	bridges, bErr := c.collectBridges(ctx)

	var errParts []string
	if iErr != nil {
		errParts = append(errParts, iErr.Error())
	}
	if bErr != nil {
		errParts = append(errParts, bErr.Error())
	}

	return MonitorSnapshot{
		Timestamp:      tsStr,
		IsRootless:     env.IsRootless,
		ModeLabel:      env.ModeLabel,
		RootlesskitPID: intPtrIfPositive(c.trafficMonitor.RootlesskitPID()),
		Containers:     containers,
		Images:         images,
		Networks:       bridges,
		Error:          strings.Join(errParts, " | "),
		DockerOK:       true,
	}
}

func (c *Collector) collectImages(
	ctx context.Context,
	showAll bool,
	usedRefs map[string]struct{},
	now time.Time,
) ([]ImageRecord, error) {
	rawImages, err := c.client.ListImages(ctx, showAll)
	if err != nil {
		return []ImageRecord{}, err
	}

	items := make([]ImageRecord, 0, len(rawImages))
	for _, img := range rawImages {
		cleanID := strings.TrimPrefix(img.ID, "sha256:")
		idShort := shortID(cleanID)
		created := FormatHumanDuration(img.Created, now)
		sizeStr := FormatHumanBytes(img.Size)
		containersStr := ""
		if img.Containers >= 0 {
			containersStr = strconv.FormatInt(img.Containers, 10)
		}
		digest := ""
		if len(img.RepoDigests) > 0 {
			if idx := strings.Index(img.RepoDigests[0], "@"); idx >= 0 {
				digest = img.RepoDigests[0][idx+1:]
			} else {
				digest = img.RepoDigests[0]
			}
		}

		tags := img.RepoTags
		if len(tags) == 0 {
			tags = []string{"<none>:<none>"}
		}

		for _, fullRef := range tags {
			repo, tag := splitRepoTag(fullRef)
			extra := ComputeImageInUseFlag(containersStr, repo, tag, idShort, img.ID, usedRefs)
			items = append(items, ImageRecord{
				IDShort:    idShort,
				IDFull:     img.ID,
				Repository: repo,
				Tag:        tag,
				Created:    created,
				Size:       sizeStr,
				DiskUsage:  sizeStr,
				Extra:      extra,
				Digest:     digest,
				Containers: containersStr,
			})
		}
	}
	return items, nil
}

func (c *Collector) collectBridges(ctx context.Context) ([]network.BridgeNetworkRecord, error) {
	rawNets, err := c.client.ListBridgeNetworks(ctx)
	if err != nil {
		return []network.BridgeNetworkRecord{}, err
	}
	if len(rawNets) == 0 {
		c.trafficMonitor.Sample(ctx, nil)
		return []network.BridgeNetworkRecord{}, nil
	}

	expectedDevs := make([]string, 0, len(rawNets))
	for _, rn := range rawNets {
		expectedDevs = append(expectedDevs, network.ResolveBridgeDeviceName(rn.Name, rn.ID, rn.Options))
	}

	rates, totals := c.trafficMonitor.Sample(ctx, expectedDevs)

	bridges := make([]network.BridgeNetworkRecord, 0, len(rawNets))
	for _, rn := range rawNets {
		bridgeDev := network.ResolveBridgeDeviceName(rn.Name, rn.ID, rn.Options)
		subnet := "-"
		gateway := "-"
		for _, cfg := range rn.IPAM.Config {
			if cfg.Subnet != "" {
				subnet = cfg.Subnet
				if cfg.Gateway != "" {
					gateway = cfg.Gateway
				}
				break
			}
		}

		endpoints := make([]network.BridgeContainerEndpoint, 0, len(rn.Containers))
		for cid, ep := range rn.Containers {
			ipv4 := ep.IPv4Address
			if ipv4 == "" {
				ipv4 = "-"
			}
			ipv6 := ep.IPv6Address
			if ipv6 == "" {
				ipv6 = "-"
			}
			mac := ep.MacAddress
			if mac == "" {
				mac = "-"
			}
			endpoints = append(endpoints, network.BridgeContainerEndpoint{
				ContainerID: shortID(cid),
				Name:        ep.Name,
				IPv4Address: ipv4,
				IPv6Address: ipv6,
				MACAddress:  mac,
			})
		}
		sort.Slice(endpoints, func(i, j int) bool {
			return endpoints[i].Name < endpoints[j].Name
		})

		rate := rates[bridgeDev]
		tot := totals[bridgeDev]
		driver := rn.Driver
		if driver == "" {
			driver = "bridge"
		}
		scope := rn.Scope
		if scope == "" {
			scope = "local"
		}

		bridges = append(bridges, network.BridgeNetworkRecord{
			NetID:      rn.ID,
			IDShort:    shortID(rn.ID),
			Name:       rn.Name,
			Driver:     driver,
			Scope:      scope,
			Subnet:     subnet,
			Gateway:    gateway,
			BridgeDev:  bridgeDev,
			Internal:   rn.Internal,
			RxBPS:      rate.RxBPS,
			TxBPS:      rate.TxBPS,
			RxTotal:    tot.RxBytes,
			TxTotal:    tot.TxBytes,
			Containers: endpoints,
		})
	}

	sort.Slice(bridges, func(i, j int) bool {
		pi := 1
		if bridges[i].Name == "bridge" {
			pi = 0
		}
		pj := 1
		if bridges[j].Name == "bridge" {
			pj = 0
		}
		if pi != pj {
			return pi < pj
		}
		return bridges[i].Name < bridges[j].Name
	})

	return bridges, nil
}

// ComputeImageInUseFlag은 이미지의 Containers 수치와 컨테이너 참조 집합을 교차 검사해
// 사용 중인 이미지이면 "U", 미사용이면 ""을 반환합니다.
func ComputeImageInUseFlag(
	containersField string,
	repository string,
	tag string,
	idShort string,
	idFull string,
	usedRefs map[string]struct{},
) string {
	if n, err := strconv.Atoi(strings.TrimSpace(containersField)); err == nil && n > 0 {
		return "U"
	}
	cleanFull := strings.TrimPrefix(idFull, "sha256:")
	candidates := map[string]struct{}{
		idShort:   {},
		idFull:    {},
		cleanFull: {},
	}
	if repository != "" && repository != "<none>" {
		if tag != "" && tag != "<none>" {
			candidates[repository+":"+tag] = struct{}{}
			if tag == "latest" {
				candidates[repository] = struct{}{}
			}
		} else {
			candidates[repository] = struct{}{}
		}
	}
	for ref := range usedRefs {
		if ref == "" {
			continue
		}
		refClean := strings.TrimPrefix(ref, "sha256:")
		if _, ok := candidates[ref]; ok {
			return "U"
		}
		if _, ok := candidates[refClean]; ok {
			return "U"
		}
		if idShort != "" && strings.HasPrefix(refClean, idShort) {
			return "U"
		}
	}
	return ""
}

func shortID(id string) string {
	clean := strings.TrimPrefix(id, "sha256:")
	if len(clean) > 12 {
		return clean[:12]
	}
	return clean
}

func intPtrIfPositive(v int) *int {
	if v <= 0 {
		return nil
	}
	cp := v
	return &cp
}

func isStateRunning(state, status string) bool {
	st := strings.ToLower(strings.TrimSpace(state))
	if st == "running" || st == "restarting" || st == "paused" {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(status)), "up ")
}

func formatContainerNames(names []string) string {
	if len(names) == 0 {
		return ""
	}
	cleaned := make([]string, 0, len(names))
	for _, n := range names {
		cleaned = append(cleaned, strings.TrimPrefix(n, "/"))
	}
	return strings.Join(cleaned, ",")
}

func formatContainerPorts(ports []APIPort) string {
	if len(ports) == 0 {
		return ""
	}
	sorted := make([]APIPort, len(ports))
	copy(sorted, ports)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].PrivatePort != sorted[j].PrivatePort {
			return sorted[i].PrivatePort < sorted[j].PrivatePort
		}
		if sorted[i].IP != sorted[j].IP {
			return sorted[i].IP < sorted[j].IP
		}
		return sorted[i].PublicPort < sorted[j].PublicPort
	})

	parts := make([]string, 0, len(sorted))
	for _, p := range sorted {
		proto := p.Type
		if proto == "" {
			proto = "tcp"
		}
		if p.PublicPort > 0 {
			ip := p.IP
			if ip == "" {
				ip = "0.0.0.0"
			}
			parts = append(parts, fmt.Sprintf("%s:%d->%d/%s", ip, p.PublicPort, p.PrivatePort, proto))
		} else {
			parts = append(parts, fmt.Sprintf("%d/%s", p.PrivatePort, proto))
		}
	}
	return strings.Join(parts, ", ")
}

func formatContainerNetworks(rc APIContainer) string {
	if len(rc.NetworkSettings.Networks) == 0 {
		return ""
	}
	names := make([]string, 0, len(rc.NetworkSettings.Networks))
	for name := range rc.NetworkSettings.Networks {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func formatContainerMounts(mounts []APIMount) string {
	if len(mounts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(mounts))
	for _, m := range mounts {
		src := m.Name
		if src == "" {
			src = m.Source
		}
		if src != "" && m.Destination != "" {
			parts = append(parts, fmt.Sprintf("%s:%s", src, m.Destination))
		} else if m.Destination != "" {
			parts = append(parts, m.Destination)
		}
	}
	return strings.Join(parts, ",")
}

func splitRepoTag(ref string) (repo, tag string) {
	if ref == "" || ref == "<none>:<none>" {
		return "<none>", "<none>"
	}
	lastColon := strings.LastIndexByte(ref, ':')
	lastSlash := strings.LastIndexByte(ref, '/')
	if lastColon > lastSlash {
		return ref[:lastColon], ref[lastColon+1:]
	}
	return ref, "<none>"
}
