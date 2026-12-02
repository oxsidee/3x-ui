package database

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

var ErrInboundLayoutConflict = errors.New("inbound layout changed")
var ErrInboundLayoutInvalid = errors.New("invalid inbound layout")
var inboundGroupID = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

func inboundLayoutIDs(userID int) ([]int, error) {
	var ids []int
	err := GetDB().Model(&model.Inbound{}).Where("user_id = ?", userID).
		Order("sub_sort_index ASC, id ASC").Pluck("id", &ids).Error
	return ids, err
}

func GetInboundLayout(userID int) (model.InboundLayout, error) {
	layout := model.InboundLayout{UserID: userID}
	if err := GetDB().Where("user_id = ?", userID).Find(&layout).Error; err != nil {
		return layout, err
	}
	ids, err := inboundLayoutIDs(userID)
	layout.Groups = layout.GroupsFor(ids)
	return layout, err
}

func SaveInboundLayout(userID, revision int, groups []model.InboundLayoutGroup) (model.InboundLayout, error) {
	layout := model.InboundLayout{UserID: userID, Revision: revision + 1, Groups: groups}
	if revision < 0 || len(groups) > 250 {
		return layout, ErrInboundLayoutInvalid
	}
	ids, err := inboundLayoutIDs(userID)
	if err != nil {
		return layout, err
	}
	available := make(map[int]bool, len(ids))
	for _, id := range ids {
		available[id] = true
	}
	groupIDs, names := make(map[string]bool), make(map[string]bool)
	for i := range groups {
		group := &groups[i]
		if !inboundGroupID.MatchString(group.ID) || group.ID == "all" || groupIDs[group.ID] {
			return layout, ErrInboundLayoutInvalid
		}
		groupIDs[group.ID] = true
		switch group.ID {
		case model.InboundGroupUngrouped, model.InboundGroupService:
			group.Name = ""
		default:
			group.Name = strings.TrimSpace(group.Name)
			name := strings.ToLower(group.Name)
			if name == "" || utf8.RuneCountInString(name) > 80 || names[name] {
				return layout, ErrInboundLayoutInvalid
			}
			names[name] = true
		}
		for _, id := range group.InboundIDs {
			if !available[id] {
				return layout, fmt.Errorf("%w: inbound %d", ErrInboundLayoutInvalid, id)
			}
			delete(available, id)
		}
	}
	if !groupIDs[model.InboundGroupUngrouped] || !groupIDs[model.InboundGroupService] {
		return layout, ErrInboundLayoutInvalid
	}
	layout.Groups = layout.GroupsFor(ids)
	query := GetDB().Model(&model.InboundLayout{})
	result := query.Where("user_id = ? AND revision = ?", userID, revision).
		Select("Revision", "Groups").Updates(layout)
	if revision == 0 && result.Error == nil && result.RowsAffected == 0 {
		result = GetDB().Clauses(clause.OnConflict{DoNothing: true}).Create(&layout)
	}
	if result.Error != nil {
		return layout, result.Error
	}
	if result.RowsAffected != 1 {
		return layout, ErrInboundLayoutConflict
	}
	return layout, nil
}
