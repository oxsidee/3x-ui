package cascade

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	ProblemNodeUnreachable     = "nodeUnreachable"
	ProblemBalancerMixedExits  = "balancerMixedExits"
	ProblemBalancerShowMembers = "balancerShowsMembers"
	ProblemBalancerName        = "balancerName"
	ProblemBalancerMissing     = "balancerMissing"
	ProblemBalancerAbsent      = "balancerAbsent"
	ProblemBalancerEmpty       = "balancerEmpty"
	ProblemRouteMissing        = "routeMissing"
	ProblemRelayVisible        = "relayVisible"
	ProblemFrontedNoHost       = "frontedNoHost"
	ProblemHostDisabled        = "hostDisabledInbound"

	SeverityError   = "error"
	SeverityWarning = "warning"
)

type Problem struct {
	Code       string            `json:"code"`
	Severity   string            `json:"severity"`
	Fixable    bool              `json:"fixable"`
	Params     map[string]string `json:"params"`
	balancerID int
	inboundIDs []int
}

func (t *Topology) nodeName(id int) string {
	if n := t.snapshot.node(id); n != nil {
		return n.Name
	}
	return "#" + strconv.Itoa(id)
}

func (t *Topology) inboundLabel(id int) string {
	ib := t.snapshot.inbound(id)
	if ib == nil {
		return "#" + strconv.Itoa(id)
	}
	return ib.Remark + " (" + t.nodeName(nodeIDOf(ib)) + ":" + strconv.Itoa(ib.Port) + ")"
}

func dominantExit(keys []int) int {
	count := map[int]int{}
	best := 0
	for _, key := range keys {
		count[key]++
		if best == 0 || count[key] > count[best] {
			best = key
		}
	}
	return best
}

func (t *Topology) balancerExit(b *model.SubBalancer) (int, bool) {
	var routed, all []int
	for _, id := range b.InboundIds {
		info := t.Inbounds[id]
		key, ok := t.exitKey(info)
		if !ok {
			return 0, false
		}
		all = append(all, key)
		if info.Role == InboundRouted {
			routed = append(routed, key)
		}
	}
	if len(routed) > 0 {
		return dominantExit(routed), true
	}
	return dominantExit(all), len(all) > 0
}

func (t *Topology) subscribable(info *InboundInfo) bool {
	return info != nil && info.Inbound.Enable && !info.Inbound.ExcludeFromSub && !info.Fronted &&
		info.Role != InboundRelay && info.ClientCount > 0
}

func (t *Topology) Problems() []Problem {
	problems := []Problem{}
	add := func(p Problem) { problems = append(problems, p) }
	s := t.snapshot

	for _, n := range s.Nodes {
		if message, ok := s.NodeErrors[n.Id]; ok && n.Enable {
			add(Problem{Code: ProblemNodeUnreachable, Severity: SeverityWarning, Params: map[string]string{"node": n.Name, "error": message}})
		}
	}

	inBalancer := map[int]bool{}
	for _, b := range s.Balancers {
		for _, id := range b.InboundIds {
			inBalancer[id] = true
		}
	}

	for _, b := range s.Balancers {
		if !b.Enabled {
			continue
		}
		if len(b.InboundIds) == 0 {
			add(Problem{Code: ProblemBalancerEmpty, Severity: SeverityError, Params: map[string]string{"balancer": b.Remark}, balancerID: b.Id})
			continue
		}
		var remarks []string
		for _, id := range b.InboundIds {
			if ib := s.inbound(id); ib != nil {
				remarks = append(remarks, ib.Remark)
			}
		}
		exit, known := t.balancerExit(b)
		if known {
			var wrong []int
			var labels []string
			for _, id := range b.InboundIds {
				if key, _ := t.exitKey(t.Inbounds[id]); key != exit {
					wrong = append(wrong, id)
					labels = append(labels, t.inboundLabel(id)+" → "+t.nodeName(key))
				}
			}
			if len(wrong) > 0 {
				add(Problem{
					Code: ProblemBalancerMixedExits, Severity: SeverityError, Fixable: true, balancerID: b.Id, inboundIDs: wrong,
					Params: map[string]string{"balancer": b.Remark, "exit": t.nodeName(exit), "members": strings.Join(labels, ", ")},
				})
			}
			var missing []int
			for _, info := range t.sortedInbounds() {
				id := info.Inbound.Id
				if inBalancer[id] || !t.subscribable(info) || !slices.Contains(remarks, info.Inbound.Remark) {
					continue
				}
				if key, ok := t.exitKey(info); ok && key == exit {
					missing = append(missing, id)
				}
			}
			for _, id := range missing {
				add(Problem{
					Code: ProblemBalancerMissing, Severity: SeverityWarning, Fixable: true, balancerID: b.Id, inboundIDs: []int{id},
					Params: map[string]string{"balancer": b.Remark, "inbound": t.inboundLabel(id)},
				})
			}
		}
		if !b.HideMembers {
			add(Problem{
				Code: ProblemBalancerShowMembers, Severity: SeverityWarning, Fixable: true, balancerID: b.Id,
				Params: map[string]string{"balancer": b.Remark},
			})
		}
		if len(remarks) > 0 && !slices.Contains(remarks, b.Remark) && !slices.ContainsFunc(remarks, func(r string) bool { return r != remarks[0] }) {
			add(Problem{
				Code: ProblemBalancerName, Severity: SeverityWarning, Fixable: true, balancerID: b.Id,
				Params: map[string]string{"balancer": b.Remark, "expected": remarks[0]},
			})
		}
	}

	groups := map[string][]int{}
	var order []string
	for _, info := range t.sortedInbounds() {
		if !t.subscribable(info) || info.Role != InboundRouted || inBalancer[info.Inbound.Id] {
			continue
		}
		key := strconv.Itoa(info.ExitID) + "\x00" + info.Inbound.Remark
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], info.Inbound.Id)
	}
	for _, key := range order {
		ids := groups[key]
		if len(ids) < 2 {
			continue
		}
		labels := make([]string, 0, len(ids))
		for _, id := range ids {
			labels = append(labels, t.inboundLabel(id))
		}
		add(Problem{
			Code: ProblemBalancerAbsent, Severity: SeverityWarning, Fixable: true, inboundIDs: ids,
			Params: map[string]string{"remark": s.inbound(ids[0]).Remark, "members": strings.Join(labels, ", ")},
		})
	}

	enabledHosts := map[int]bool{}
	for _, h := range s.Hosts {
		if h.IsDisabled {
			continue
		}
		enabledHosts[h.InboundId] = true
		if ib := s.inbound(h.InboundId); ib != nil && !ib.Enable {
			add(Problem{Code: ProblemHostDisabled, Severity: SeverityError, Params: map[string]string{"host": h.Remark, "inbound": t.inboundLabel(ib.Id)}})
		}
	}

	for _, info := range t.sortedInbounds() {
		ib := info.Inbound
		if !ib.Enable {
			continue
		}
		label := t.inboundLabel(ib.Id)
		if info.Role == InboundRelay {
			if !ib.ExcludeFromSub {
				add(Problem{
					Code: ProblemRelayVisible, Severity: SeverityWarning, Fixable: true, inboundIDs: []int{ib.Id},
					Params: map[string]string{"inbound": label},
				})
			}
			continue
		}
		if t.Roles[info.NodeID] == RoleBridge && info.Role == InboundDirect && info.ClientCount > 0 && s.Templates[info.NodeID] != nil {
			add(Problem{
				Code: ProblemRouteMissing, Severity: SeverityError,
				Params: map[string]string{"inbound": label, "node": t.nodeName(info.NodeID), "outbound": info.OutboundTag},
			})
		}
		if info.Fronted && !ib.ExcludeFromSub && !enabledHosts[ib.Id] && info.ClientCount > 0 {
			add(Problem{Code: ProblemFrontedNoHost, Severity: SeverityError, Params: map[string]string{"inbound": label}})
		}
	}
	return problems
}

func (t *Topology) sortedInbounds() []*InboundInfo {
	out := make([]*InboundInfo, 0, len(t.Inbounds))
	for _, info := range t.Inbounds {
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b *InboundInfo) int { return cmp.Compare(a.Inbound.Id, b.Inbound.Id) })
	return out
}
