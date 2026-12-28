// =======================================
// @author : parkjunhong77@gmail.com
// @title : DOCKMON1 Write-Only 루프백 TCP·Unix 소켓 클립보드 브릿지 데몬 서버
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

// Package clipboard는 dockmon CLI(--clipboard-bridge, --setup-ssh-bridge) 하위 호환을 위한
// Write-Only 클립보드 브릿지 데몬 어댑터 및 로컬 SSH 브릿지 설정기를 제공합니다.
// 프로토콜 코덱, 클라이언트, 로컬 OS CLI/X11(CLIPBOARD+PRIMARY), OSC 52, DA2 판별 및 통합 복사 로직은
// github.com/parkjunhong/ssh-clip-bridge/src/clipbridge 모듈을 직접 사용합니다.
package clipboard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.28.1"

// BridgeServerOptions는 Write-Only 클립보드 브릿지 데몬 실행 옵션입니다.
type BridgeServerOptions struct {
	TCPPort    int                                          // 0이면 TCP 비활성, 양수면 127.0.0.1:<port> 바인딩
	TCPAddr    string                                       // 테스트용 루프백 주소 지정(예: "127.0.0.1:0"); 비어 있으면 TCPPort 사용
	SocketPath string                                       // 비어 있으면 Unix 소켓 비활성
	Handler    func(ctx context.Context, text string) error // nil이면 기본 LocalWriter(CLI+xgb+systemd 갱신) 사용
	LogWriter  io.Writer
	OnReady    func(tcpAddr, sockPath string)
}

// RunBridgeServer는 루프백 TCP(127.0.0.1) 및 0600 Unix 소켓에서 Write-Only DOCKMON1 프로토콜
// 요청을 수신하여 로컬 클립보드에 기록하며, ctx 취소 시 모든 리소스를 안전하게 정리합니다.
func RunBridgeServer(ctx context.Context, opts BridgeServerOptions) error {
	logOut := opts.LogWriter
	if logOut == nil {
		logOut = io.Discard
	}

	var local *clipbridge.LocalWriter
	handler := opts.Handler
	if handler == nil {
		clipbridge.RefreshGUIEnvFromSystemd(ctx)
		local = clipbridge.NewLocalWriter(true, true)
		defer local.Close()
		handler = func(hctx context.Context, text string) error {
			_, err := local.Write(hctx, text)
			return err
		}
	}

	var listeners []net.Listener
	boundTCP := ""
	boundSock := ""

	cleanup := func() {
		for _, ln := range listeners {
			if closeErr := ln.Close(); closeErr != nil {
				continue
			}
		}
		if boundSock != "" {
			if rmErr := os.Remove(boundSock); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				fmt.Fprintf(logOut, "[WARN] 소켓 파일 정리 실패(%s): %v\n", boundSock, rmErr)
			}
		}
	}

	// 1) TCP 루프백 바인딩 (0.0.0.0 바인딩 절대 금지)
	tcpTarget := strings.TrimSpace(opts.TCPAddr)
	if tcpTarget == "" && opts.TCPPort > 0 {
		tcpTarget = fmt.Sprintf("127.0.0.1:%d", opts.TCPPort)
	}
	if tcpTarget != "" {
		host, _, splitErr := net.SplitHostPort(tcpTarget)
		if splitErr != nil || (host != "127.0.0.1" && host != "::1" && host != "localhost") {
			return fmt.Errorf("보안상 루프백 주소(127.0.0.1)에만 바인딩할 수 있습니다: %s", tcpTarget)
		}
		ln, err := net.Listen("tcp", tcpTarget)
		if err != nil {
			cleanup()
			return fmt.Errorf("클립보드 브릿지 TCP 바인딩 실패(%s): %w", tcpTarget, err)
		}
		listeners = append(listeners, ln)
		boundTCP = ln.Addr().String()
	}

	// 2) Unix 도메인 소켓 바인딩 (디렉토리 0700, 소켓 0600)
	sockPath := strings.TrimSpace(opts.SocketPath)
	if sockPath != "" {
		parent := filepath.Dir(sockPath)
		if err := os.MkdirAll(parent, 0o700); err != nil {
			cleanup()
			return fmt.Errorf("소켓 디렉토리 생성 실패(%s): %w", parent, err)
		}
		if chmodErr := os.Chmod(parent, 0o700); chmodErr != nil {
			fmt.Fprintf(logOut, "[WARN] 소켓 디렉토리 권한(0700) 설정 실패: %v\n", chmodErr)
		}
		if rmErr := os.Remove(sockPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			cleanup()
			return fmt.Errorf("기존 소켓 파일 제거 실패(%s): %w", sockPath, rmErr)
		}
		ln, err := net.Listen("unix", sockPath)
		if err != nil {
			cleanup()
			return fmt.Errorf("클립보드 브릿지 Unix 소켓 바인딩 실패(%s): %w", sockPath, err)
		}
		if err := os.Chmod(sockPath, 0o600); err != nil {
			if closeErr := ln.Close(); closeErr != nil {
				// 정리 시도
			}
			cleanup()
			return fmt.Errorf("Unix 소켓 권한(0600) 설정 실패: %w", err)
		}
		listeners = append(listeners, ln)
		boundSock = sockPath
	}

	if len(listeners) == 0 {
		return errors.New("클립보드 브릿지에 활성화된 TCP 포트 또는 Unix 소켓이 없습니다")
	}

	fmt.Fprintf(logOut, "dockmon clipboard bridge listening (tcp=%s, unix=%s)\n", boundTCP, boundSock)
	if opts.OnReady != nil {
		opts.OnReady(boundTCP, boundSock)
	}

	var wg sync.WaitGroup
	stopOnce := sync.Once{}
	stopListeners := func() {
		stopOnce.Do(func() {
			for _, ln := range listeners {
				if closeErr := ln.Close(); closeErr != nil {
					continue
				}
			}
		})
	}

	// 컨텍스트 취소 감시 -> 리스너 즉시 닫아 Accept 깨우기
	doneCtx := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			stopListeners()
		case <-doneCtx:
		}
	}()

	for _, ln := range listeners {
		ln := ln
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				conn, err := ln.Accept()
				if err != nil {
					if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
						return
					}
					continue
				}
				wg.Add(1)
				go func(c net.Conn) {
					defer wg.Done()
					handleBridgeConn(ctx, c, handler)
				}(conn)
			}
		}()
	}

	<-ctx.Done()
	close(doneCtx)
	stopListeners()
	wg.Wait()

	if boundSock != "" {
		if rmErr := os.Remove(boundSock); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			fmt.Fprintf(logOut, "[WARN] 종료 시 소켓 파일 제거 실패(%s): %v\n", boundSock, rmErr)
		}
	}
	return nil
}

func handleBridgeConn(ctx context.Context, conn net.Conn, handler func(context.Context, string) error) {
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			return
		}
	}()

	if err := conn.SetDeadline(time.Now().Add(clipbridge.ServerClientTimeout)); err != nil {
		return
	}

	text, err := clipbridge.ReadFrame(conn)
	if err != nil {
		writeBridgeResp(conn, clipbridge.ResponseErr)
		return
	}

	hctx, cancel := context.WithTimeout(ctx, clipbridge.ServerClientTimeout)
	defer cancel()
	if err := handler(hctx, text); err != nil {
		writeBridgeResp(conn, clipbridge.ResponseErr)
		return
	}
	writeBridgeResp(conn, clipbridge.ResponseOK)
}

func writeBridgeResp(conn net.Conn, resp string) {
	if _, err := io.WriteString(conn, resp); err != nil {
		return
	}
}
