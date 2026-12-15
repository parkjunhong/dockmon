// =======================================
// @author : parkjunhong77@gmail.com
// @title : 모달 공통 배치(좌측 대시보드 경계 엄수) 및 줄바꿈 유틸리티
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// computeModalRect는 좌측 대시보드 영역 폭(areaW) 내부에 중앙 정렬된 모달 PanelRect를 계산합니다.
// areaW가 0 이하이면 전체 화면 폭을 사용하며, [5] 터미널이 열린 상태에서도 절대 침범하지 않습니다.
func computeModalRect(screen tcell.Screen, areaW, desiredW, desiredH int) PanelRect {
	sw, sh := screen.Size()
	availW := sw
	if areaW > 0 && areaW < sw {
		availW = areaW
	}
	availW = maxInt(20, availW)
	availH := maxInt(8, sh-2)

	mw := minInt(availW, maxInt(minInt(availW, 44), minInt(availW-2, desiredW)))
	mh := minInt(availH, maxInt(7, desiredH))
	mx := maxInt(0, (availW-mw)/2)
	my := maxInt(1, (sh-mh)/2)
	return PanelRect{Y: my, X: mx, H: mh, W: mw}
}

// WrapDisplayText는 Unicode 셀 폭 기준으로 문자열을 maxW 폭 이하의 줄 슬라이스로 분할합니다.
func WrapDisplayText(text string, maxW int) []string {
	if maxW < 4 {
		maxW = 4
	}
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		clean := SanitizeText(raw)
		if clean == "" {
			out = append(out, "")
			continue
		}
		if DisplayWidth(clean) <= maxW {
			out = append(out, clean)
			continue
		}
		var cur strings.Builder
		curW := 0
		g := uniseg.NewGraphemes(clean)
		for g.Next() {
			cluster := g.Str()
			cw := g.Width()
			if curW+cw > maxW && curW > 0 {
				out = append(out, cur.String())
				cur.Reset()
				curW = 0
			}
			cur.WriteString(cluster)
			curW += cw
		}
		if cur.Len() > 0 {
			out = append(out, cur.String())
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// normalizeModalRune은 모달 내 단축키(y/n/q/u/d/r 등)에도 한글 2벌식 자모를 지원하기 위한 경량 변환입니다.
func normalizeModalShortcut(r rune) rune {
	switch r {
	case 'ㅂ':
		return 'q'
	case 'ㅛ':
		return 'y'
	case 'ㅜ':
		return 'n'
	case 'ㄱ':
		return 'r'
	case 'ㅕ':
		return 'u'
	case 'ㅇ':
		return 'd'
	case 'ㅐ':
		return 'o'
	case 'ㅓ':
		return 'j'
	case 'ㅏ':
		return 'k'
	case 'ㅗ':
		return 'h'
	case 'ㅣ':
		return 'l'
	case 'ㄹ':
		return 'f'
	default:
		return r
	}
}
