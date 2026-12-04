package cascade

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type exitEntry struct {
	source  *model.Inbound
	port    int
	remark  string
	tag     string
	bridges map[int]Link
}

type exitSlot struct {
	sources map[int]*InboundInfo
	port    int
	remark  string
	entry   int
}

type exitExtra struct {
	source  *model.Inbound
	port    int
	remark  string
	fronted bool
}

type exitPlan struct {
	*Plan
	request  AddRequest
	snapshot *Snapshot
	topology *Topology
	template *model.Node
	bridges  []*model.Node
	entries  []*exitEntry
	slots    []*exitSlot
	extras   []*exitExtra
}

func remarkSuffix(remark string) string {
	open := strings.LastIndex(remark, " (")
	if open > 0 && strings.HasSuffix(remark, ")") {
		return remark[open:]
	}
	return ""
}

func indexed(base string, i int) string {
	if i == 0 {
		return base
	}
	return base + " " + strconv.Itoa(i+1)
}

func (e *Engine) planExit(s *Snapshot, req AddRequest) *exitPlan {
	p := &exitPlan{Plan: newPlan(req.Name), snapshot: s, topology: BuildTopology(s)}
	e.checkCommon(s, &req, p.Plan)
	p.request = req
	if req.ConnectionName == "" {
		p.block("connectionNameRequired")
	}
	p.template = s.node(req.TemplateNodeID)
	if p.template == nil {
		p.block("templateRequired")
		return p
	}
	existing := s.existingNode(req.Name, req.Address)
	if existing != nil && existing.Id == p.template.Id {
		p.block("templateIsSame")
		return p
	}
	links := p.topology.LinksTo(p.template.Id)
	var bridgeIDs []int
	for _, link := range links {
		if len(req.BridgeNodeIDs) > 0 && !slices.Contains(req.BridgeNodeIDs, link.BridgeID) {
			continue
		}
		if !slices.Contains(bridgeIDs, link.BridgeID) {
			bridgeIDs = append(bridgeIDs, link.BridgeID)
		}
	}
	slices.Sort(bridgeIDs)
	for id, message := range s.NodeErrors {
		if node := s.node(id); node != nil && node.Enable && (existing == nil || existing.Id != id) && p.topology.Roles[id] != RoleExit {
			p.warn("nodeSkipped", "node", node.Name, "error", message)
		}
	}
	if len(bridgeIDs) == 0 {
		p.block("noBridges", "node", p.template.Name)
		return p
	}
	for _, id := range bridgeIDs {
		p.bridges = append(p.bridges, s.node(id))
	}

	for _, link := range links {
		if !slices.Contains(bridgeIDs, link.BridgeID) {
			continue
		}
		source := s.inbound(link.ExitInboundID)
		index := slices.IndexFunc(p.entries, func(entry *exitEntry) bool { return entry.source.Id == source.Id })
		if index < 0 {
			p.entries = append(p.entries, &exitEntry{source: source, bridges: map[int]Link{}})
			index = len(p.entries) - 1
		}
		if _, taken := p.entries[index].bridges[link.BridgeID]; !taken {
			p.entries[index].bridges[link.BridgeID] = link
		}
	}

	for _, bridge := range p.bridges {
		position := 0
		for _, info := range p.topology.RoutedTo(bridge.Id, p.template.Id) {
			if info.Fronted {
				p.warn("frontedNotCopied", "inbound", p.topology.inboundLabel(info.Inbound.Id))
				continue
			}
			if !info.Inbound.Enable {
				continue
			}
			link := p.topology.link(bridge.Id, info.OutboundTag)
			if link == nil {
				continue
			}
			entry := slices.IndexFunc(p.entries, func(entry *exitEntry) bool { return entry.source.Id == link.ExitInboundID })
			if entry < 0 {
				continue
			}
			if position == len(p.slots) {
				p.slots = append(p.slots, &exitSlot{sources: map[int]*InboundInfo{}, entry: entry, remark: indexed(req.ConnectionName, position)})
			}
			p.slots[position].sources[bridge.Id] = info
			position++
		}
	}
	if len(p.slots) == 0 {
		p.block("noBridgeInbounds", "node", p.template.Name)
		return p
	}

	allNodes := slices.Clone(bridgeIDs)
	if existing != nil {
		allNodes = append(allNodes, existing.Id)
	}
	used := s.usedPorts(allNodes)
	used[req.PanelPort] = true
	for _, ib := range s.nodeInbounds(p.template.Id) {
		used[ib.Port] = true
	}

	for i, entry := range p.entries {
		entry.remark = indexed(fmt.Sprintf("%s%s вход каскада", flagOf(req.ConnectionName), req.Name), i)
		entry.tag = strings.ReplaceAll(indexed(outboundTagFor(req.Name), i), " ", "-")
		if existing != nil {
			for _, ib := range s.nodeInbounds(existing.Id) {
				if ib.Remark == entry.remark {
					entry.port = ib.Port
				}
			}
		}
	}

	ours := func(ib *model.Inbound) bool {
		info := p.topology.Inbounds[ib.Id]
		return existing != nil && info != nil && info.Role == InboundRouted && info.ExitID == existing.Id
	}
	for i, slot := range p.slots {
		taken := false
		for _, ib := range s.Inbounds {
			if ib.Remark != slot.remark || (existing != nil && nodeIDOf(ib) == existing.Id) {
				continue
			}
			if ours(ib) {
				slot.port = ib.Port
			} else {
				taken = true
			}
		}
		for _, b := range s.Balancers {
			if b.Remark != slot.remark {
				continue
			}
			for _, id := range b.InboundIds {
				if ib := s.inbound(id); ib == nil || !ours(ib) {
					taken = true
				}
			}
		}
		if taken {
			p.block("connectionNameTaken", "name", slot.remark)
		}
		if slot.port == 0 && i == 0 && len(p.entries) > 0 && p.entries[0].port > 0 {
			slot.port = p.entries[0].port
		}
		if slot.port == 0 {
			slot.port = used.next(firstCascadePort)
		}
		var remarks []string
		for _, source := range slot.sources {
			remarks = append(remarks, source.Inbound.Remark)
		}
		for _, node := range s.Nodes {
			if node.Enable && s.Templates[node.Id] == nil && slices.ContainsFunc(s.nodeInbounds(node.Id), func(ib *model.Inbound) bool { return slices.Contains(remarks, ib.Remark) }) {
				p.block("bridgeUnreachable", "node", node.Name, "error", s.NodeErrors[node.Id])
			}
		}
	}
	for i, entry := range p.entries {
		switch {
		case entry.port > 0:
		case i == 0:
			entry.port = p.slots[0].port
		default:
			entry.port = used.next(firstCascadePort)
		}
	}

	taken := map[int]bool{req.PanelPort: true}
	for _, entry := range p.entries {
		taken[entry.port] = true
	}
	isEntry := func(id int) bool {
		return slices.ContainsFunc(links, func(l Link) bool { return l.ExitInboundID == id })
	}
	for _, ib := range s.nodeInbounds(p.template.Id) {
		if isEntry(ib.Id) {
			continue
		}
		selected := ib.Enable
		if len(req.ExtraInboundIDs) > 0 {
			selected = slices.Contains(req.ExtraInboundIDs, ib.Id)
		}
		if !selected {
			continue
		}
		port := ib.Port
		for taken[port] {
			port = used.next(firstCascadePort)
		}
		taken[port] = true
		extra := &exitExtra{source: ib, port: port, remark: req.ConnectionName + remarkSuffix(ib.Remark), fronted: isFronted(ib.Listen)}
		if extra.remark == req.ConnectionName {
			extra.remark = req.ConnectionName + " (" + req.Name + ")"
		}
		if extra.fronted {
			p.warn("frontedManual", "inbound", extra.remark, "node", req.Name)
		}
		p.extras = append(p.extras, extra)
	}

	p.action("install", "node", req.Name, "address", req.Address, "port", portText(req.PanelPort))
	p.action("register", "node", req.Name)
	for _, entry := range p.entries {
		for _, bridge := range p.bridges {
			if _, ok := entry.bridges[bridge.Id]; ok {
				p.action("relay", "email", relayEmail(bridge.Name, req.Name), "node", req.Name)
			}
		}
		p.action("inbound", "node", req.Name, "remark", entry.remark, "port", portText(entry.port))
	}
	for _, extra := range p.extras {
		p.action("inbound", "node", req.Name, "remark", extra.remark, "port", portText(extra.port))
	}
	for _, slot := range p.slots {
		for _, bridge := range p.bridges {
			source := slot.sources[bridge.Id]
			if source == nil {
				continue
			}
			p.action("bridgeInbound", "node", bridge.Name, "remark", slot.remark, "port", portText(slot.port),
				"source", source.Inbound.Remark, "clients", countText(len(s.Clients[source.Inbound.Id])))
			p.action("route", "node", bridge.Name, "port", portText(slot.port), "outbound", p.entries[slot.entry].tag, "target", req.Name)
		}
		p.action("balancer", "remark", slot.remark, "members", countText(len(slot.sources)))
	}
	return p
}

func (p *exitPlan) openPorts() []int {
	var ports []int
	for _, entry := range p.entries {
		ports = append(ports, entry.port)
	}
	for _, extra := range p.extras {
		if !extra.fronted {
			ports = append(ports, extra.port)
		}
	}
	return ports
}

func exitSteps() []string {
	return []string{StepInstall, StepRegister, StepRelay, StepInbounds, StepRoutes, StepBridges, StepSync, StepVerify, StepBalancer}
}

func (e *Engine) runExit(ctx context.Context, p *exitPlan, report *Reporter) error {
	req := p.request
	report.Step(StepInstall)
	prov, err := e.Provision(ctx, ProvisionRequest{
		SshAccessID: req.SshAccessID, SshJumpAccessID: req.SshJumpAccessID, Address: req.Address, PanelPort: req.PanelPort,
		OpenPorts: p.openPorts(), ConnectVia: p.template.OutboundTag,
	}, report.Log)
	if err != nil {
		return err
	}
	report.Step(StepRegister)
	node, err := e.registerNode(ctx, req.Name, prov, p.template.OutboundTag, report)
	if err != nil {
		return err
	}

	report.Step(StepRelay)
	relays := make([]map[int]model.Client, len(p.entries))
	for i, entry := range p.entries {
		relays[i] = map[int]model.Client{}
		for _, bridge := range p.bridges {
			link, ok := entry.bridges[bridge.Id]
			if !ok {
				continue
			}
			email := indexed(relayEmail(bridge.Name, req.Name), i)
			email = strings.ReplaceAll(email, " ", "-")
			client, err := e.relayClient(email, link.Target.Flow, bridge.Name+" → "+req.Name)
			if err != nil {
				return err
			}
			relays[i][bridge.Id] = client
		}
	}

	report.Step(StepInbounds)
	for i, entry := range p.entries {
		var clients []model.Client
		for _, bridge := range p.bridges {
			if client, ok := relays[i][bridge.Id]; ok {
				clients = append(clients, client)
			}
		}
		if _, err := e.ensureInbound(inboundSpec{
			source: entry.source, nodeID: node.Id, port: entry.port, remark: entry.remark, exclude: true, clients: clients,
		}, report); err != nil {
			return err
		}
		for bridgeID, client := range relays[i] {
			record, err := e.Clients.GetRecordByEmail(nil, client.Email)
			if err != nil {
				return err
			}
			client.ID = record.UUID
			relays[i][bridgeID] = client
		}
	}
	for _, extra := range p.extras {
		if _, err := e.ensureInbound(inboundSpec{
			source: extra.source, nodeID: node.Id, port: extra.port, remark: extra.remark,
			exclude: extra.source.ExcludeFromSub || extra.fronted, clients: p.snapshot.Clients[extra.source.Id], limits: extra.source.Id,
		}, report); err != nil {
			return err
		}
	}

	report.Step(StepRoutes)
	templates := map[int]*Template{}
	for _, bridge := range p.bridges {
		template, err := e.editTemplate(ctx, bridge, func(t *Template) (*Template, error) {
			for i, entry := range p.entries {
				link, ok := entry.bridges[bridge.Id]
				if !ok {
					continue
				}
				source := t.Outbound(link.Target.Tag)
				if source == nil {
					return nil, fmt.Errorf("outbound %q is missing on %s", link.Target.Tag, bridge.Name)
				}
				target := link.Target
				target.Tag = entry.tag
				target.Address = node.Address
				target.Port = entry.port
				target.ID = relays[i][bridge.Id].ID
				if params, ok := realityOf(entry.source.StreamSettings); ok {
					target.PublicKey, target.ShortID, target.SNI = params.PublicKey, params.ShortID, params.SNI
				}
				if err := t.UpsertOutbound(source, target); err != nil {
					return nil, err
				}
			}
			for _, slot := range p.slots {
				if slot.sources[bridge.Id] == nil {
					continue
				}
				t.RouteInbound(inboundTags(bridge.Id, "in-"+portText(slot.port)+"-tcp"), slot.port, p.entries[slot.entry].tag)
			}
			return t, nil
		})
		if err != nil {
			return err
		}
		templates[bridge.Id] = template
		report.Log("routes on " + bridge.Name + " are saved")
	}

	report.Step(StepBridges)
	created := make([]map[int]*model.Inbound, len(p.slots))
	for k, slot := range p.slots {
		created[k] = map[int]*model.Inbound{}
		for _, bridge := range p.bridges {
			source := slot.sources[bridge.Id]
			if source == nil {
				continue
			}
			inbound, err := e.ensureInbound(inboundSpec{
				source: source.Inbound, nodeID: bridge.Id, port: slot.port, remark: slot.remark,
				exclude: true, clients: p.snapshot.Clients[source.Inbound.Id], limits: source.Inbound.Id,
			}, report)
			if err != nil {
				return err
			}
			if !slices.Contains(inboundTags(bridge.Id, "in-"+portText(slot.port)+"-tcp"), inbound.Tag) {
				if _, err := e.editTemplate(ctx, bridge, func(t *Template) (*Template, error) {
					t.RouteInbound(inboundTags(bridge.Id, inbound.Tag), slot.port, p.entries[slot.entry].tag)
					return t, nil
				}); err != nil {
					return err
				}
			}
			created[k][bridge.Id] = inbound
		}
	}

	report.Step(StepSync)
	ids := []int{node.Id}
	for _, bridge := range p.bridges {
		ids = append(ids, bridge.Id)
	}
	if err := e.WaitSynced(ctx, ids); err != nil {
		return err
	}

	report.Step(StepVerify)
	works := map[string]bool{}
	var failed []string
	for _, bridge := range p.bridges {
		for _, entry := range p.entries {
			if _, ok := entry.bridges[bridge.Id]; !ok {
				continue
			}
			if e.verifyOutbound(ctx, bridge, templates[bridge.Id], entry.tag, report) {
				works[strconv.Itoa(bridge.Id)+" "+entry.tag] = true
			} else {
				failed = append(failed, bridge.Name+" → "+req.Name)
			}
		}
	}

	report.Step(StepBalancer)
	for k, slot := range p.slots {
		var members []int
		for _, bridge := range p.bridges {
			inbound := created[k][bridge.Id]
			if inbound == nil || !works[strconv.Itoa(bridge.Id)+" "+p.entries[slot.entry].tag] || slot.sources[bridge.Id].Inbound.ExcludeFromSub {
				continue
			}
			members = append(members, inbound.Id)
		}
		if len(members) == 0 {
			continue
		}
		if err := e.publish(members); err != nil {
			return err
		}
		strategy, order := "leastLoad", 1
		var sources []int
		for _, source := range slot.sources {
			sources = append(sources, source.Inbound.Id)
			order = max(1, source.Inbound.SubSortIndex)
		}
		if template := p.snapshot.balancerFor(sources); template != nil {
			strategy, order = template.Strategy, template.SortOrder
		}
		if err := e.ensureBalancer(slot.remark, strategy, order, members, report); err != nil {
			return err
		}
	}
	return unverified(failed)
}
