// =======================================
// @author : parkjunhong77@gmail.com
// @title : 컨테이너 생명주기 제어 명령(systemd / compose / docker) 안전 빌더
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package docker

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var safeSystemdUnitRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._:-]{0,254}$`)

// ErrUnsupportedAction은 현재 컨테이너 상태 또는 실행 방식에서 허용되지 않는 제어 동작을 요청했을 때 반환됩니다.
var ErrUnsupportedAction = errors.New("지원되지 않거나 현재 상태에서 실행할 수 없는 제어 동작입니다")

// ActionSpec은 컨테이너 제어 실행에 필요한 명령 인자 슬라이스, 작업 디렉토리 및 sudo 필요 여부를 담습니다.
type ActionSpec struct {
	Args      []string
	WorkDir   string
	NeedsSudo bool
}

// BuildContainerActionCommand는 컨테이너 실행 방식(systemd/compose/docker)과 현재 상태에 따라
// 안전한 exec.CommandContext 인자 슬라이스(ActionSpec)를 생성합니다.
// 옵션 주입('-' 시작) 또는 제어문자가 포함된 인자는 오류로 차단합니다.
func BuildContainerActionCommand(rec ContainerRecord, action string) (ActionSpec, error) {
	launch := rec.Launch
	act := strings.ToLower(strings.TrimSpace(action))

	switch act {
	case "start":
		if rec.IsRunning() {
			return ActionSpec{}, fmt.Errorf("이미 실행 중인 컨테이너입니다: %w", ErrUnsupportedAction)
		}
		if launch.Mode == "systemd" && launch.SystemdUnit != "" {
			return buildSystemdAction(launch, "start")
		}
		if launch.Mode == "compose" {
			subCmd := []string{"start"}
			if rec.IsVirtualDown {
				subCmd = []string{"up", "-d"}
			}
			return buildComposeAction(launch, subCmd, true)
		}
		if rec.IsVirtualDown {
			return ActionSpec{}, fmt.Errorf("단독 docker down 항목은 재기동 명령을 복원할 수 없습니다: %w", ErrUnsupportedAction)
		}
		if !isSafeCLIToken(rec.Names) {
			return ActionSpec{}, fmt.Errorf("유효하지 않은 컨테이너 이름입니다 (%s): %w", rec.Names, ErrUnsupportedAction)
		}
		return ActionSpec{Args: []string{"docker", "start", "--", rec.Names}}, nil

	case "restart":
		if launch.Mode == "systemd" && launch.SystemdUnit != "" {
			return buildSystemdAction(launch, "restart")
		}
		if rec.IsVirtualDown {
			return ActionSpec{}, fmt.Errorf("down 상태 항목은 Restart할 수 없습니다 ([S/s] Start로 기동하세요): %w", ErrUnsupportedAction)
		}
		if launch.Mode == "compose" {
			return buildComposeAction(launch, []string{"restart"}, true)
		}
		if !isSafeCLIToken(rec.Names) {
			return ActionSpec{}, fmt.Errorf("유효하지 않은 컨테이너 이름입니다 (%s): %w", rec.Names, ErrUnsupportedAction)
		}
		return ActionSpec{Args: []string{"docker", "restart", "--", rec.Names}}, nil

	case "stop":
		if rec.IsVirtualDown || !rec.IsRunning() {
			return ActionSpec{}, fmt.Errorf("이미 중지(또는 down)된 컨테이너입니다: %w", ErrUnsupportedAction)
		}
		if launch.Mode == "systemd" && launch.SystemdUnit != "" {
			return buildSystemdAction(launch, "stop")
		}
		if launch.Mode == "compose" {
			return buildComposeAction(launch, []string{"stop"}, true)
		}
		if !isSafeCLIToken(rec.Names) {
			return ActionSpec{}, fmt.Errorf("유효하지 않은 컨테이너 이름입니다 (%s): %w", rec.Names, ErrUnsupportedAction)
		}
		return ActionSpec{Args: []string{"docker", "stop", "--", rec.Names}}, nil

	case "down":
		if rec.IsVirtualDown {
			return ActionSpec{}, fmt.Errorf("이미 down 상태입니다: %w", ErrUnsupportedAction)
		}
		if launch.Mode != "compose" {
			return ActionSpec{}, fmt.Errorf("'%s' 실행 방식은 Down을 지원하지 않습니다 (docker compose 전용): %w", launch.Mode, ErrUnsupportedAction)
		}
		return buildComposeAction(launch, []string{"down"}, false)

	default:
		return ActionSpec{}, fmt.Errorf("알 수 없는 제어 동작입니다 (%s): %w", action, ErrUnsupportedAction)
	}
}

func buildSystemdAction(launch LaunchInfo, verb string) (ActionSpec, error) {
	if !isSafeSystemdUnit(launch.SystemdUnit) {
		return ActionSpec{}, fmt.Errorf("유효하지 않은 systemd 유닛 이름입니다 (%s): %w", launch.SystemdUnit, ErrUnsupportedAction)
	}
	if launch.SystemdScope == "user" {
		return ActionSpec{
			Args: []string{"systemctl", "--user", verb, "--", launch.SystemdUnit},
		}, nil
	}
	return ActionSpec{
		Args:      []string{"systemctl", verb, "--", launch.SystemdUnit},
		NeedsSudo: os.Geteuid() != 0,
	}, nil
}

func buildComposeAction(launch LaunchInfo, subCmd []string, includeService bool) (ActionSpec, error) {
	if err := validateComposeLaunch(launch); err != nil {
		return ActionSpec{}, err
	}
	args := []string{"docker", "compose"}
	for _, cf := range launch.ComposeFiles {
		args = append(args, "-f", cf)
	}
	if launch.ComposeProject != "" {
		args = append(args, "-p", launch.ComposeProject)
	}
	args = append(args, subCmd...)
	if includeService && launch.ComposeService != "" {
		args = append(args, "--", launch.ComposeService)
	}
	workDir := ""
	if launch.ComposeWorkdir != "" {
		if fi, err := os.Stat(launch.ComposeWorkdir); err == nil && fi.IsDir() {
			workDir = launch.ComposeWorkdir
		}
	}
	return ActionSpec{
		Args:    args,
		WorkDir: workDir,
	}, nil
}

func isSafeCLIToken(val string) bool {
	if val == "" || strings.HasPrefix(val, "-") {
		return false
	}
	for _, r := range val {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

func isSafeSystemdUnit(unit string) bool {
	return unit != "" && safeSystemdUnitRe.MatchString(unit)
}

func validateComposeLaunch(launch LaunchInfo) error {
	if launch.ComposeProject != "" && !isSafeCLIToken(launch.ComposeProject) {
		return fmt.Errorf("안전하지 않은 compose project 이름입니다 (%s): %w", launch.ComposeProject, ErrUnsupportedAction)
	}
	if launch.ComposeService != "" && !isSafeCLIToken(launch.ComposeService) {
		return fmt.Errorf("안전하지 않은 compose service 이름입니다 (%s): %w", launch.ComposeService, ErrUnsupportedAction)
	}
	for _, cf := range launch.ComposeFiles {
		if !isSafeCLIToken(cf) {
			return fmt.Errorf("안전하지 않은 compose 파일 경로입니다 (%s): %w", cf, ErrUnsupportedAction)
		}
	}
	if launch.ComposeWorkdir != "" && !isSafeCLIToken(launch.ComposeWorkdir) {
		return fmt.Errorf("안전하지 않은 compose 작업 디렉토리 경로입니다 (%s): %w", launch.ComposeWorkdir, ErrUnsupportedAction)
	}
	return nil
}
