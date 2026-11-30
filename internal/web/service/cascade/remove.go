package cascade

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type hostMove struct {
	host *model.Host
	to   *model.Inbound
}

type mainRepoint struct {
	tag     string
	address string
	node    string
}

type removePlan struct {
	*Plan
	request  RemoveRequest
	snapshot *Snapshot
	topology *Topology
	node     *model.Node
	role     string
	routes   map[int][]string
	front    []*model.Inbound
	back     []*model.Inbound
	relays   []model.ClientRecord
	hosts    []hostMove
	repoints []mainRepoint
}

func (s *Snapshot) sameServer(a, b string) bool {
	first := s.addresses(a)
	return slices.ContainsFunc(s.addresses(b), func(x string) bool { return slices.Contains(first, x) })
}

func (s *Snapshot) replacementFor(removed *model.Node, topology *Topology, target VlessTarget) *model.Node {
	for _, node := range s.Nodes {
		if node.Id == removed.Id || !node.Enable || topology.Roles[node.Id] != RoleBridge {
			continue
		}
		for _, ib := range s.nodeInbounds(node.Id) {
			if ib.Port != target.Port || !ib.Enable {
				continue
			}
			params, ok := realityOf(ib.StreamSettings)
			if !ok || params.PublicKey != target.PublicKey {
				continue
			}
			if slices.ContainsFunc(s.Clients[ib.Id], func(c model.Client) bool { return c.ID == target.ID }) {
				return node
			}
		}
	}
	return nil
}

func (s *Snapshot) twinInbound(removed *model.Node, ib *model.Inbound) *model.Inbound {
	for _, other := range s.Inbounds {
		if nodeIDOf(other) == removed.Id || other.NodeID == nil {
			continue
		}
		if other.Remark == ib.Remark && other.Port == ib.Port && isFronted(other.Listen) && other.Enable {
			return other
		}
	}
	return nil
}

func (p *removePlan) linkedOutbounds() []string {
	var ids []string
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, other := range p.snapshot.Nodes {
		template := p.snapshot.Templates[other.Id]
		if other.Id == p.node.Id || template == nil {
			continue
		}
		for _, target := range template.VlessTargets() {
			if !p.snapshot.sameServer(target.Address, p.node.Address) {
				continue
			}
			add(target.ID)
			p.routes[other.Id] = append(p.routes[other.Id], target.Tag)
		}
	}
	for _, link := range p.topology.LinksFrom(p.node.Id) {
		add(link.Target.ID)
		p.routes[p.node.Id] = append(p.routes[p.node.Id], link.Target.Tag)
	}
	return ids
}

func (p *removePlan) relayEmails() []string {
	var emails []string
	own := p.node.Name
	for _, other := range p.snapshot.Nodes {
		if other.Id == p.node.Id {
			continue
		}
		for _, base := range []string{relayEmail(other.Name, own), relayEmail(own, other.Name)} {
			emails = append(emails, base, base+"-2", base+"-3")
		}
	}
	return emails
}

func (p *removePlan) uuidsStillUsed() map[string]bool {
	used := map[string]bool{}
	for _, node := range p.snapshot.Nodes {
		template := p.snapshot.Templates[node.Id]
		if node.Id == p.node.Id || template == nil {
			continue
		}
		for _, target := range template.VlessTargets() {
			if !slices.Contains(p.routes[node.Id], target.Tag) {
				used[target.ID] = true
			}
		}
	}
	return used
}

func (p *removePlan) findRelays(ids []string) error {
	var records []model.ClientRecord
	query := database.GetDB().Where("email IN ?", p.relayEmails())
	if len(ids) > 0 {
		query = query.Or("uuid IN ?", ids)
	}
	if err := query.Order("email asc").Find(&records).Error; err != nil {
		return err
	}
	used := p.uuidsStillUsed()
	for _, record := range records {
		if strings.HasPrefix(record.Email, "relay-") && !used[record.UUID] {
			p.relays = append(p.relays, record)
		}
	}
	return nil
}

func (e *Engine) planRemove(s *Snapshot, req RemoveRequest) (*removePlan, error) {
	p := &removePlan{request: req, snapshot: s, topology: BuildTopology(s), routes: map[int][]string{}}
	p.node = s.node(req.NodeID)
	if p.node == nil {
		p.Plan = newPlan("")
		p.block("nodeMissing")
		return p, nil
	}
	p.Plan = newPlan(p.node.Name)
	p.role = p.topology.Roles[p.node.Id]
	if s.Templates[p.node.Id] == nil {
		p.warn("nodeOffline", "node", p.node.Name)
	}
	for _, id := range sortedKeys(s.NodeErrors) {
		if node := s.node(id); node != nil && node.Enable && id != p.node.Id {
			p.warn("nodeSkipped", "node", node.Name, "error", s.NodeErrors[id])
		}
	}

	ids := p.linkedOutbounds()
	var dependent []*model.Inbound
	for _, bridgeID := range sortedKeys(p.routes) {
		if bridgeID == p.node.Id {
			continue
		}
		for _, info := range p.topology.NodeInbounds(bridgeID) {
			if info.Role != InboundRelay && slices.Contains(p.routes[bridgeID], info.OutboundTag) {
				dependent = append(dependent, info.Inbound)
			}
		}
	}
	own := s.nodeInbounds(p.node.Id)
	switch {
	case len(dependent) > 0 || p.role == RoleExit:
		p.front, p.back = dependent, own
	default:
		p.front = own
	}

	if p.role == RoleBridge {
		for _, link := range p.topology.LinksFrom(p.node.Id) {
			exit := s.node(link.ExitID)
			others := slices.ContainsFunc(p.topology.LinksTo(link.ExitID), func(l Link) bool { return l.BridgeID != p.node.Id })
			if !others {
				p.warn("lastBridge", "exit", exit.Name)
			}
		}
		for _, ib := range own {
			if !isFronted(ib.Listen) {
				continue
			}
			twin := s.twinInbound(p.node, ib)
			for _, host := range s.Hosts {
				if host.InboundId != ib.Id {
					continue
				}
				if twin == nil {
					p.warn("hostRemoved", "host", host.Remark, "inbound", ib.Remark)
					continue
				}
				p.hosts = append(p.hosts, hostMove{host: host, to: twin})
			}
		}
	}

	if err := p.planMainOutbounds(e); err != nil {
		return nil, err
	}
	if err := p.findRelays(ids); err != nil {
		return nil, err
	}
	p.describe()
	return p, nil
}

func (p *removePlan) describe() {
	s := p.snapshot
	for _, repoint := range p.repoints {
		p.action("repointMain", "outbound", repoint.tag, "node", repoint.node)
	}
	for _, move := range p.hosts {
		p.action("moveHost", "host", move.host.Remark, "node", s.node(nodeIDOf(move.to)).Name)
	}
	doomed := p.doomed()
	for _, b := range s.Balancers {
		lost := 0
		for _, id := range b.InboundIds {
			if doomed[id] {
				lost++
			}
		}
		switch {
		case lost == 0:
		case lost == len(b.InboundIds):
			p.action("removeBalancer", "remark", b.Remark)
		default:
			p.action("shrinkBalancer", "remark", b.Remark, "members", countText(len(b.InboundIds)-lost))
		}
	}
	inbounds := func(list []*model.Inbound) {
		for _, ib := range list {
			p.action("removeInbound", "node", s.node(nodeIDOf(ib)).Name, "remark", ib.Remark, "port", portText(ib.Port))
		}
	}
	inbounds(p.front)
	for _, nodeID := range sortedKeys(p.routes) {
		for _, tag := range p.routes[nodeID] {
			p.action("removeRoute", "node", s.node(nodeID).Name, "outbound", tag)
		}
	}
	for _, record := range p.relays {
		p.action("removeClient", "email", record.Email)
	}
	inbounds(p.back)
	p.action("removeNode", "node", p.node.Name)
	if p.request.Uninstall {
		if p.request.SshAccessID == 0 {
			p.block("sshRequired")
		}
		p.action("uninstall", "node", p.node.Name)
	}
}

func (p *removePlan) doomed() map[int]bool {
	doomed := map[int]bool{}
	for _, ib := range append(slices.Clone(p.front), p.back...) {
		doomed[ib.Id] = true
	}
	return doomed
}

func (p *removePlan) planMainOutbounds(e *Engine) error {
	raw, err := e.Settings.GetXrayConfigTemplate()
	if err != nil {
		return err
	}
	main, err := ParseTemplate(raw)
	if err != nil {
		return err
	}
	panelOutbound, err := e.Settings.GetPanelOutbound()
	if err != nil {
		return err
	}
	for _, target := range main.VlessTargets() {
		if !p.snapshot.sameServer(target.Address, p.node.Address) {
			continue
		}
		used := target.Tag == panelOutbound || slices.ContainsFunc(p.snapshot.Nodes, func(n *model.Node) bool {
			return n.Id != p.node.Id && n.OutboundTag == target.Tag
		})
		replacement := p.snapshot.replacementFor(p.node, p.topology, target)
		switch {
		case replacement != nil:
			p.repoints = append(p.repoints, mainRepoint{tag: target.Tag, address: replacement.Address, node: replacement.Name})
		case used:
			p.block("mainOutbound", "outbound", target.Tag, "node", p.node.Name)
		default:
			p.warn("mainOutboundStale", "outbound", target.Tag, "node", p.node.Name)
		}
	}
	return nil
}

func removeSteps(p *removePlan) []string {
	var steps []string
	if len(p.repoints) > 0 {
		steps = append(steps, StepMainOutbound)
	}
	if len(p.hosts) > 0 {
		steps = append(steps, StepHosts)
	}
	steps = append(steps, StepBalancer, StepInbounds, StepRoutes, StepClients)
	if len(p.back) > 0 {
		steps = append(steps, StepNodeInbounds)
	}
	steps = append(steps, StepSync, StepNode)
	if p.request.Uninstall {
		steps = append(steps, StepUninstall)
	}
	return append(steps, StepVerify)
}

func (e *Engine) applied(ctx context.Context, nodeID int) error {
	node, err := e.Nodes.GetById(nodeID)
	if err != nil {
		return err
	}
	if !node.Enable || node.Status == "offline" {
		return fmt.Errorf("%s is offline", node.Name)
	}
	return e.WaitSynced(ctx, []int{nodeID})
}

func (e *Engine) editMain(ctx context.Context, change func(target *VlessTarget) bool, report *Reporter) error {
	raw, err := e.Settings.GetXrayConfigTemplate()
	if err != nil {
		return err
	}
	main, err := ParseTemplate(raw)
	if err != nil {
		return err
	}
	changed := false
	for _, target := range main.VlessTargets() {
		next := target
		if !change(&next) || next == target {
			continue
		}
		if err := main.UpsertOutbound(main.Outbound(target.Tag), next); err != nil {
			return err
		}
		changed = true
		report.Log(fmt.Sprintf("main outbound %s now points to %s:%d", next.Tag, next.Address, next.Port))
	}
	if !changed {
		return nil
	}
	next, err := main.String()
	if err != nil {
		return err
	}
	if err := e.Xray.SaveXraySetting(next); err != nil {
		return err
	}
	if e.MainChanged != nil {
		e.MainChanged()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(e.MainPause):
		return nil
	}
}

func (e *Engine) moveHosts(p *removePlan, report *Reporter) error {
	for _, move := range p.hosts {
		if err := database.GetDB().Model(&model.Host{}).Where("id = ?", move.host.Id).Update("inbound_id", move.to.Id).Error; err != nil {
			return err
		}
		if move.to.ExcludeFromSub {
			if err := database.GetDB().Model(&model.Inbound{}).Where("id = ?", move.to.Id).Update("exclude_from_sub", false).Error; err != nil {
				return err
			}
			if err := e.Nodes.MarkNodeDirty(nodeIDOf(move.to)); err != nil {
				return err
			}
		}
		report.Log("host " + move.host.Remark + " is moved to " + strconv.Quote(move.to.Remark))
	}
	service.InvalidateSubData()
	return nil
}

func (e *Engine) leaveBalancers(doomed map[int]bool, report *Reporter) error {
	balancers, err := e.Balancers.List()
	if err != nil {
		return err
	}
	for _, b := range balancers {
		before := len(b.InboundIds)
		b.InboundIds = slices.DeleteFunc(b.InboundIds, func(id int) bool { return doomed[id] })
		switch {
		case len(b.InboundIds) == before:
			continue
		case len(b.InboundIds) == 0:
			if err := e.Balancers.Delete(b.Id); err != nil {
				return err
			}
			report.Log("balancer " + strconv.Quote(b.Remark) + " is removed")
		default:
			if _, err := e.Balancers.Update(b.Id, b, nil); err != nil {
				return err
			}
			report.Log("balancer " + strconv.Quote(b.Remark) + " is updated")
		}
	}
	return nil
}

func (e *Engine) deleteInbounds(list []*model.Inbound, report *Reporter) error {
	for _, ib := range list {
		if _, err := e.Inbounds.DelInbound(ib.Id); err != nil {
			return err
		}
		report.Log("inbound " + strconv.Quote(ib.Remark) + " is removed")
	}
	return nil
}

func (e *Engine) removeRoutes(ctx context.Context, p *removePlan, pending map[int]error, report *Reporter) {
	for _, nodeID := range sortedKeys(p.routes) {
		node := p.snapshot.node(nodeID)
		tags := p.routes[nodeID]
		err := pending[nodeID]
		if err == nil {
			_, err = e.editTemplate(ctx, node, func(t *Template) (*Template, error) {
				for _, tag := range tags {
					t.RemoveOutbound(tag)
				}
				return t, nil
			})
		}
		if err != nil {
			report.Warn("routesNotRemoved", map[string]string{"node": node.Name, "outbound": strings.Join(tags, ", "), "error": err.Error()})
			continue
		}
		report.Log("routes on " + node.Name + " are removed")
	}
}

func (e *Engine) verifyRemaining(ctx context.Context, p *removePlan, report *Reporter) {
	checked := map[string]bool{}
	for _, link := range p.topology.Links {
		key := strconv.Itoa(link.BridgeID) + " " + link.Target.Tag
		if link.BridgeID == p.node.Id || link.ExitID == p.node.Id || checked[key] {
			continue
		}
		checked[key] = true
		node := p.snapshot.node(link.BridgeID)
		template, _, err := e.readTemplate(ctx, node)
		if err != nil {
			report.Warn("outboundTestFailed", map[string]string{"node": node.Name, "outbound": link.Target.Tag, "error": err.Error()})
			continue
		}
		e.verifyOutbound(ctx, node, template, link.Target.Tag, report)
	}
}

func (e *Engine) runRemove(ctx context.Context, p *removePlan, report *Reporter) error {
	if len(p.repoints) > 0 {
		report.Step(StepMainOutbound)
		if err := e.editMain(ctx, func(target *VlessTarget) bool {
			for _, repoint := range p.repoints {
				if target.Tag == repoint.tag {
					target.Address = repoint.address
					return true
				}
			}
			return false
		}, report); err != nil {
			return err
		}
	}
	if len(p.hosts) > 0 {
		report.Step(StepHosts)
		if err := e.moveHosts(p, report); err != nil {
			return err
		}
	}

	report.Step(StepBalancer)
	if err := e.leaveBalancers(p.doomed(), report); err != nil {
		return err
	}

	report.Step(StepInbounds)
	if err := e.deleteInbounds(p.front, report); err != nil {
		return err
	}
	pending := map[int]error{}
	waited := map[int]bool{}
	for _, ib := range p.front {
		nodeID := nodeIDOf(ib)
		if waited[nodeID] || nodeID == p.node.Id {
			continue
		}
		waited[nodeID] = true
		if err := e.applied(ctx, nodeID); err != nil {
			pending[nodeID] = err
		}
	}

	report.Step(StepRoutes)
	e.removeRoutes(ctx, p, pending, report)

	report.Step(StepClients)
	touched := []int{p.node.Id}
	for _, record := range p.relays {
		inboundIDs, err := e.Clients.GetInboundIdsForRecord(record.Id)
		if err != nil {
			return err
		}
		for _, id := range inboundIDs {
			if ib := p.snapshot.inbound(id); ib != nil && !slices.Contains(touched, nodeIDOf(ib)) {
				touched = append(touched, nodeIDOf(ib))
			}
		}
		if _, err := e.Clients.Delete(&e.Inbounds, record.Id, false); err != nil {
			return err
		}
		report.Log("relay client " + record.Email + " is removed")
	}

	if len(p.back) > 0 {
		report.Step(StepNodeInbounds)
		if err := e.deleteInbounds(p.back, report); err != nil {
			return err
		}
	}

	report.Step(StepSync)
	for _, nodeID := range touched {
		if p.snapshot.node(nodeID) == nil {
			continue
		}
		if err := e.applied(ctx, nodeID); err != nil {
			report.Warn("notApplied", map[string]string{"node": p.snapshot.node(nodeID).Name, "error": err.Error()})
		}
	}

	report.Step(StepNode)
	if err := e.Nodes.Delete(p.node.Id); err != nil {
		return err
	}
	report.Log("node " + p.node.Name + " is removed from the panel")

	if p.request.Uninstall {
		report.Step(StepUninstall)
		if err := e.Uninstall(ctx, p.request.SshAccessID, p.node.Address, p.node.OutboundTag, report.Log); err != nil {
			report.Warn("uninstallFailed", map[string]string{"node": p.node.Name, "error": err.Error()})
		}
	}

	report.Step(StepVerify)
	e.verifyRemaining(ctx, p, report)
	return nil
}
