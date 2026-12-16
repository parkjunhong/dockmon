// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 리소스 데이터 모델, 스냅샷 및 표시 포맷터
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

// Package docker는 Rootful/Rootless Docker 환경 감지, Unix 소켓 기반 경량 Docker Engine API 클라이언트,
// systemd/compose 실행 방식 역추적, 영속 컨테이너 레지스트리 및 events 기반 실시간 백그라운드 스토어를 제공합니다.
package docker

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/network"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.15.2"

// Docker 데몬 연결 및 API 호출 중 반환되는 센티넬 오류입니다.
var (
	// ErrDockerUnavailable은 Docker 소켓이 없거나 데몬에 연결할 수 없을 때 반환됩니다.
	ErrDockerUnavailable = errors.New("Docker 데몬에 연결할 수 없습니다")
	// ErrPermissionDenied는 Docker 소켓 접근 권한이 부족할 때 반환됩니다.
	ErrPermissionDenied = errors.New("Docker 소켓 접근 권한이 부족합니다")
	// ErrAPIError는 Docker Engine API가 비정상 HTTP 상태 코드를 반환했을 때 반환됩니다.
	ErrAPIError = errors.New("Docker Engine API 오류")
)

// LaunchInfo는 컨테이너의 기동 주체(systemd / compose / docker) 메타데이터를 담습니다.
type LaunchInfo struct {
	Mode           string   `json:"mode"`
	ComposeProject string   `json:"compose_project"`
	ComposeService string   `json:"compose_service"`
	ComposeWorkdir string   `json:"compose_workdir"`
	ComposeFiles   []string `json:"compose_files"`
	SystemdUnit    string   `json:"systemd_unit"`
	SystemdScope   string   `json:"systemd_scope"`
}

// Summary는 UI 상세 패널 및 상태 안내에 사용할 간결한 실행 방식 요약 문자열을 반환합니다.
func (l LaunchInfo) Summary() string {
	if l.Mode == "systemd" && l.SystemdUnit != "" {
		sc := "system"
		if l.SystemdScope == "user" {
			sc = "user"
		}
		return fmt.Sprintf("systemd (%s, %s)", l.SystemdUnit, sc)
	}
	if l.Mode == "compose" {
		proj := l.ComposeProject
		if proj == "" {
			proj = "-"
		}
		svc := l.ComposeService
		if svc == "" {
			svc = "-"
		}
		return fmt.Sprintf("compose (%s/%s)", proj, svc)
	}
	return "docker"
}

// ContainerRecord는 단일 컨테이너(또는 영속 레지스트리의 virtual down 항목)의 관제 모델입니다.
// JSON 키는 Python v1.1.0(--once --format json)과 1:1 호환됩니다.
type ContainerRecord struct {
	IDShort       string     `json:"id_short"`
	IDFull        string     `json:"id_full"`
	Names         string     `json:"names"`
	Image         string     `json:"image"`
	Command       string     `json:"command"`
	Created       string     `json:"created"`
	Status        string     `json:"status"`
	State         string     `json:"state"`
	Ports         string     `json:"ports"`
	Networks      string     `json:"networks"`
	Mounts        string     `json:"mounts"`
	Size          string     `json:"size"`
	Labels        string     `json:"labels"`
	Launch        LaunchInfo `json:"launch"`
	IsVirtualDown bool       `json:"is_virtual_down"`
	RegistryKey   string     `json:"registry_key"`
}

// IsRunning은 컨테이너가 현재 활성 실행 상태(running, restarting, paused)인지 반환합니다.
func (c ContainerRecord) IsRunning() bool {
	if c.IsVirtualDown {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(c.State))
	if st != "" {
		return st == "running" || st == "restarting" || st == "paused"
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.Status)), "up")
}

// GetField는 컨테이너 테이블 컬럼 키(NAMES, STATUS, IMAGE 등)에 해당하는 표시 문자열을 반환합니다.
func (c ContainerRecord) GetField(key string) string {
	switch key {
	case "ID":
		return c.IDShort
	case "NAMES":
		return c.Names
	case "IMAGE":
		return StripImageDigest(c.Image)
	case "COMMAND":
		return c.Command
	case "CREATED":
		return c.Created
	case "STATUS":
		return c.Status
	case "PORTS":
		return c.Ports
	case "NETWORKS":
		return c.Networks
	case "MOUNTS":
		return c.Mounts
	case "SIZE":
		return c.Size
	case "LAUNCH":
		if c.Launch.Mode == "" {
			return "docker"
		}
		return c.Launch.Mode
	default:
		return ""
	}
}

// ImageRecord는 로컬 Docker 이미지의 메타데이터와 사용 여부('U')를 담습니다.
// JSON 키는 Python v1.1.0(--once --format json)과 1:1 호환됩니다.
type ImageRecord struct {
	IDShort    string `json:"id_short"`
	IDFull     string `json:"id_full"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Created    string `json:"created"`
	Size       string `json:"size"`
	DiskUsage  string `json:"disk_usage"`
	Extra      string `json:"extra"`
	Digest     string `json:"digest"`
	Containers string `json:"containers"`
}

// GetField는 이미지 테이블 컬럼 키(REPOSITORY, TAG, DISK_USAGE 등)에 해당하는 표시 문자열을 반환합니다.
func (i ImageRecord) GetField(key string) string {
	du := i.DiskUsage
	if du == "" {
		du = i.Size
	}
	switch key {
	case "REPOSITORY":
		return i.Repository
	case "TAG":
		return i.Tag
	case "ID":
		return i.IDShort
	case "CREATED":
		return i.Created
	case "DISK_USAGE", "SIZE":
		return du
	case "EXTRA":
		return i.Extra
	default:
		return ""
	}
}

// MonitorSnapshot은 특정 시점에 수집된 Docker 전체 상태의 불변 스냅샷입니다.
type MonitorSnapshot struct {
	Timestamp      string                        `json:"timestamp"`
	IsRootless     bool                          `json:"is_rootless"`
	ModeLabel      string                        `json:"mode"`
	RootlesskitPID *int                          `json:"rootlesskit_pid"`
	Containers     []ContainerRecord             `json:"containers"`
	Images         []ImageRecord                 `json:"images"`
	Networks       []network.BridgeNetworkRecord `json:"networks"`
	Error          string                        `json:"error"`
	DockerOK       bool                          `json:"docker_ok"`
}

// Event는 Docker Engine /events 스트림에서 수신한 실시간 상태 변경 이벤트입니다.
type Event struct {
	Type     string `json:"Type"`
	Action   string `json:"Action"`
	Time     int64  `json:"time"`
	TimeNano int64  `json:"timeNano"`
	Actor    struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
}

// StripImageDigest는 이미지 참조 문자열에서 '@sha256:...' 다이제스트 접미사를 제거합니다.
func StripImageDigest(imageRef string) string {
	if idx := strings.Index(imageRef, "@sha256:"); idx > 0 {
		return imageRef[:idx]
	}
	return imageRef
}

// FormatHumanBytes는 바이트 크기를 Docker CLI 스타일의 읽기 쉬운 단위(B/kB/MB/GB/TB)로 변환합니다.
func FormatHumanBytes(n int64) string {
	if n < 0 {
		return "0B"
	}
	units := []string{"B", "kB", "MB", "GB", "TB"}
	val := float64(n)
	for i, unit := range units {
		if val < 1000.0 || i == len(units)-1 {
			if i == 0 {
				return fmt.Sprintf("%.0f%s", val, unit)
			}
			if val >= 100 {
				return fmt.Sprintf("%.0f%s", val, unit)
			}
			return fmt.Sprintf("%.1f%s", val, unit)
		}
		val /= 1000.0
	}
	return fmt.Sprintf("%.1fTB", val)
}

// FormatHumanDuration은 unixSec 시점으로부터 now까지의 경과 시간을 '3 days ago' 형태로 변환합니다.
func FormatHumanDuration(unixSec int64, now time.Time) string {
	if unixSec <= 0 {
		return "-"
	}
	d := now.Sub(time.Unix(unixSec, 0))
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d seconds ago", int(d.Seconds()))
	case d < 2*time.Minute:
		return "About a minute ago"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 2*time.Hour:
		return "About an hour ago"
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d weeks ago", int(d.Hours()/(24*7)))
	case d < 2*365*24*time.Hour:
		return fmt.Sprintf("%d months ago", int(d.Hours()/(24*30)))
	default:
		return fmt.Sprintf("%d years ago", int(d.Hours()/(24*365)))
	}
}

// FormatDockerLabels는 라벨 맵을 결정론적 정렬 순의 'k1=v1,k2=v2' 문자열로 직렬화합니다.
func FormatDockerLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, labels[k]))
	}
	return strings.Join(parts, ",")
}
