// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 브릿지 네트워크 생성·수정 입력 검증, 라우팅 충돌 검사 및 재연결 계획
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package network

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	netNameRegex   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	bridgeDevRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,14}$`)
)

// HostRoute는 호스트 또는 Rootless 네임스페이스의 IPv4 라우팅 엔트리(디바이스, 프리픽스)를 나타냅니다.
type HostRoute struct {
	Device string
	Prefix netip.Prefix
}

// BridgeForm은 브릿지 네트워크 생성 또는 수정 시 사용자가 입력하는 폼 데이터입니다.
type BridgeForm struct {
	Name      string
	BridgeDev string
	Subnet    string
	Gateway   string
}

// BridgeReconnectEndpoint는 브릿지 수정(재생성) 전 연결되어 있던 컨테이너의 별칭 및 고정 IP 정보입니다.
type BridgeReconnectEndpoint struct {
	ContainerID string
	Name        string
	Aliases     []string
	IPv4Address string
}

// ReconnectPlan은 브릿지 재생성 후 개별 컨테이너를 재연결할 때 보존·제외되는 IPv4 계획을 담습니다.
type ReconnectPlan struct {
	ContainerID   string
	Name          string
	Aliases       []string
	PreservedIPv4 string
	DroppedIPv4   string
}

// CollectSystemRouteSubnets는 현재 시스템(또는 Rootless 네임스페이스)의 활성 IPv4 라우팅 대역을 수집합니다.
// ip 명령어가 없거나 실행에 실패하면 빈 슬라이스를 반환합니다.
func CollectSystemRouteSubnets(ctx context.Context, isRootless bool, rkPID int) []HostRoute {
	ipBin, err := exec.LookPath("ip")
	if err != nil {
		return nil
	}

	bin := ipBin
	args := []string{"-4", "route", "show"}
	if isRootless && rkPID > 0 {
		if nsenterBin, nsErr := exec.LookPath("nsenter"); nsErr == nil {
			bin = nsenterBin
			args = []string{"-U", "--preserve-credentials", "-n", "-t", strconv.Itoa(rkPID), "ip", "-4", "route", "show"}
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(cmdCtx, bin, args...).Output()
	if err != nil {
		return nil
	}
	return ParseIPRouteOutput(string(out))
}

// ParseIPRouteOutput은 'ip -4 route show' 출력 문자열에서 기본 경로를 제외한 IPv4 HostRoute 목록을 파싱합니다.
func ParseIPRouteOutput(raw string) []HostRoute {
	var routes []HostRoute
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Fields(line)
		if len(parts) == 0 || parts[0] == "default" || parts[0] == "0.0.0.0/0" {
			continue
		}
		target := parts[0]
		dev := ""
		for i := 0; i+1 < len(parts); i++ {
			if parts[i] == "dev" {
				dev = parts[i+1]
				break
			}
		}
		if !strings.Contains(target, "/") {
			target += "/32"
		}
		prefix, err := netip.ParsePrefix(target)
		if err != nil || !prefix.Addr().Is4() {
			continue
		}
		routes = append(routes, HostRoute{
			Device: dev,
			Prefix: prefix.Masked(),
		})
	}
	return routes
}

// ValidateBridgeForm은 브릿지 생성/수정 입력값(이름, 디바이스명, Subnet CIDR, Gateway, 중첩 충돌)을 종합 검증하고
// 발견된 모든 검증 오류 메시지 슬라이스를 반환합니다(유효하면 빈 슬라이스 반환).
func ValidateBridgeForm(
	form BridgeForm,
	existing []BridgeNetworkRecord,
	hostRoutes []HostRoute,
	excludeNetID string,
) []string {
	var errs []string
	name := strings.TrimSpace(form.Name)
	bridgeDev := strings.TrimSpace(form.BridgeDev)
	subnetStr := strings.TrimSpace(form.Subnet)
	gatewayStr := strings.TrimSpace(form.Gateway)

	// 1. Network Name 검증
	switch {
	case name == "":
		errs = append(errs, "Network Name을 입력해야 합니다.")
	case name == "bridge":
		errs = append(errs, "'bridge'는 Docker 기본 예약 네트워크 이름입니다.")
	case !netNameRegex.MatchString(name):
		errs = append(errs, "Network Name은 영문/숫자로 시작하며 영문·숫자·_·-·. 만 허용됩니다.")
	default:
		for _, net := range existing {
			if net.NetID != excludeNetID && net.Name == name {
				errs = append(errs, fmt.Sprintf("이미 존재하는 네트워크 이름입니다: %s", name))
				break
			}
		}
	}

	// 2. Bridge Device 검증 (선택 입력)
	if bridgeDev != "" {
		switch {
		case len(bridgeDev) > 15:
			errs = append(errs, "Bridge Device 이름은 Linux IFNAMSIZ(최대 15자)를 초과할 수 없습니다.")
		case !bridgeDevRegex.MatchString(bridgeDev):
			errs = append(errs, "Bridge Device는 영문/숫자로 시작하며 영문·숫자·_·-·. 만 허용됩니다.")
		default:
			for _, net := range existing {
				if net.NetID != excludeNetID && net.BridgeDev == bridgeDev {
					errs = append(errs, fmt.Sprintf("이미 사용 중인 Bridge Device 이름입니다: %s", bridgeDev))
					break
				}
			}
		}
	}

	// 자기 자신의 기존 브릿지 디바이스명 및 서브넷(수정 시 라우팅 충돌 검사 제외용)
	selfDevs := make(map[string]struct{})
	selfSubnets := make(map[string]struct{})
	for _, net := range existing {
		if excludeNetID != "" && net.NetID == excludeNetID {
			if net.BridgeDev != "" {
				selfDevs[net.BridgeDev] = struct{}{}
			}
			if net.Subnet != "" {
				selfSubnets[net.Subnet] = struct{}{}
			}
		}
	}

	// 3. Subnet (CIDR) 엄격 검증
	var parsedSubnet netip.Prefix
	hasSubnet := false
	switch {
	case subnetStr == "":
		errs = append(errs, "Subnet(CIDR)을 입력해야 합니다 (예: 172.31.255.0/24).")
	case !strings.Contains(subnetStr, "/"):
		errs = append(errs, "Subnet은 프리픽스를 포함한 CIDR 형식이어야 합니다 (예: 172.31.255.0/24).")
	default:
		p, err := netip.ParsePrefix(subnetStr)
		if err != nil || !p.Addr().Is4() {
			errs = append(errs, fmt.Sprintf("유효하지 않은 Subnet CIDR입니다 (%s).", subnetStr))
		} else if p.Masked() != p {
			errs = append(errs, fmt.Sprintf("Subnet CIDR에 호스트 비트가 설정되어 있습니다 (%s -> %s).", subnetStr, p.Masked().String()))
		} else if p.Bits() < 8 || p.Bits() > 30 {
			errs = append(errs, "Subnet 프리픽스는 /8 ~ /30 범위여야 합니다.")
		} else {
			parsedSubnet = p
			hasSubnet = true
		}
	}

	// 4. Gateway (IPv4) 검증
	var parsedGW netip.Addr
	hasGW := false
	if gatewayStr == "" {
		errs = append(errs, "Gateway IPv4 주소를 입력해야 합니다 (예: 172.31.255.1).")
	} else {
		addr, err := netip.ParseAddr(gatewayStr)
		if err != nil || !addr.Is4() {
			errs = append(errs, fmt.Sprintf("유효하지 않은 Gateway IPv4 주소입니다: %s", gatewayStr))
		} else {
			parsedGW = addr
			hasGW = true
		}
	}

	if hasSubnet && hasGW {
		netAddr := parsedSubnet.Addr()
		bcastAddr := ipv4BroadcastAddr(parsedSubnet)
		switch {
		case !parsedSubnet.Contains(parsedGW):
			errs = append(errs, fmt.Sprintf("Gateway(%s)가 Subnet(%s) 범위에 속하지 않습니다.", parsedGW, parsedSubnet))
		case parsedGW == netAddr:
			errs = append(errs, fmt.Sprintf("Gateway는 네트워크 주소(%s)일 수 없습니다.", netAddr))
		case parsedGW == bcastAddr:
			errs = append(errs, fmt.Sprintf("Gateway는 브로드캐스트 주소(%s)일 수 없습니다.", bcastAddr))
		}
	}

	// 5. Subnet 대역 중첩(Overlap) 충돌 검증 (기존 Docker 네트워크 + 시스템 라우팅 테이블)
	if hasSubnet {
		for _, net := range existing {
			if net.NetID == excludeNetID || net.Subnet == "" || net.Subnet == "-" {
				continue
			}
			other, err := netip.ParsePrefix(net.Subnet)
			if err != nil || !other.Addr().Is4() {
				continue
			}
			other = other.Masked()
			if parsedSubnet.Overlaps(other) {
				errs = append(errs, fmt.Sprintf("Subnet(%s)이 기존 Docker 네트워크 '%s'(%s)와 충돌합니다.", parsedSubnet, net.Name, other))
				break
			}
		}

		for _, route := range hostRoutes {
			if _, ok := selfDevs[route.Device]; ok {
				continue
			}
			if _, ok := selfSubnets[route.Prefix.String()]; ok {
				continue
			}
			if parsedSubnet.Overlaps(route.Prefix) {
				devLabel := route.Device
				if devLabel == "" {
					devLabel = "-"
				}
				errs = append(errs, fmt.Sprintf("Subnet(%s)이 시스템 라우팅 대역(%s, dev=%s)과 충돌합니다.", parsedSubnet, route.Prefix, devLabel))
				break
			}
		}
	}

	return errs
}

// BuildBridgeCreateArgs는 docker network create 실행에 사용할 인자 슬라이스를 생성합니다.
func BuildBridgeCreateArgs(form BridgeForm) []string {
	args := []string{
		"network",
		"create",
		"--driver",
		"bridge",
		"--subnet",
		strings.TrimSpace(form.Subnet),
		"--gateway",
		strings.TrimSpace(form.Gateway),
	}
	if dev := strings.TrimSpace(form.BridgeDev); dev != "" {
		args = append(args, "-o", "com.docker.network.bridge.name="+dev)
	}
	args = append(args, strings.TrimSpace(form.Name))
	return args
}

// PlanReconnectEndpoints는 브릿지 수정(재생성) 시 기존 연결 컨테이너들의 별칭과 호환 가능한 고정 IPv4 보존 계획을 산출합니다.
// 새 서브넷 범위에 속하고 네트워크/브로드캐스트/게이트웨이와 충돌하지 않는 고정 IPv4는 PreservedIPv4로 유지하며,
// 호환되지 않는 고정 IPv4는 DroppedIPv4에 기록해 자동 할당 전환을 안내합니다.
func PlanReconnectEndpoints(
	newSubnet netip.Prefix,
	newGateway netip.Addr,
	endpoints []BridgeReconnectEndpoint,
) []ReconnectPlan {
	masked := newSubnet.Masked()
	netAddr := masked.Addr()
	bcastAddr := ipv4BroadcastAddr(masked)

	plans := make([]ReconnectPlan, 0, len(endpoints))
	for _, ep := range endpoints {
		aliases := make([]string, len(ep.Aliases))
		copy(aliases, ep.Aliases)

		plan := ReconnectPlan{
			ContainerID: ep.ContainerID,
			Name:        ep.Name,
			Aliases:     aliases,
		}

		rawIP := strings.TrimSpace(ep.IPv4Address)
		if slashIdx := strings.IndexByte(rawIP, '/'); slashIdx >= 0 {
			rawIP = rawIP[:slashIdx]
		}
		if rawIP != "" && rawIP != "-" {
			if addr, err := netip.ParseAddr(rawIP); err == nil && addr.Is4() {
				if masked.Contains(addr) && addr != netAddr && addr != bcastAddr && addr != newGateway {
					plan.PreservedIPv4 = addr.String()
				} else {
					plan.DroppedIPv4 = addr.String()
				}
			}
		}
		plans = append(plans, plan)
	}
	return plans
}

func ipv4BroadcastAddr(prefix netip.Prefix) netip.Addr {
	addr4 := prefix.Masked().Addr().As4()
	ipNum := binary.BigEndian.Uint32(addr4[:])
	hostBits := uint(32 - prefix.Bits())
	var mask uint32
	if hostBits >= 32 {
		mask = ^uint32(0)
	} else {
		mask = (uint32(1) << hostBits) - 1
	}
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], ipNum|mask)
	return netip.AddrFrom4(out)
}
