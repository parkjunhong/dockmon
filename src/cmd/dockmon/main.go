// =======================================
// @author : parkjunhong77@gmail.com
// @title : dockmon CLI 진입점, 시그널 컨텍스트 관리 및 실행 모드 분기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

// Package main은 dockmon CLI 진입점, Long Option 전용 인자 파싱 및 실행 모드 분기를 제공합니다.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/app"
	"github.com/parkjunhong/dockmon/src/internal/clipboard"
	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/ssh-clip-bridge/src/clipbridge"
)

// FileVersion은 동일 실행 진입점에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.28.1"

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("exit status %d", e.code)
}

func (e *exitError) Unwrap() error {
	return e.err
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	return 1
}

type runtimeDeps struct {
	isTTY          func() bool
	isStderrTTY    func() bool
	detectDA2      func(timeout time.Duration) *bool
	collectOnce    func(ctx context.Context, opts docker.CollectorOptions) (docker.MonitorSnapshot, error)
	runBridge      func(ctx context.Context, opts clipboard.BridgeServerOptions) error
	setupSSHBridge func(ctx context.Context, opts clipboard.SetupOptions) error
	runTUI         func(ctx context.Context, cfgMgr *config.Manager, collectorOpts docker.CollectorOptions, intervalSec float64, bridgePort int, bridgeSock string, osc52Supported *bool) error
}

func defaultRuntimeDeps() runtimeDeps {
	return runtimeDeps{
		isTTY:          defaultIsTTY,
		isStderrTTY:    isStderrTTY,
		detectDA2:      clipbridge.DetectTerminalOSC52Support,
		runBridge:      clipboard.RunBridgeServer,
		setupSSHBridge: clipboard.SetupLocalSSHBridge,
		collectOnce: func(ctx context.Context, opts docker.CollectorOptions) (docker.MonitorSnapshot, error) {
			collector, err := docker.NewCollector(ctx, opts)
			if err != nil {
				return docker.MonitorSnapshot{}, err
			}
			return collector.CollectOnce(ctx), nil
		},
		runTUI: func(ctx context.Context, cfgMgr *config.Manager, collectorOpts docker.CollectorOptions, intervalSec float64, bridgePort int, bridgeSock string, osc52Supported *bool) error {
			// TUI 실행 중 OS SIGINT가 유입되어 dockmon이 즉시 종료되는 것을 방지하되,
			// signal.Ignore(SIG_IGN)는 execve 시 내부 터미널([5]) 자식 프로세스로 상속되어
			// tail -f 등 포그라운드 명령의 Ctrl+C 중단을 막으므로 signal.Notify 기반 핸들러를 사용합니다.
			tuiCtx, stopSignals := newTUISignalContext(ctx)
			defer stopSignals()

			collector, err := docker.NewCollector(tuiCtx, collectorOpts)
			if err != nil {
				return err
			}
			store := docker.NewDataStore(collector, intervalSec)
			application, err := app.NewApp(app.Options{
				Store:            store,
				ConfigManager:    cfgMgr,
				VersionTitle:     FormatVersionTitle(),
				ShortTitle:       fmt.Sprintf("%s %s", config.AppName, Version),
				OSC52Supported:   osc52Supported,
				BridgePort:       bridgePort,
				BridgeSocketPath: bridgeSock,
			})
			if err != nil {
				return err
			}
			return application.Run(tuiCtx)
		},
	}
}

// newTUISignalContext는 TUI 실행 중 OS SIGINT 유입으로 인한 dockmon 즉시 종료를 방지하면서도
// 자식 프로세스(내부 터미널 쉘 및 tail -f 등 포그라운드 명령)에 SIG_IGN이 상속되지 않도록
// signal.Notify 기반 핸들러를 등록하고 SIGTERM 전용 컨텍스트를 반환합니다.
func newTUISignalContext(parent context.Context) (context.Context, func()) {
	if parent.Err() != nil {
		return parent, func() {}
	}
	ignCh := make(chan os.Signal, 1)
	signal.Notify(ignCh, os.Interrupt)
	tuiCtx, stopTerm := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	return tuiCtx, func() {
		stopTerm()
		signal.Stop(ignCh)
	}
}

func defaultIsTTY() bool {
	inInfo, errIn := os.Stdin.Stat()
	outInfo, errOut := os.Stdout.Stat()
	if errIn != nil || errOut != nil {
		return false
	}
	return (inInfo.Mode()&os.ModeCharDevice) != 0 && (outInfo.Mode()&os.ModeCharDevice) != 0
}

func debugLog(w io.Writer, enabled bool, format string, args ...any) {
	if !enabled {
		return
	}
	fmt.Fprintf(w, "[DEBUG] "+format+"\n", args...)
}

func run(ctx context.Context, argv []string, stdout, stderr io.Writer, isTTY func() bool) error {
	deps := defaultRuntimeDeps()
	deps.isTTY = isTTY
	return runWithDeps(ctx, argv, stdout, stderr, deps)
}

func runWithDeps(ctx context.Context, argv []string, stdout, stderr io.Writer, deps runtimeDeps) error {
	if err := ctx.Err(); err != nil {
		return &exitError{code: 1, err: fmt.Errorf("실행이 취소되었습니다: %w", err)}
	}

	opts, err := ParseArgs(argv)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %s\n도움말을 보려면 '%s --help'를 실행하세요.\n", err.Error(), config.AppName)
		return &exitError{code: 1, err: err}
	}

	if opts.Help {
		WriteHelp(stdout)
		return nil
	}

	if opts.Version {
		fmt.Fprintln(stdout, FormatVersionTitle())
		return nil
	}

	cfgMgr := config.NewManager(opts.ConfigPath)
	if loadErr := cfgMgr.LastLoadError(); loadErr != nil {
		debugLog(stderr, opts.Verbose, "config load fallback to defaults: %v", loadErr)
	}
	if opts.MouseScrollLines != nil {
		cfgMgr.UpdateGeneral(func(g *config.GeneralConfig) {
			g.MouseScrollLines = *opts.MouseScrollLines
		})
	}
	gen := cfgMgr.General()

	effBridgePort := gen.ClipboardBridgePort
	if opts.BridgePort != nil {
		effBridgePort = *opts.BridgePort
	}
	effInterval := gen.RefreshIntervalSec
	if opts.Interval != nil {
		effInterval = *opts.Interval
	}
	effShowAllContainers := gen.ShowAllContainers
	if opts.RunningOnly {
		effShowAllContainers = false
	}
	effShowAllImages := gen.ShowAllImages
	if opts.NoDanglingImages {
		effShowAllImages = false
	}

	debugLog(
		stderr,
		opts.Verbose,
		"config=%s interval=%.1fs scroll=%d show_all_containers=%t show_all_images=%t theme=%s bridge_port=%d",
		cfgMgr.ConfigPath(),
		effInterval,
		gen.MouseScrollLines,
		effShowAllContainers,
		effShowAllImages,
		gen.Theme,
		effBridgePort,
	)

	sockPath := config.ExpandPath(opts.BridgeSocket)
	if sockPath == "" {
		sockPath = config.ResolveClipboardBridgeSocketPath()
	}

	if opts.ClipboardBridge {
		debugLog(stderr, opts.Verbose, "clipboard-bridge target port=%d socket=%s", effBridgePort, sockPath)
		if deps.runBridge == nil {
			return &exitError{code: 1, err: errors.New("클립보드 브릿지 실행기가 초기화되지 않았습니다")}
		}
		if err := deps.runBridge(ctx, clipboard.BridgeServerOptions{
			TCPPort:    effBridgePort,
			SocketPath: sockPath,
			LogWriter:  stderr,
		}); err != nil {
			fmt.Fprintf(stderr, "[ERROR] 클립보드 브릿지 실행 실패: %v\n", err)
			return &exitError{code: 1, err: err}
		}
		return nil
	}

	if opts.SetupSSHBridge {
		debugLog(stderr, opts.Verbose, "setup-ssh-bridge target port=%d", effBridgePort)
		if deps.setupSSHBridge == nil {
			return &exitError{code: 1, err: errors.New("SSH 브릿지 설정기가 초기화되지 않았습니다")}
		}
		if err := deps.setupSSHBridge(ctx, clipboard.SetupOptions{
			Port:          effBridgePort,
			EnableSystemd: true,
			Stdout:        stdout,
			Stderr:        stderr,
		}); err != nil {
			fmt.Fprintf(stderr, "[ERROR] SSH 클립보드 브릿지 설정 실패: %v\n", err)
			return &exitError{code: 1, err: err}
		}
		return nil
	}

	registry := docker.NewContainerRegistry(config.ResolveRegistryPath(opts.ConfigPath), 60*time.Second)
	collectorOpts := docker.CollectorOptions{
		ShowAllContainers: effShowAllContainers,
		ShowAllImages:     effShowAllImages,
		Verbose:           opts.Verbose,
		Registry:          registry,
	}

	if opts.Once {
		debugLog(stderr, opts.Verbose, "once mode format=%s", opts.Format)
		spinnerEnabled := !opts.Verbose && deps.isStderrTTY != nil && deps.isStderrTTY()
		spinner := StartStepSpinner(ctx, stderr, spinnerEnabled, "Docker 리소스 및 브릿지 상태 수집")

		snap, collectErr := deps.collectOnce(ctx, collectorOpts)
		if collectErr != nil {
			spinner.Stop("실패", false)
			spinner.Clear()
			fmt.Fprintf(stderr, "[ERROR] Docker 수집기 초기화 실패: %v\n", collectErr)
			return &exitError{code: 1, err: collectErr}
		}

		if snap.DockerOK {
			spinner.Stop("완료", true)
		} else {
			spinner.Stop("실패", false)
		}
		spinner.Clear()

		code := RenderOnceOutput(stdout, stderr, snap, cfgMgr, opts.Format, FormatVersionTitle(), FileVersion)
		if code != 0 {
			return &exitError{code: code, err: errors.New(snap.Error)}
		}
		return nil
	}

	if deps.isTTY == nil || !deps.isTTY() {
		fmt.Fprintln(stderr, "[ERROR] 대화형 터미널(TTY)이 아닙니다. 비대화형 환경에서는 '--once' 옵션을 사용하세요.")
		return &exitError{code: 1, err: ErrNotTTY}
	}

	if deps.runTUI == nil {
		return &exitError{code: 1, err: errors.New("TUI 실행기가 초기화되지 않았습니다")}
	}
	var osc52Supported *bool
	if deps.detectDA2 != nil {
		osc52Supported = deps.detectDA2(clipbridge.DefaultDA2Timeout)
		debugLog(stderr, opts.Verbose, "DA2 osc52_supported=%v", osc52Supported)
	}
	if err := deps.runTUI(ctx, cfgMgr, collectorOpts, effInterval, effBridgePort, sockPath, osc52Supported); err != nil {
		fmt.Fprintf(stderr, "[ERROR] TUI 실행 중 오류가 발생했습니다: %v\n", err)
		return &exitError{code: 1, err: err}
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := runWithDeps(ctx, os.Args[1:], os.Stdout, os.Stderr, defaultRuntimeDeps())
	stop()
	os.Exit(exitCode(err))
}
