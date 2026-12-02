package model

const (
	InboundGroupUngrouped = "ungrouped"
	InboundGroupService   = "service"
)

type InboundLayoutGroup struct {
	ID         string `json:"id" example:"ungrouped"`
	Name       string `json:"name" example:"Europe"`
	InboundIDs []int  `json:"inboundIds" example:"1,2"`
}

type InboundLayout struct {
	UserID   int                  `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Revision int                  `json:"revision" example:"1"`
	Groups   []InboundLayoutGroup `json:"groups" gorm:"serializer:json"`
}

func (l InboundLayout) GroupsFor(ids []int) []InboundLayoutGroup {
	groups := make([]InboundLayoutGroup, len(l.Groups))
	copy(groups, l.Groups)
	free := -1
	serviceFound := false
	available := make(map[int]bool, len(ids))
	for _, id := range ids {
		available[id] = true
	}
	for i := range groups {
		switch groups[i].ID {
		case InboundGroupUngrouped:
			free = i
		case InboundGroupService:
			serviceFound = true
		}
		groupIDs := groups[i].InboundIDs
		groups[i].InboundIDs = make([]int, 0, len(groupIDs))
		for _, id := range groupIDs {
			if available[id] {
				groups[i].InboundIDs = append(groups[i].InboundIDs, id)
				delete(available, id)
			}
		}
	}
	if free < 0 {
		free = len(groups)
		groups = append(groups, InboundLayoutGroup{ID: InboundGroupUngrouped, InboundIDs: []int{}})
	}
	if !serviceFound {
		groups = append(groups, InboundLayoutGroup{ID: InboundGroupService, InboundIDs: []int{}})
	}
	for _, id := range ids {
		if available[id] {
			groups[free].InboundIDs = append(groups[free].InboundIDs, id)
		}
	}
	return groups
}
