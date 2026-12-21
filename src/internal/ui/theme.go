// =======================================
// @author : parkjunhong77@gmail.com
// @title : 24-bit TrueColor 시맨틱 테마 4종 및 16색 폴백 팔레트
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// =======================================

// Package ui는 tcell 기반 24-bit TrueColor 테마, 반응형 레이아웃 엔진, 이미지 트리 그룹화,
// 자연 정렬 및 4패널 대시보드([1]~[4]) 순수 렌더링 계층을 제공합니다.
package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/parkjunhong/dockmon/src/internal/config"
)

// FileVersion은 동일 패키지에 대한 당일 커밋 순번 기반 버전(YYYY.MM.DD.N)입니다.
const FileVersion = "2026.12.21.1"

// Theme는 대시보드 전역 UI 요소에 적용하는 시맨틱 tcell.Style 토큰 집합입니다.
// 순수 값 구조체이므로 여러 고루틴에서 안전하게 읽을 수 있습니다.
type Theme struct {
	Name               string
	Base               tcell.Style
	Header             tcell.Style
	HeaderErr          tcell.Style
	HeaderHost         tcell.Style
	HeaderHostErr      tcell.Style
	HeaderIssues       tcell.Style
	HeaderIssuesErr    tcell.Style
	Footer             tcell.Style
	FooterAuthorCap    tcell.Style
	FooterAuthor       tcell.Style
	BorderFocus        tcell.Style
	Border             tcell.Style
	BorderHover        tcell.Style
	TabActive          tcell.Style
	TabUnfocusedActive tcell.Style
	TabInactive        tcell.Style
	ColHeader          tcell.Style
	RowSelected        tcell.Style
	RowSelectedDim     tcell.Style
	StatusUp           tcell.Style
	StatusWarn         tcell.Style
	StatusDown         tcell.Style
	TrafficActive      tcell.Style
	ActionBar          tcell.Style
	ActionOK           tcell.Style
	ActionWarn         tcell.Style
	ActionErr          tcell.Style
	Dim                tcell.Style
	DropPreview        tcell.Style
	ModalBg            tcell.Style
}

// ResolveTheme는 설정 테마 이름에 대응하는 Theme를 반환합니다.
// 알 수 없는 이름이 주어지면 기본 테마(tokyo-night)를 반환합니다.
func ResolveTheme(name string) Theme {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case config.ThemeCatppuccinMocha:
		return themeCatppuccinMocha()
	case config.ThemeHighContrast:
		return themeHighContrast()
	case config.ThemeClassic:
		return themeClassic()
	default:
		return themeTokyoNight()
	}
}

func themeTokyoNight() Theme {
	base := tcell.StyleDefault.Foreground(tcell.NewRGBColor(0xc0, 0xca, 0xf5))
	hdrBg := tcell.NewRGBColor(0x1a, 0x1b, 0x26)
	hdrFg := tcell.NewRGBColor(0x7a, 0xa2, 0xf7)
	errRed := tcell.NewRGBColor(0xf7, 0x76, 0x8e)
	green := tcell.NewRGBColor(0x9e, 0xce, 0x6a)
	yellow := tcell.NewRGBColor(0xe0, 0xaf, 0x68)
	cyan := tcell.NewRGBColor(0x7d, 0xcf, 0xff)
	dimFg := tcell.NewRGBColor(0x56, 0x5f, 0x89)
	darkFg := tcell.NewRGBColor(0x15, 0x16, 0x1e)
	selBg := tcell.NewRGBColor(0x28, 0x34, 0x57)
	selDimBg := tcell.NewRGBColor(0x24, 0x28, 0x3b)

	return Theme{
		Name:               config.ThemeTokyoNight,
		Base:               base,
		Header:             tcell.StyleDefault.Background(hdrBg).Foreground(hdrFg).Bold(true),
		HeaderErr:          tcell.StyleDefault.Background(errRed).Foreground(tcell.ColorWhite).Bold(true),
		HeaderHost:         tcell.StyleDefault.Background(hdrBg).Foreground(yellow).Bold(true),
		HeaderHostErr:      tcell.StyleDefault.Background(errRed).Foreground(yellow).Bold(true),
		HeaderIssues:       tcell.StyleDefault.Background(errRed).Foreground(tcell.ColorWhite).Bold(true),
		HeaderIssuesErr:    tcell.StyleDefault.Background(yellow).Foreground(darkFg).Bold(true),
		Footer:             tcell.StyleDefault.Background(hdrBg).Foreground(tcell.NewRGBColor(0xa9, 0xb1, 0xd6)),
		FooterAuthorCap:    tcell.StyleDefault.Background(hdrBg).Foreground(yellow),
		FooterAuthor:       tcell.StyleDefault.Background(yellow).Foreground(darkFg).Bold(true),
		BorderFocus:        tcell.StyleDefault.Foreground(cyan).Bold(true),
		Border:             tcell.StyleDefault.Foreground(tcell.NewRGBColor(0x41, 0x48, 0x68)),
		BorderHover:        tcell.StyleDefault.Foreground(yellow).Bold(true),
		TabActive:          tcell.StyleDefault.Background(green).Foreground(darkFg).Bold(true),
		TabUnfocusedActive: tcell.StyleDefault.Background(selDimBg).Foreground(cyan).Bold(true),
		TabInactive:        tcell.StyleDefault.Foreground(dimFg),
		ColHeader:          tcell.StyleDefault.Foreground(hdrFg).Bold(true),
		RowSelected:        tcell.StyleDefault.Background(selBg).Foreground(tcell.NewRGBColor(0xc0, 0xca, 0xf5)).Bold(true),
		RowSelectedDim:     tcell.StyleDefault.Background(selDimBg).Foreground(tcell.NewRGBColor(0xa9, 0xb1, 0xd6)),
		StatusUp:           tcell.StyleDefault.Foreground(green),
		StatusWarn:         tcell.StyleDefault.Foreground(yellow),
		StatusDown:         tcell.StyleDefault.Foreground(errRed),
		TrafficActive:      tcell.StyleDefault.Foreground(cyan).Bold(true),
		ActionBar:          tcell.StyleDefault.Background(selDimBg).Foreground(tcell.NewRGBColor(0xa9, 0xb1, 0xd6)),
		ActionOK:           tcell.StyleDefault.Background(selDimBg).Foreground(green).Bold(true),
		ActionWarn:         tcell.StyleDefault.Background(selDimBg).Foreground(yellow).Bold(true),
		ActionErr:          tcell.StyleDefault.Background(selDimBg).Foreground(errRed).Bold(true),
		Dim:                tcell.StyleDefault.Foreground(dimFg),
		DropPreview:        tcell.StyleDefault.Background(tcell.NewRGBColor(0x2e, 0x3c, 0x64)).Foreground(tcell.ColorWhite).Bold(true),
		ModalBg:            tcell.StyleDefault.Background(hdrBg).Foreground(tcell.NewRGBColor(0xc0, 0xca, 0xf5)),
	}
}

func themeCatppuccinMocha() Theme {
	base := tcell.StyleDefault.Foreground(tcell.NewRGBColor(0xcd, 0xd6, 0xf4))
	hdrBg := tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	blue := tcell.NewRGBColor(0x89, 0xb4, 0xfa)
	red := tcell.NewRGBColor(0xf3, 0x8b, 0xa8)
	green := tcell.NewRGBColor(0xa6, 0xe3, 0xa1)
	yellow := tcell.NewRGBColor(0xf9, 0xe2, 0xaf)
	sky := tcell.NewRGBColor(0x89, 0xdc, 0xeb)
	dimFg := tcell.NewRGBColor(0x6c, 0x70, 0x86)
	crust := tcell.NewRGBColor(0x11, 0x11, 0x1b)
	selBg := tcell.NewRGBColor(0x31, 0x32, 0x44)
	selDimBg := tcell.NewRGBColor(0x24, 0x27, 0x3a)

	return Theme{
		Name:               config.ThemeCatppuccinMocha,
		Base:               base,
		Header:             tcell.StyleDefault.Background(hdrBg).Foreground(blue).Bold(true),
		HeaderErr:          tcell.StyleDefault.Background(red).Foreground(crust).Bold(true),
		HeaderHost:         tcell.StyleDefault.Background(hdrBg).Foreground(yellow).Bold(true),
		HeaderHostErr:      tcell.StyleDefault.Background(red).Foreground(yellow).Bold(true),
		HeaderIssues:       tcell.StyleDefault.Background(red).Foreground(crust).Bold(true),
		HeaderIssuesErr:    tcell.StyleDefault.Background(yellow).Foreground(crust).Bold(true),
		Footer:             tcell.StyleDefault.Background(hdrBg).Foreground(tcell.NewRGBColor(0xba, 0xc2, 0xde)),
		FooterAuthorCap:    tcell.StyleDefault.Background(hdrBg).Foreground(yellow),
		FooterAuthor:       tcell.StyleDefault.Background(yellow).Foreground(crust).Bold(true),
		BorderFocus:        tcell.StyleDefault.Foreground(sky).Bold(true),
		Border:             tcell.StyleDefault.Foreground(tcell.NewRGBColor(0x45, 0x47, 0x5a)),
		BorderHover:        tcell.StyleDefault.Foreground(yellow).Bold(true),
		TabActive:          tcell.StyleDefault.Background(green).Foreground(crust).Bold(true),
		TabUnfocusedActive: tcell.StyleDefault.Background(selDimBg).Foreground(sky).Bold(true),
		TabInactive:        tcell.StyleDefault.Foreground(dimFg),
		ColHeader:          tcell.StyleDefault.Foreground(blue).Bold(true),
		RowSelected:        tcell.StyleDefault.Background(selBg).Foreground(tcell.NewRGBColor(0xcd, 0xd6, 0xf4)).Bold(true),
		RowSelectedDim:     tcell.StyleDefault.Background(selDimBg).Foreground(tcell.NewRGBColor(0xba, 0xc2, 0xde)),
		StatusUp:           tcell.StyleDefault.Foreground(green),
		StatusWarn:         tcell.StyleDefault.Foreground(yellow),
		StatusDown:         tcell.StyleDefault.Foreground(red),
		TrafficActive:      tcell.StyleDefault.Foreground(sky).Bold(true),
		ActionBar:          tcell.StyleDefault.Background(selDimBg).Foreground(tcell.NewRGBColor(0xba, 0xc2, 0xde)),
		ActionOK:           tcell.StyleDefault.Background(selDimBg).Foreground(green).Bold(true),
		ActionWarn:         tcell.StyleDefault.Background(selDimBg).Foreground(yellow).Bold(true),
		ActionErr:          tcell.StyleDefault.Background(selDimBg).Foreground(red).Bold(true),
		Dim:                tcell.StyleDefault.Foreground(dimFg),
		DropPreview:        tcell.StyleDefault.Background(tcell.NewRGBColor(0x45, 0x47, 0x5a)).Foreground(tcell.ColorWhite).Bold(true),
		ModalBg:            tcell.StyleDefault.Background(hdrBg).Foreground(tcell.NewRGBColor(0xcd, 0xd6, 0xf4)),
	}
}

func themeHighContrast() Theme {
	return Theme{
		Name:               config.ThemeHighContrast,
		Base:               tcell.StyleDefault.Foreground(tcell.ColorWhite),
		Header:             tcell.StyleDefault.Background(tcell.ColorNavy).Foreground(tcell.ColorWhite).Bold(true),
		HeaderErr:          tcell.StyleDefault.Background(tcell.ColorRed).Foreground(tcell.ColorWhite).Bold(true),
		HeaderHost:         tcell.StyleDefault.Background(tcell.ColorNavy).Foreground(tcell.ColorYellow).Bold(true),
		HeaderHostErr:      tcell.StyleDefault.Background(tcell.ColorRed).Foreground(tcell.ColorYellow).Bold(true),
		HeaderIssues:       tcell.StyleDefault.Background(tcell.ColorRed).Foreground(tcell.ColorWhite).Bold(true),
		HeaderIssuesErr:    tcell.StyleDefault.Background(tcell.ColorYellow).Foreground(tcell.ColorBlack).Bold(true),
		Footer:             tcell.StyleDefault.Background(tcell.ColorNavy).Foreground(tcell.ColorWhite),
		FooterAuthorCap:    tcell.StyleDefault.Background(tcell.ColorNavy).Foreground(tcell.ColorYellow),
		FooterAuthor:       tcell.StyleDefault.Background(tcell.ColorYellow).Foreground(tcell.ColorBlack).Bold(true),
		BorderFocus:        tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		Border:             tcell.StyleDefault.Foreground(tcell.ColorSilver),
		BorderHover:        tcell.StyleDefault.Foreground(tcell.ColorYellow).Bold(true),
		TabActive:          tcell.StyleDefault.Background(tcell.ColorLime).Foreground(tcell.ColorBlack).Bold(true),
		TabUnfocusedActive: tcell.StyleDefault.Background(tcell.ColorTeal).Foreground(tcell.ColorWhite).Bold(true),
		TabInactive:        tcell.StyleDefault.Foreground(tcell.ColorSilver),
		ColHeader:          tcell.StyleDefault.Foreground(tcell.ColorYellow).Bold(true),
		RowSelected:        tcell.StyleDefault.Background(tcell.ColorWhite).Foreground(tcell.ColorBlack).Bold(true),
		RowSelectedDim:     tcell.StyleDefault.Background(tcell.ColorGray).Foreground(tcell.ColorWhite),
		StatusUp:           tcell.StyleDefault.Foreground(tcell.ColorLime).Bold(true),
		StatusWarn:         tcell.StyleDefault.Foreground(tcell.ColorYellow).Bold(true),
		StatusDown:         tcell.StyleDefault.Foreground(tcell.ColorRed).Bold(true),
		TrafficActive:      tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		ActionBar:          tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorWhite),
		ActionOK:           tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorLime).Bold(true),
		ActionWarn:         tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorYellow).Bold(true),
		ActionErr:          tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorRed).Bold(true),
		Dim:                tcell.StyleDefault.Foreground(tcell.ColorSilver),
		DropPreview:        tcell.StyleDefault.Background(tcell.ColorBlue).Foreground(tcell.ColorWhite).Bold(true),
		ModalBg:            tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorWhite),
	}
}

func themeClassic() Theme {
	return Theme{
		Name:               config.ThemeClassic,
		Base:               tcell.StyleDefault,
		Header:             tcell.StyleDefault.Background(tcell.ColorTeal).Foreground(tcell.ColorBlack).Bold(true),
		HeaderErr:          tcell.StyleDefault.Background(tcell.ColorMaroon).Foreground(tcell.ColorWhite).Bold(true),
		HeaderHost:         tcell.StyleDefault.Background(tcell.ColorTeal).Foreground(tcell.ColorYellow).Bold(true),
		HeaderHostErr:      tcell.StyleDefault.Background(tcell.ColorMaroon).Foreground(tcell.ColorYellow).Bold(true),
		HeaderIssues:       tcell.StyleDefault.Background(tcell.ColorMaroon).Foreground(tcell.ColorWhite).Bold(true),
		HeaderIssuesErr:    tcell.StyleDefault.Background(tcell.ColorOlive).Foreground(tcell.ColorBlack).Bold(true),
		Footer:             tcell.StyleDefault.Background(tcell.ColorTeal).Foreground(tcell.ColorBlack),
		FooterAuthorCap:    tcell.StyleDefault.Background(tcell.ColorTeal).Foreground(tcell.ColorOlive),
		FooterAuthor:       tcell.StyleDefault.Background(tcell.ColorOlive).Foreground(tcell.ColorBlack).Bold(true),
		BorderFocus:        tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		Border:             tcell.StyleDefault.Foreground(tcell.ColorGray),
		BorderHover:        tcell.StyleDefault.Foreground(tcell.ColorYellow).Bold(true),
		TabActive:          tcell.StyleDefault.Background(tcell.ColorGreen).Foreground(tcell.ColorBlack).Bold(true),
		TabUnfocusedActive: tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		TabInactive:        tcell.StyleDefault.Foreground(tcell.ColorGray),
		ColHeader:          tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		RowSelected:        tcell.StyleDefault.Reverse(true).Bold(true),
		RowSelectedDim:     tcell.StyleDefault.Reverse(true),
		StatusUp:           tcell.StyleDefault.Foreground(tcell.ColorGreen),
		StatusWarn:         tcell.StyleDefault.Foreground(tcell.ColorYellow),
		StatusDown:         tcell.StyleDefault.Foreground(tcell.ColorRed),
		TrafficActive:      tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true),
		ActionBar:          tcell.StyleDefault,
		ActionOK:           tcell.StyleDefault.Foreground(tcell.ColorGreen).Bold(true),
		ActionWarn:         tcell.StyleDefault.Foreground(tcell.ColorYellow).Bold(true),
		ActionErr:          tcell.StyleDefault.Foreground(tcell.ColorRed).Bold(true),
		Dim:                tcell.StyleDefault.Foreground(tcell.ColorGray),
		DropPreview:        tcell.StyleDefault.Background(tcell.ColorNavy).Foreground(tcell.ColorWhite).Bold(true),
		ModalBg:            tcell.StyleDefault.Background(tcell.ColorBlack).Foreground(tcell.ColorWhite),
	}
}
