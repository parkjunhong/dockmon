// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 브릿지 네트워크 데이터 모델 및 표시 포맷터
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package network는 Docker 브릿지 네트워크 모델, /proc/net/dev 실시간 RX/TX 트래픽 계측,
// 브릿지 생성·수정 입력 검증(CIDR·Gateway·라우팅 중첩) 및 재연결 계획 로직을 제공합니다.
package network

import (
	"fmt"
	"strconv"
	"strings"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.15.1"

// BridgeContainerEndpoint는 브릿지 네트워크에 연결된 개별 컨테이너의 네트워크 엔드포인트 정보입니다.
// JSON 직렬화 키는 Python v1.1.0(--once --format json)과 1:1 호환됩니다.
type BridgeContainerEndpoint struct {
	ContainerID string `json:"container_id"`
	Name        string `json:"name"`
	IPv4Address string `json:"ipv4_address"`
	IPv6Address string `json:"ipv6_address"`
	MACAddress  string `json:"mac_address"`
}

// BridgeNetworkRecord는 Docker 브릿지 네트워크의 메타데이터, 실시간 전송 속도 및 연결 컨테이너 목록을 담습니다.
// JSON 직렬화 키는 Python v1.1.0(--once --format json)과 1:1 호환됩니다.
type BridgeNetworkRecord struct {
	NetID      string                    `json:"net_id"`
	IDShort    string                    `json:"id_short"`
	Name       string                    `json:"name"`
	Driver     string                    `json:"driver"`
	Scope      string                    `json:"scope"`
	Subnet     string                    `json:"subnet"`
	Gateway    string                    `json:"gateway"`
	BridgeDev  string                    `json:"bridge_dev"`
	Internal   bool                      `json:"internal"`
	RxBPS      float64                   `json:"rx_bps"`
	TxBPS      float64                   `json:"tx_bps"`
	RxTotal    uint64                    `json:"rx_total"`
	TxTotal    uint64                    `json:"tx_total"`
	Containers []BridgeContainerEndpoint `json:"containers"`
}

// GetField는 테이블 컬럼 키(INTERFACE, IPV4, RX_TX 등)에 대응하는 표시 문자열을 반환합니다.
func (b BridgeNetworkRecord) GetField(key string) string {
	iface := b.Name
	if b.Name == "bridge" && b.BridgeDev != "" {
		iface = fmt.Sprintf("%s (%s)", b.Name, b.BridgeDev)
	}
	ipv4 := b.Gateway
	if ipv4 == "" || ipv4 == "-" {
		ipv4 = b.Subnet
	}

	switch key {
	case "INTERFACE":
		return iface
	case "IPV4":
		return ipv4
	case "RX_TX":
		return fmt.Sprintf("↓ %s  ↑ %s", FormatRate(b.RxBPS), FormatRate(b.TxBPS))
	case "SUBNET":
		return b.Subnet
	case "BRIDGE_DEV":
		return b.BridgeDev
	case "CONTAINERS":
		return strconv.Itoa(len(b.Containers))
	case "ID":
		return b.IDShort
	case "DRIVER":
		return b.Driver
	case "SCOPE":
		return b.Scope
	case "TOTAL_TRAFFIC":
		return fmt.Sprintf("↓ %s  ↑ %s", FormatRate(float64(b.RxTotal)), FormatRate(float64(b.TxTotal)))
	default:
		return ""
	}
}

// FormatRate는 바이트 단위의 수치를 사람이 읽기 쉬운 B/KB/MB/GB/TB 문자열로 변환합니다.
func FormatRate(bytes float64) string {
	if bytes < 0 {
		bytes = 0
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	val := bytes
	for i, unit := range units {
		if val < 1024.0 || i == len(units)-1 {
			if i == 0 {
				return fmt.Sprintf("%.0f%s", val, unit)
			}
			return fmt.Sprintf("%.1f%s", val, unit)
		}
		val /= 1024.0
	}
	return fmt.Sprintf("%.1fTB", val)
}

// ResolveBridgeDeviceName은 Docker 네트워크 이름, ID, Options 맵에서 커널 브릿지 인터페이스명을 도출합니다.
func ResolveBridgeDeviceName(netName, netID string, options map[string]string) string {
	if options != nil {
		if custom := strings.TrimSpace(options["com.docker.network.bridge.name"]); custom != "" {
			return custom
		}
	}
	if netName == "bridge" {
		return "docker0"
	}
	shortID := netID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	return "br-" + shortID
}
