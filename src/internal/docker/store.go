// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker events 실시간 푸시 구독 및 주기적 정합성 보정 백그라운드 스토어
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package docker

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/config"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

const eventDebounceWindow = 150 * time.Millisecond

// DataStore는 백그라운드 고루틴으로 Docker /events 실시간 푸시 구독과 주기적 스냅샷 보정을 수행합니다.
// 스냅샷과 설정 상태는 sync.RWMutex로 보호되며 Start/Stop은 context.Context와 sync.WaitGroup으로
// 고루틴 누수 없이 안전하게 종료됩니다(goroutine-safe).
type DataStore struct {
	collector *Collector

	mu          sync.RWMutex
	snapshot    MonitorSnapshot
	interval    time.Duration
	paused      bool
	running     bool
	cancel      context.CancelFunc
	subscribers map[uint64]chan struct{}
	nextSubID   uint64

	eventsLive atomic.Bool
	triggerCh  chan struct{}
	intervalCh chan struct{}
	wg         sync.WaitGroup
}

// NewDataStore는 collector와 갱신 주기(intervalSec)로 DataStore를 생성합니다.
func NewDataStore(collector *Collector, intervalSec float64) *DataStore {
	clamped := clampIntervalSec(intervalSec)
	env := collector.Env()
	return &DataStore{
		collector: collector,
		snapshot: MonitorSnapshot{
			Timestamp:      time.Now().Format("2006-01-02 15:04:05"),
			IsRootless:     env.IsRootless,
			ModeLabel:      env.ModeLabel,
			RootlesskitPID: intPtrIfPositive(env.RootlesskitPID),
			Containers:     []ContainerRecord{},
			Images:         []ImageRecord{},
			Networks:       []network.BridgeNetworkRecord{},
			DockerOK:       true,
		},
		interval:    time.Duration(clamped * float64(time.Second)),
		subscribers: make(map[uint64]chan struct{}),
		triggerCh:   make(chan struct{}, 1),
		intervalCh:  make(chan struct{}, 1),
	}
}

// Start는 백그라운드 수집 워커와 Docker /events 스트림 구독 고루틴을 시작합니다.
// 이미 실행 중이면 중복 시작하지 않습니다.
func (s *DataStore) Start(parentCtx context.Context) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancel = cancel
	s.running = true
	s.mu.Unlock()

	s.wg.Add(2)
	go s.pollLoop(ctx)
	go s.eventsLoop(ctx)
}

// Stop은 실행 중인 모든 백그라운드 고루틴에 취소 신호를 보내고 완전 종료될 때까지 대기합니다.
func (s *DataStore) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	cancel := s.cancel
	s.cancel = nil
	s.running = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	s.eventsLive.Store(false)
}

// Snapshot은 최신 MonitorSnapshot 복사본을 반환합니다.
func (s *DataStore) Snapshot() MonitorSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot
}

// Collector는 내부 Docker Collector 인스턴스를 반환합니다.
func (s *DataStore) Collector() *Collector {
	return s.collector
}

// EventsLive는 Docker /events 실시간 스트림이 현재 정상 연결되어 있는지 반환합니다.
func (s *DataStore) EventsLive() bool {
	return s.eventsLive.Load()
}

// SetInterval은 백그라운드 정합성 보정 주기를 허용 범위(0.5 ~ 60.0초)로 조정하고 적용된 초 값을 반환합니다.
func (s *DataStore) SetInterval(intervalSec float64) float64 {
	clamped := clampIntervalSec(intervalSec)
	s.mu.Lock()
	s.interval = time.Duration(clamped * float64(time.Second))
	s.mu.Unlock()
	signalNonBlocking(s.intervalCh)
	return clamped
}

// Interval은 현재 설정된 갱신 주기를 반환합니다.
func (s *DataStore) Interval() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.interval
}

// SetPaused는 모니터링 일시정지 상태를 전환합니다. 재개 시 즉시 새로고침을 트리거합니다.
func (s *DataStore) SetPaused(paused bool) {
	s.mu.Lock()
	s.paused = paused
	s.mu.Unlock()
	if !paused {
		signalNonBlocking(s.triggerCh)
	}
}

// IsPaused는 현재 모니터링이 일시정지 상태인지 반환합니다.
func (s *DataStore) IsPaused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.paused
}

// TriggerRefresh는 systemd 활성 캐시를 무효화하고 즉시 비동기 스냅샷 재수집을 요청합니다.
func (s *DataStore) TriggerRefresh() {
	if idx := s.collector.SystemdIndex(); idx != nil {
		idx.InvalidateActiveCache()
	}
	signalNonBlocking(s.triggerCh)
}

// Subscribe는 스냅샷이 갱신될 때마다 알림을 받는 읽기 전용 채널과 구독 해제 함수를 반환합니다.
func (s *DataStore) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	id := s.nextSubID
	s.nextSubID++
	s.subscribers[id] = ch
	s.mu.Unlock()

	unsub := func() {
		s.mu.Lock()
		delete(s.subscribers, id)
		s.mu.Unlock()
	}
	return ch, unsub
}

func (s *DataStore) pollLoop(ctx context.Context) {
	defer s.wg.Done()

	s.collectAndPublish(ctx)

	timer := time.NewTimer(s.Interval())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.triggerCh:
			if !s.IsPaused() {
				s.collectAndPublish(ctx)
			}
			resetTimer(timer, s.Interval())
		case <-s.intervalCh:
			resetTimer(timer, s.Interval())
		case <-timer.C:
			if !s.IsPaused() {
				s.collectAndPublish(ctx)
			}
			timer.Reset(s.Interval())
		}
	}
}

func (s *DataStore) eventsLoop(ctx context.Context) {
	defer s.wg.Done()

	backoff := time.Second
	const maxBackoff = 10 * time.Second

	for {
		if ctx.Err() != nil {
			s.eventsLive.Store(false)
			return
		}

		evCh := make(chan Event, 32)
		streamErrCh := make(chan error, 1)
		streamCtx, cancelStream := context.WithCancel(ctx)

		go func() {
			streamErrCh <- s.collector.Client().StreamEvents(streamCtx, evCh)
		}()

		s.eventsLive.Store(true)
		var debounceTimer *time.Timer
		var debounceCh <-chan time.Time

		streamOpen := true
		for streamOpen {
			select {
			case <-ctx.Done():
				cancelStream()
				<-streamErrCh
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				s.eventsLive.Store(false)
				return
			case ev := <-evCh:
				backoff = time.Second
				if isRelevantEvent(ev) {
					if debounceTimer == nil {
						debounceTimer = time.NewTimer(eventDebounceWindow)
						debounceCh = debounceTimer.C
					} else {
						resetTimer(debounceTimer, eventDebounceWindow)
					}
				}
			case <-debounceCh:
				debounceTimer = nil
				debounceCh = nil
				if !s.IsPaused() {
					signalNonBlocking(s.triggerCh)
				}
			case <-streamErrCh:
				streamOpen = false
			}
		}

		cancelStream()
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
		s.eventsLive.Store(false)

		retryTimer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			retryTimer.Stop()
			return
		case <-retryTimer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (s *DataStore) collectAndPublish(ctx context.Context) {
	snap := s.collector.CollectOnce(ctx)
	s.mu.Lock()
	s.snapshot = snap
	subs := make([]chan struct{}, 0, len(s.subscribers))
	for _, ch := range s.subscribers {
		subs = append(subs, ch)
	}
	s.mu.Unlock()

	for _, ch := range subs {
		signalNonBlocking(ch)
	}
}

func isRelevantEvent(ev Event) bool {
	switch ev.Type {
	case "container", "image", "network":
		return true
	default:
		return false
	}
}

func clampIntervalSec(v float64) float64 {
	if v < config.MinRefreshInterval {
		v = config.MinRefreshInterval
	}
	if v > config.MaxRefreshInterval {
		v = config.MaxRefreshInterval
	}
	return math.Round(v*10) / 10
}

func signalNonBlocking(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}
