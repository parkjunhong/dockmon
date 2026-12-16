// =======================================
// @author : parkjunhong77@gmail.com
// @title : stderr TTY 전용 장시간 작업 회전 스피너(StepSpinner)
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// StepSpinner는 대화형 터미널(stderr TTY) 환경에서 장시간 작업의 회전 스피너와 경과 시간을 표시합니다.
// Stop 및 Clear는 멱등적이며 내부 상태는 sync.Mutex로 보호되어 goroutine-safe 합니다.
type StepSpinner struct {
	mu      sync.Mutex
	w       io.Writer
	label   string
	enabled bool
	startAt time.Time
	cancel  context.CancelFunc
	doneCh  chan struct{}
	stopped bool
}

// StartStepSpinner는 enabled가 true일 때 stderr TTY용 회전 스피너 고루틴을 시작합니다.
// parentCtx가 취소되면 고루틴과 time.Ticker가 즉시 안전 종료됩니다.
func StartStepSpinner(parentCtx context.Context, w io.Writer, enabled bool, label string) *StepSpinner {
	sp := &StepSpinner{
		w:       w,
		label:   label,
		enabled: enabled && w != nil,
		startAt: time.Now(),
	}
	if !sp.enabled {
		return sp
	}

	ctx, cancel := context.WithCancel(parentCtx)
	sp.cancel = cancel
	sp.doneCh = make(chan struct{})

	go func() {
		defer close(sp.doneCh)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()

		idx := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				elapsed := int(time.Since(sp.startAt).Seconds())
				fmt.Fprintf(
					sp.w,
					"\r\033[K  \033[36m%s\033[0m %s: \033[2m진행 중... (%ds)\033[0m",
					frames[idx%len(frames)],
					sp.label,
					elapsed,
				)
				idx++
			}
		}
	}()

	return sp
}

// Stop은 스피너 고루틴을 안전하게 종료하고 최종 상태(✓ 완료 / ✗ 실패)와 경과 시간을 출력합니다.
func (sp *StepSpinner) Stop(resultText string, ok bool) {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	if sp.stopped {
		sp.mu.Unlock()
		return
	}
	sp.stopped = true
	cancel := sp.cancel
	doneCh := sp.doneCh
	enabled := sp.enabled
	w := sp.w
	label := sp.label
	startAt := sp.startAt
	sp.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		<-doneCh
	}
	if !enabled {
		return
	}
	if resultText == "" {
		if ok {
			resultText = "완료"
		} else {
			resultText = "실패"
		}
	}
	mark := "\033[32m✓\033[0m"
	if !ok {
		mark = "\033[31m✗\033[0m"
	}
	elapsed := int(time.Since(startAt).Seconds())
	fmt.Fprintf(w, "\r\033[K  %s %s: %s (%ds)\n", mark, label, resultText, elapsed)
}

// Clear는 출력 전 남아 있을 수 있는 임시 진행 줄을 안전하게 정리합니다.
func (sp *StepSpinner) Clear() {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	cancel := sp.cancel
	doneCh := sp.doneCh
	enabled := sp.enabled
	w := sp.w
	alreadyStopped := sp.stopped
	sp.stopped = true
	sp.mu.Unlock()

	if !alreadyStopped {
		if cancel != nil {
			cancel()
		}
		if doneCh != nil {
			<-doneCh
		}
	}
	if enabled {
		fmt.Fprint(w, "\r\033[K")
	}
}

func isStderrTTY() bool {
	stat, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) != 0
}
