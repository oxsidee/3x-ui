package cascade

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

type bridgeLink struct {
	link  Link
	exit  *model.Node
	email string
}

type bridgeInbound struct {
	info    *InboundInfo
	exclude bool
	balance bool
}

type bridgePlan struct {
	*Plan
	request  AddRequest
	snapshot *Snapshot
	topology *Topology
	template *model.Node
	links    []*bridgeLink
	inbounds []*bridgeInbound
}

func (e *Engine) planBridge(s *Snapshot, req AddRequest) *bridgePlan {
	p := &bridgePlan{Plan: newPlan(req.Name), snapshot: s, topology: BuildTopology(s)}
	e.checkCommon(s, &req, p.Plan)
	p.request = req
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
	if s.Templates[p.template.Id] == nil {
		p.block("templateUnreachable", "node", p.template.Name, "error", s.NodeErrors[p.template.Id])
		return p
	}
	exitCount := map[int]int{}
	for _, link := range p.topology.LinksFrom(p.template.Id) {
		exit := s.node(link.ExitID)
		email := relayEmail(req.Name, exit.Name)
		if n := exitCount[link.ExitID]; n > 0 {
			email += "-" + strconv.Itoa(n+1)
		}
		exitCount[link.ExitID]++
		if !exit.Enable || (exit.Status != "" && exit.Status != "online") {
			p.warn("exitOffline", "node", exit.Name)
		}
		p.links = append(p.links, &bridgeLink{link: link, exit: exit, email: email})
	}
	if len(p.links) == 0 {
		p.block("noExits", "node", p.template.Name)
		return p
	}
	for _, info := range p.topology.NodeInbounds(p.template.Id) {
		if info.Role == InboundRelay {
			continue
		}
		ib := info.Inbound
		entry := &bridgeInbound{info: info, exclude: ib.ExcludeFromSub || info.Fronted}
		entry.balance = !entry.exclude && ib.Enable && info.ClientCount > 0
		if ib.Port == req.PanelPort {
			p.block("panelPortBusy", "port", portText(ib.Port))
		}
		if info.Fronted {
			p.warn("frontedManual", "inbound", ib.Remark, "node", req.Name)
		}
		if info.Role == InboundDirect && ib.Enable && info.ClientCount > 0 {
			p.warn("templateDirectInbound", "inbound", ib.Remark, "node", p.template.Name)
		}
		p.inbounds = append(p.inbounds, entry)
	}
	if len(p.inbounds) == 0 {
		p.block("noBridgeInbounds", "node", p.template.Name)
		return p
	}
	if existing != nil {
		for _, entry := range p.inbounds {
			for _, ib := range s.nodeInbounds(existing.Id) {
				if ib.Port == entry.info.Inbound.Port && ib.Remark != entry.info.Inbound.Remark {
					p.block("panelPortBusy", "port", portText(ib.Port))
				}
			}
		}
	}

	p.action("install", "node", req.Name, "address", req.Address, "port", portText(req.PanelPort))
	p.action("register", "node", req.Name)
	for _, link := range p.links {
		p.action("relay", "email", link.email, "node", link.exit.Name)
		p.action("route", "node", req.Name, "port", portText(link.link.Target.Port), "outbound", link.link.Target.Tag, "target", link.exit.Name)
	}
	for _, entry := range p.inbounds {
		ib := entry.info.Inbound
		p.action("inbound", "node", req.Name, "remark", ib.Remark, "port", portText(ib.Port))
		if entry.balance {
			p.action("balancer", "remark", ib.Remark, "members", countText(len(p.balancerMembers(ib.Id))+1))
		}
	}
	return p
}

func (p *bridgePlan) balancerMembers(sourceID int) []int {
	if b := p.snapshot.balancerFor([]int{sourceID}); b != nil {
		return b.InboundIds
	}
	return []int{sourceID}
}

func (p *bridgePlan) openPorts() []int {
	var ports []int
	for _, entry := range p.inbounds {
		if !entry.info.Fronted {
			ports = append(ports, entry.info.Inbound.Port)
		}
	}
	return ports
}

func bridgeSteps() []string {
	return []string{StepInstall, StepRegister, StepRelay, StepRoutes, StepInbounds, StepSync, StepVerify, StepBalancer}
}

func copyHosts(hosts []*model.Host, fromAddress, toAddress string, toInbound int) error {
	var count int64
	db := database.GetDB()
	if err := db.Model(&model.Host{}).Where("inbound_id = ?", toInbound).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	for _, host := range hosts {
		if host.Address != "" && !strings.EqualFold(host.Address, fromAddress) {
			continue
		}
		next := *host
		next.Id = 0
		next.InboundId = toInbound
		next.GroupId = random.NumLower(16)
		next.CreatedAt, next.UpdatedAt = 0, 0
		next.NodeGuids = nil
		if next.Address != "" {
			next.Address = toAddress
		}
		if err := db.Create(&next).Error; err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) runBridge(ctx context.Context, p *bridgePlan, report *Reporter) error {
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
	relays := make([]model.Client, len(p.links))
	exitIDs := []int{}
	for i, link := range p.links {
		client, err := e.relayClient(link.email, link.link.Target.Flow, req.Name+" → "+link.exit.Name)
		if err != nil {
			return err
		}
		if err := e.attachClients(link.link.ExitInboundID, []model.Client{client}); err != nil {
			return err
		}
		record, err := e.Clients.GetRecordByEmail(nil, link.email)
		if err != nil {
			return err
		}
		client.ID = record.UUID
		relays[i] = client
		if !slices.Contains(exitIDs, link.exit.Id) {
			exitIDs = append(exitIDs, link.exit.Id)
		}
		report.Log("relay client " + link.email + " is ready on " + link.exit.Name)
	}

	report.Step(StepRoutes)
	source := p.snapshot.Templates[p.template.Id]
	rename := map[string]string{}
	for _, entry := range p.inbounds {
		ib := entry.info.Inbound
		local := inboundTags(p.template.Id, ib.Tag)
		fresh := "in-" + portText(ib.Port) + "-tcp"
		rename[local[0]] = fresh
		for _, tag := range local[1:] {
			rename[tag] = "n" + strconv.Itoa(node.Id) + "-" + fresh
		}
	}
	template, err := e.editTemplate(ctx, node, func(*Template) (*Template, error) {
		next, err := source.Clone()
		if err != nil {
			return nil, err
		}
		for i, link := range p.links {
			target := link.link.Target
			target.ID = relays[i].ID
			if err := next.UpsertOutbound(next.Outbound(target.Tag), target); err != nil {
				return nil, err
			}
		}
		next.RenameInboundTags(rename)
		return next, nil
	})
	if err != nil {
		return err
	}
	report.Log("routes of " + p.template.Name + " are copied to " + node.Name)

	report.Step(StepInbounds)
	created := map[int]int{}
	for _, entry := range p.inbounds {
		ib := entry.info.Inbound
		inbound, err := e.ensureInbound(inboundSpec{
			source: ib, nodeID: node.Id, port: ib.Port, remark: ib.Remark, exclude: entry.exclude || entry.info.Role == InboundRouted,
			clients: p.snapshot.Clients[ib.Id], limits: ib.Id,
		}, report)
		if err != nil {
			return err
		}
		created[ib.Id] = inbound.Id
		if !entry.info.Fronted {
			var hosts []*model.Host
			for _, host := range p.snapshot.Hosts {
				if host.InboundId == ib.Id {
					hosts = append(hosts, host)
				}
			}
			if err := copyHosts(hosts, p.template.Address, node.Address, inbound.Id); err != nil {
				return err
			}
		}
		expected := "in-" + portText(ib.Port) + "-tcp"
		if !slices.Contains(inboundTags(node.Id, expected), inbound.Tag) && entry.info.Role == InboundRouted {
			if template, err = e.editTemplate(ctx, node, func(t *Template) (*Template, error) {
				t.RouteInbound(inboundTags(node.Id, inbound.Tag), ib.Port, entry.info.OutboundTag)
				return t, nil
			}); err != nil {
				return err
			}
		}
		if entry.info.Role == InboundRouted {
			tags := inboundTags(node.Id, inbound.Tag)
			if template.DefaultRoute(tags, ib.Port) != entry.info.OutboundTag {
				if template, err = e.editTemplate(ctx, node, func(t *Template) (*Template, error) {
					t.RouteInbound(tags, ib.Port, entry.info.OutboundTag)
					return t, nil
				}); err != nil {
					return err
				}
			}
		}
	}

	report.Step(StepSync)
	if err := e.WaitSynced(ctx, append([]int{node.Id}, exitIDs...)); err != nil {
		return err
	}

	report.Step(StepVerify)
	works := map[string]bool{}
	var failed []string
	for _, link := range p.links {
		if e.verifyOutbound(ctx, node, template, link.link.Target.Tag, report) {
			works[link.link.Target.Tag] = true
		} else {
			failed = append(failed, req.Name+" → "+link.exit.Name)
		}
	}

	report.Step(StepBalancer)
	for _, entry := range p.inbounds {
		ib := entry.info.Inbound
		if entry.info.Role == InboundRouted && !works[entry.info.OutboundTag] {
			continue
		}
		if !entry.exclude {
			if err := e.publish([]int{created[ib.Id]}); err != nil {
				return err
			}
		}
		if !entry.balance {
			continue
		}
		strategy, order := "leastLoad", max(1, ib.SubSortIndex)
		if existing := p.snapshot.balancerFor([]int{ib.Id}); existing != nil {
			strategy, order = existing.Strategy, existing.SortOrder
		}
		if err := e.ensureBalancer(ib.Remark, strategy, order, []int{ib.Id, created[ib.Id]}, report); err != nil {
			return err
		}
	}
	return unverified(failed)
}
