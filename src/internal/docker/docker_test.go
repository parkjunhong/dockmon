// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker Engine API, systemd 색인, 레지스트리, 제어 명령 및 DataStore 단위 테스트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/parkjunhong/dockmon/src/internal/network"
)

func newMockDockerServer(t *testing.T, eventCh <-chan string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.45")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("OK")); err != nil {
			t.Errorf("write ping response: %v", err)
		}
	})

	handleInfo := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.45")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(DaemonInfo{
			ServerVersion:   "29.10.1",
			SecurityOptions: []string{"name=apparmor", "name=seccomp"},
		}); err != nil {
			t.Errorf("encode info: %v", err)
		}
	}
	mux.HandleFunc("/info", handleInfo)
	mux.HandleFunc("/v1.45/info", handleInfo)

	var containerCalls atomic.Int32
	handleContainers := func(w http.ResponseWriter, _ *http.Request) {
		callNum := containerCalls.Add(1)
		status := "Up 2 hours"
		if callNum >= 2 {
			status = "Up 2 hours (updated)"
		}
		w.Header().Set("Content-Type", "application/json")
		resp := []APIContainer{
			{
				ID:      "abcdef1234567890abcdef1234567890",
				Names:   []string{"/web-app"},
				Image:   "nginx:1.27@sha256:deadbeef",
				ImageID: "sha256:1111222233334444",
				Command: "nginx -g 'daemon off;'",
				Created: time.Now().Add(-2 * time.Hour).Unix(),
				Ports: []APIPort{
					{IP: "0.0.0.0", PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
				},
				Labels: map[string]string{
					"com.docker.compose.project":             "demo",
					"com.docker.compose.service":             "web",
					"com.docker.compose.project.working_dir": "/opt/demo",
				},
				State:  "running",
				Status: status,
				Mounts: []APIMount{
					{Type: "bind", Source: "/opt/demo/html", Destination: "/usr/share/nginx/html"},
				},
			},
		}
		resp[0].NetworkSettings.Networks = map[string]struct {
			NetworkID string `json:"NetworkID"`
			IPAddress string `json:"IPAddress"`
		}{
			"app-net": {NetworkID: "net111122223333", IPAddress: "172.30.0.2"},
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Errorf("encode containers: %v", err)
		}
	}
	mux.HandleFunc("/containers/json", handleContainers)
	mux.HandleFunc("/v1.45/containers/json", handleContainers)

	handleImages := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := []APIImage{
			{
				ID:          "sha256:111122223333444455556666",
				RepoTags:    []string{"nginx:1.27"},
				RepoDigests: []string{"nginx@sha256:deadbeef"},
				Created:     time.Now().Add(-72 * time.Hour).Unix(),
				Size:        185000000,
				Containers:  -1,
			},
			{
				ID:         "sha256:999988887777666655554444",
				RepoTags:   []string{"alpine:3.20"},
				Created:    time.Now().Add(-24 * time.Hour).Unix(),
				Size:       7800000,
				Containers: 0,
			},
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Errorf("encode images: %v", err)
		}
	}
	mux.HandleFunc("/images/json", handleImages)
	mux.HandleFunc("/v1.45/images/json", handleImages)

	netObj := APINetwork{
		Name:   "app-net",
		ID:     "net11112222333344445555",
		Scope:  "local",
		Driver: "bridge",
		Options: map[string]string{
			"com.docker.network.bridge.name": "br-app0",
		},
		Containers: map[string]APINetworkEndpoint{
			"abcdef1234567890": {
				Name:        "web-app",
				IPv4Address: "172.30.0.2/24",
				MacAddress:  "02:42:ac:1e:00:02",
			},
		},
	}
	netObj.IPAM.Config = []struct {
		Subnet  string `json:"Subnet"`
		Gateway string `json:"Gateway"`
	}{
		{Subnet: "172.30.0.0/24", Gateway: "172.30.0.1"},
	}

	handleNetworks := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/networks" || r.URL.Path == "/v1.45/networks" {
			summary := netObj
			summary.Containers = nil
			if err := json.NewEncoder(w).Encode([]APINetwork{summary}); err != nil {
				t.Errorf("encode networks summary: %v", err)
			}
			return
		}
		if strings.HasSuffix(r.URL.Path, "/create") && r.Method == http.MethodPost {
			if err := json.NewEncoder(w).Encode(map[string]string{"Id": "new-net-123456"}); err != nil {
				t.Errorf("encode create network: %v", err)
			}
			return
		}
		if strings.HasSuffix(r.URL.Path, "/connect") || strings.HasSuffix(r.URL.Path, "/disconnect") {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := json.NewEncoder(w).Encode(netObj); err != nil {
			t.Errorf("encode network detail: %v", err)
		}
	}
	mux.HandleFunc("/networks", handleNetworks)
	mux.HandleFunc("/networks/", handleNetworks)
	mux.HandleFunc("/v1.45/networks", handleNetworks)
	mux.HandleFunc("/v1.45/networks/", handleNetworks)

	handleEvents := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		flusher, ok := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		if ok {
			flusher.Flush()
		}
		if eventCh == nil {
			<-r.Context().Done()
			return
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case evLine, open := <-eventCh:
				if !open {
					return
				}
				if _, err := fmt.Fprintln(w, evLine); err != nil {
					return
				}
				if ok {
					flusher.Flush()
				}
			}
		}
	}
	mux.HandleFunc("/events", handleEvents)
	mux.HandleFunc("/v1.45/events", handleEvents)

	return httptest.NewServer(mux)
}

func TestClientCollectorAndDataStoreEvents(t *testing.T) {
	t.Parallel()

	evCh := make(chan string, 4)
	srv := newMockDockerServer(t, evCh)
	defer srv.Close()

	client := NewClientWithHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	apiVer, err := client.Ping(ctx)
	if err != nil || apiVer != "1.45" {
		t.Fatalf("Ping() = (%q, %v), want ('1.45', nil)", apiVer, err)
	}

	netID, err := client.CreateBridgeNetwork(ctx, "test-br", "br-test", "172.31.1.0/24", "172.31.1.1")
	if err != nil || netID != "new-net-123456" {
		t.Fatalf("CreateBridgeNetwork() = (%q, %v)", netID, err)
	}
	if err := client.ConnectNetwork(ctx, netID, "abcdef123456", []string{"web"}, "172.31.1.10"); err != nil {
		t.Fatalf("ConnectNetwork() error: %v", err)
	}
	if err := client.DisconnectNetwork(ctx, netID, "abcdef123456", false); err != nil {
		t.Fatalf("DisconnectNetwork() error: %v", err)
	}
	if err := client.RemoveNetwork(ctx, netID); err != nil {
		t.Fatalf("RemoveNetwork() error: %v", err)
	}

	regPath := filepath.Join(t.TempDir(), "containers.json")
	reg := NewContainerRegistry(regPath, time.Minute)
	sysIdx := NewSystemdUnitIndex(time.Minute, time.Second, []ScanTarget{}, nil)
	tm := network.NewTrafficMonitor(false, 0)

	collector, err := NewCollector(ctx, CollectorOptions{
		ShowAllContainers: true,
		ShowAllImages:     true,
		Client:            client,
		Registry:          reg,
		SystemdIndex:      sysIdx,
		TrafficMonitor:    tm,
	})
	if err != nil {
		t.Fatalf("NewCollector() error: %v", err)
	}

	snap := collector.CollectOnce(ctx)
	if !snap.DockerOK || snap.Error != "" {
		t.Fatalf("CollectOnce() failed: docker_ok=%v err=%q", snap.DockerOK, snap.Error)
	}
	if len(snap.Containers) != 1 || snap.Containers[0].Names != "web-app" || snap.Containers[0].Launch.Mode != "compose" {
		t.Fatalf("containers unexpected: %+v", snap.Containers)
	}
	if snap.Containers[0].GetField("IMAGE") != "nginx:1.27" {
		t.Errorf("IMAGE field = %q, want nginx:1.27", snap.Containers[0].GetField("IMAGE"))
	}
	if len(snap.Images) != 2 || snap.Images[0].Extra != "U" || snap.Images[1].Extra != "" {
		t.Fatalf("images in-use flags unexpected: %+v", snap.Images)
	}
	if len(snap.Networks) != 1 || len(snap.Networks[0].Containers) != 1 || snap.Networks[0].BridgeDev != "br-app0" {
		t.Fatalf("networks unexpected: %+v", snap.Networks)
	}

	// DataStore 실시간 이벤트 수신 및 무누수 종료 검증
	store := NewDataStore(collector, 30.0)
	subCh, unsub := store.Subscribe()
	defer unsub()

	store.Start(ctx)
	defer store.Stop()

	select {
	case <-subCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial snapshot")
	}

	evCh <- `{"Type":"container","Action":"start","time":1700000000,"Actor":{"ID":"abcdef123456"}}`
	select {
	case <-subCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event-driven snapshot refresh")
	}
	if got := store.Snapshot().Containers[0].Status; !strings.Contains(got, "updated") {
		t.Errorf("event-driven snapshot status = %q, want updated", got)
	}
	store.Stop()
}

func TestSystemdUnitIndexDropInWrapperAndActiveCheck(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	unitDir := filepath.Join(tmpDir, "systemd")
	dropinDir := filepath.Join(unitDir, "demo-stack.service.d")
	appDir := filepath.Join(tmpDir, "opt", "demo-stack")
	for _, d := range []string{unitDir, dropinDir, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	wrapperPath := filepath.Join(appDir, "start.sh")
	if err := os.WriteFile(wrapperPath, []byte("#!/bin/sh\ndocker compose up -d\n"), 0o755); err != nil {
		t.Fatalf("write wrapper: %v", err)
	}
	unitContent := fmt.Sprintf("[Service]\nExecStart=%s\n", wrapperPath)
	if err := os.WriteFile(filepath.Join(unitDir, "demo-stack.service"), []byte(unitContent), 0o644); err != nil {
		t.Fatalf("write unit: %v", err)
	}
	dropinContent := fmt.Sprintf("[Service]\nWorkingDirectory=%s\n", appDir)
	if err := os.WriteFile(filepath.Join(dropinDir, "override.conf"), []byte(dropinContent), 0o644); err != nil {
		t.Fatalf("write dropin: %v", err)
	}

	var activeState atomic.Bool
	activeState.Store(true)
	probe := func(_ context.Context, scope string) (map[string]struct{}, bool) {
		if scope != "system" {
			return map[string]struct{}{}, true
		}
		if activeState.Load() {
			return map[string]struct{}{"demo-stack.service": {}}, true
		}
		return map[string]struct{}{}, true
	}

	idx := NewSystemdUnitIndex(time.Minute, time.Minute, []ScanTarget{{Dir: unitDir, Scope: "system"}}, probe)
	running := true
	labels := map[string]string{
		"com.docker.compose.project":             "demo",
		"com.docker.compose.service":             "web",
		"com.docker.compose.project.working_dir": appDir,
	}

	// systemd 유닛이 active일 때는 systemd로 판별
	info := DetectContainerLaunchInfo(context.Background(), "demo-web", labels, idx, false, &running, "")
	if info.Mode != "systemd" || info.SystemdUnit != "demo-stack.service" {
		t.Fatalf("active systemd launch = %+v, want systemd/demo-stack.service", info)
	}

	// 외부에서 수동 docker compose up -d로 전환(systemd inactive) 시 compose로 자동 전환
	activeState.Store(false)
	idx.InvalidateActiveCache()
	info2 := DetectContainerLaunchInfo(context.Background(), "demo-web", labels, idx, false, &running, "")
	if info2.Mode != "compose" {
		t.Fatalf("inactive systemd running container launch = %+v, want compose", info2)
	}
}

func TestContainerRegistryPersistenceVirtualDownAndReconcile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	composeFile := filepath.Join(tmpDir, "compose.yaml")
	if err := os.WriteFile(composeFile, []byte("services:\n  web:\n    image: nginx\n"), 0o644); err != nil {
		t.Fatalf("write compose file: %v", err)
	}
	regPath := filepath.Join(tmpDir, "containers.json")
	reg := NewContainerRegistry(regPath, time.Hour)

	live := []ContainerRecord{
		{
			IDShort: "111122223333",
			IDFull:  "1111222233334444",
			Names:   "demo-web",
			Image:   "nginx:latest",
			State:   "running",
			Status:  "Up 10m",
			Launch: LaunchInfo{
				Mode:           "compose",
				ComposeProject: "demo",
				ComposeService: "web",
				ComposeWorkdir: tmpDir,
				ComposeFiles:   []string{composeFile},
			},
		},
	}

	ctx := context.Background()
	merged := reg.SyncAndMerge(ctx, live, true)
	if len(merged) != 1 || merged[0].RegistryKey == "" {
		t.Fatalf("first SyncAndMerge unexpected: %+v", merged)
	}
	if reg.LastLaunchMode("demo-web") != "compose" {
		t.Errorf("LastLaunchMode = %q, want compose", reg.LastLaunchMode("demo-web"))
	}

	// 컨테이너가 docker compose down으로 사라지면 가상 down 항목으로 유지
	downMerged := reg.SyncAndMerge(ctx, nil, true)
	if len(downMerged) != 1 || !downMerged[0].IsVirtualDown || downMerged[0].State != "down" {
		t.Fatalf("virtual down merge unexpected: %+v", downMerged)
	}

	// compose 파일이 삭제되면 Reconcile로 소멸 항목 자동 정리
	if err := os.Remove(composeFile); err != nil {
		t.Fatalf("remove compose file: %v", err)
	}
	if removed := reg.Reconcile(ctx, true); removed != 1 {
		t.Fatalf("Reconcile() removed = %d, want 1", removed)
	}
	if after := reg.SyncAndMerge(ctx, nil, true); len(after) != 0 {
		t.Fatalf("after reconcile expected 0 items, got %d", len(after))
	}
}

func TestBuildContainerActionCommand(t *testing.T) {
	t.Parallel()

	composeDown := ContainerRecord{
		Names:         "api",
		IsVirtualDown: true,
		State:         "down",
		Launch: LaunchInfo{
			Mode:           "compose",
			ComposeProject: "proj",
			ComposeService: "api",
			ComposeFiles:   []string{"/opt/proj/compose.yaml"},
		},
	}
	spec, err := BuildContainerActionCommand(composeDown, "start")
	if err != nil {
		t.Fatalf("compose down start error: %v", err)
	}
	if got := strings.Join(spec.Args, " "); !strings.Contains(got, "docker compose -f /opt/proj/compose.yaml -p proj up -d -- api") {
		t.Errorf("compose up -d args = %q", got)
	}

	if _, err := BuildContainerActionCommand(composeDown, "restart"); !errors.Is(err, ErrUnsupportedAction) {
		t.Errorf("restart on virtual down expected ErrUnsupportedAction, got %v", err)
	}

	systemdUser := ContainerRecord{
		Names: "svc",
		State: "running",
		Launch: LaunchInfo{
			Mode:         "systemd",
			SystemdUnit:  "my-app.service",
			SystemdScope: "user",
		},
	}
	stopSpec, err := BuildContainerActionCommand(systemdUser, "stop")
	if err != nil {
		t.Fatalf("systemd user stop error: %v", err)
	}
	if stopSpec.NeedsSudo || strings.Join(stopSpec.Args, " ") != "systemctl --user stop -- my-app.service" {
		t.Errorf("systemd user stop spec unexpected: %+v", stopSpec)
	}
	if _, err := BuildContainerActionCommand(systemdUser, "down"); !errors.Is(err, ErrUnsupportedAction) {
		t.Errorf("down on systemd expected ErrUnsupportedAction, got %v", err)
	}

	// 옵션 주입 방어 검증
	malicious := ContainerRecord{
		Names: "--privileged",
		State: "exited",
		Launch: LaunchInfo{
			Mode: "docker",
		},
	}
	if _, err := BuildContainerActionCommand(malicious, "start"); !errors.Is(err, ErrUnsupportedAction) {
		t.Errorf("option injection should fail with ErrUnsupportedAction, got %v", err)
	}
}

func TestClientDecodeAPIErrorAndLogStream(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/logs") {
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte("hello log line\n")); err != nil {
				t.Errorf("write logs: %v", err)
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
		if _, err := w.Write([]byte(`{"message":"No such container: missing"}`)); err != nil {
			t.Errorf("write error json: %v", err)
		}
	}))
	defer srv.Close()

	client := NewClientWithHTTP(srv.URL, srv.Client())
	if _, err := client.InspectContainer(context.Background(), "missing"); !errors.Is(err, ErrAPIError) {
		t.Fatalf("InspectContainer missing err = %v, want ErrAPIError", err)
	}

	rc, err := client.StreamContainerLogs(context.Background(), "abc", "50", false)
	if err != nil {
		t.Fatalf("StreamContainerLogs() error: %v", err)
	}
	body, readErr := io.ReadAll(rc)
	closeErr := rc.Close()
	if readErr != nil || closeErr != nil || !strings.Contains(string(body), "hello log line") {
		t.Fatalf("logs body=%q readErr=%v closeErr=%v", string(body), readErr, closeErr)
	}
}

func TestImagePullValidationDeleteAndDemuxLogReader(t *testing.T) {
	t.Parallel()

	full, repo, tag, err := ValidateImagePullRef("sudo docker image pull ghcr.io/org/app:1.2.3")
	if err != nil || full != "ghcr.io/org/app:1.2.3" || repo != "ghcr.io/org/app" || tag != "1.2.3" {
		t.Fatalf("ValidateImagePullRef(prefix) = (%q, %q, %q, %v)", full, repo, tag, err)
	}
	full, repo, tag, err = ValidateImagePullRef("nginx")
	if err != nil || full != "nginx:latest" || repo != "nginx" || tag != "latest" {
		t.Fatalf("ValidateImagePullRef(default tag) = (%q, %q, %q, %v)", full, repo, tag, err)
	}
	if _, _, _, err := ValidateImagePullRef("nginx:sha256:abcdef"); !errors.Is(err, ErrInvalidImageRef) {
		t.Errorf("bad :sha256: ref expected ErrInvalidImageRef, got %v", err)
	}
	if !IsSuspiciousSHA256Tag("sha256-0123456789abcdef0123") {
		t.Errorf("IsSuspiciousSHA256Tag should detect cosign/OCI metadata tag")
	}

	existing := []ImageRecord{
		{IDShort: "aaa111", Repository: "nginx", Tag: "latest", Extra: "U"},
		{IDShort: "bbb222", Repository: "alpine", Tag: "3.20", Extra: ""},
	}
	if dup := FindExistingImage(existing, "docker.io/library/nginx", "latest"); dup == nil || dup.IDShort != "aaa111" {
		t.Errorf("FindExistingImage(docker hub prefix) = %+v", dup)
	}
	if _, err := BuildImageDeleteArgs(existing[0]); !errors.Is(err, ErrImageInUse) {
		t.Errorf("deleting in-use image expected ErrImageInUse, got %v", err)
	}
	delArgs, err := BuildImageDeleteArgs(existing[1])
	if err != nil || strings.Join(delArgs, " ") != "docker image rm alpine:3.20" {
		t.Errorf("BuildImageDeleteArgs = (%v, %v)", delArgs, err)
	}

	// Docker 8-byte 멀티플렉스 로그 프레임 디멀티플렉싱 검증
	var muxBuf bytes.Buffer
	msg1 := []byte("stdout line 1\n")
	msg2 := []byte("stderr line 2\n")
	var h1, h2 [8]byte
	h1[0] = 1
	binary.BigEndian.PutUint32(h1[4:8], uint32(len(msg1)))
	h2[0] = 2
	binary.BigEndian.PutUint32(h2[4:8], uint32(len(msg2)))
	muxBuf.Write(h1[:])
	muxBuf.Write(msg1)
	muxBuf.Write(h2[:])
	muxBuf.Write(msg2)

	var lines []string
	if err := DemuxLogReader(&muxBuf, func(line string) { lines = append(lines, line) }); err != nil {
		t.Fatalf("DemuxLogReader(mux) error: %v", err)
	}
	if len(lines) != 2 || lines[0] != "stdout line 1" || lines[1] != "stderr line 2" {
		t.Fatalf("demuxed lines = %v", lines)
	}
}

func TestValidateImageLoadPathTagCompleteAndClientAPI(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	imgTar := filepath.Join(tmpDir, "my-custom-app.tar.gz")
	imgTar2 := filepath.Join(tmpDir, "my-custom-api.tar")
	emptyFile := filepath.Join(tmpDir, "empty.tar")
	if err := os.WriteFile(imgTar, []byte("fake tar archive payload"), 0o644); err != nil {
		t.Fatalf("write imgTar: %v", err)
	}
	if err := os.WriteFile(imgTar2, []byte("fake tar payload 2"), 0o644); err != nil {
		t.Fatalf("write imgTar2: %v", err)
	}
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatalf("write emptyFile: %v", err)
	}

	// docker load -i 접두어 및 따옴표 자동 제거 검증
	absPath, sz, err := ValidateImageLoadPath("docker load -i '" + imgTar + "'")
	if err != nil || absPath != imgTar || sz <= 0 {
		t.Fatalf("ValidateImageLoadPath(valid) = (%q, %d, %v)", absPath, sz, err)
	}
	if _, _, err := ValidateImageLoadPath(tmpDir); !errors.Is(err, ErrInvalidImagePath) {
		t.Errorf("ValidateImageLoadPath(dir) = %v, want ErrInvalidImagePath", err)
	}
	if _, _, err := ValidateImageLoadPath(emptyFile); !errors.Is(err, ErrInvalidImagePath) {
		t.Errorf("ValidateImageLoadPath(empty) = %v, want ErrInvalidImagePath", err)
	}
	if _, _, err := ValidateImageLoadPath(filepath.Join(tmpDir, "missing.tar")); !errors.Is(err, ErrInvalidImagePath) {
		t.Errorf("ValidateImageLoadPath(missing) = %v, want ErrInvalidImagePath", err)
	}

	// 선택적 태그 검증
	if full, repo, tag, err := ValidateImageTagRef(""); err != nil || full != "" || repo != "" || tag != "" {
		t.Errorf("ValidateImageTagRef(empty) = (%q,%q,%q,%v)", full, repo, tag, err)
	}
	if full, repo, tag, err := ValidateImageTagRef("internal.corp/app:1.2.3"); err != nil || full != "internal.corp/app:1.2.3" || repo != "internal.corp/app" || tag != "1.2.3" {
		t.Errorf("ValidateImageTagRef(valid) = (%q,%q,%q,%v)", full, repo, tag, err)
	}
	if _, _, _, err := ValidateImageTagRef("app@sha256:abcdef"); !errors.Is(err, ErrInvalidImageRef) {
		t.Errorf("ValidateImageTagRef(digest) = %v, want ErrInvalidImageRef", err)
	}

	// Tab 경로 자동완성 LCP 및 후보 검증
	completed, cands := CompleteLocalFilePath(filepath.Join(tmpDir, "my-c"))
	if completed != filepath.Join(tmpDir, "my-custom-ap") || len(cands) != 2 {
		t.Fatalf("CompleteLocalFilePath = (%q, %v)", completed, cands)
	}
	completedSingle, candsSingle := CompleteLocalFilePath(filepath.Join(tmpDir, "my-custom-app"))
	if completedSingle != imgTar || len(candsSingle) != 1 {
		t.Fatalf("CompleteLocalFilePath(single) = (%q, %v)", completedSingle, candsSingle)
	}

	// Loaded image / Loaded image ID 파싱 검증
	if got := ParseLoadedImageRef("Loaded image: myorg/app:1.0\n"); got != "myorg/app:1.0" {
		t.Errorf("ParseLoadedImageRef(tag) = %q", got)
	}
	if got := ParseLoadedImageRef("Loaded image ID: sha256:1234567890ab"); got != "sha256:1234567890ab" {
		t.Errorf("ParseLoadedImageRef(id) = %q", got)
	}

	// LoadImage + TagImage HTTP API 테스트
	var gotLoadContentType string
	var gotLoadBody []byte
	var gotTagPath, gotTagRepo, gotTagName string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/images/load":
			gotLoadContentType = r.Header.Get("Content-Type")
			raw, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				t.Errorf("read load body: %v", readErr)
			}
			gotLoadBody = raw
			w.Header().Set("Content-Type", "application/json")
			if _, wErr := w.Write([]byte(`{"stream":"Loaded image: myorg/app:1.0\n"}` + "\n")); wErr != nil {
				t.Errorf("write load resp: %v", wErr)
			}
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag"):
			gotTagPath = r.URL.Path
			gotTagRepo = r.URL.Query().Get("repo")
			gotTagName = r.URL.Query().Get("tag")
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := NewClientWithHTTP(srv.URL, srv.Client())
	rc, err := cli.LoadImage(context.Background(), strings.NewReader("tar-bytes"))
	if err != nil {
		t.Fatalf("LoadImage error: %v", err)
	}
	respBytes, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read LoadImage response: %v", err)
	}
	if err := rc.Close(); err != nil {
		t.Fatalf("close LoadImage response: %v", err)
	}
	if gotLoadContentType != "application/x-tar" || string(gotLoadBody) != "tar-bytes" || !strings.Contains(string(respBytes), "Loaded image: myorg/app:1.0") {
		t.Fatalf("LoadImage unexpected: ct=%q body=%q resp=%q", gotLoadContentType, string(gotLoadBody), string(respBytes))
	}

	if err := cli.TagImage(context.Background(), "myorg/app:1.0", "internal.corp/app", "v2"); err != nil {
		t.Fatalf("TagImage error: %v", err)
	}
	if !strings.Contains(gotTagPath, "/tag") || gotTagRepo != "internal.corp/app" || gotTagName != "v2" {
		t.Fatalf("TagImage unexpected: path=%q repo=%q tag=%q", gotTagPath, gotTagRepo, gotTagName)
	}
}

func TestListLocalDirEntriesSortingAndFilters(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	subDirB := filepath.Join(tmpDir, "z-dir")
	subDirA := filepath.Join(tmpDir, "AlphaDir")
	hiddenDir := filepath.Join(tmpDir, ".hidden-dir")
	for _, d := range []string{subDirB, subDirA, hiddenDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	files := map[string]string{
		"beta.tar.gz": "archive-data-12345",
		"alpha.txt":   "plain-text",
		".secret.tar": "hidden-archive",
		"Service.TAR": "upper-archive",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	linkDir := filepath.Join(tmpDir, "link-to-dir")
	if err := os.Symlink(subDirA, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// 1) 기본(숨김 제외, 전체 파일): .. -> 디렉토리(알파벳순, 심볼릭 링크 디렉토리 포함) -> 파일(알파벳순)
	absDir, entries, err := ListLocalDirEntries(tmpDir, false, false, "")
	if err != nil {
		t.Fatalf("ListLocalDirEntries default error: %v", err)
	}
	if absDir != tmpDir {
		t.Fatalf("absDir = %q, want %q", absDir, tmpDir)
	}
	wantNames := []string{"..", "AlphaDir", "link-to-dir", "z-dir", "alpha.txt", "beta.tar.gz", "Service.TAR"}
	if len(entries) != len(wantNames) {
		t.Fatalf("len(entries) = %d, want %d (%+v)", len(entries), len(wantNames), entries)
	}
	for i, want := range wantNames {
		if entries[i].Name != want {
			t.Errorf("entries[%d].Name = %q, want %q", i, entries[i].Name, want)
		}
	}
	if !entries[0].IsParent || !entries[0].IsDir {
		t.Errorf("first entry must be parent dir: %+v", entries[0])
	}
	if !entries[2].IsDir || !entries[2].IsSymlink {
		t.Errorf("symlink to dir must be marked IsDir && IsSymlink: %+v", entries[2])
	}
	if !entries[5].IsArchive || !entries[6].IsArchive || entries[4].IsArchive {
		t.Errorf("IsArchive flags unexpected: txt=%v gz=%v tar=%v", entries[4].IsArchive, entries[5].IsArchive, entries[6].IsArchive)
	}

	// 2) 숨김 표시 + 아카이브 전용 필터
	_, archEntries, err := ListLocalDirEntries(tmpDir, true, true, "")
	if err != nil {
		t.Fatalf("ListLocalDirEntries archiveOnly error: %v", err)
	}
	for _, e := range archEntries {
		if !e.IsDir && !e.IsArchive {
			t.Errorf("archiveOnly included non-archive file: %+v", e)
		}
	}
	foundHiddenArchive := false
	for _, e := range archEntries {
		if e.Name == ".secret.tar" {
			foundHiddenArchive = true
		}
	}
	if !foundHiddenArchive {
		t.Errorf("showHidden=true should include .secret.tar")
	}

	// 3) 대소문자 무시 이름 검색 필터
	_, filtered, err := ListLocalDirEntries(tmpDir, false, false, "serv")
	if err != nil {
		t.Fatalf("ListLocalDirEntries filter error: %v", err)
	}
	if len(filtered) != 2 || filtered[0].Name != ".." || filtered[1].Name != "Service.TAR" {
		t.Fatalf("filtered entries unexpected: %+v", filtered)
	}

	// 4) ResolveBrowseStartDir 폴백 검증
	if got := ResolveBrowseStartDir(filepath.Join(tmpDir, "missing-dir")); got == "" {
		t.Errorf("ResolveBrowseStartDir fallback returned empty path")
	}
	if got := ResolveBrowseStartDir(tmpDir); got != tmpDir {
		t.Errorf("ResolveBrowseStartDir(valid) = %q, want %q", got, tmpDir)
	}
}

func TestImageProgressDetailFormatAndTracker(t *testing.T) {
	t.Parallel()

	// 1) FormatProgressBytes 단위/정밀도 검증
	byteCases := []struct {
		in   int64
		want string
	}{
		{-5, "0 B"},
		{0, "0 B"},
		{512, "512 B"},
		{1500, "1.5 kB"},
		{12_400_000, "12.4 MB"},
		{1_250_000_000, "1.25 GB"},
		{2_500_000_000_000, "2.50 TB"},
	}
	for _, tc := range byteCases {
		if got := FormatProgressBytes(tc.in); got != tc.want {
			t.Errorf("FormatProgressBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 2) FormatProgressDetail: Docker Engine v29+ progressDetail 전용, hidecounts, 커스텀 단위, total 미제공, 레거시 폴백, 클램핑
	if got := FormatProgressDetail(&ImageProgressDetail{Current: 1_250_000_000, Total: 2_500_000_000}, ""); !strings.Contains(got, "50.0%") || !strings.Contains(got, "1.25 GB / 2.50 GB") || !strings.Contains(got, "[============>") {
		t.Errorf("FormatProgressDetail(bytes) = %q", got)
	}
	if got := FormatProgressDetail(&ImageProgressDetail{Current: 50, Total: 100, HideCounts: true}, ""); got != "[============>           ]  50.0%" {
		t.Errorf("FormatProgressDetail(hidecounts) = %q", got)
	}
	if got := FormatProgressDetail(&ImageProgressDetail{Current: 2, Total: 4, Units: "layers"}, ""); !strings.Contains(got, "2 / 4 layers") || !strings.Contains(got, "50.0%") {
		t.Errorf("FormatProgressDetail(custom units) = %q", got)
	}
	if got := FormatProgressDetail(&ImageProgressDetail{Current: 128_400_000, Total: 0}, ""); got != "128.4 MB" {
		t.Errorf("FormatProgressDetail(no total) = %q, want '128.4 MB'", got)
	}
	if got := FormatProgressDetail(&ImageProgressDetail{Current: 300, Total: 100}, ""); !strings.Contains(got, "100.0%") || !strings.Contains(got, "[========================]") {
		t.Errorf("FormatProgressDetail(clamp >100%%) = %q", got)
	}
	if got := FormatProgressDetail(&ImageProgressDetail{}, "[===>  ] 3MB/10MB"); got != "[===>  ] 3MB/10MB" {
		t.Errorf("FormatProgressDetail(legacy fallback) = %q", got)
	}

	// 3) FormatImageStreamLine & ErrorMessage 우선순위
	line := FormatImageStreamLine(ImageStreamMessage{
		ID:             "1c14f6d6e602",
		Status:         "Downloading",
		ProgressDetail: &ImageProgressDetail{Current: 500_000_000, Total: 1_000_000_000},
	})
	if !strings.HasPrefix(line, "1c14f6d6e602: Downloading") || !strings.Contains(line, "50.0%") || !strings.Contains(line, "500.0 MB / 1.00 GB") {
		t.Errorf("FormatImageStreamLine = %q", line)
	}
	errMsg := (ImageStreamMessage{
		Error:       "legacy err",
		ErrorDetail: &ImageErrorDetail{Code: 1, Message: "modern v29 error"},
	}).ErrorMessage()
	if errMsg != "modern v29 error" {
		t.Errorf("ErrorMessage(errorDetail priority) = %q", errMsg)
	}
	if legacy := (ImageStreamMessage{Error: "legacy err"}).ErrorMessage(); legacy != "legacy err" {
		t.Errorf("ErrorMessage(legacy fallback) = %q", legacy)
	}

	// 4) PullProgressTracker 전이 검증
	tr := NewPullProgressTracker()
	if badge, changed := tr.Update(ImageStreamMessage{ID: "layerA", Status: "Pulling fs layer"}); !changed || badge != "RUNNING (0/1)" {
		t.Fatalf("step1 = (%q, %v), want ('RUNNING (0/1)', true)", badge, changed)
	}
	if badge, changed := tr.Update(ImageStreamMessage{ID: "layerB", Status: "Pulling fs layer"}); !changed || badge != "RUNNING (0/2)" {
		t.Fatalf("step2 = (%q, %v), want ('RUNNING (0/2)', true)", badge, changed)
	}
	if badge, changed := tr.Update(ImageStreamMessage{
		ID:             "layerA",
		Status:         "Downloading",
		ProgressDetail: &ImageProgressDetail{Current: 50, Total: 100},
	}); !changed || badge != "PULLING 50% (0/2)" {
		t.Fatalf("step3 = (%q, %v), want ('PULLING 50%% (0/2)', true)", badge, changed)
	}
	if _, changed := tr.Update(ImageStreamMessage{
		ID:             "layerA",
		Status:         "Downloading",
		ProgressDetail: &ImageProgressDetail{Current: 50, Total: 100},
	}); changed {
		t.Fatalf("duplicate badge should report changed=false")
	}
	if badge, changed := tr.Update(ImageStreamMessage{ID: "layerA", Status: "Download complete"}); !changed || badge != "RUNNING (0/2)" {
		t.Fatalf("step4 = (%q, %v), want ('RUNNING (0/2)', true)", badge, changed)
	}
	if badge, changed := tr.Update(ImageStreamMessage{
		ID:             "layerA",
		Status:         "Extracting",
		ProgressDetail: &ImageProgressDetail{Current: 75, Total: 100},
	}); !changed || badge != "EXTRACTING 75% (0/2)" {
		t.Fatalf("step5 = (%q, %v), want ('EXTRACTING 75%% (0/2)', true)", badge, changed)
	}
	if badge, changed := tr.Update(ImageStreamMessage{ID: "layerA", Status: "Pull complete"}); !changed || badge != "RUNNING (1/2)" {
		t.Fatalf("step6 = (%q, %v), want ('RUNNING (1/2)', true)", badge, changed)
	}
	if badge, changed := tr.Update(ImageStreamMessage{ID: "layerB", Status: "Already exists"}); !changed || badge != "RUNNING (2/2)" {
		t.Fatalf("step7 = (%q, %v), want ('RUNNING (2/2)', true)", badge, changed)
	}
}
