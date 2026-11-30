package cascade

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

var relaySuffixes = []string{"", "-2", "-3"}

func (e *Engine) current(ctx context.Context, nodeID int) (*Snapshot, *Topology, *model.Node, error) {
	s, err := e.LoadSnapshot(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	node := s.node(nodeID)
	if node == nil {
		return nil, nil, nil, errNodeMissing
	}
	return s, BuildTopology(s), node, nil
}

func (e *Engine) updateInbound(id int, change func(ib *model.Inbound) error) (*model.Inbound, error) {
	stored, err := e.Inbounds.GetInbound(id)
	if err != nil {
		return nil, err
	}
	next := *stored
	if err := change(&next); err != nil {
		return nil, err
	}
	if _, _, err := e.Inbounds.UpdateInbound(&next); err != nil {
		return nil, fmt.Errorf("update inbound %q: %w", stored.Remark, err)
	}
	return e.Inbounds.GetInbound(id)
}

func (e *Engine) requireApplied(ctx context.Context, nodeIDs ...int) error {
	var done []int
	for _, id := range nodeIDs {
		if slices.Contains(done, id) {
			continue
		}
		done = append(done, id)
		if err := e.applied(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Snapshot) targetsOn(nodeID int, address string) []VlessTarget {
	template := s.Templates[nodeID]
	if template == nil {
		return nil
	}
	var out []VlessTarget
	for _, target := range template.VlessTargets() {
		if s.sameServer(target.Address, address) {
			out = append(out, target)
		}
	}
	return out
}

func (e *Engine) editOutbounds(ctx context.Context, node *model.Node, change func(target *VlessTarget) bool) (*Template, error) {
	return e.editTemplate(ctx, node, func(t *Template) (*Template, error) {
		for _, target := range t.VlessTargets() {
			next := target
			if !change(&next) || next == target {
				continue
			}
			if err := t.UpsertOutbound(t.Outbound(target.Tag), next); err != nil {
				return nil, err
			}
		}
		return t, nil
	})
}

func (e *Engine) rebuildTemplate(s *Snapshot, t *Topology, node *model.Node) (*Template, error) {
	mine := t.peers(node.Id, RoleBridge)
	plan := &editPlan{node: node}
	twin := plan.twinBridge(s, t)
	if twin == nil || len(mine) == 0 {
		return nil, common.NewError("there is no bridge to restore the routing from")
	}
	template, err := s.Templates[twin.Id].Clone()
	if err != nil {
		return nil, err
	}
	for _, link := range t.LinksFrom(twin.Id) {
		record, err := e.Clients.GetRecordByEmail(nil, relayEmail(node.Name, t.nodeName(link.ExitID)))
		if err != nil {
			return nil, fmt.Errorf("relay client of %s: %w", node.Name, err)
		}
		target := link.Target
		target.ID = record.UUID
		if err := template.UpsertOutbound(template.Outbound(target.Tag), target); err != nil {
			return nil, err
		}
	}
	rename := map[string]string{}
	for _, ib := range s.nodeInbounds(node.Id) {
		for _, other := range s.nodeInbounds(twin.Id) {
			if other.Port != ib.Port {
				continue
			}
			from, to := inboundTags(twin.Id, other.Tag), inboundTags(node.Id, ib.Tag)
			rename[from[0]], rename[from[1]] = to[0], to[1]
		}
	}
	template.RenameInboundTags(rename)
	return template, nil
}

func (e *Engine) applyServer(ctx context.Context, p *editPlan, report *Reporter) error {
	report.Step(StepServer)
	s, t, node, err := e.current(ctx, p.node.Id)
	if err != nil {
		return err
	}
	if node.Address == p.address && node.Port == p.panelPort {
		return nil
	}
	move := node.Address != p.address
	oldAddress := node.Address
	var ports []int
	for _, ib := range s.nodeInbounds(node.Id) {
		if !isFronted(ib.Listen) {
			ports = append(ports, ib.Port)
		}
	}
	prov, err := e.Provision(ctx, ProvisionRequest{
		SshAccessID: p.request.SshAccessID, Address: p.address, PanelPort: p.panelPort,
		OpenPorts: ports, ConnectVia: node.OutboundTag, ChangePort: true,
	}, report.Log)
	if err != nil {
		return err
	}
	candidate := *node
	applyConnection(&candidate, prov)
	candidate.InboundsAdoptedAt = 0
	if err := e.reach(ctx, &candidate, prov, node.OutboundTag); err != nil {
		return err
	}

	if move {
		if err := e.prepareServer(ctx, s, t, node, &candidate, prov, report); err != nil {
			return err
		}
		if err := e.repointReferences(ctx, s, node, oldAddress, candidate.Address, report); err != nil {
			return err
		}
	}

	if err := e.Nodes.Update(node.Id, &candidate); err != nil {
		return err
	}
	if err := database.GetDB().Model(&model.Node{}).Where("id = ?", node.Id).Update("inbounds_adopted_at", 0).Error; err != nil {
		return err
	}
	report.Log(fmt.Sprintf("node %s now uses %s:%d", node.Name, candidate.Address, candidate.Port))
	return nil
}

func (e *Engine) prepareServer(ctx context.Context, s *Snapshot, t *Topology, node, candidate *model.Node, prov *ProvisionResult, report *Reporter) error {
	api, err := e.Direct(candidate)
	if err != nil {
		return err
	}
	readCtx, cancel := context.WithTimeout(ctx, nodeAPITimeout)
	defer cancel()
	setting, err := api.GetXraySetting(readCtx)
	if err != nil {
		return fmt.Errorf("read xray settings of the new server: %w", err)
	}
	present, err := ParseTemplate(setting.Template)
	if err != nil {
		return err
	}
	wanted := s.Templates[node.Id]
	if wanted == nil && t.Roles[node.Id] == RoleBridge {
		if wanted, err = e.rebuildTemplate(s, t, node); err != nil {
			return err
		}
	}
	outdated := prov.Fresh || slices.ContainsFunc(t.LinksFrom(node.Id), func(link Link) bool {
		return !slices.ContainsFunc(present.VlessTargets(), func(v VlessTarget) bool { return v.ID == link.Target.ID })
	})
	if wanted != nil && outdated {
		text, err := wanted.String()
		if err != nil {
			return err
		}
		setting.Template = text
		saveCtx, cancelSave := context.WithTimeout(ctx, nodeAPITimeout)
		defer cancelSave()
		if err := api.SaveXraySetting(saveCtx, *setting); err != nil {
			return fmt.Errorf("save xray settings of the new server: %w", err)
		}
		present = wanted
		report.Log("routing is copied to the new server")
	}
	if err := e.Deploy(ctx, candidate); err != nil {
		return fmt.Errorf("copy inbounds to the new server: %w", err)
	}
	report.Log("inbounds are copied to the new server")

	var failed []string
	switch t.Roles[node.Id] {
	case RoleBridge:
		for _, tag := range linkTags(t.LinksFrom(node.Id)) {
			if !e.verifyThrough(ctx, api, node.Name, present, tag, report) {
				failed = append(failed, node.Name+" → "+tag)
			}
		}
	case RoleExit:
		for _, link := range t.LinksTo(node.Id) {
			bridge := s.node(link.BridgeID)
			if s.Templates[bridge.Id] == nil {
				return common.NewError(bridge.Name + " is unavailable")
			}
			trial, err := s.Templates[bridge.Id].Clone()
			if err != nil {
				return err
			}
			target := link.Target
			target.Address = candidate.Address
			if err := trial.UpsertOutbound(trial.Outbound(target.Tag), target); err != nil {
				return err
			}
			if !e.verifyOutbound(ctx, bridge, trial, target.Tag, report) {
				failed = append(failed, bridge.Name+" → "+node.Name)
			}
		}
	}
	if len(failed) > 0 {
		return common.NewError("the new server does not pass the check, nothing is switched: " + strings.Join(failed, ", "))
	}
	return nil
}

func linkTags(links []Link) []string {
	var tags []string
	for _, link := range links {
		if !slices.Contains(tags, link.Target.Tag) {
			tags = append(tags, link.Target.Tag)
		}
	}
	return tags
}

func (e *Engine) repointReferences(ctx context.Context, s *Snapshot, node *model.Node, from, to string, report *Reporter) error {
	for _, other := range s.Nodes {
		if other.Id == node.Id || len(s.targetsOn(other.Id, from)) == 0 {
			continue
		}
		if _, err := e.editOutbounds(ctx, other, func(target *VlessTarget) bool {
			if !s.sameServer(target.Address, from) {
				return false
			}
			target.Address = to
			return true
		}); err != nil {
			return err
		}
		report.Log("outbounds of " + other.Name + " now point to " + to)
	}
	if err := e.editMain(ctx, func(target *VlessTarget) bool {
		if !s.sameServer(target.Address, from) {
			return false
		}
		target.Address = to
		return true
	}, report); err != nil {
		return err
	}
	if err := database.GetDB().Model(&model.Host{}).Where("address = ?", from).Update("address", to).Error; err != nil {
		return err
	}
	service.InvalidateSubData()
	return nil
}

func (e *Engine) connectPair(ctx context.Context, bridgeID, exitID int, report *Reporter) error {
	s, t, bridge, err := e.current(ctx, bridgeID)
	if err != nil {
		return err
	}
	exit := s.node(exitID)
	if exit == nil {
		return errNodeMissing
	}
	source := s.sourceBridge(t, exitID, bridgeID)
	if source == nil {
		return common.NewError("there is no other bridge to copy the connection to " + exit.Name + " from")
	}
	var links []Link
	for _, link := range t.LinksFrom(source.Id) {
		if link.ExitID == exitID {
			links = append(links, link)
		}
	}
	infos := t.RoutedTo(source.Id, exitID)

	tags := map[string]string{}
	ids := map[string]string{}
	for i, link := range links {
		email := relayEmail(bridge.Name, exit.Name)
		if i > 0 {
			email += "-" + strconv.Itoa(i+1)
		}
		client, err := e.relayClient(email, link.Target.Flow, bridge.Name+" → "+exit.Name)
		if err != nil {
			return err
		}
		if err := e.attachClients(link.ExitInboundID, []model.Client{client}); err != nil {
			return err
		}
		record, err := e.Clients.GetRecordByEmail(nil, email)
		if err != nil {
			return err
		}
		ids[link.Target.Tag] = record.UUID
		tags[link.Target.Tag] = link.Target.Tag
		if existing := s.Templates[bridgeID].Outbound(link.Target.Tag); existing != nil {
			if target, ok := vlessTargetOf(existing); !ok || !s.sameServer(target.Address, exit.Address) {
				tags[link.Target.Tag] = link.Target.Tag + "-2"
			}
		}
	}

	sourceTemplate := s.Templates[source.Id]
	template, err := e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
		for _, link := range links {
			target := link.Target
			target.ID = ids[link.Target.Tag]
			target.Tag = tags[link.Target.Tag]
			if err := next.UpsertOutbound(sourceTemplate.Outbound(link.Target.Tag), target); err != nil {
				return nil, err
			}
		}
		for _, info := range infos {
			port := info.Inbound.Port
			next.RouteInbound(inboundTags(bridgeID, "in-"+portText(port)+"-tcp"), port, tags[info.OutboundTag])
		}
		return next, nil
	})
	if err != nil {
		return err
	}

	created := map[int]int{}
	for _, info := range infos {
		ib := info.Inbound
		inbound, err := e.ensureInbound(inboundSpec{
			source: ib, nodeID: bridgeID, port: ib.Port, remark: ib.Remark, exclude: true,
			clients: s.Clients[ib.Id], limits: ib.Id,
		}, report)
		if err != nil {
			return err
		}
		if template.DefaultRoute(inboundTags(bridgeID, inbound.Tag), ib.Port) != tags[info.OutboundTag] {
			if template, err = e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
				next.RouteInbound(inboundTags(bridgeID, inbound.Tag), ib.Port, tags[info.OutboundTag])
				return next, nil
			}); err != nil {
				return err
			}
		}
		if !info.Fronted {
			var hosts []*model.Host
			for _, host := range s.Hosts {
				if host.InboundId == ib.Id {
					hosts = append(hosts, host)
				}
			}
			if err := copyHosts(hosts, source.Address, bridge.Address, inbound.Id); err != nil {
				return err
			}
		}
		created[ib.Id] = inbound.Id
	}

	if err := e.WaitSynced(ctx, []int{bridgeID, exitID}); err != nil {
		return err
	}
	works := map[string]bool{}
	var failed []string
	for _, tag := range linkTags(links) {
		if e.verifyOutbound(ctx, bridge, template, tags[tag], report) {
			works[tag] = true
		} else {
			failed = append(failed, bridge.Name+" → "+exit.Name)
		}
	}
	for _, info := range infos {
		ib := info.Inbound
		if !works[info.OutboundTag] || info.Fronted || ib.ExcludeFromSub {
			continue
		}
		if err := e.publish([]int{created[ib.Id]}); err != nil {
			return err
		}
		strategy, order := "leastLoad", max(1, ib.SubSortIndex)
		if existing := s.balancerFor([]int{ib.Id}); existing != nil {
			strategy, order = existing.Strategy, existing.SortOrder
		}
		if err := e.ensureBalancer(ib.Remark, strategy, order, []int{ib.Id, created[ib.Id]}, report); err != nil {
			return err
		}
	}
	return unverified(failed)
}

func (e *Engine) disconnectPair(ctx context.Context, bridgeID, exitID int, report *Reporter) error {
	s, t, bridge, err := e.current(ctx, bridgeID)
	if err != nil {
		return err
	}
	exit := s.node(exitID)
	if exit == nil {
		return errNodeMissing
	}
	var tags []string
	for _, target := range s.targetsOn(bridgeID, exit.Address) {
		tags = append(tags, target.Tag)
	}
	var doomed []*model.Inbound
	ids := map[int]bool{}
	for _, info := range t.NodeInbounds(bridgeID) {
		if info.Role != InboundRelay && slices.Contains(tags, info.OutboundTag) {
			doomed = append(doomed, info.Inbound)
			ids[info.Inbound.Id] = true
		}
	}
	if err := e.leaveBalancers(ids, report); err != nil {
		return err
	}
	if err := e.deleteInbounds(doomed, report); err != nil {
		return err
	}
	if len(doomed) > 0 {
		if err := e.requireApplied(ctx, bridgeID); err != nil {
			return fmt.Errorf("%s has not removed the connection yet, its routes are kept: %w", bridge.Name, err)
		}
	}
	if len(tags) > 0 {
		if _, err := e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
			for _, tag := range tags {
				next.RemoveOutbound(tag)
			}
			return next, nil
		}); err != nil {
			return err
		}
		report.Log("routes on " + bridge.Name + " are removed")
	}
	for _, suffix := range relaySuffixes {
		record, err := e.Clients.GetRecordByEmail(nil, relayEmail(bridge.Name, exit.Name)+suffix)
		if database.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := e.Clients.Delete(&e.Inbounds, record.Id, false); err != nil {
			return err
		}
		report.Log("relay client " + record.Email + " is removed")
	}
	return nil
}

func findConnection(t *Topology, exitID int, change connectionChange) *connection {
	list := t.connectionsTo(exitID)
	for _, name := range []string{change.from, change.name} {
		for _, item := range list {
			if item.name == name && item.fronted == change.fronted {
				return item
			}
		}
	}
	return nil
}

func (e *Engine) applyConnection(ctx context.Context, p *editPlan, change connectionChange, report *Reporter) error {
	if change.movePort {
		if err := e.moveEntryPort(ctx, p.node.Id, change, report); err != nil {
			return err
		}
	}
	s, t, _, err := e.current(ctx, p.node.Id)
	if err != nil {
		return err
	}
	item := findConnection(t, p.node.Id, change)
	if item == nil {
		return common.NewError("connection " + change.from + " is not found")
	}
	if change.name != change.from {
		if err := e.renameConnection(item, change.name, report); err != nil {
			return err
		}
	}
	if change.movePort {
		if err := e.moveClientPort(ctx, s, t, item, change, report); err != nil {
			return err
		}
	}
	if change.moveSNI {
		if err := e.changeClientSNI(ctx, s, item, change, report); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) renameConnection(item *connection, name string, report *Reporter) error {
	ids := map[int]bool{}
	for _, info := range item.inbounds {
		ids[info.Inbound.Id] = true
		if info.Inbound.Remark == name {
			continue
		}
		if _, err := e.updateInbound(info.Inbound.Id, func(ib *model.Inbound) error {
			ib.Remark = name
			return nil
		}); err != nil {
			return err
		}
	}
	balancers, err := e.Balancers.List()
	if err != nil {
		return err
	}
	for _, b := range balancers {
		foreign := slices.ContainsFunc(b.InboundIds, func(id int) bool { return !ids[id] })
		if len(b.InboundIds) == 0 || foreign || b.Remark == name {
			continue
		}
		b.Remark = name
		if _, err := e.Balancers.Update(b.Id, b, nil); err != nil {
			return err
		}
	}
	report.Log("connection is renamed to " + strconv.Quote(name))
	return nil
}

func publicKeys(inbounds []*InboundInfo) []string {
	var keys []string
	for _, info := range inbounds {
		if params, ok := realityOf(info.Inbound.StreamSettings); ok && params.PublicKey != "" {
			keys = append(keys, params.PublicKey)
		}
	}
	return keys
}

func (s *Snapshot) dialsBridge(target VlessTarget, item *connection) bool {
	return slices.ContainsFunc(item.inbounds, func(info *InboundInfo) bool {
		node := s.node(info.NodeID)
		return node != nil && s.sameServer(target.Address, node.Address)
	}) && slices.Contains(publicKeys(item.inbounds), target.PublicKey)
}

func (e *Engine) moveClientPort(ctx context.Context, s *Snapshot, t *Topology, item *connection, change connectionChange, report *Reporter) error {
	type moved struct {
		info    *InboundInfo
		oldTags []string
		oldPort int
		tag     string
	}
	var list []moved
	var bridges []int
	for _, info := range item.inbounds {
		if info.Inbound.Port == change.port {
			continue
		}
		bridge := s.node(info.NodeID)
		entry := moved{info: info, oldTags: inboundTags(bridge.Id, info.Inbound.Tag), oldPort: info.Inbound.Port, tag: info.OutboundTag}
		if _, err := e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
			next.RouteInbound(inboundTags(bridge.Id, "in-"+portText(change.port)+"-tcp"), change.port, entry.tag)
			return next, nil
		}); err != nil {
			return err
		}
		if _, err := e.updateInbound(info.Inbound.Id, func(ib *model.Inbound) error {
			ib.Port = change.port
			return nil
		}); err != nil {
			return err
		}
		if err := database.GetDB().Model(&model.Host{}).Where("inbound_id = ? AND port = ?", info.Inbound.Id, entry.oldPort).Update("port", change.port).Error; err != nil {
			return err
		}
		list = append(list, entry)
		bridges = append(bridges, bridge.Id)
		report.Log(fmt.Sprintf("port of %q on %s is %d", info.Inbound.Remark, bridge.Name, change.port))
	}
	if err := e.editMain(ctx, func(target *VlessTarget) bool {
		if target.Port != change.oldPort || !s.dialsBridge(*target, item) {
			return false
		}
		target.Port = change.port
		return true
	}, report); err != nil {
		return err
	}
	if err := e.requireApplied(ctx, bridges...); err != nil {
		return err
	}
	for _, entry := range list {
		bridge := s.node(entry.info.NodeID)
		fresh, err := e.Inbounds.GetInbound(entry.info.Inbound.Id)
		if err != nil {
			return err
		}
		if _, err := e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
			next.UnrouteInbound(entry.oldTags, entry.oldPort)
			next.RouteInbound(inboundTags(bridge.Id, fresh.Tag), change.port, entry.tag)
			return next, nil
		}); err != nil {
			return err
		}
	}
	service.InvalidateSubData()
	return nil
}

func (e *Engine) changeClientSNI(ctx context.Context, s *Snapshot, item *connection, change connectionChange, report *Reporter) error {
	var bridges []int
	ports := map[int]bool{}
	for _, info := range item.inbounds {
		fresh, err := e.Inbounds.GetInbound(info.Inbound.Id)
		if err != nil {
			return err
		}
		ports[fresh.Port] = true
		bridges = append(bridges, info.NodeID)
		if strings.EqualFold(sniOf(fresh), change.sni) {
			continue
		}
		if _, err := e.updateInbound(fresh.Id, func(ib *model.Inbound) error {
			stream, err := withServerNames(ib.StreamSettings, change.sni)
			ib.StreamSettings = stream
			return err
		}); err != nil {
			return err
		}
		if err := database.GetDB().Model(&model.Host{}).Where("inbound_id = ? AND sni = ?", fresh.Id, change.oldSNI).Update("sni", change.sni).Error; err != nil {
			return err
		}
	}
	if err := e.editMain(ctx, func(target *VlessTarget) bool {
		if !ports[target.Port] || !s.dialsBridge(*target, item) {
			return false
		}
		target.SNI = change.sni
		return true
	}, report); err != nil {
		return err
	}
	service.InvalidateSubData()
	report.Log("domain of " + strconv.Quote(change.name) + " is " + change.sni)
	return e.requireApplied(ctx, bridges...)
}

func (e *Engine) moveEntryPort(ctx context.Context, exitID int, change connectionChange, report *Reporter) error {
	s, t, exit, err := e.current(ctx, exitID)
	if err != nil {
		return err
	}
	for _, entry := range t.entryInbounds(exitID) {
		if entry.Port != change.oldPort {
			continue
		}
		created, err := e.ensureInbound(inboundSpec{
			source: entry, nodeID: exitID, port: change.port, remark: entry.Remark, exclude: true,
			clients: s.Clients[entry.Id], limits: entry.Id,
		}, report)
		if err != nil {
			return err
		}
		if err := e.requireApplied(ctx, exitID); err != nil {
			return err
		}
		if err := e.switchEntry(ctx, s, t, exit, func(target VlessTarget) bool { return target.Port == entry.Port }, func(target *VlessTarget) {
			target.Port = created.Port
		}, report); err != nil {
			return err
		}
		if err := e.deleteInbounds([]*model.Inbound{entry}, report); err != nil {
			return err
		}
		if err := e.requireApplied(ctx, exitID); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) switchEntry(ctx context.Context, s *Snapshot, t *Topology, exit *model.Node, matches func(VlessTarget) bool, change func(*VlessTarget), report *Reporter) error {
	rewrite := func(tags *[]string) func(target *VlessTarget) bool {
		return func(target *VlessTarget) bool {
			if !s.sameServer(target.Address, exit.Address) || !matches(*target) {
				return false
			}
			change(target)
			if !slices.Contains(*tags, target.Tag) {
				*tags = append(*tags, target.Tag)
			}
			return true
		}
	}
	var bridges []*model.Node
	var failed []string
	for _, bridgeID := range t.peers(exit.Id, RoleExit) {
		bridge := s.node(bridgeID)
		if s.Templates[bridgeID] == nil {
			return common.NewError(bridge.Name + " is unavailable")
		}
		trial, err := s.Templates[bridgeID].Clone()
		if err != nil {
			return err
		}
		var tags []string
		edit := rewrite(&tags)
		for _, target := range trial.VlessTargets() {
			next := target
			if !edit(&next) || next == target {
				continue
			}
			if err := trial.UpsertOutbound(trial.Outbound(target.Tag), next); err != nil {
				return err
			}
		}
		for _, tag := range tags {
			if !e.verifyOutbound(ctx, bridge, trial, tag, report) {
				failed = append(failed, bridge.Name+" → "+exit.Name)
			}
		}
		bridges = append(bridges, bridge)
	}
	if len(failed) > 0 {
		return common.NewError("the connection check failed, the bridges keep the previous entry: " + strings.Join(failed, ", "))
	}
	for _, bridge := range bridges {
		var tags []string
		if _, err := e.editOutbounds(ctx, bridge, rewrite(&tags)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) applyEntrySNI(ctx context.Context, p *editPlan, report *Reporter) error {
	report.Step(StepEntry)
	s, t, exit, err := e.current(ctx, p.node.Id)
	if err != nil {
		return err
	}
	entries := t.entryInbounds(exit.Id)
	setNames := func(id int, names ...string) error {
		_, err := e.updateInbound(id, func(ib *model.Inbound) error {
			stream, err := withServerNames(ib.StreamSettings, names...)
			ib.StreamSettings = stream
			return err
		})
		return err
	}
	for _, entry := range entries {
		names := []string{p.entrySNI}
		for _, name := range serverNames(entry.StreamSettings) {
			if !strings.EqualFold(name, p.entrySNI) {
				names = append(names, name)
			}
		}
		if err := setNames(entry.Id, names...); err != nil {
			return err
		}
	}
	if err := e.requireApplied(ctx, exit.Id); err != nil {
		return err
	}
	if err := e.switchEntry(ctx, s, t, exit, func(VlessTarget) bool { return true }, func(target *VlessTarget) {
		target.SNI = p.entrySNI
	}, report); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := setNames(entry.Id, p.entrySNI); err != nil {
			return err
		}
	}
	return e.requireApplied(ctx, exit.Id)
}

func replaceName(text, from, to string) string {
	pattern := regexp.MustCompile(`(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(from) + `($|[^\p{L}\p{N}])`)
	for range 4 {
		text = pattern.ReplaceAllString(text, "${1}"+strings.ReplaceAll(to, "$", "$$")+"${2}")
	}
	return text
}

func (e *Engine) renameRelay(from, to, from2, to2 string, report *Reporter) error {
	record, err := e.Clients.GetRecordByEmail(nil, from)
	if database.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := e.Clients.GetRecordByEmail(nil, to); err == nil {
		return common.NewError("client " + to + " already exists")
	} else if !database.IsNotFound(err) {
		return err
	}
	flow, err := e.Clients.EffectiveFlow(nil, record.Id)
	if err != nil {
		return err
	}
	client := record.ToClient()
	client.Email = to
	client.Flow = flow
	client.Comment = replaceName(client.Comment, from2, to2)
	if _, err := e.Clients.Update(&e.Inbounds, record.Id, *client, record.LimitHwid); err != nil {
		return fmt.Errorf("rename relay client %s: %w", from, err)
	}
	report.Log("relay client " + from + " is renamed to " + to)
	return nil
}

func (e *Engine) applyRename(ctx context.Context, p *editPlan, report *Reporter) error {
	report.Step(StepRename)
	s, t, node, err := e.current(ctx, p.node.Id)
	if err != nil {
		return err
	}
	from, to := node.Name, p.newName
	if from == to {
		return nil
	}
	for _, other := range s.Nodes {
		if other.Id == node.Id {
			continue
		}
		for _, suffix := range relaySuffixes {
			if err := e.renameRelay(relayEmail(from, other.Name)+suffix, relayEmail(to, other.Name)+suffix, from, to, report); err != nil {
				return err
			}
			if err := e.renameRelay(relayEmail(other.Name, from)+suffix, relayEmail(other.Name, to)+suffix, from, to, report); err != nil {
				return err
			}
		}
	}
	if t.Roles[node.Id] == RoleExit {
		for _, bridgeID := range t.peers(node.Id, RoleExit) {
			bridge := s.node(bridgeID)
			if _, err := e.editTemplate(ctx, bridge, func(next *Template) (*Template, error) {
				for _, suffix := range relaySuffixes {
					next.RenameOutbound(outboundTagFor(from)+suffix, outboundTagFor(to)+suffix)
				}
				return next, nil
			}); err != nil {
				return err
			}
		}
	}
	for _, info := range t.sortedInbounds() {
		ib := info.Inbound
		if info.Role != InboundRelay && info.NodeID != node.Id {
			continue
		}
		remark := replaceName(ib.Remark, from, to)
		if remark == ib.Remark {
			continue
		}
		if _, err := e.updateInbound(ib.Id, func(next *model.Inbound) error {
			next.Remark = remark
			return nil
		}); err != nil {
			return err
		}
	}
	stored, err := e.Nodes.GetById(node.Id)
	if err != nil {
		return err
	}
	stored.ApiToken = ""
	stored.Name = to
	if err := e.Nodes.Update(node.Id, stored); err != nil {
		return err
	}
	report.Log("node " + from + " is renamed to " + to)
	return nil
}

func (e *Engine) runEdit(ctx context.Context, p *editPlan, report *Reporter) error {
	if p.move || p.repanel {
		if err := e.applyServer(ctx, p, report); err != nil {
			return err
		}
	}
	var failed []error
	if len(p.connect) > 0 {
		report.Step(StepConnect)
		for _, item := range p.connect {
			if err := e.connectPair(ctx, item.bridge.Id, item.exit.Id, report); err != nil {
				failed = append(failed, err)
			}
		}
		if len(failed) > 0 {
			return errors.Join(failed...)
		}
	}
	if len(p.disconnect) > 0 {
		report.Step(StepDisconnect)
		for _, item := range p.disconnect {
			if err := e.disconnectPair(ctx, item.bridge.Id, item.exit.Id, report); err != nil {
				return err
			}
		}
	}
	if len(p.connections) > 0 {
		report.Step(StepConnections)
		for _, change := range p.connections {
			if err := e.applyConnection(ctx, p, change, report); err != nil {
				return err
			}
		}
	}
	if p.entrySNI != "" {
		if err := e.applyEntrySNI(ctx, p, report); err != nil {
			return err
		}
	}
	if p.newName != p.oldName {
		if err := e.applyRename(ctx, p, report); err != nil {
			return err
		}
	}

	report.Step(StepSync)
	s, t, node, err := e.current(ctx, p.node.Id)
	if err != nil {
		return err
	}
	touched := []int{node.Id}
	var links []Link
	for _, link := range t.Links {
		if link.BridgeID == node.Id || link.ExitID == node.Id {
			links = append(links, link)
			touched = append(touched, link.BridgeID, link.ExitID)
		}
	}
	slices.Sort(touched)
	for _, id := range slices.Compact(touched) {
		if err := e.applied(ctx, id); err != nil {
			report.Warn("notApplied", map[string]string{"node": t.nodeName(id), "error": err.Error()})
		}
	}

	report.Step(StepVerify)
	var broken []string
	checked := map[string]bool{}
	for _, link := range links {
		key := strconv.Itoa(link.BridgeID) + " " + link.Target.Tag
		if checked[key] {
			continue
		}
		checked[key] = true
		bridge := s.node(link.BridgeID)
		if s.Templates[bridge.Id] == nil {
			report.Warn("notApplied", map[string]string{"node": bridge.Name, "error": s.NodeErrors[bridge.Id]})
			continue
		}
		if !e.verifyOutbound(ctx, bridge, s.Templates[bridge.Id], link.Target.Tag, report) {
			broken = append(broken, bridge.Name+" → "+t.nodeName(link.ExitID))
		}
	}
	if len(broken) > 0 {
		return common.NewError("the changes are applied, but the check failed: " + strings.Join(broken, ", "))
	}
	return nil
}
