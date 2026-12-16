// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 브릿지 네트워크 모델, 트래픽 계측 및 CRUD 검증 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package network

import (
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestModelFormatAndDeviceResolution(t *testing.T) {
	t.Parallel()

	if got := ResolveBridgeDeviceName("bridge", "abcdef1234567890", nil); got != "docker0" {
		t.Errorf("default bridge dev = %q, want docker0", got)
	}
	if got := ResolveBridgeDeviceName("app-net", "abcdef1234567890", nil); got != "br-abcdef123456" {
		t.Errorf("custom net default dev = %q, want br-abcdef123456", got)
	}
	if got := ResolveBridgeDeviceName("app-net", "abcdef1234567890", map[string]string{
		"com.docker.network.bridge.name": "br-custom0",
	}); got != "br-custom0" {
		t.Errorf("custom bridge dev option = %q, want br-custom0", got)
	}

	if got := FormatRate(512); got != "512B" {
		t.Errorf("FormatRate(512) = %q, want 512B", got)
	}
	if got := FormatRate(2048); got != "2.0KB" {
		t.Errorf("FormatRate(2048) = %q, want 2.0KB", got)
	}
	if got := FormatRate(1024 * 1024 * 3.5); got != "3.5MB" {
		t.Errorf("FormatRate(3.5MB) = %q, want 3.5MB", got)
	}

	rec := BridgeNetworkRecord{
		NetID:     "abcdef1234567890",
		IDShort:   "abcdef123456",
		Name:      "bridge",
		Driver:    "bridge",
		Scope:     "local",
		Subnet:    "172.17.0.0/16",
		Gateway:   "172.17.0.1",
		BridgeDev: "docker0",
		RxBPS:     1024,
		TxBPS:     2048,
		RxTotal:   4096,
		TxTotal:   8192,
		Containers: []BridgeContainerEndpoint{
			{ContainerID: "111122223333", Name: "web", IPv4Address: "172.17.0.2/16"},
		},
	}
	if got := rec.GetField("INTERFACE"); got != "bridge (docker0)" {
		t.Errorf("INTERFACE = %q", got)
	}
	if got := rec.GetField("IPV4"); got != "172.17.0.1" {
		t.Errorf("IPV4 = %q", got)
	}
	if got := rec.GetField("CONTAINERS"); got != "1" {
		t.Errorf("CONTAINERS = %q", got)
	}
	if !strings.Contains(rec.GetField("RX_TX"), "1.0KB") || !strings.Contains(rec.GetField("TOTAL_TRAFFIC"), "4.0KB") {
		t.Errorf("RX_TX=%q TOTAL_TRAFFIC=%q", rec.GetField("RX_TX"), rec.GetField("TOTAL_TRAFFIC"))
	}
}

func TestParseProcNetDevAndTrafficMonitor(t *testing.T) {
	t.Parallel()

	raw := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:   12345     100    0    0    0     0          0         0    12345     100    0    0    0     0       0          0
docker0: 100000     500    0    0    0     0          0         0   200000     600    0    0    0     0       0          0
br-1234567890ab: 5000 10 0 0 0 0 0 0 9000 20 0 0 0 0 0 0
`
	parsed := ParseProcNetDev(raw)
	if len(parsed) != 3 {
		t.Fatalf("parsed interfaces = %d, want 3", len(parsed))
	}
	if parsed["docker0"] != (NetDevStats{RxBytes: 100000, TxBytes: 200000}) {
		t.Fatalf("docker0 stats = %+v", parsed["docker0"])
	}

	tm := NewTrafficMonitor(false, 0)
	t0 := time.Unix(1000, 0)
	rates0, totals0 := tm.SampleWithStats(t0, parsed)
	if rates0["docker0"].RxBPS != 0 || rates0["docker0"].TxBPS != 0 {
		t.Errorf("first sample rates should be 0, got %+v", rates0["docker0"])
	}
	if totals0["docker0"].RxBytes != 100000 {
		t.Errorf("totals0 docker0 = %+v", totals0["docker0"])
	}

	next := map[string]NetDevStats{
		"docker0": {RxBytes: 104096, TxBytes: 202048},
	}
	rates1, _ := tm.SampleWithStats(t0.Add(2*time.Second), next)
	if rates1["docker0"].RxBPS != 2048 || rates1["docker0"].TxBPS != 1024 {
		t.Errorf("second sample rates = %+v, want rx=2048 tx=1024", rates1["docker0"])
	}

	// 모드 전환 시 이전 캐시 초기화 확인
	tm.UpdateMode(true, 4242)
	if tm.RootlesskitPID() != 4242 {
		t.Errorf("RootlesskitPID() = %d, want 4242", tm.RootlesskitPID())
	}

	// 동시성 레이스 검증
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(step int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rates, totals := tm.SampleWithStats(t0.Add(time.Duration(step*10+j+3)*time.Second), next)
				if len(rates) == 0 || len(totals) == 0 {
					t.Errorf("concurrent SampleWithStats returned empty result")
				}
				if tm.RootlesskitPID() != 4242 {
					t.Errorf("concurrent RootlesskitPID() changed unexpectedly")
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestValidateBridgeFormAndBuildArgs(t *testing.T) {
	t.Parallel()

	existing := []BridgeNetworkRecord{
		{
			NetID:     "net-1",
			Name:      "existing-net",
			BridgeDev: "br-exist",
			Subnet:    "172.20.0.0/24",
			Gateway:   "172.20.0.1",
		},
	}
	routes := ParseIPRouteOutput(`default via 192.168.1.1 dev eth0
192.168.1.0/24 dev eth0 proto kernel scope link src 192.168.1.10
172.20.0.0/24 dev br-exist proto kernel scope link src 172.20.0.1
`)

	// 정상 케이스
	validForm := BridgeForm{
		Name:      "app-bridge",
		BridgeDev: "br-app0",
		Subnet:    "172.31.10.0/24",
		Gateway:   "172.31.10.1",
	}
	if errs := ValidateBridgeForm(validForm, existing, routes, ""); len(errs) != 0 {
		t.Fatalf("valid form returned errors: %v", errs)
	}

	args := BuildBridgeCreateArgs(validForm)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--subnet 172.31.10.0/24") || !strings.Contains(joined, "com.docker.network.bridge.name=br-app0") {
		t.Errorf("BuildBridgeCreateArgs = %q", joined)
	}

	// 자기 자신 수정(excludeNetID="net-1")은 기존 이름/디바이스/서브넷 충돌 제외
	selfEdit := BridgeForm{
		Name:      "existing-net",
		BridgeDev: "br-exist",
		Subnet:    "172.20.0.0/24",
		Gateway:   "172.20.0.1",
	}
	if errs := ValidateBridgeForm(selfEdit, existing, routes, "net-1"); len(errs) != 0 {
		t.Fatalf("self-edit form returned unexpected errors: %v", errs)
	}

	// 오류 케이스 모음
	invalidCases := []struct {
		name     string
		form     BridgeForm
		wantPart string
	}{
		{"reserved name", BridgeForm{Name: "bridge", Subnet: "172.31.1.0/24", Gateway: "172.31.1.1"}, "예약"},
		{"duplicate name", BridgeForm{Name: "existing-net", Subnet: "172.31.1.0/24", Gateway: "172.31.1.1"}, "이미 존재"},
		{"long bridge dev", BridgeForm{Name: "ok-net", BridgeDev: "br-123456789012345", Subnet: "172.31.1.0/24", Gateway: "172.31.1.1"}, "15자"},
		{"non-strict subnet", BridgeForm{Name: "ok-net", Subnet: "172.31.1.5/24", Gateway: "172.31.1.1"}, "호스트 비트"},
		{"prefix too narrow", BridgeForm{Name: "ok-net", Subnet: "172.31.1.0/31", Gateway: "172.31.1.1"}, "/8 ~ /30"},
		{"gw is network addr", BridgeForm{Name: "ok-net", Subnet: "172.31.1.0/24", Gateway: "172.31.1.0"}, "네트워크 주소"},
		{"gw is broadcast addr", BridgeForm{Name: "ok-net", Subnet: "172.31.1.0/24", Gateway: "172.31.1.255"}, "브로드캐스트"},
		{"gw outside subnet", BridgeForm{Name: "ok-net", Subnet: "172.31.1.0/24", Gateway: "172.31.2.1"}, "범위에 속하지"},
		{"overlap docker net", BridgeForm{Name: "ok-net", Subnet: "172.20.0.0/25", Gateway: "172.20.0.1"}, "existing-net"},
		{"overlap host route", BridgeForm{Name: "ok-net", Subnet: "192.168.1.0/25", Gateway: "192.168.1.1"}, "라우팅 대역"},
	}
	for _, tc := range invalidCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			errs := ValidateBridgeForm(tc.form, existing, routes, "")
			if len(errs) == 0 {
				t.Fatalf("expected error containing %q, got none", tc.wantPart)
			}
			if !strings.Contains(strings.Join(errs, " | "), tc.wantPart) {
				t.Fatalf("errors = %v, want substring %q", errs, tc.wantPart)
			}
		})
	}
}

func TestPlanReconnectEndpoints(t *testing.T) {
	t.Parallel()

	subnet := netip.MustParsePrefix("172.31.20.0/24")
	gw := netip.MustParseAddr("172.31.20.1")
	plans := PlanReconnectEndpoints(subnet, gw, []BridgeReconnectEndpoint{
		{ContainerID: "c1", Name: "api", Aliases: []string{"api", "backend"}, IPv4Address: "172.31.20.10/24"},
		{ContainerID: "c2", Name: "db", Aliases: []string{"db"}, IPv4Address: "172.31.20.1/24"},
		{ContainerID: "c3", Name: "cache", Aliases: []string{"cache"}, IPv4Address: "172.20.0.5/24"},
	})

	if len(plans) != 3 {
		t.Fatalf("plans len = %d, want 3", len(plans))
	}
	if plans[0].PreservedIPv4 != "172.31.20.10" || plans[0].DroppedIPv4 != "" || len(plans[0].Aliases) != 2 {
		t.Errorf("plan[0] unexpected: %+v", plans[0])
	}
	if plans[1].PreservedIPv4 != "" || plans[1].DroppedIPv4 != "172.31.20.1" {
		t.Errorf("plan[1] (gw collision) unexpected: %+v", plans[1])
	}
	if plans[2].PreservedIPv4 != "" || plans[2].DroppedIPv4 != "172.20.0.5" {
		t.Errorf("plan[2] (out of subnet) unexpected: %+v", plans[2])
	}
}
