// =======================================
// @author : parkjunhong77@gmail.com
// @title : Docker 이미지 Pull/Delete 검증, 중복 탐지 및 로그 스트림 디멀티플렉서
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	imageRefRegex        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,255}$`)
	dockerPullPrefixRe   = regexp.MustCompile(`(?i)^(?:sudo\s+)?docker\s+(?:image\s+)?pull\s+`)
	badColonSHA256Re     = regexp.MustCompile(`(?i):sha256:[0-9a-f]+$`)
	suspiciousSHA256TagR = regexp.MustCompile(`(?i)^sha256-[0-9a-f]{16,}$`)
)

// ErrInvalidImageRef는 이미지 Pull/Delete 대상 참조 문자열이 규격에 맞지 않을 때 반환됩니다.
var ErrInvalidImageRef = errors.New("유효하지 않은 이미지 참조입니다")

// ErrImageInUse는 컨테이너가 사용 중인(EXTRA=U) 이미지 삭제를 시도할 때 반환됩니다.
var ErrImageInUse = errors.New("사용 중인 이미지(EXTRA=U)는 삭제할 수 없습니다")

// NormalizeImageRef는 이미지 참조 문자열을 (정규화 전체 ref, repository, tag)로 분리합니다.
// 태그가 생략된 경우 ':latest'를 기본 태그로 부여합니다.
func NormalizeImageRef(rawRef string) (fullRef, repo, tag string) {
	ref := strings.TrimSpace(rawRef)
	if atIdx := strings.IndexByte(ref, '@'); atIdx >= 0 {
		return ref, ref[:atIdx], ref[atIdx:]
	}
	lastSlash := strings.LastIndexByte(ref, '/')
	lastColon := strings.LastIndexByte(ref, ':')
	if lastColon > lastSlash {
		return ref, ref[:lastColon], ref[lastColon+1:]
	}
	return ref + ":latest", ref, "latest"
}

// IsSuspiciousSHA256Tag는 GHCR 등의 OCI/Cosign 메타데이터 태그(':sha256-<hex>') 형태인지 판별합니다.
func IsSuspiciousSHA256Tag(tag string) bool {
	return suspiciousSHA256TagR.MatchString(strings.TrimSpace(tag))
}

// ValidateImagePullRef는 사용자 입력에서 'docker pull ' 접두어를 제거하고 유효성을 검증한 뒤
// (정규화 ref, repository, tag, error)를 반환합니다.
func ValidateImagePullRef(rawRef string) (fullRef, repo, tag string, err error) {
	ref := strings.TrimSpace(dockerPullPrefixRe.ReplaceAllString(strings.TrimSpace(rawRef), ""))
	if ref == "" {
		return "", "", "", fmt.Errorf("다운로드할 이미지 이름(예: nginx:latest)을 입력해 주세요: %w", ErrInvalidImageRef)
	}
	for _, r := range ref {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return "", "", "", fmt.Errorf("이미지 이름에 공백을 포함할 수 없습니다: %w", ErrInvalidImageRef)
		}
	}
	if badColonSHA256Re.MatchString(ref) {
		return "", "", "", fmt.Errorf("다이제스트 참조는 ':' 대신 '@sha256:...' 형식을 사용해야 합니다: %w", ErrInvalidImageRef)
	}
	if !imageRefRegex.MatchString(ref) {
		return "", "", "", fmt.Errorf("유효하지 않은 이미지 참조 형식입니다: %w", ErrInvalidImageRef)
	}
	fullRef, repo, tag = NormalizeImageRef(ref)
	if repo == "" || tag == "" || tag == "@" {
		return "", "", "", fmt.Errorf("Repository 또는 Tag/Digest 형식이 올바르지 않습니다: %w", ErrInvalidImageRef)
	}
	return fullRef, repo, tag, nil
}

// FindExistingImage는 로컬 이미지 목록에서 동일한 repository:tag가 이미 존재하는지 확인합니다.
func FindExistingImage(images []ImageRecord, repo, tag string) *ImageRecord {
	normRepo := stripDockerHubPrefix(repo)
	for i := range images {
		if stripDockerHubPrefix(images[i].Repository) == normRepo && images[i].Tag == tag {
			found := images[i]
			return &found
		}
	}
	return nil
}

// BuildImageDeleteArgs는 미사용 이미지 삭제용 docker CLI 인자 슬라이스를 생성합니다.
// 사용 중인 이미지(EXTRA == "U" 또는 Containers > 0)는 ErrImageInUse를 반환하여 보호합니다.
func BuildImageDeleteArgs(img ImageRecord) ([]string, error) {
	if img.Extra == "U" {
		return nil, fmt.Errorf("%w: %s:%s", ErrImageInUse, img.Repository, img.Tag)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(img.Containers)); err == nil && n > 0 {
		return nil, fmt.Errorf("%w: %s:%s", ErrImageInUse, img.Repository, img.Tag)
	}
	if img.Repository != "" && img.Repository != "<none>" && img.Tag != "" && img.Tag != "<none>" {
		return []string{"docker", "image", "rm", fmt.Sprintf("%s:%s", img.Repository, img.Tag)}, nil
	}
	targetID := img.IDShort
	if targetID == "" {
		targetID = img.IDFull
	}
	if targetID == "" {
		return nil, fmt.Errorf("삭제할 이미지 식별자가 유효하지 않습니다: %w", ErrInvalidImageRef)
	}
	return []string{"docker", "image", "rm", targetID}, nil
}

// DemuxLogReader는 Docker Engine /containers/{id}/logs 응답 스트림에서
// 8바이트 멀티플렉스 프레임 헤더가 있으면 자동으로 제거하고 줄 단위로 onLine 콜백을 호출합니다.
// TTY 컨테이너의 원시 텍스트 스트림도 자동으로 감지하여 동일하게 줄 단위로 전달합니다.
func DemuxLogReader(r io.Reader, onLine func(line string)) error {
	if r == nil || onLine == nil {
		return nil
	}
	br := bufio.NewReaderSize(r, 32*1024)
	hdr, err := br.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	if len(hdr) == 8 && isDockerMuxHeader(hdr) {
		return readMuxedLogStream(br, onLine)
	}
	return readRawLogStream(br, onLine)
}

func isDockerMuxHeader(hdr []byte) bool {
	if len(hdr) < 8 {
		return false
	}
	if hdr[0] > 2 || hdr[1] != 0 || hdr[2] != 0 || hdr[3] != 0 {
		return false
	}
	size := binary.BigEndian.Uint32(hdr[4:8])
	return size > 0 && size <= 16*1024*1024
}

func readMuxedLogStream(br *bufio.Reader, onLine func(line string)) error {
	var header [8]byte
	var pending bytes.Buffer

	emitChunk := func(chunk []byte) {
		for _, b := range chunk {
			if b == '\n' {
				line := strings.TrimSuffix(pending.String(), "\r")
				onLine(line)
				pending.Reset()
				continue
			}
			pending.WriteByte(b)
		}
	}

	for {
		if _, err := io.ReadFull(br, header[:]); err != nil {
			if pending.Len() > 0 {
				onLine(strings.TrimSuffix(pending.String(), "\r"))
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		frameLen := binary.BigEndian.Uint32(header[4:8])
		if frameLen == 0 {
			continue
		}
		if frameLen > 16*1024*1024 {
			return fmt.Errorf("비정상 Docker 로그 프레임 크기: %d", frameLen)
		}
		buf := make([]byte, frameLen)
		if _, err := io.ReadFull(br, buf); err != nil {
			if pending.Len() > 0 {
				onLine(strings.TrimSuffix(pending.String(), "\r"))
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		emitChunk(buf)
	}
}

func readRawLogStream(br *bufio.Reader, onLine func(line string)) error {
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for scanner.Scan() {
		onLine(strings.TrimSuffix(scanner.Text(), "\r"))
	}
	return scanner.Err()
}

func stripDockerHubPrefix(repo string) string {
	r := strings.TrimSpace(repo)
	for _, prefix := range []string{
		"docker.io/library/",
		"index.docker.io/library/",
		"library/",
		"docker.io/",
		"index.docker.io/",
	} {
		if strings.HasPrefix(r, prefix) {
			return r[len(prefix):]
		}
	}
	return r
}
