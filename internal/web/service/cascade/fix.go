package cascade

import (
	"slices"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func (e *Engine) Fix() (*Overview, error) {
	if Jobs.Running() {
		return nil, common.NewError("another node operation is already running")
	}
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	t := BuildTopology(s)
	changed := map[int]*model.SubBalancer{}
	edit := func(id int) *model.SubBalancer {
		if b, ok := changed[id]; ok {
			return b
		}
		for _, b := range s.Balancers {
			if b.Id == id {
				next := *b
				next.InboundIds = slices.Clone(b.InboundIds)
				changed[id] = &next
				return &next
			}
		}
		return nil
	}
	var removals []int
	for _, problem := range t.Problems() {
		if !problem.Fixable {
			continue
		}
		switch problem.Code {
		case ProblemBalancerMixedExits:
			if b := edit(problem.balancerID); b != nil {
				b.InboundIds = slices.DeleteFunc(b.InboundIds, func(id int) bool { return slices.Contains(problem.inboundIDs, id) })
				if len(b.InboundIds) == 0 {
					removals = append(removals, b.Id)
				}
			}
		case ProblemBalancerMissing:
			if b := edit(problem.balancerID); b != nil {
				for _, id := range problem.inboundIDs {
					if !slices.Contains(b.InboundIds, id) {
						b.InboundIds = append(b.InboundIds, id)
					}
				}
			}
		case ProblemBalancerShowMembers:
			if b := edit(problem.balancerID); b != nil {
				b.HideMembers = true
			}
		case ProblemBalancerName:
			if b := edit(problem.balancerID); b != nil {
				b.Remark = problem.Params["expected"]
			}
		case ProblemBalancerAbsent:
			if _, err := e.Balancers.Create(&model.SubBalancer{
				Remark: problem.Params["remark"], Strategy: "leastLoad", InboundIds: problem.inboundIDs,
				SortOrder: 1, Enabled: true, HideMembers: true,
			}); err != nil {
				return nil, err
			}
		case ProblemRelayVisible:
			for _, id := range problem.inboundIDs {
				ib := s.inbound(id)
				if ib == nil {
					continue
				}
				if err := database.GetDB().Model(&model.Inbound{}).Where("id = ?", id).Update("exclude_from_sub", true).Error; err != nil {
					return nil, err
				}
				if err := e.Nodes.MarkNodeDirty(nodeIDOf(ib)); err != nil {
					return nil, err
				}
			}
		}
	}
	service.InvalidateSubData()
	for _, id := range sortedKeys(changed) {
		if slices.Contains(removals, id) {
			if err := e.Balancers.Delete(id); err != nil {
				return nil, err
			}
			continue
		}
		if _, err := e.Balancers.Update(id, changed[id], nil); err != nil {
			return nil, err
		}
	}
	return e.Overview()
}
