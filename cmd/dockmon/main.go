package main

import (
	"fmt"
	"io"
	"os"

	"github.com/parkjunhong/dockmon/internal/config"
)

const exitNotImplemented = 2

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

func run(argv []string, stdout, stderr io.Writer, isTTY func() bool) int {
	opts, err := ParseArgs(argv)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %s\n도움말을 보려면 '%s --help'를 실행하세요.\n", err.Error(), config.AppName)
		return 1
	}

	if opts.Help {
		WriteHelp(stdout)
		return 0
	}

	if opts.Version {
		fmt.Fprintln(stdout, FormatVersionTitle())
		return 0
	}

	cfgMgr := config.NewManager(opts.ConfigPath)
	gen := cfgMgr.General()

	effBridgePort := gen.ClipboardBridgePort
	if opts.BridgePort != nil {
		effBridgePort = *opts.BridgePort
	}
	effInterval := gen.RefreshIntervalSec
	if opts.Interval != nil {
		effInterval = *opts.Interval
	}
	effMouseScroll := gen.MouseScrollLines
	if opts.MouseScrollLines != nil {
		effMouseScroll = *opts.MouseScrollLines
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
		effMouseScroll,
		effShowAllContainers,
		effShowAllImages,
		gen.Theme,
		effBridgePort,
	)

	if opts.ClipboardBridge {
		sockPath := config.ExpandPath(opts.BridgeSocket)
		if sockPath == "" {
			sockPath = config.ResolveClipboardBridgeSocketPath()
		}
		debugLog(stderr, opts.Verbose, "clipboard-bridge target port=%d socket=%s", effBridgePort, sockPath)
		fmt.Fprintln(stderr, "[INFO] --clipboard-bridge 모드는 Phase 5(internal/clipboard)에서 구현 예정입니다.")
		return exitNotImplemented
	}

	if opts.SetupSSHBridge {
		debugLog(stderr, opts.Verbose, "setup-ssh-bridge target port=%d", effBridgePort)
		fmt.Fprintln(stderr, "[INFO] --setup-ssh-bridge 모드는 Phase 5(internal/clipboard)에서 구현 예정입니다.")
		return exitNotImplemented
	}

	if opts.Once {
		debugLog(stderr, opts.Verbose, "once mode format=%s", opts.Format)
		fmt.Fprintln(stderr, "[INFO] --once 모드는 Phase 1(internal/docker)에서 구현 예정입니다.")
		return exitNotImplemented
	}

	if isTTY == nil || !isTTY() {
		fmt.Fprintln(stderr, "[ERROR] 대화형 터미널(TTY)이 아닙니다. 비대화형 환경에서는 '--once' 옵션을 사용하세요.")
		return 1
	}

	fmt.Fprintln(stderr, "[INFO] 대화형 TUI 대시보드는 Phase 2(internal/ui, internal/app)에서 구현 예정입니다.")
	return exitNotImplemented
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, defaultIsTTY))
}
