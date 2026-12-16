// =======================================
// @author : parkjunhong77@gmail.com
// @title : [2] IMAGES 리포지토리 트리 그룹화 및 표시 행 변환기
// @license : Apache License 2.0
// @since : 2026-12-15
// @desc : support macOS 11.2.3, Ubuntu 18.04 or higher, RockyOS 8 or higher
// @installation :
// 1. `$HOME/bin/scriptctl` 또는 `/usr/local/bin/scriptctl` 도구를 통해 설치하십시오.
// =======================================

package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/parkjunhong/dockmon/src/internal/docker"
	"github.com/parkjunhong/dockmon/src/internal/network"
)

// ImageDisplayRow는 [2] IMAGES 테이블의 표시 행(단일 이미지, 트리 그룹 헤더, 트리 자식 태그)을 표현합니다.
type ImageDisplayRow struct {
	IsGroupHeader  bool
	GroupRepo      string
	TagCount       int
	Collapsed      bool
	TreePrefix     string
	Image          *docker.ImageRecord
	SummarySize    string
	SummaryExtra   string
	SummaryCreated string
}

// GetField는 이미지 테이블 컬럼 키(REPOSITORY, TAG, DISK_USAGE 등)에 대응하는 표시 문자열을 반환합니다.
func (r ImageDisplayRow) GetField(key string) string {
	if r.IsGroupHeader {
		icon := "▾"
		if r.Collapsed {
			icon = "▸"
		}
		created := r.SummaryCreated
		if created == "" {
			created = "-"
		}
		switch key {
		case "REPOSITORY":
			return fmt.Sprintf("%s %s", icon, r.GroupRepo)
		case "TAG":
			return fmt.Sprintf("(%d tags)", r.TagCount)
		case "ID":
			return "-"
		case "CREATED":
			return created
		case "DISK_USAGE", "SIZE":
			return r.SummarySize
		case "EXTRA":
			return r.SummaryExtra
		default:
			return ""
		}
	}
	if r.Image == nil {
		return ""
	}
	if key == "REPOSITORY" && r.TreePrefix != "" {
		return r.TreePrefix + r.Image.Tag
	}
	return r.Image.GetField(key)
}

// BuildImageDisplayRows는 이미지 목록을 트리 모드(동일 Repository 다중 태그 그룹화) 또는 플랫 모드로 변환합니다.
// 동일 Image ID를 공유하는 태그들은 중복 합산을 방지해 고유 ID 기준으로 그룹 크기를 합산합니다.
func BuildImageDisplayRows(
	images []docker.ImageRecord,
	treeMode bool,
	collapsedRepos map[string]bool,
	sortKey string,
	sortAsc bool,
) []ImageDisplayRow {
	effSortKey := sortKey
	effSortAsc := sortAsc
	if effSortKey == "" {
		effSortKey = "REPOSITORY"
		effSortAsc = true
	}

	sortedImgs := SortImages(images, effSortKey, effSortAsc)
	if !treeMode {
		rows := make([]ImageDisplayRow, len(sortedImgs))
		for i := range sortedImgs {
			imgCopy := sortedImgs[i]
			rows[i] = ImageDisplayRow{
				IsGroupHeader: false,
				Image:         &imgCopy,
			}
		}
		return rows
	}

	type orderItem struct {
		isRepo    bool
		repo      string
		singleImg *docker.ImageRecord
	}

	grouped := make(map[string][]docker.ImageRecord)
	seenRepos := make(map[string]struct{})
	orderKeys := make([]orderItem, 0, len(sortedImgs))

	for i := range sortedImgs {
		img := sortedImgs[i]
		if img.Repository == "" || img.Repository == "<none>" {
			imgCopy := img
			orderKeys = append(orderKeys, orderItem{isRepo: false, singleImg: &imgCopy})
			continue
		}
		grouped[img.Repository] = append(grouped[img.Repository], img)
		if _, seen := seenRepos[img.Repository]; !seen {
			seenRepos[img.Repository] = struct{}{}
			orderKeys = append(orderKeys, orderItem{isRepo: true, repo: img.Repository})
		}
	}

	rows := make([]ImageDisplayRow, 0, len(sortedImgs))
	for _, item := range orderKeys {
		if !item.isRepo && item.singleImg != nil {
			rows = append(rows, ImageDisplayRow{
				IsGroupHeader: false,
				Image:         item.singleImg,
			})
			continue
		}

		members := grouped[item.repo]
		if len(members) <= 1 {
			if len(members) == 1 {
				imgCopy := members[0]
				rows = append(rows, ImageDisplayRow{
					IsGroupHeader: false,
					Image:         &imgCopy,
				})
			}
			continue
		}

		if sortKey == "" || sortKey == "REPOSITORY" {
			sort.SliceStable(members, func(i, j int) bool {
				ti := strings.ToLower(members[i].Tag)
				tj := strings.ToLower(members[j].Tag)
				if ti != tj {
					return ti < tj
				}
				return members[i].IDShort < members[j].IDShort
			})
		}

		uniqSizes := make(map[string]float64, len(members))
		anyInUse := ""
		for _, m := range members {
			uid := m.IDShort
			if uid == "" {
				uid = m.IDFull
			}
			if uid == "" {
				uid = m.Tag
			}
			if _, exists := uniqSizes[uid]; !exists {
				uniqSizes[uid] = ParseSizeToBytes(m.GetField("DISK_USAGE"))
			}
			if m.Extra == "U" {
				anyInUse = "U"
			}
		}
		var totalBytes float64
		for _, sz := range uniqSizes {
			totalBytes += sz
		}

		isCollapsed := collapsedRepos != nil && collapsedRepos[item.repo]
		rows = append(rows, ImageDisplayRow{
			IsGroupHeader:  true,
			GroupRepo:      item.repo,
			TagCount:       len(members),
			Collapsed:      isCollapsed,
			SummarySize:    network.FormatRate(totalBytes),
			SummaryExtra:   anyInUse,
			SummaryCreated: members[0].Created,
		})

		if !isCollapsed {
			for idx := range members {
				branch := "  ├─ "
				if idx == len(members)-1 {
					branch = "  └─ "
				}
				imgCopy := members[idx]
				rows = append(rows, ImageDisplayRow{
					IsGroupHeader: false,
					GroupRepo:     item.repo,
					TreePrefix:    branch,
					Image:         &imgCopy,
				})
			}
		}
	}

	return rows
}
