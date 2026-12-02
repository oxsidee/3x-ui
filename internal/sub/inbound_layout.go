package sub

import (
	"sort"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func (s *SubService) orderInboundsByLayout(inbounds []*model.Inbound) error {
	if len(inbounds) == 0 {
		return nil
	}
	idsByUser := make(map[int][]int)
	byID := make(map[int]*model.Inbound, len(inbounds))
	positions := make(map[int][]int)
	for i, inbound := range inbounds {
		idsByUser[inbound.UserId] = append(idsByUser[inbound.UserId], inbound.Id)
		positions[inbound.UserId] = append(positions[inbound.UserId], i+1)
		byID[inbound.Id] = inbound
	}
	users := make([]int, 0, len(idsByUser))
	for userID := range idsByUser {
		users = append(users, userID)
	}
	var layouts []model.InboundLayout
	if err := database.GetDB().Where("user_id IN ?", users).Find(&layouts).Error; err != nil {
		return err
	}
	if len(layouts) == 0 {
		return nil
	}
	s.layoutOrder = true
	for i, inbound := range inbounds {
		inbound.SubSortIndex = i + 1
	}
	for _, layout := range layouts {
		index := 0
		for _, group := range layout.GroupsFor(idsByUser[layout.UserID]) {
			for _, id := range group.InboundIDs {
				byID[id].SubSortIndex = positions[layout.UserID][index]
				index++
			}
		}
	}
	sort.SliceStable(inbounds, func(i, j int) bool {
		return inbounds[i].SubSortIndex < inbounds[j].SubSortIndex
	})
	return nil
}
