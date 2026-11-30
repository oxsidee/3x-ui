package cascade

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

const snapshotTimeout = 40 * time.Second

type OverviewNode struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Address     string   `json:"address"`
	Role        string   `json:"role"`
	Status      string   `json:"status"`
	Enable      bool     `json:"enable"`
	OutboundTag string   `json:"outboundTag"`
	Error       string   `json:"error"`
	Exits       []string `json:"exits"`
	Bridges     []string `json:"bridges"`
}

type OverviewInbound struct {
	ID      int    `json:"id"`
	NodeID  int    `json:"nodeId"`
	Remark  string `json:"remark"`
	Port    int    `json:"port"`
	Role    string `json:"role"`
	Exit    string `json:"exit"`
	Fronted bool   `json:"fronted"`
	Enable  bool   `json:"enable"`
	Clients int    `json:"clients"`
}

type Overview struct {
	Nodes    []OverviewNode    `json:"nodes"`
	Inbounds []OverviewInbound `json:"inbounds"`
	Problems []Problem         `json:"problems"`
}

func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	return slices.Sorted(maps.Keys(m))
}

func appendUnique(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}

func (e *Engine) snapshot() (*Snapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), snapshotTimeout)
	defer cancel()
	return e.LoadSnapshot(ctx)
}

func (e *Engine) Overview() (*Overview, error) {
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	t := BuildTopology(s)
	overview := &Overview{Nodes: []OverviewNode{}, Inbounds: []OverviewInbound{}, Problems: t.Problems()}
	for _, node := range s.Nodes {
		row := OverviewNode{
			ID: node.Id, Name: node.Name, Address: node.Address, Role: t.Roles[node.Id], Status: node.Status,
			Enable: node.Enable, OutboundTag: node.OutboundTag, Error: s.NodeErrors[node.Id], Exits: []string{}, Bridges: []string{},
		}
		for _, link := range t.LinksFrom(node.Id) {
			row.Exits = appendUnique(row.Exits, t.nodeName(link.ExitID))
		}
		for _, link := range t.LinksTo(node.Id) {
			row.Bridges = appendUnique(row.Bridges, t.nodeName(link.BridgeID))
		}
		overview.Nodes = append(overview.Nodes, row)
	}
	for _, info := range t.sortedInbounds() {
		ib := info.Inbound
		row := OverviewInbound{
			ID: ib.Id, NodeID: info.NodeID, Remark: ib.Remark, Port: ib.Port, Role: info.Role,
			Fronted: info.Fronted, Enable: ib.Enable, Clients: info.ClientCount,
		}
		if info.Role == InboundRouted {
			row.Exit = t.nodeName(info.ExitID)
		}
		overview.Inbounds = append(overview.Inbounds, row)
	}
	return overview, nil
}

func (e *Engine) PlanAdd(req AddRequest) (*Plan, error) {
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	switch req.Role {
	case RoleExit:
		return e.planExit(s, req).Plan, nil
	case RoleBridge:
		return e.planBridge(s, req).Plan, nil
	}
	return nil, common.NewError("unknown node role")
}

func (e *Engine) Add(req AddRequest) (*Job, error) {
	if Jobs.Running() {
		return nil, common.NewError("another node operation is already running")
	}
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	switch req.Role {
	case RoleExit:
		plan := e.planExit(s, req)
		if len(plan.Blockers) > 0 {
			return nil, common.NewError(plan.blocked())
		}
		return Jobs.Start("add", plan.Node, exitSteps(), func(ctx context.Context, report *Reporter) error {
			for _, warning := range plan.Warnings {
				report.Warn(warning.Code, warning.Params)
			}
			return e.runExit(ctx, plan, report)
		})
	case RoleBridge:
		plan := e.planBridge(s, req)
		if len(plan.Blockers) > 0 {
			return nil, common.NewError(plan.blocked())
		}
		return Jobs.Start("add", plan.Node, bridgeSteps(), func(ctx context.Context, report *Reporter) error {
			for _, warning := range plan.Warnings {
				report.Warn(warning.Code, warning.Params)
			}
			return e.runBridge(ctx, plan, report)
		})
	}
	return nil, common.NewError("unknown node role")
}

func (e *Engine) PlanRemove(req RemoveRequest) (*Plan, error) {
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	plan, err := e.planRemove(s, req)
	if err != nil {
		return nil, err
	}
	return plan.Plan, nil
}

func (e *Engine) Remove(req RemoveRequest) (*Job, error) {
	if Jobs.Running() {
		return nil, common.NewError("another node operation is already running")
	}
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	plan, err := e.planRemove(s, req)
	if err != nil {
		return nil, err
	}
	if len(plan.Blockers) > 0 {
		return nil, common.NewError(plan.blocked())
	}
	return Jobs.Start("remove", plan.Node, removeSteps(plan), func(ctx context.Context, report *Reporter) error {
		for _, warning := range plan.Warnings {
			report.Warn(warning.Code, warning.Params)
		}
		return e.runRemove(ctx, plan, report)
	})
}

func (e *Engine) PlanEdit(req EditRequest) (*Plan, error) {
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	return e.planEdit(s, req).Plan, nil
}

func (e *Engine) Edit(req EditRequest) (*Job, error) {
	if Jobs.Running() {
		return nil, common.NewError("another node operation is already running")
	}
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	plan := e.planEdit(s, req)
	if len(plan.Blockers) > 0 {
		return nil, common.NewError(plan.blocked())
	}
	return Jobs.Start("edit", plan.Node, editSteps(plan), func(ctx context.Context, report *Reporter) error {
		for _, warning := range plan.Warnings {
			report.Warn(warning.Code, warning.Params)
		}
		return e.runEdit(ctx, plan, report)
	})
}
