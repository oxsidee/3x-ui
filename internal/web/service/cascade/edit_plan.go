package cascade

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type ConnectionEdit struct {
	Key  string `json:"key" form:"key"`
	Name string `json:"name" form:"name"`
	Port int    `json:"port" form:"port"`
	SNI  string `json:"sni" form:"sni"`
}

type EditRequest struct {
	NodeID      int              `json:"nodeId" form:"nodeId"`
	Name        string           `json:"name" form:"name"`
	Address     string           `json:"address" form:"address"`
	PanelPort   int              `json:"panelPort" form:"panelPort"`
	SshAccessID int              `json:"sshAccessId" form:"sshAccessId"`
	Connections []ConnectionEdit `json:"connections" form:"connections"`
	EntrySNI    string           `json:"entrySni" form:"entrySni"`
	PeerIDs     []int            `json:"peerIds" form:"peerIds"`
}

type ConnectionForm struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Port    int      `json:"port"`
	SNI     string   `json:"sni"`
	Fronted bool     `json:"fronted"`
	Bridges []string `json:"bridges"`
}

type PeerForm struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"`
}

type EditForm struct {
	NodeID      int              `json:"nodeId"`
	Name        string           `json:"name"`
	Address     string           `json:"address"`
	PanelPort   int              `json:"panelPort"`
	Role        string           `json:"role"`
	Connections []ConnectionForm `json:"connections"`
	EntrySNI    string           `json:"entrySni"`
	Peers       []PeerForm       `json:"peers"`
}

type connection struct {
	key      string
	name     string
	fronted  bool
	inbounds []*InboundInfo
}

type pair struct {
	bridge *model.Node
	exit   *model.Node
}

type connectionChange struct {
	key      string
	from     string
	name     string
	port     int
	oldPort  int
	sni      string
	oldSNI   string
	fronted  bool
	movePort bool
	moveSNI  bool
}

type editPlan struct {
	*Plan
	request     EditRequest
	node        *model.Node
	role        string
	oldName     string
	newName     string
	address     string
	panelPort   int
	move        bool
	repanel     bool
	connect     []pair
	disconnect  []pair
	connections []connectionChange
	entrySNI    string
}

var hostnamePattern = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

func mainTargets() []VlessTarget {
	raw, err := (&service.SettingService{}).GetXrayConfigTemplate()
	if err != nil {
		return nil
	}
	main, err := ParseTemplate(raw)
	if err != nil {
		return nil
	}
	return main.VlessTargets()
}

func connectionKey(name string, fronted bool) string {
	return name + "|" + strconv.FormatBool(fronted)
}

func (t *Topology) connectionsTo(exitID int) []*connection {
	var out []*connection
	byKey := map[string]*connection{}
	for _, link := range t.LinksTo(exitID) {
		for _, info := range t.RoutedTo(link.BridgeID, exitID) {
			key := connectionKey(info.Inbound.Remark, info.Fronted)
			item := byKey[key]
			if item == nil {
				item = &connection{key: key, name: info.Inbound.Remark, fronted: info.Fronted}
				byKey[key] = item
				out = append(out, item)
			}
			if !slices.Contains(item.inbounds, info) {
				item.inbounds = append(item.inbounds, info)
			}
		}
	}
	return out
}

func (t *Topology) entryInbounds(exitID int) []*model.Inbound {
	var out []*model.Inbound
	for _, link := range t.LinksTo(exitID) {
		ib := t.snapshot.inbound(link.ExitInboundID)
		if ib != nil && !slices.Contains(out, ib) {
			out = append(out, ib)
		}
	}
	return out
}

func sniOf(ib *model.Inbound) string {
	params, _ := realityOf(ib.StreamSettings)
	return params.SNI
}

func (t *Topology) peers(nodeID int, role string) []int {
	var out []int
	for _, link := range t.Links {
		var peer int
		switch {
		case role == RoleBridge && link.BridgeID == nodeID:
			peer = link.ExitID
		case role == RoleExit && link.ExitID == nodeID:
			peer = link.BridgeID
		default:
			continue
		}
		if !slices.Contains(out, peer) {
			out = append(out, peer)
		}
	}
	slices.Sort(out)
	return out
}

func peerRole(role string) string {
	if role == RoleBridge {
		return RoleExit
	}
	return RoleBridge
}

func buildEditForm(s *Snapshot, t *Topology, node *model.Node) *EditForm {
	role := t.Roles[node.Id]
	form := &EditForm{
		NodeID: node.Id, Name: node.Name, Address: node.Address, PanelPort: node.Port, Role: role,
		Connections: []ConnectionForm{}, Peers: []PeerForm{},
	}
	if role == RoleExit {
		for _, item := range t.connectionsTo(node.Id) {
			first := item.inbounds[0].Inbound
			row := ConnectionForm{Key: item.key, Name: item.name, Port: first.Port, SNI: sniOf(first), Fronted: item.fronted, Bridges: []string{}}
			for _, info := range item.inbounds {
				row.Bridges = appendUnique(row.Bridges, t.nodeName(info.NodeID))
			}
			form.Connections = append(form.Connections, row)
		}
		if entries := t.entryInbounds(node.Id); len(entries) > 0 {
			form.EntrySNI = sniOf(entries[0])
		}
	}
	if role == RoleExit || role == RoleBridge {
		linked := t.peers(node.Id, role)
		for _, other := range s.Nodes {
			if other.Id != node.Id && t.Roles[other.Id] == peerRole(role) {
				form.Peers = append(form.Peers, PeerForm{ID: other.Id, Name: other.Name, Linked: slices.Contains(linked, other.Id)})
			}
		}
	}
	return form
}

func (e *Engine) EditForm(nodeID int) (*EditForm, error) {
	s, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	node := s.node(nodeID)
	if node == nil {
		return nil, errNodeMissing
	}
	return buildEditForm(s, BuildTopology(s), node), nil
}

func (p *editPlan) requireTemplate(s *Snapshot, node *model.Node) {
	if s.Templates[node.Id] != nil || (p.move && node.Id == p.node.Id) {
		return
	}
	for _, blocker := range p.Blockers {
		if blocker.Code == "bridgeUnreachable" && blocker.Params["node"] == node.Name {
			return
		}
	}
	p.block("bridgeUnreachable", "node", node.Name, "error", s.NodeErrors[node.Id])
}

func (e *Engine) planEdit(s *Snapshot, req EditRequest) *editPlan {
	t := BuildTopology(s)
	p := &editPlan{request: req, node: s.node(req.NodeID)}
	if p.node == nil {
		p.Plan = newPlan("")
		p.block("nodeMissing")
		return p
	}
	node := p.node
	p.Plan = newPlan(node.Name)
	p.role = t.Roles[node.Id]
	p.oldName = node.Name

	p.planIdentity(s, t)
	p.planServer(s, t)
	p.planPeers(s, t)
	p.planConnections(s, t)
	p.planEntry(s, t)
	if len(p.Blockers) == 0 && len(p.Actions) == 0 {
		p.block("nothingToChange")
	}
	return p
}

func (p *editPlan) planIdentity(s *Snapshot, t *Topology) {
	p.newName = strings.TrimSpace(p.request.Name)
	if p.newName == "" {
		p.newName = p.oldName
	}
	if p.newName == p.oldName {
		return
	}
	if slug(p.newName) == "" {
		p.block("nameRequired")
		return
	}
	for _, other := range s.Nodes {
		if other.Id != p.node.Id && (strings.EqualFold(other.Name, p.newName) || slug(other.Name) == slug(p.newName)) {
			p.block("nameTaken", "node", other.Name, "address", other.Address)
			return
		}
	}
	for _, peer := range t.peers(p.node.Id, p.role) {
		if p.role == RoleExit {
			p.requireTemplate(s, s.node(peer))
		}
	}
	p.action("renameNode", "from", p.oldName, "to", p.newName)
}

func (p *editPlan) planServer(s *Snapshot, t *Topology) {
	p.address = strings.TrimSpace(p.request.Address)
	if p.address == "" {
		p.address = p.node.Address
	}
	p.panelPort = p.request.PanelPort
	if p.panelPort == 0 {
		p.panelPort = p.node.Port
	}
	if p.address != p.node.Address {
		host, err := netsafe.NormalizeHost(p.address)
		if err != nil {
			p.block("addressRequired")
			return
		}
		p.address = host
		p.move = true
	}
	p.repanel = !p.move && p.panelPort != p.node.Port
	if !p.move && !p.repanel {
		return
	}
	if p.panelPort < 1 || p.panelPort > 65535 {
		p.block("panelPortInvalid")
	}
	for _, ib := range s.nodeInbounds(p.node.Id) {
		if ib.Port == p.panelPort {
			p.block("panelPortBusy", "port", portText(ib.Port))
		}
	}
	if p.request.SshAccessID == 0 {
		p.block("sshRequired")
	} else if _, err := (&SshAccessService{}).Get(p.request.SshAccessID); err != nil {
		p.block("sshRequired")
	}
	if p.repanel {
		p.action("panelPort", "node", p.oldName, "from", portText(p.node.Port), "to", portText(p.panelPort))
		return
	}
	for _, other := range s.Nodes {
		if other.Id != p.node.Id && strings.EqualFold(other.Address, p.address) {
			p.block("addressTaken", "node", other.Name, "address", other.Address)
		}
	}
	p.action("moveServer", "node", p.oldName, "from", p.node.Address, "to", p.address)
	p.action("deploy", "node", p.oldName, "count", countText(len(s.nodeInbounds(p.node.Id))))
	if s.Templates[p.node.Id] == nil {
		if p.role == RoleBridge && p.twinBridge(s, t) == nil {
			p.block("templateUnreachable", "node", p.oldName, "error", s.NodeErrors[p.node.Id])
		} else {
			p.warn("templateRebuilt", "node", p.oldName)
		}
	}
	for _, other := range s.Nodes {
		template := s.Templates[other.Id]
		if other.Id == p.node.Id {
			continue
		}
		if template == nil {
			if p.role == RoleExit && slices.Contains(t.peers(p.node.Id, p.role), other.Id) {
				p.requireTemplate(s, other)
			}
			continue
		}
		for _, target := range template.VlessTargets() {
			if s.sameServer(target.Address, p.node.Address) {
				p.action("repointOutbound", "node", other.Name, "outbound", target.Tag, "address", p.address)
			}
		}
	}
	for _, target := range mainTargets() {
		if s.sameServer(target.Address, p.node.Address) {
			p.action("repointMain", "outbound", target.Tag, "node", p.address)
		}
	}
	for _, host := range s.Hosts {
		if strings.EqualFold(host.Address, p.node.Address) {
			p.action("hostAddress", "host", host.Remark, "address", p.address)
		}
	}
	for _, ib := range s.nodeInbounds(p.node.Id) {
		if isFronted(ib.Listen) {
			p.warn("frontedManual", "inbound", ib.Remark, "node", p.oldName)
		}
	}
	p.warn("oldServerKept", "address", p.node.Address)
}

func (p *editPlan) twinBridge(s *Snapshot, t *Topology) *model.Node {
	mine := t.peers(p.node.Id, RoleBridge)
	for _, other := range s.Nodes {
		if other.Id == p.node.Id || t.Roles[other.Id] != RoleBridge || s.Templates[other.Id] == nil {
			continue
		}
		theirs := t.peers(other.Id, RoleBridge)
		if !slices.ContainsFunc(mine, func(id int) bool { return !slices.Contains(theirs, id) }) {
			return other
		}
	}
	return nil
}

func (s *Snapshot) sourceBridge(t *Topology, exitID, excluded int) *model.Node {
	for _, id := range t.peers(exitID, RoleExit) {
		if id != excluded && s.Templates[id] != nil && len(t.RoutedTo(id, exitID)) > 0 {
			return s.node(id)
		}
	}
	return nil
}

func (p *editPlan) planPeers(s *Snapshot, t *Topology) {
	if p.request.PeerIDs == nil || (p.role != RoleBridge && p.role != RoleExit) {
		return
	}
	current := t.peers(p.node.Id, p.role)
	wanted := p.request.PeerIDs
	if len(wanted) == 0 {
		p.block("noPeers", "node", p.oldName)
		return
	}
	pairOf := func(peer *model.Node) pair {
		if p.role == RoleBridge {
			return pair{bridge: p.node, exit: peer}
		}
		return pair{bridge: peer, exit: p.node}
	}
	for _, id := range wanted {
		if slices.Contains(current, id) {
			continue
		}
		peer := s.node(id)
		if peer == nil || t.Roles[id] != peerRole(p.role) {
			p.block("nodeMissing")
			continue
		}
		item := pairOf(peer)
		p.requireTemplate(s, item.bridge)
		source := s.sourceBridge(t, item.exit.Id, item.bridge.Id)
		if source == nil {
			p.block("noBridges", "node", item.exit.Name)
			continue
		}
		for _, info := range t.RoutedTo(source.Id, item.exit.Id) {
			for _, ib := range s.nodeInbounds(item.bridge.Id) {
				if ib.Port == info.Inbound.Port && ib.Remark != info.Inbound.Remark {
					p.block("portBusy", "port", portText(ib.Port), "node", item.bridge.Name)
				}
			}
		}
		p.connect = append(p.connect, item)
		p.action("connect", "bridge", item.bridge.Name, "exit", item.exit.Name)
	}
	for _, id := range current {
		if slices.Contains(wanted, id) {
			continue
		}
		item := pairOf(s.node(id))
		p.requireTemplate(s, item.bridge)
		others := slices.ContainsFunc(t.LinksTo(item.exit.Id), func(l Link) bool { return l.BridgeID != item.bridge.Id })
		joining := slices.ContainsFunc(p.connect, func(c pair) bool { return c.exit.Id == item.exit.Id })
		if !others && !joining {
			p.block("lastBridgeKept", "bridge", item.bridge.Name, "exit", item.exit.Name)
			continue
		}
		p.disconnect = append(p.disconnect, item)
		p.action("disconnect", "bridge", item.bridge.Name, "exit", item.exit.Name)
	}
}

func (p *editPlan) planConnections(s *Snapshot, t *Topology) {
	if p.role != RoleExit {
		return
	}
	current := t.connectionsTo(p.node.Id)
	bridges := t.peers(p.node.Id, RoleExit)
	for _, item := range p.connect {
		bridges = append(bridges, item.bridge.Id)
	}
	ownInbounds := map[int]bool{}
	for _, item := range current {
		for _, info := range item.inbounds {
			ownInbounds[info.Inbound.Id] = true
		}
	}
	for _, edit := range p.request.Connections {
		index := slices.IndexFunc(current, func(c *connection) bool { return c.key == edit.Key })
		if index < 0 {
			index = slices.IndexFunc(current, func(c *connection) bool {
				return strings.HasPrefix(edit.Key, c.name+"|") || c.name == strings.TrimSpace(edit.Name)
			})
		}
		if index < 0 {
			continue
		}
		item := current[index]
		first := item.inbounds[0].Inbound
		change := connectionChange{
			key: item.key, from: item.name, name: strings.TrimSpace(edit.Name), port: first.Port, oldPort: first.Port,
			sni: sniOf(first), oldSNI: sniOf(first), fronted: item.fronted,
		}
		if change.name == "" {
			change.name = item.name
		}
		portChanged := false
		if edit.Port != 0 && !item.fronted {
			for _, info := range item.inbounds {
				if info.Inbound.Port != edit.Port {
					change.port, change.oldPort, portChanged = edit.Port, info.Inbound.Port, true
					break
				}
			}
		}
		sniChanged := false
		if wanted := strings.ToLower(strings.TrimSpace(edit.SNI)); wanted != "" {
			for _, info := range item.inbounds {
				if current := sniOf(info.Inbound); current != "" && !strings.EqualFold(current, wanted) {
					change.sni, change.oldSNI, sniChanged = wanted, current, true
					break
				}
			}
		}
		change.movePort, change.moveSNI = portChanged, sniChanged
		if change.name == item.name && !portChanged && !sniChanged {
			continue
		}
		if change.name != item.name {
			taken := slices.ContainsFunc(s.Inbounds, func(ib *model.Inbound) bool {
				return ib.Remark == change.name && !ownInbounds[ib.Id]
			}) || slices.ContainsFunc(s.Balancers, func(b *model.SubBalancer) bool {
				return b.Remark == change.name && slices.ContainsFunc(b.InboundIds, func(id int) bool { return !ownInbounds[id] })
			})
			if taken {
				p.block("connectionNameTaken", "name", change.name)
			}
			p.action("renameConnection", "from", item.name, "to", change.name, "count", countText(len(item.inbounds)))
		}
		if portChanged {
			p.planPort(s, t, bridges, change, item)
		}
		if sniChanged {
			if !hostnamePattern.MatchString(change.sni) {
				p.block("sniInvalid", "sni", change.sni)
			}
			p.action("changeSni", "name", change.name, "from", change.oldSNI, "to", change.sni)
			p.warnOnce("subscriptionRefresh")
		}
		for _, id := range bridges {
			p.requireTemplate(s, s.node(id))
		}
		p.connections = append(p.connections, change)
	}
}

func (p *editPlan) warnOnce(code string) {
	if !slices.ContainsFunc(p.Warnings, func(n Note) bool { return n.Code == code }) {
		p.warn(code)
	}
}

func (p *editPlan) planPort(s *Snapshot, t *Topology, bridges []int, change connectionChange, item *connection) {
	port := change.port
	if port < 1 || port > 65535 || slices.Contains([]int{22, 53, 80, 443, 11111, 62789}, port) {
		p.block("portBusy", "port", portText(port), "node", p.oldName)
		return
	}
	moving := map[int]bool{}
	for _, info := range item.inbounds {
		moving[info.Inbound.Id] = true
	}
	entries := t.entryInbounds(p.node.Id)
	for _, entry := range entries {
		if entry.Port == change.oldPort {
			moving[entry.Id] = true
		}
	}
	for _, id := range append(slices.Clone(bridges), p.node.Id) {
		node := s.node(id)
		busy := node.Port == port || slices.ContainsFunc(s.nodeInbounds(id), func(ib *model.Inbound) bool {
			if ib.Port != port || moving[ib.Id] {
				return false
			}
			return !(id == p.node.Id && slices.ContainsFunc(entries, func(entry *model.Inbound) bool { return entry.Remark == ib.Remark }))
		}) || slices.Contains(templatePorts(s.Templates[id]), port)
		if busy {
			p.block("portBusy", "port", portText(port), "node", node.Name)
		}
	}
	p.action("changePort", "name", change.name, "from", portText(change.oldPort), "to", portText(port))
	p.warnOnce("subscriptionRefresh")
	if slices.ContainsFunc(entries, func(entry *model.Inbound) bool { return entry.Port == change.oldPort }) {
		p.action("entryPort", "node", p.oldName, "from", portText(change.oldPort), "to", portText(port))
	}
}

func (p *editPlan) planEntry(s *Snapshot, t *Topology) {
	if p.role != RoleExit {
		return
	}
	sni := strings.ToLower(strings.TrimSpace(p.request.EntrySNI))
	if sni == "" {
		return
	}
	current := ""
	for _, entry := range t.entryInbounds(p.node.Id) {
		if names := serverNames(entry.StreamSettings); len(names) > 0 && (len(names) > 1 || !strings.EqualFold(names[0], sni)) {
			current = names[len(names)-1]
		}
	}
	for _, link := range t.LinksTo(p.node.Id) {
		if link.Target.SNI != "" && !strings.EqualFold(link.Target.SNI, sni) {
			current = link.Target.SNI
		}
	}
	if current == "" {
		return
	}
	if !hostnamePattern.MatchString(sni) {
		p.block("sniInvalid", "sni", sni)
		return
	}
	for _, id := range t.peers(p.node.Id, RoleExit) {
		p.requireTemplate(s, s.node(id))
	}
	p.entrySNI = sni
	p.action("changeEntrySni", "node", p.oldName, "from", current, "to", sni)
}

func editSteps(p *editPlan) []string {
	var steps []string
	add := func(when bool, step string) {
		if when {
			steps = append(steps, step)
		}
	}
	add(p.move || p.repanel, StepServer)
	add(len(p.connect) > 0, StepConnect)
	add(len(p.disconnect) > 0, StepDisconnect)
	add(len(p.connections) > 0, StepConnections)
	add(p.entrySNI != "", StepEntry)
	add(p.newName != p.oldName, StepRename)
	return append(steps, StepSync, StepVerify)
}
