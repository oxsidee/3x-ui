package cascade

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

const (
	RoleBridge = "bridge"
	RoleExit   = "exit"
	RoleOther  = "standalone"

	InboundRelay  = "relay"
	InboundRouted = "routed"
	InboundDirect = "direct"
)

type Snapshot struct {
	Nodes      []*model.Node
	Templates  map[int]*Template
	NodeErrors map[int]string
	Inbounds   []*model.Inbound
	Balancers  []*model.SubBalancer
	Hosts      []*model.Host
	Clients    map[int][]model.Client
	Resolve    func(string) []string
}

type Link struct {
	BridgeID      int
	ExitID        int
	ExitInboundID int
	Target        VlessTarget
}

type InboundInfo struct {
	Inbound     *model.Inbound
	NodeID      int
	Role        string
	ExitID      int
	OutboundTag string
	Fronted     bool
	ClientCount int
}

type Topology struct {
	snapshot *Snapshot
	Links    []Link
	Inbounds map[int]*InboundInfo
	Roles    map[int]string
	relayIDs map[string]struct{}
}

func (s *Snapshot) node(id int) *model.Node {
	for _, n := range s.Nodes {
		if n.Id == id {
			return n
		}
	}
	return nil
}

func (s *Snapshot) inbound(id int) *model.Inbound {
	for _, ib := range s.Inbounds {
		if ib.Id == id {
			return ib
		}
	}
	return nil
}

func nodeIDOf(ib *model.Inbound) int {
	if ib.NodeID == nil {
		return 0
	}
	return *ib.NodeID
}

func (s *Snapshot) nodeInbounds(nodeID int) []*model.Inbound {
	var out []*model.Inbound
	for _, ib := range s.Inbounds {
		if nodeIDOf(ib) == nodeID {
			out = append(out, ib)
		}
	}
	slices.SortFunc(out, func(a, b *model.Inbound) int { return cmp.Compare(a.Id, b.Id) })
	return out
}

func inboundTags(nodeID int, tag string) []string {
	local := runtime.NodeSideTag(nodeID, tag)
	prefixed := "n" + strconv.Itoa(nodeID) + "-" + local
	tags := []string{local, prefixed}
	if !slices.Contains(tags, tag) {
		tags = append(tags, tag)
	}
	return tags
}

func isFronted(listen string) bool {
	listen = strings.TrimSpace(listen)
	return listen == "localhost" || listen == "::1" || strings.HasPrefix(listen, "127.") ||
		strings.HasPrefix(listen, "@") || strings.HasPrefix(listen, "/")
}

func (s *Snapshot) addresses(host string) []string {
	host = strings.ToLower(strings.TrimSpace(host))
	out := []string{host}
	if s.Resolve != nil {
		out = append(out, s.Resolve(host)...)
	}
	return out
}

func (s *Snapshot) exitFor(bridgeID int, target VlessTarget) (int, int) {
	wanted := s.addresses(target.Address)
	for _, n := range s.Nodes {
		if n.Id == bridgeID {
			continue
		}
		have := s.addresses(n.Address)
		if !slices.ContainsFunc(have, func(a string) bool { return slices.Contains(wanted, a) }) {
			continue
		}
		for _, ib := range s.nodeInbounds(n.Id) {
			if ib.Port == target.Port && ib.Protocol == model.VLESS && !isFronted(ib.Listen) {
				return n.Id, ib.Id
			}
		}
	}
	return 0, 0
}

func BuildTopology(s *Snapshot) *Topology {
	t := &Topology{snapshot: s, Inbounds: map[int]*InboundInfo{}, Roles: map[int]string{}, relayIDs: map[string]struct{}{}}
	relayInbounds := map[int]bool{}
	for _, n := range s.Nodes {
		template := s.Templates[n.Id]
		if template == nil {
			continue
		}
		for _, target := range template.VlessTargets() {
			exitID, inboundID := s.exitFor(n.Id, target)
			if exitID == 0 {
				continue
			}
			t.Links = append(t.Links, Link{BridgeID: n.Id, ExitID: exitID, ExitInboundID: inboundID, Target: target})
			relayInbounds[inboundID] = true
			if target.ID != "" {
				t.relayIDs[target.ID] = struct{}{}
			}
		}
	}
	for _, n := range s.Nodes {
		t.Roles[n.Id] = RoleOther
	}
	for _, link := range t.Links {
		t.Roles[link.ExitID] = RoleExit
	}
	for _, link := range t.Links {
		t.Roles[link.BridgeID] = RoleBridge
	}
	for _, ib := range s.Inbounds {
		nodeID := nodeIDOf(ib)
		if nodeID == 0 {
			continue
		}
		info := &InboundInfo{Inbound: ib, NodeID: nodeID, Role: InboundDirect, Fronted: isFronted(ib.Listen)}
		for _, client := range s.Clients[ib.Id] {
			if !t.IsRelayClient(client) {
				info.ClientCount++
			}
		}
		if relayInbounds[ib.Id] {
			info.Role = InboundRelay
		} else if template := s.Templates[nodeID]; template != nil {
			outbound := template.DefaultRoute(inboundTags(nodeID, ib.Tag), ib.Port)
			if link := t.link(nodeID, outbound); link != nil {
				info.Role = InboundRouted
				info.ExitID = link.ExitID
				info.OutboundTag = outbound
			} else {
				info.OutboundTag = outbound
			}
		}
		t.Inbounds[ib.Id] = info
	}
	return t
}

func (t *Topology) IsRelayClient(client model.Client) bool {
	if _, ok := t.relayIDs[client.ID]; ok && client.ID != "" {
		return true
	}
	return strings.HasPrefix(client.Email, "relay-")
}

func (t *Topology) link(bridgeID int, outboundTag string) *Link {
	for i := range t.Links {
		if t.Links[i].BridgeID == bridgeID && t.Links[i].Target.Tag == outboundTag {
			return &t.Links[i]
		}
	}
	return nil
}

func (t *Topology) LinksFrom(bridgeID int) []Link {
	var out []Link
	for _, link := range t.Links {
		if link.BridgeID == bridgeID {
			out = append(out, link)
		}
	}
	return out
}

func (t *Topology) LinksTo(exitID int) []Link {
	var out []Link
	for _, link := range t.Links {
		if link.ExitID == exitID {
			out = append(out, link)
		}
	}
	return out
}

func (t *Topology) NodesWithRole(role string) []int {
	var out []int
	for _, id := range slices.Sorted(maps.Keys(t.Roles)) {
		if t.Roles[id] == role {
			out = append(out, id)
		}
	}
	return out
}

func (t *Topology) NodeInbounds(nodeID int) []*InboundInfo {
	var out []*InboundInfo
	for _, ib := range t.snapshot.nodeInbounds(nodeID) {
		if info := t.Inbounds[ib.Id]; info != nil {
			out = append(out, info)
		}
	}
	return out
}

func (t *Topology) RoutedTo(bridgeID, exitID int) []*InboundInfo {
	var out []*InboundInfo
	for _, info := range t.NodeInbounds(bridgeID) {
		if info.Role == InboundRouted && info.ExitID == exitID {
			out = append(out, info)
		}
	}
	return out
}

func (t *Topology) exitKey(info *InboundInfo) (int, bool) {
	if info == nil || t.snapshot.Templates[info.NodeID] == nil {
		return 0, false
	}
	if info.Role == InboundRouted {
		return info.ExitID, true
	}
	return info.NodeID, true
}

func (t *Topology) BalancersWith(inboundID int) []*model.SubBalancer {
	var out []*model.SubBalancer
	for _, b := range t.snapshot.Balancers {
		if slices.Contains(b.InboundIds, inboundID) {
			out = append(out, b)
		}
	}
	return out
}
