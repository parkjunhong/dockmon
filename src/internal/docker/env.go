// =======================================
// @author : parkjunhong77@gmail.com
// @title : Rootful 및 Rootless Docker 소켓·실행 환경 자동 감지기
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
	"os"
	"path/filepath"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/network"
)

const defaultUnixSocket = "/var/run/docker.sock"

// EnvInfo는 감지된 Docker 데몬 연결 주소, Rootful/Rootless 모드 및 서버 버전 정보를 담습니다.
type EnvInfo struct {
	Host           string
	SocketPath     string
	IsRootless     bool
	RootlesskitPID int
	ModeLabel      string
	ServerVersion  string
	Available      bool
}

// ResolveDockerHost는 DOCKER_HOST, /var/run/docker.sock 및 $XDG_RUNTIME_DIR/docker.sock을 점검해
// 연결할 Docker 호스트 URI, Unix 소켓 경로(해당 시), Rootless 추정 여부를 반환합니다.
func ResolveDockerHost() (host string, unixSocket string, isRootlessHint bool) {
	uidPrefix := fmt.Sprintf("/run/user/%d/", os.Getuid())

	if envHost := strings.TrimSpace(os.Getenv("DOCKER_HOST")); envHost != "" {
		if strings.Contains(envHost, uidPrefix) {
			isRootlessHint = true
		}
		if strings.HasPrefix(envHost, "unix://") {
			return envHost, strings.TrimPrefix(envHost, "unix://"), isRootlessHint
		}
		return envHost, "", isRootlessHint
	}

	if _, err := os.Stat(defaultUnixSocket); err == nil {
		return "unix://" + defaultUnixSocket, defaultUnixSocket, false
	}

	if xdgRuntime := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdgRuntime != "" {
		rlSock := filepath.Join(xdgRuntime, "docker.sock")
		if _, err := os.Stat(rlSock); err == nil {
			return "unix://" + rlSock, rlSock, true
		}
	}

	userSock := filepath.Join(uidPrefix, "docker.sock")
	if _, err := os.Stat(userSock); err == nil {
		return "unix://" + userSock, userSock, true
	}

	return "unix://" + defaultUnixSocket, defaultUnixSocket, false
}

// ResolveDockerHostURI는 자동 감지된 Docker 데몬 호스트 URI 문자열만 반환합니다.
func ResolveDockerHostURI() string {
	host, _, _ := ResolveDockerHost()
	return host
}

// EnvDetector는 Docker Engine API /info 응답과 소켓 경로를 결합해 Rootful/Rootless 환경을 판별합니다.
type EnvDetector struct {
	host           string
	socketPath     string
	isRootlessHint bool
}

// NewEnvDetector는 지정된 host(비어 있으면 자동 감지)용 EnvDetector를 생성합니다.
func NewEnvDetector(host string) *EnvDetector {
	resolvedHost := strings.TrimSpace(host)
	var sockPath string
	var rlHint bool
	if resolvedHost == "" {
		resolvedHost, sockPath, rlHint = ResolveDockerHost()
	} else {
		uidPrefix := fmt.Sprintf("/run/user/%d/", os.Getuid())
		rlHint = strings.Contains(resolvedHost, uidPrefix)
		if strings.HasPrefix(resolvedHost, "unix://") {
			sockPath = strings.TrimPrefix(resolvedHost, "unix://")
		}
	}
	return &EnvDetector{
		host:           resolvedHost,
		socketPath:     sockPath,
		isRootlessHint: rlHint,
	}
}

// Host는 감지된 Docker 호스트 URI(예: unix:///var/run/docker.sock)를 반환합니다.
func (d *EnvDetector) Host() string {
	return d.host
}

// Detect는 client.Info(ctx) 응답을 바탕으로 최신 EnvInfo를 반환합니다.
func (d *EnvDetector) Detect(ctx context.Context, client *Client) EnvInfo {
	info := EnvInfo{
		Host:       d.host,
		SocketPath: d.socketPath,
		IsRootless: d.isRootlessHint,
		ModeLabel:  "Rootful",
	}

	if client != nil {
		daemonInfo, err := client.Info(ctx)
		if err == nil {
			info.Available = true
			info.ServerVersion = daemonInfo.ServerVersion
			for _, opt := range daemonInfo.SecurityOptions {
				if strings.Contains(strings.ToLower(opt), "rootless") {
					info.IsRootless = true
					break
				}
			}
		}
	}

	if info.IsRootless {
		info.ModeLabel = "Rootless"
		info.RootlesskitPID = network.FindRootlesskitPID()
	} else {
		info.ModeLabel = "Rootful"
		info.RootlesskitPID = 0
	}

	return info
}
