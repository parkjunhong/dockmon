// =======================================
// @author : parkjunhong77@gmail.com
// @title : 테이블 컬럼 자연 정렬(크기·IPv4·트래픽·문자열) 유틸리티
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"encoding/binary"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

// ParseSizeToBytes는 '241MB', '1.5GiB', '512kB' 등의 용량 문자열을 바이트 단위 float64로 변환합니다.
func ParseSizeToBytes(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return 0
	}
	// '12MB (virtual 240MB)' 형태는 선두 토큰만 추출
	if spaceIdx := strings.IndexByte(s, ' '); spaceIdx > 0 {
		s = s[:spaceIdx]
	}
	idx := 0
	for idx < len(s) && ((s[idx] >= '0' && s[idx] <= '9') || s[idx] == '.') {
		idx++
	}
	if idx == 0 {
		return 0
	}
	val, err := strconv.ParseFloat(s[:idx], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToUpper(strings.TrimSpace(s[idx:]))
	switch unit {
	case "", "B":
		return val
	case "KB", "K", "KIB":
		return val * 1024
	case "MB", "M", "MIB":
		return val * 1024 * 1024
	case "GB", "G", "GIB":
		return val * 1024 * 1024 * 1024
	case "TB", "T", "TIB":
		return val * 1024 * 1024 * 1024 * 1024
	default:
		return val
	}
}

// ParseIPv4SortKey는 IPv4 또는 CIDR 문자열을 오름차순 숫자 비교용 uint32 키로 변환합니다.
func ParseIPv4SortKey(raw string) uint32 {
	s := strings.TrimSpace(raw)
	if slashIdx := strings.IndexByte(s, '/'); slashIdx >= 0 {
		s = s[:slashIdx]
	}
	addr, err := netip.ParseAddr(s)
	if err != nil || !addr.Is4() {
		return ^uint32(0)
	}
	b := addr.As4()
	return binary.BigEndian.Uint32(b[:])
}

// SortContainers는 지정된 컬럼 키와 방향(asc)에 따라 ContainerRecord 복사본을 정렬합니다.
func SortContainers(items []docker.ContainerRecord, sortKey string, asc bool) []docker.ContainerRecord {
	out := make([]docker.ContainerRecord, len(items))
	copy(out, items)
	if sortKey == "" || len(out) <= 1 {
		return out
	}

	sort.SliceStable(out, func(i, j int) bool {
		if sortKey == "SIZE" {
			si := ParseSizeToBytes(out[i].Size)
			sj := ParseSizeToBytes(out[j].Size)
			if si != sj {
				if asc {
					return si < sj
				}
				return si > sj
			}
		}
		vi := strings.ToLower(out[i].GetField(sortKey))
		vj := strings.ToLower(out[j].GetField(sortKey))
		if asc {
			return vi < vj
		}
		return vi > vj
	})
	return out
}

// SortImages는 지정된 컬럼 키와 방향(asc)에 따라 ImageRecord 복사본을 자연 정렬합니다.
// REPOSITORY 정렬 시 <none> 댕글링 이미지는 항상 목록 하단에 배치합니다.
func SortImages(items []docker.ImageRecord, sortKey string, asc bool) []docker.ImageRecord {
	out := make([]docker.ImageRecord, len(items))
	copy(out, items)
	if sortKey == "" || len(out) <= 1 {
		return out
	}

	if sortKey == "REPOSITORY" {
		var normal, dangling []docker.ImageRecord
		for _, img := range out {
			if img.Repository == "" || img.Repository == "<none>" {
				dangling = append(dangling, img)
			} else {
				normal = append(normal, img)
			}
		}
		sort.SliceStable(normal, func(i, j int) bool {
			ri := strings.ToLower(normal[i].Repository)
			rj := strings.ToLower(normal[j].Repository)
			if ri != rj {
				if asc {
					return ri < rj
				}
				return ri > rj
			}
			ti := strings.ToLower(normal[i].Tag)
			tj := strings.ToLower(normal[j].Tag)
			if ti != tj {
				return ti < tj
			}
			return normal[i].IDShort < normal[j].IDShort
		})
		sort.SliceStable(dangling, func(i, j int) bool {
			ti := strings.ToLower(dangling[i].Tag)
			tj := strings.ToLower(dangling[j].Tag)
			if ti != tj {
				return ti < tj
			}
			return dangling[i].IDShort < dangling[j].IDShort
		})
		return append(normal, dangling...)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if sortKey == "DISK_USAGE" || sortKey == "SIZE" {
			si := ParseSizeToBytes(out[i].GetField("DISK_USAGE"))
			sj := ParseSizeToBytes(out[j].GetField("DISK_USAGE"))
			if si != sj {
				if asc {
					return si < sj
				}
				return si > sj
			}
		}
		vi := strings.ToLower(out[i].GetField(sortKey))
		vj := strings.ToLower(out[j].GetField(sortKey))
		if asc {
			return vi < vj
		}
		return vi > vj
	})
	return out
}

// SortBridges는 지정된 컬럼 키와 방향(asc)에 따라 BridgeNetworkRecord 복사본을 자연 정렬합니다.
func SortBridges(items []network.BridgeNetworkRecord, sortKey string, asc bool) []network.BridgeNetworkRecord {
	out := make([]network.BridgeNetworkRecord, len(items))
	copy(out, items)
	if sortKey == "" || len(out) <= 1 {
		return out
	}

	sort.SliceStable(out, func(i, j int) bool {
		switch sortKey {
		case "IPV4", "SUBNET":
			ki := ParseIPv4SortKey(out[i].GetField(sortKey))
			kj := ParseIPv4SortKey(out[j].GetField(sortKey))
			if ki != kj {
				if asc {
					return ki < kj
				}
				return ki > kj
			}
		case "RX_TX":
			ri := out[i].RxBPS + out[i].TxBPS
			rj := out[j].RxBPS + out[j].TxBPS
			if ri != rj {
				if asc {
					return ri < rj
				}
				return ri > rj
			}
		case "TOTAL_TRAFFIC":
			ti := out[i].RxTotal + out[i].TxTotal
			tj := out[j].RxTotal + out[j].TxTotal
			if ti != tj {
				if asc {
					return ti < tj
				}
				return ti > tj
			}
		case "CONTAINERS":
			ci := len(out[i].Containers)
			cj := len(out[j].Containers)
			if ci != cj {
				if asc {
					return ci < cj
				}
				return ci > cj
			}
		}
		vi := strings.ToLower(out[i].GetField(sortKey))
		vj := strings.ToLower(out[j].GetField(sortKey))
		if asc {
			return vi < vj
		}
		return vi > vj
	})
	return out
}
