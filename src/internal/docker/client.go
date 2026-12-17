// =======================================
// @author : parkjunhong77@gmail.com
// @title : Go 표준 net/http over Unix 소켓 경량 Docker Engine API 클라이언트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// DaemonInfo는 Docker Engine GET /info 응답의 핵심 필드입니다.
type DaemonInfo struct {
	ServerVersion   string   `json:"ServerVersion"`
	SecurityOptions []string `json:"SecurityOptions"`
}

// APIPort는 Docker Engine 컨테이너 포트 매핑 응답 구조체입니다.
type APIPort struct {
	IP          string `json:"IP"`
	PrivatePort uint16 `json:"PrivatePort"`
	PublicPort  uint16 `json:"PublicPort"`
	Type        string `json:"Type"`
}

// APIMount는 Docker Engine 컨테이너 마운트 응답 구조체입니다.
type APIMount struct {
	Type        string `json:"Type"`
	Name        string `json:"Name"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
}

// APIContainer는 Docker Engine GET /containers/json 응답 항목입니다.
type APIContainer struct {
	ID              string            `json:"Id"`
	Names           []string          `json:"Names"`
	Image           string            `json:"Image"`
	ImageID         string            `json:"ImageID"`
	Command         string            `json:"Command"`
	Created         int64             `json:"Created"`
	Ports           []APIPort         `json:"Ports"`
	SizeRw          int64             `json:"SizeRw"`
	SizeRootFs      int64             `json:"SizeRootFs"`
	Labels          map[string]string `json:"Labels"`
	State           string            `json:"State"`
	Status          string            `json:"Status"`
	NetworkSettings struct {
		Networks map[string]struct {
			NetworkID string `json:"NetworkID"`
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
	Mounts []APIMount `json:"Mounts"`
}

// APIImage는 Docker Engine GET /images/json 응답 항목입니다.
type APIImage struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
	Created     int64    `json:"Created"`
	Size        int64    `json:"Size"`
	Containers  int64    `json:"Containers"`
}

// APINetworkEndpoint는 Docker Engine 네트워크 연결 컨테이너 상세 항목입니다.
type APINetworkEndpoint struct {
	Name        string `json:"Name"`
	EndpointID  string `json:"EndpointID"`
	MacAddress  string `json:"MacAddress"`
	IPv4Address string `json:"IPv4Address"`
	IPv6Address string `json:"IPv6Address"`
}

// APINetwork는 Docker Engine GET /networks 및 GET /networks/{id} 응답 항목입니다.
type APINetwork struct {
	Name     string `json:"Name"`
	ID       string `json:"Id"`
	Scope    string `json:"Scope"`
	Driver   string `json:"Driver"`
	Internal bool   `json:"Internal"`
	IPAM     struct {
		Config []struct {
			Subnet  string `json:"Subnet"`
			Gateway string `json:"Gateway"`
		} `json:"Config"`
	} `json:"IPAM"`
	Containers map[string]APINetworkEndpoint `json:"Containers"`
	Options    map[string]string             `json:"Options"`
}

// Client는 Unix 도메인 소켓 또는 TCP 엔드포인트를 통해 Docker Engine API를 직접 호출하는 경량 클라이언트입니다.
// 내부 API 버전 캐시는 sync.RWMutex로 보호되며 http.Client는 동시 호출 안전(goroutine-safe)합니다.
type Client struct {
	baseURL      string
	httpClient   *http.Client
	streamClient *http.Client

	verMu      sync.RWMutex
	apiVersion string
}

// NewClient는 지정한 host(예: unix:///var/run/docker.sock, tcp://127.0.0.1:2375)용 Client를 생성합니다.
// host가 비어 있으면 ResolveDockerHost로 자동 감지한 주소를 사용합니다.
func NewClient(host string) (*Client, error) {
	resolved := strings.TrimSpace(host)
	if resolved == "" {
		resolved = ResolveDockerHostURI()
	}

	var baseURL string
	var transport *http.Transport

	switch {
	case strings.HasPrefix(resolved, "unix://"):
		sockPath := strings.TrimPrefix(resolved, "unix://")
		if sockPath == "" {
			return nil, fmt.Errorf("빈 Unix 소켓 경로입니다: %w", ErrDockerUnavailable)
		}
		baseURL = "http://docker"
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", sockPath)
			},
			MaxIdleConns:          16,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		}
	case strings.HasPrefix(resolved, "tcp://"):
		baseURL = "http://" + strings.TrimPrefix(resolved, "tcp://")
		transport = &http.Transport{
			MaxIdleConns:          16,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		}
	case strings.HasPrefix(resolved, "http://") || strings.HasPrefix(resolved, "https://"):
		baseURL = strings.TrimRight(resolved, "/")
		transport = &http.Transport{
			MaxIdleConns:          16,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		}
	default:
		return nil, fmt.Errorf("지원하지 않는 DOCKER_HOST 형식입니다 (%s): %w", resolved, ErrDockerUnavailable)
	}

	streamTransport := transport.Clone()
	streamTransport.ResponseHeaderTimeout = 0

	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   10 * time.Second,
		},
		streamClient: &http.Client{
			Transport: streamTransport,
		},
	}, nil
}

// NewClientWithHTTP는 테스트용 httptest.Server 등 사용자 지정 http.Client로 Client를 생성합니다.
func NewClientWithHTTP(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	streamClient := &http.Client{
		Transport: httpClient.Transport,
	}
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		httpClient:   httpClient,
		streamClient: streamClient,
	}
}

// Ping은 GET /_ping 호출로 데몬 응답 가능 여부를 확인하고 협상된 API 버전을 반환합니다.
func (c *Client) Ping(ctx context.Context) (apiVer string, retErr error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/_ping", nil)
	if err != nil {
		return "", fmt.Errorf("ping 요청 생성 실패: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", classifyTransportError(err)
	}
	defer func() {
		if _, drainErr := io.Copy(io.Discard, resp.Body); drainErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("ping 응답 본문 비우기 실패: %w", drainErr))
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("ping 응답 닫기 실패: %w", closeErr))
		}
	}()

	if resp.StatusCode >= 400 {
		return "", decodeAPIError(resp)
	}
	apiVer = strings.TrimSpace(resp.Header.Get("Api-Version"))
	if apiVer != "" {
		c.verMu.Lock()
		c.apiVersion = apiVer
		c.verMu.Unlock()
	}
	return apiVer, nil
}

// Info는 GET /info 호출로 Docker 데몬의 서버 버전과 SecurityOptions를 조회합니다.
func (c *Client) Info(ctx context.Context) (DaemonInfo, error) {
	var info DaemonInfo
	if err := c.doJSON(ctx, http.MethodGet, "/info", nil, &info); err != nil {
		return DaemonInfo{}, err
	}
	return info, nil
}

// ListContainers는 GET /containers/json 호출로 컨테이너 목록을 조회합니다.
func (c *Client) ListContainers(ctx context.Context, all bool) ([]APIContainer, error) {
	q := url.Values{}
	if all {
		q.Set("all", "true")
	} else {
		q.Set("all", "false")
	}
	var items []APIContainer
	if err := c.doJSON(ctx, http.MethodGet, "/containers/json?"+q.Encode(), nil, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// InspectContainer는 GET /containers/{id}/json 호출로 단일 컨테이너 상세 JSON을 조회합니다.
func (c *Client) InspectContainer(ctx context.Context, id string) (map[string]any, error) {
	var out map[string]any
	path := fmt.Sprintf("/containers/%s/json", url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListImages는 GET /images/json 호출로 로컬 이미지 목록을 조회합니다.
func (c *Client) ListImages(ctx context.Context, all bool) ([]APIImage, error) {
	q := url.Values{}
	if all {
		q.Set("all", "true")
	} else {
		q.Set("all", "false")
	}
	var items []APIImage
	if err := c.doJSON(ctx, http.MethodGet, "/images/json?"+q.Encode(), nil, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// ListBridgeNetworks는 driver=bridge 네트워크를 조회하고, 각 네트워크 상세(/networks/{id})로
// 연결된 컨테이너 엔드포인트(IPv4/MAC) 정보를 보강하여 반환합니다.
func (c *Client) ListBridgeNetworks(ctx context.Context) ([]APINetwork, error) {
	filterBytes, err := json.Marshal(map[string][]string{"driver": {"bridge"}})
	if err != nil {
		return nil, fmt.Errorf("네트워크 필터 직렬화 실패: %w", err)
	}
	q := url.Values{}
	q.Set("filters", string(filterBytes))

	var summaries []APINetwork
	if err := c.doJSON(ctx, http.MethodGet, "/networks?"+q.Encode(), nil, &summaries); err != nil {
		return nil, err
	}

	detailed := make([]APINetwork, 0, len(summaries))
	for _, netSummary := range summaries {
		if netSummary.ID == "" {
			detailed = append(detailed, netSummary)
			continue
		}
		var full APINetwork
		path := fmt.Sprintf("/networks/%s", url.PathEscape(netSummary.ID))
		if err := c.doJSON(ctx, http.MethodGet, path, nil, &full); err != nil {
			// 개별 네트워크 상세 조회가 실패하면 요약 정보를 보존합니다.
			detailed = append(detailed, netSummary)
			continue
		}
		detailed = append(detailed, full)
	}
	return detailed, nil
}

// StreamEvents는 GET /events NDJSON 스트림을 구독해 수신한 Event를 out 채널로 전송합니다.
// ctx가 취소되면 nil을 반환하고 스트림 연결을 안전하게 닫습니다.
func (c *Client) StreamEvents(ctx context.Context, out chan<- Event) error {
	endpoint := c.buildEndpoint("/events")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("events 요청 생성 실패: %w", err)
	}

	resp, err := c.streamClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return classifyTransportError(err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && ctx.Err() == nil {
			// 연결 종료 시점은 스트림 완료 직후이므로 호출 측 오류가 없는 경우에만 무시합니다.
			return
		}
	}()

	if resp.StatusCode >= 400 {
		return decodeAPIError(resp)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case out <- ev:
		}
	}

	if ctx.Err() != nil {
		return nil
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("events 스트림 읽기 오류: %w", err)
	}
	return io.EOF
}

// StreamContainerLogs는 GET /containers/{id}/logs 스트림 응답 본문을 반환합니다.
// 호출자는 반환된 io.ReadCloser를 반드시 닫아야 합니다.
func (c *Client) StreamContainerLogs(ctx context.Context, id string, tail string, follow bool) (io.ReadCloser, error) {
	q := url.Values{}
	q.Set("stdout", "true")
	q.Set("stderr", "true")
	if follow {
		q.Set("follow", "true")
	}
	if strings.TrimSpace(tail) != "" {
		q.Set("tail", strings.TrimSpace(tail))
	}
	endpoint := c.buildEndpoint(fmt.Sprintf("/containers/%s/logs?%s", url.PathEscape(id), q.Encode()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("로그 요청 생성 실패: %w", err)
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, classifyTransportError(err)
	}
	if resp.StatusCode >= 400 {
		apiErr := decodeAPIError(resp)
		if closeErr := resp.Body.Close(); closeErr != nil {
			return nil, errors.Join(apiErr, closeErr)
		}
		return nil, apiErr
	}
	return resp.Body, nil
}

// PullImage는 POST /images/create 스트림으로 이미지를 내려받으며 진행률 JSON 스트림을 반환합니다.
// 호출자는 반환된 io.ReadCloser를 반드시 닫아야 합니다.
func (c *Client) PullImage(ctx context.Context, imageRef string) (io.ReadCloser, error) {
	ref := strings.TrimSpace(imageRef)
	if ref == "" {
		return nil, fmt.Errorf("이미지 참조가 비어 있습니다: %w", ErrAPIError)
	}
	q := url.Values{}
	q.Set("fromImage", ref)
	endpoint := c.buildEndpoint("/images/create?" + q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("이미지 Pull 요청 생성 실패: %w", err)
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, classifyTransportError(err)
	}
	if resp.StatusCode >= 400 {
		apiErr := decodeAPIError(resp)
		if closeErr := resp.Body.Close(); closeErr != nil {
			return nil, errors.Join(apiErr, closeErr)
		}
		return nil, apiErr
	}
	return resp.Body, nil
}

// LoadImage는 POST /images/load?quiet=false 스트림으로 로컬 tar/tar.gz/tgz/tar.xz/tar.bz2 아카이브를
// Docker Engine에 등록하고 데몬 진행률/결과 NDJSON 스트림을 반환합니다.
// 호출자는 반환된 io.ReadCloser를 반드시 닫아야 합니다.
func (c *Client) LoadImage(ctx context.Context, archive io.Reader) (io.ReadCloser, error) {
	if archive == nil {
		return nil, fmt.Errorf("로드할 이미지 아카이브 스트림이 비어 있습니다: %w", ErrAPIError)
	}
	endpoint := c.buildEndpoint("/images/load?quiet=false")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, archive)
	if err != nil {
		return nil, fmt.Errorf("이미지 Load 요청 생성 실패: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-tar")

	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, classifyTransportError(err)
	}
	if resp.StatusCode >= 400 {
		apiErr := decodeAPIError(resp)
		if closeErr := resp.Body.Close(); closeErr != nil {
			return nil, errors.Join(apiErr, closeErr)
		}
		return nil, apiErr
	}
	return resp.Body, nil
}

// TagImage는 POST /images/{name}/tag 호출로 로컬 이미지에 추가 Repository:Tag 별칭을 부여합니다.
func (c *Client) TagImage(ctx context.Context, sourceRef, repo, tag string) error {
	src := strings.TrimSpace(sourceRef)
	r := strings.TrimSpace(repo)
	t := strings.TrimSpace(tag)
	if src == "" || r == "" {
		return fmt.Errorf("태그 대상 이미지 또는 Repository가 비어 있습니다: %w", ErrInvalidImageRef)
	}
	q := url.Values{}
	q.Set("repo", r)
	if t != "" {
		q.Set("tag", t)
	}
	path := fmt.Sprintf("/images/%s/tag?%s", url.PathEscape(src), q.Encode())
	return c.doJSON(ctx, http.MethodPost, path, nil, nil)
}

// CreateBridgeNetwork는 POST /networks/create 호출로 새 브릿지 네트워크를 생성하고 ID를 반환합니다.
func (c *Client) CreateBridgeNetwork(ctx context.Context, name, bridgeDev, subnet, gateway string) (string, error) {
	options := map[string]string{}
	if dev := strings.TrimSpace(bridgeDev); dev != "" {
		options["com.docker.network.bridge.name"] = dev
	}
	body := map[string]any{
		"Name":   strings.TrimSpace(name),
		"Driver": "bridge",
		"IPAM": map[string]any{
			"Config": []map[string]string{
				{
					"Subnet":  strings.TrimSpace(subnet),
					"Gateway": strings.TrimSpace(gateway),
				},
			},
		},
		"Options": options,
	}
	var resp struct {
		ID string `json:"Id"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/networks/create", body, &resp); err != nil {
		return "", err
	}
	return resp.ID, nil
}

// RemoveNetwork는 DELETE /networks/{id} 호출로 네트워크를 삭제합니다.
func (c *Client) RemoveNetwork(ctx context.Context, id string) error {
	path := fmt.Sprintf("/networks/%s", url.PathEscape(id))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// ConnectNetwork는 POST /networks/{id}/connect 호출로 컨테이너를 네트워크에 연결합니다.
func (c *Client) ConnectNetwork(ctx context.Context, netID, containerID string, aliases []string, ipv4 string) error {
	epCfg := map[string]any{}
	if len(aliases) > 0 {
		epCfg["Aliases"] = aliases
	}
	if ip := strings.TrimSpace(ipv4); ip != "" {
		epCfg["IPAMConfig"] = map[string]string{
			"IPv4Address": ip,
		}
	}
	body := map[string]any{
		"Container":      containerID,
		"EndpointConfig": epCfg,
	}
	path := fmt.Sprintf("/networks/%s/connect", url.PathEscape(netID))
	return c.doJSON(ctx, http.MethodPost, path, body, nil)
}

// DisconnectNetwork는 POST /networks/{id}/disconnect 호출로 컨테이너를 네트워크에서 분리합니다.
func (c *Client) DisconnectNetwork(ctx context.Context, netID, containerID string, force bool) error {
	body := map[string]any{
		"Container": containerID,
		"Force":     force,
	}
	path := fmt.Sprintf("/networks/%s/disconnect", url.PathEscape(netID))
	return c.doJSON(ctx, http.MethodPost, path, body, nil)
}

func (c *Client) buildEndpoint(path string) string {
	c.verMu.RLock()
	ver := c.apiVersion
	c.verMu.RUnlock()

	if ver != "" && !strings.HasPrefix(path, "/v") && path != "/_ping" {
		return fmt.Sprintf("%s/v%s%s", c.baseURL, ver, path)
	}
	return c.baseURL + path
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, dst any) (retErr error) {
	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("요청 JSON 직렬화 실패 (%s %s): %w", method, path, err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.buildEndpoint(path), bodyReader)
	if err != nil {
		return fmt.Errorf("HTTP 요청 생성 실패 (%s %s): %w", method, path, err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return classifyTransportError(err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("응답 본문 닫기 실패 (%s %s): %w", method, path, closeErr))
		}
	}()

	if apiVer := strings.TrimSpace(resp.Header.Get("Api-Version")); apiVer != "" {
		c.verMu.Lock()
		if c.apiVersion == "" {
			c.apiVersion = apiVer
		}
		c.verMu.Unlock()
	}

	if resp.StatusCode >= 400 {
		return decodeAPIError(resp)
	}

	if dst == nil || resp.StatusCode == http.StatusNoContent {
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			return fmt.Errorf("응답 본문 비우기 실패 (%s %s): %w", method, path, err)
		}
		return nil
	}

	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("응답 JSON 디코딩 실패 (%s %s): %w", method, path, err)
	}
	return nil
}

func classifyTransportError(err error) error {
	if errors.Is(err, os.ErrPermission) || strings.Contains(strings.ToLower(err.Error()), "permission denied") {
		return fmt.Errorf("%w (%v)", ErrPermissionDenied, err)
	}
	return fmt.Errorf("%w (%v)", ErrDockerUnavailable, err)
}

func decodeAPIError(resp *http.Response) error {
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if readErr != nil {
		return fmt.Errorf("%w (HTTP %d): 응답 읽기 실패: %v", ErrAPIError, resp.StatusCode, readErr)
	}
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil && strings.TrimSpace(payload.Message) != "" {
		return fmt.Errorf("%w (HTTP %d): %s", ErrAPIError, resp.StatusCode, strings.TrimSpace(payload.Message))
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("%w (HTTP %d): %s", ErrAPIError, resp.StatusCode, msg)
}
