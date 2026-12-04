package cascade

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

const (
	firstCascadePort = 10001
	defaultPanelPort = 2053

	StepInstall      = "install"
	StepRegister     = "register"
	StepRelay        = "relay"
	StepInbounds     = "inbounds"
	StepRoutes       = "routes"
	StepBalancer     = "balancer"
	StepSync         = "sync"
	StepVerify       = "verify"
	StepMainOutbound = "mainOutbound"
	StepHosts        = "hosts"
	StepClients      = "clients"
	StepUninstall    = "uninstall"
	StepNode         = "node"
	StepNodeInbounds = "nodeInbounds"
	StepBridges      = "bridgeInbounds"
	StepServer       = "server"
	StepConnect      = "connect"
	StepDisconnect   = "disconnect"
	StepConnections  = "connections"
	StepEntry        = "entry"
	StepRename       = "rename"
)

type AddRequest struct {
	Role            string `json:"role" form:"role"`
	TemplateNodeID  int    `json:"templateNodeId" form:"templateNodeId"`
	Name            string `json:"name" form:"name"`
	ConnectionName  string `json:"connectionName" form:"connectionName"`
	SshAccessID     int    `json:"sshAccessId" form:"sshAccessId"`
	SshJumpAccessID int    `json:"sshJumpAccessId,omitempty" form:"sshJumpAccessId"`
	Address         string `json:"address" form:"address"`
	PanelPort       int    `json:"panelPort" form:"panelPort"`
	BridgeNodeIDs   []int  `json:"bridgeNodeIds" form:"bridgeNodeIds"`
	ExtraInboundIDs []int  `json:"extraInboundIds" form:"extraInboundIds"`
}

type RemoveRequest struct {
	NodeID      int  `json:"nodeId" form:"nodeId"`
	Uninstall   bool `json:"uninstall" form:"uninstall"`
	SshAccessID int  `json:"sshAccessId" form:"sshAccessId"`
}

type Plan struct {
	Node     string `json:"node"`
	Actions  []Note `json:"actions"`
	Warnings []Note `json:"warnings"`
	Blockers []Note `json:"blockers"`
}

func newPlan(node string) *Plan {
	return &Plan{Node: node, Actions: []Note{}, Warnings: []Note{}, Blockers: []Note{}}
}

func note(code string, pairs ...string) Note {
	params := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		params[pairs[i]] = pairs[i+1]
	}
	return Note{Code: code, Params: params}
}

func (p *Plan) action(code string, pairs ...string) {
	p.Actions = append(p.Actions, note(code, pairs...))
}

func (p *Plan) warn(code string, pairs ...string) {
	p.Warnings = append(p.Warnings, note(code, pairs...))
}

func (p *Plan) block(code string, pairs ...string) {
	p.Blockers = append(p.Blockers, note(code, pairs...))
}

func (p *Plan) blocked() string {
	codes := make([]string, 0, len(p.Blockers))
	for _, b := range p.Blockers {
		text := b.Code
		for _, key := range sortedKeys(b.Params) {
			text += " " + key + "=" + b.Params[key]
		}
		codes = append(codes, text)
	}
	return strings.Join(codes, "; ")
}

type portSet map[int]bool

func (s portSet) next(start int) int {
	port := start
	for s[port] && port < 65535 {
		port++
	}
	s[port] = true
	return port
}

func templatePorts(t *Template) []int {
	if t == nil {
		return nil
	}
	var ports []int
	for _, inbound := range objects(t.root["inbounds"]) {
		if port := asInt(inbound["port"]); port > 0 {
			ports = append(ports, port)
		}
	}
	return ports
}

type realityParams struct {
	PublicKey string
	ShortID   string
	SNI       string
}

func serverNames(streamSettings string) []string {
	var stream struct {
		RealitySettings struct {
			ServerNames []string `json:"serverNames"`
		} `json:"realitySettings"`
	}
	if json.Unmarshal([]byte(streamSettings), &stream) != nil {
		return nil
	}
	return stream.RealitySettings.ServerNames
}

func withServerNames(streamSettings string, names ...string) (string, error) {
	var stream map[string]any
	if err := json.Unmarshal([]byte(streamSettings), &stream); err != nil {
		return "", err
	}
	reality := object(stream, "realitySettings")
	if reality == nil || len(names) == 0 {
		return streamSettings, nil
	}
	reality["serverNames"] = names
	key := "target"
	if _, ok := reality["target"]; !ok {
		if _, legacy := reality["dest"]; legacy {
			key = "dest"
		}
	}
	port := "443"
	if _, current, found := strings.Cut(asString(reality[key]), ":"); found {
		port = current
	}
	reality[key] = names[0] + ":" + port
	raw, err := json.MarshalIndent(stream, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func realityOf(streamSettings string) (realityParams, bool) {
	var stream struct {
		Security        string `json:"security"`
		RealitySettings struct {
			ServerNames []string `json:"serverNames"`
			ShortIDs    []string `json:"shortIds"`
			Settings    struct {
				PublicKey string `json:"publicKey"`
			} `json:"settings"`
		} `json:"realitySettings"`
	}
	if json.Unmarshal([]byte(streamSettings), &stream) != nil || stream.Security != "reality" {
		return realityParams{}, false
	}
	params := realityParams{PublicKey: stream.RealitySettings.Settings.PublicKey}
	if len(stream.RealitySettings.ShortIDs) > 0 {
		params.ShortID = stream.RealitySettings.ShortIDs[0]
	}
	if len(stream.RealitySettings.ServerNames) > 0 {
		params.SNI = stream.RealitySettings.ServerNames[0]
	}
	return params, true
}

func (e *Engine) checkCommon(s *Snapshot, req *AddRequest, plan *Plan) {
	req.Name = strings.TrimSpace(req.Name)
	req.ConnectionName = strings.TrimSpace(req.ConnectionName)
	req.Address = strings.TrimSpace(req.Address)
	if req.PanelPort == 0 {
		req.PanelPort = defaultPanelPort
	}
	plan.Node = req.Name
	if req.Name == "" || slug(req.Name) == "" {
		plan.block("nameRequired")
	}
	if req.PanelPort < 1 || req.PanelPort > 65535 {
		plan.block("panelPortInvalid")
	}
	accessService := &SshAccessService{}
	var sshPort int
	if req.SshAccessID <= 0 {
		plan.block("sshRequired")
	} else if access, err := accessService.Get(req.SshAccessID); err != nil {
		plan.block("sshRequired")
	} else {
		sshPort = access.Port
		if req.Address == "" {
			req.Address = access.Host
		}
	}
	if req.SshJumpAccessID != 0 {
		jump, err := accessService.Get(req.SshJumpAccessID)
		switch {
		case req.SshJumpAccessID == req.SshAccessID:
			plan.block("sshJumpSameTarget")
		case err != nil || jump.Host == "":
			plan.block("sshJumpUnavailable")
		case sameSshEndpoint(jump.Host, jump.Port, req.Address, sshPort):
			plan.block("sshJumpSameTarget")
		default:
			plan.action("sshJump", "jump", jump.Name)
		}
	}
	if req.Address == "" {
		plan.block("addressRequired")
		return
	}
	for _, node := range s.Nodes {
		sameName := strings.EqualFold(node.Name, req.Name)
		sameAddress := strings.EqualFold(node.Address, req.Address)
		switch {
		case sameName && !sameAddress:
			plan.block("nameTaken", "node", node.Name, "address", node.Address)
		case !sameName && sameAddress:
			plan.block("addressTaken", "node", node.Name, "address", node.Address)
		case sameName && sameAddress:
			plan.warn("nodeExists", "node", node.Name)
		}
	}
}

func (s *Snapshot) existingNode(name, address string) *model.Node {
	for _, node := range s.Nodes {
		if strings.EqualFold(node.Name, name) && strings.EqualFold(node.Address, address) {
			return node
		}
	}
	return nil
}

func (s *Snapshot) usedPorts(nodeIDs []int) portSet {
	used := portSet{22: true, 53: true, 80: true, 443: true, 11111: true, 62789: true}
	for _, id := range nodeIDs {
		for _, ib := range s.nodeInbounds(id) {
			used[ib.Port] = true
		}
		for _, port := range templatePorts(s.Templates[id]) {
			used[port] = true
		}
		if node := s.node(id); node != nil {
			used[node.Port] = true
		}
	}
	return used
}

func (s *Snapshot) balancerFor(inboundIDs []int) *model.SubBalancer {
	for _, b := range s.Balancers {
		if slices.ContainsFunc(inboundIDs, func(id int) bool { return slices.Contains(b.InboundIds, id) }) {
			return b
		}
	}
	return nil
}

func unverified(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	return common.NewError("the connection check failed, these paths are not published: " + strings.Join(paths, ", "))
}

func portText(port int) string {
	return strconv.Itoa(port)
}

func countText(n int) string {
	return strconv.Itoa(n)
}
