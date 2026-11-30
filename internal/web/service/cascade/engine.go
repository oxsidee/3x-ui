package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const (
	verifyAttempts   = 3
	mainRestartPause = 4 * time.Second
	nodeAPITimeout   = 45 * time.Second
	nodeSyncTimeout  = 4 * time.Minute
	relayGroup       = "inner"
)

var errNodeMissing = common.NewError("the node no longer exists")

type NodeAPI interface {
	GetXraySetting(ctx context.Context) (*runtime.RemoteXraySetting, error)
	SaveXraySetting(ctx context.Context, setting runtime.RemoteXraySetting) error
	TestOutbound(ctx context.Context, outbound, allOutbounds string) (*runtime.RemoteOutboundTest, error)
}

type Engine struct {
	Inbounds  service.InboundService
	Clients   service.ClientService
	Nodes     service.NodeService
	Balancers service.SubBalancerService
	Settings  service.SettingService
	Xray      service.XraySettingService

	NodeAPI     func(node *model.Node) (NodeAPI, error)
	Provision   func(ctx context.Context, req ProvisionRequest, log func(string)) (*ProvisionResult, error)
	Uninstall   func(ctx context.Context, accessID int, address, via string, log func(string)) error
	Probe       func(ctx context.Context, node *model.Node, outboundTag string) error
	WaitSynced  func(ctx context.Context, nodeIDs []int) error
	Resolve     func(host string) []string
	MainChanged func()
	VerifyPause time.Duration
	MainPause   time.Duration
	Direct      func(node *model.Node) (NodeAPI, error)
	Deploy      func(ctx context.Context, node *model.Node) error
}

func NewEngine(mainChanged func()) *Engine {
	e := &Engine{
		Provision:   ProvisionNode,
		Uninstall:   UninstallNode,
		Resolve:     resolveHost,
		MainChanged: mainChanged,
		VerifyPause: 5 * time.Second,
		MainPause:   mainRestartPause,
	}
	direct := func(node *model.Node) (*runtime.Remote, error) {
		manager := runtime.GetManager()
		if manager == nil {
			return nil, errors.New("runtime manager is not ready")
		}
		return runtime.NewRemote(node, manager), nil
	}
	e.Direct = func(node *model.Node) (NodeAPI, error) {
		return direct(node)
	}
	e.Deploy = func(ctx context.Context, node *model.Node) error {
		remote, err := direct(node)
		if err != nil {
			return err
		}
		return e.Inbounds.ReconcileNode(ctx, remote, node)
	}
	e.NodeAPI = func(node *model.Node) (NodeAPI, error) {
		manager := runtime.GetManager()
		if manager == nil {
			return nil, errors.New("runtime manager is not ready")
		}
		return manager.RemoteFor(node)
	}
	e.Probe = func(ctx context.Context, node *model.Node, outboundTag string) error {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		_, err := e.Nodes.ProbeWithOutbound(ctx, node, outboundTag)
		return err
	}
	e.WaitSynced = e.waitSynced
	return e
}

func resolveHost(host string) []string {
	if net.ParseIP(host) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return nil
	}
	return addresses
}

func (e *Engine) waitSynced(ctx context.Context, nodeIDs []int) error {
	ctx, cancel := context.WithTimeout(ctx, nodeSyncTimeout)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		var pending []string
		for _, id := range nodeIDs {
			node, err := e.Nodes.GetById(id)
			if err != nil {
				return err
			}
			if node.Status != "online" || node.ConfigDirty {
				state := node.Name + " (" + node.Status
				if node.LastError != "" {
					state += ": " + node.LastError
				}
				pending = append(pending, state+")")
			}
		}
		if len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("nodes did not apply the configuration in time: %s", strings.Join(pending, ", "))
		case <-ticker.C:
		}
	}
}

func (e *Engine) LoadRoutingSnapshot(ctx context.Context) (*Snapshot, error) {
	nodes, err := e.Nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	snapshot := &Snapshot{
		Nodes:      nodes,
		Templates:  map[int]*Template{},
		NodeErrors: map[int]string{},
		Clients:    map[int][]model.Client{},
		Resolve:    e.Resolve,
	}
	db := database.GetDB()
	if err := db.Order("id asc").Find(&snapshot.Inbounds).Error; err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, node := range nodes {
		if !node.Enable {
			mu.Lock()
			snapshot.NodeErrors[node.Id] = "node is disabled"
			mu.Unlock()
			continue
		}
		wg.Add(1)
		common.GoRecover("cascade-template:"+node.Name, func() {
			defer wg.Done()
			template, _, err := e.readTemplate(ctx, node)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				snapshot.NodeErrors[node.Id] = err.Error()
				return
			}
			snapshot.Templates[node.Id] = template
		})
	}
	wg.Wait()
	return snapshot, nil
}

func (e *Engine) LoadSnapshot(ctx context.Context) (*Snapshot, error) {
	snapshot, err := e.LoadRoutingSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	db := database.GetDB()
	if err := db.Order("id asc").Find(&snapshot.Hosts).Error; err != nil {
		return nil, err
	}
	if snapshot.Balancers, err = e.Balancers.List(); err != nil {
		return nil, err
	}
	for _, ib := range snapshot.Inbounds {
		if ib.NodeID == nil {
			continue
		}
		clients, err := e.Clients.ListForInbound(nil, ib.Id)
		if err != nil {
			return nil, err
		}
		snapshot.Clients[ib.Id] = clients
	}
	return snapshot, nil
}

func (e *Engine) readTemplate(ctx context.Context, node *model.Node) (*Template, *runtime.RemoteXraySetting, error) {
	api, err := e.NodeAPI(node)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, nodeAPITimeout)
	defer cancel()
	setting, err := api.GetXraySetting(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read xray settings of %s: %w", node.Name, err)
	}
	template, err := ParseTemplate(setting.Template)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", node.Name, err)
	}
	return template, setting, nil
}

func (e *Engine) editTemplate(ctx context.Context, node *model.Node, edit func(*Template) (*Template, error)) (*Template, error) {
	template, setting, err := e.readTemplate(ctx, node)
	if err != nil {
		return nil, err
	}
	before, err := template.String()
	if err != nil {
		return nil, err
	}
	next, err := edit(template)
	if err != nil {
		return nil, err
	}
	after, err := next.String()
	if err != nil {
		return nil, err
	}
	if before == after {
		return next, nil
	}
	api, err := e.NodeAPI(node)
	if err != nil {
		return nil, err
	}
	saveCtx, cancel := context.WithTimeout(ctx, nodeAPITimeout)
	defer cancel()
	if err := api.SaveXraySetting(saveCtx, runtime.RemoteXraySetting{Template: after, TestURL: setting.TestURL}); err != nil {
		return nil, fmt.Errorf("save xray settings of %s: %w", node.Name, err)
	}
	return next, nil
}

func testThrough(ctx context.Context, api NodeAPI, template *Template, tag string) (int64, error) {
	outbound := template.Outbound(tag)
	if outbound == nil {
		return 0, errors.New("outbound is missing")
	}
	one, err := json.Marshal(outbound)
	if err != nil {
		return 0, err
	}
	all, err := json.Marshal(template.Outbounds())
	if err != nil {
		return 0, err
	}
	testCtx, cancel := context.WithTimeout(ctx, nodeAPITimeout)
	defer cancel()
	result, err := api.TestOutbound(testCtx, string(one), string(all))
	if err != nil {
		return 0, err
	}
	if !result.Success {
		return 0, errors.New(result.Error)
	}
	return result.Delay, nil
}

func (e *Engine) verifyThrough(ctx context.Context, api NodeAPI, nodeName string, template *Template, tag string, report *Reporter) bool {
	var delay int64
	var err error
	for attempt := range verifyAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(e.VerifyPause):
			}
		}
		if delay, err = testThrough(ctx, api, template, tag); err == nil {
			report.Log(fmt.Sprintf("check: %s → %s works, %d ms", nodeName, tag, delay))
			return true
		}
	}
	report.Warn("outboundTestFailed", map[string]string{"node": nodeName, "outbound": tag, "error": err.Error()})
	return false
}

func (e *Engine) verifyOutbound(ctx context.Context, node *model.Node, template *Template, tag string, report *Reporter) bool {
	api, err := e.NodeAPI(node)
	if err != nil {
		report.Warn("outboundTestFailed", map[string]string{"node": node.Name, "outbound": tag, "error": err.Error()})
		return false
	}
	return e.verifyThrough(ctx, api, node.Name, template, tag, report)
}

func (e *Engine) publish(inboundIDs []int) error {
	for _, id := range inboundIDs {
		var inbound model.Inbound
		if err := database.GetDB().Select("id", "node_id", "exclude_from_sub").First(&inbound, id).Error; err != nil {
			return err
		}
		if !inbound.ExcludeFromSub {
			continue
		}
		if err := database.GetDB().Model(&model.Inbound{}).Where("id = ?", id).Update("exclude_from_sub", false).Error; err != nil {
			return err
		}
		if err := e.Nodes.MarkNodeDirty(nodeIDOf(&inbound)); err != nil {
			return err
		}
	}
	service.InvalidateSubData()
	return nil
}

func slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func flagOf(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) >= 2 && runes[0] >= 0x1F1E6 && runes[0] <= 0x1F1FF && runes[1] >= 0x1F1E6 && runes[1] <= 0x1F1FF {
		return string(runes[:2])
	}
	return ""
}

func relayEmail(bridge, exit string) string {
	return "relay-" + slug(bridge) + "-" + slug(exit)
}

func outboundTagFor(exit string) string {
	return "to-" + slug(exit)
}

func (e *Engine) findNode(name string) (*model.Node, error) {
	nodes, err := e.Nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		if strings.EqualFold(node.Name, name) {
			return node, nil
		}
	}
	return nil, nil
}

func applyConnection(node *model.Node, prov *ProvisionResult) {
	node.Scheme = "https"
	node.Address = prov.Address
	node.Port = prov.Port
	node.BasePath = prov.BasePath
	node.ApiToken = prov.Token
	node.TlsVerifyMode = "pin"
	node.PinnedCertSha256 = prov.Pin
	if prov.Trusted {
		node.TlsVerifyMode = "verify"
		node.PinnedCertSha256 = ""
	}
}

func (e *Engine) reach(ctx context.Context, node *model.Node, prov *ProvisionResult, fallbackOutbound string) error {
	outbounds := []string{""}
	for _, tag := range []string{prov.Via, fallbackOutbound} {
		if tag != "" && !slices.Contains(outbounds, tag) {
			outbounds = append(outbounds, tag)
		}
	}
	var probeErr error
	reached := false
	for attempt := 0; attempt < 3 && !reached; attempt++ {
		for _, tag := range outbounds {
			candidate := *node
			candidate.OutboundTag = tag
			if probeErr = e.Probe(ctx, &candidate, tag); probeErr == nil {
				node.OutboundTag = tag
				reached = true
				break
			}
		}
		if !reached && attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(e.VerifyPause):
			}
		}
	}
	if !reached {
		return fmt.Errorf("the panel of %s does not answer on %s:%d: %w", node.Name, node.Address, node.Port, probeErr)
	}
	return nil
}

func (e *Engine) registerNode(ctx context.Context, name string, prov *ProvisionResult, fallbackOutbound string, report *Reporter) (*model.Node, error) {
	node := &model.Node{Name: name, Enable: true, InboundSyncMode: "all"}
	applyConnection(node, prov)
	if err := e.reach(ctx, node, prov, fallbackOutbound); err != nil {
		return nil, err
	}
	existing, err := e.findNode(name)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		if err := e.Nodes.Create(node); err != nil {
			return nil, err
		}
		report.Log("node " + name + " is added to the panel")
		return e.Nodes.GetById(node.Id)
	}
	if existing.Address != node.Address {
		return nil, common.NewError("a node with this name already exists with another address")
	}
	node.Remark = existing.Remark
	if err := e.Nodes.Update(existing.Id, node); err != nil {
		return nil, err
	}
	report.Log("node " + name + " already exists, connection settings are refreshed")
	return e.Nodes.GetById(existing.Id)
}

func (e *Engine) inboundOn(nodeID, port int) (*model.Inbound, error) {
	var rows []*model.Inbound
	if err := database.GetDB().Where("node_id = ? AND port = ?", nodeID, port).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

func settingsWithClients(settings string, clients []model.Client) (string, error) {
	root := map[string]any{}
	if strings.TrimSpace(settings) != "" {
		if err := json.Unmarshal([]byte(settings), &root); err != nil {
			return "", err
		}
	}
	if clients == nil {
		clients = []model.Client{}
	}
	root["clients"] = clients
	raw, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

type inboundSpec struct {
	source  *model.Inbound
	nodeID  int
	port    int
	remark  string
	exclude bool
	clients []model.Client
	limits  int
}

func (e *Engine) attachClients(inboundID int, clients []model.Client) error {
	existing, err := e.Clients.ListForInbound(nil, inboundID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, c := range existing {
		have[strings.ToLower(c.Email)] = true
	}
	var missing []model.Client
	for _, c := range clients {
		if !have[strings.ToLower(c.Email)] {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	settings, err := settingsWithClients("", missing)
	if err != nil {
		return err
	}
	_, err = e.Clients.AddInboundClient(&e.Inbounds, &model.Inbound{Id: inboundID, Settings: settings})
	return err
}

func copyConnectionLimits(fromInbound, toInbound int) error {
	db := database.GetDB()
	var links []model.ClientInbound
	if err := db.Where("inbound_id = ?", fromInbound).Find(&links).Error; err != nil {
		return err
	}
	for _, link := range links {
		if err := db.Model(&model.ClientInbound{}).
			Where("client_id = ? AND inbound_id = ?", link.ClientId, toInbound).
			Updates(map[string]any{
				"total_gb": link.TotalGB, "limit_ip": link.LimitIP, "limit_hwid": link.LimitHwid,
				"speed_limit": link.SpeedLimit, "expiry_time": link.ExpiryTime, "flow_override": link.FlowOverride,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) ensureInbound(spec inboundSpec, report *Reporter) (*model.Inbound, error) {
	existing, err := e.inboundOn(spec.nodeID, spec.port)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.Remark != spec.remark {
			return nil, common.NewError(fmt.Sprintf("port %d of the node is already used by the inbound %q", spec.port, existing.Remark))
		}
		if err := e.attachClients(existing.Id, spec.clients); err != nil {
			return nil, err
		}
	} else {
		settings, err := settingsWithClients(spec.source.Settings, spec.clients)
		if err != nil {
			return nil, err
		}
		nodeID := spec.nodeID
		inbound := &model.Inbound{
			UserId:            spec.source.UserId,
			NodeID:            &nodeID,
			Remark:            spec.remark,
			Enable:            spec.source.Enable,
			SubSortIndex:      spec.source.SubSortIndex,
			ExcludeFromSub:    spec.exclude,
			ExpiryTime:        spec.source.ExpiryTime,
			Total:             spec.source.Total,
			TrafficReset:      spec.source.TrafficReset,
			TrafficResetDay:   spec.source.TrafficResetDay,
			Listen:            spec.source.Listen,
			Port:              spec.port,
			Protocol:          spec.source.Protocol,
			Settings:          settings,
			StreamSettings:    spec.source.StreamSettings,
			Sniffing:          spec.source.Sniffing,
			ShareAddrStrategy: "node",
			DisableFlow:       spec.source.DisableFlow,
		}
		if existing, _, err = e.Inbounds.AddInbound(inbound); err != nil {
			return nil, fmt.Errorf("create inbound %q on port %d: %w", spec.remark, spec.port, err)
		}
		report.Log(fmt.Sprintf("inbound %q is created on port %d", spec.remark, spec.port))
	}
	if spec.limits > 0 {
		if err := copyConnectionLimits(spec.limits, existing.Id); err != nil {
			return nil, err
		}
	}
	if err := e.Nodes.MarkNodeDirty(spec.nodeID); err != nil {
		return nil, err
	}
	return existing, nil
}

func (e *Engine) relayClient(email, flow, comment string) (model.Client, error) {
	record, err := e.Clients.GetRecordByEmail(nil, email)
	if err == nil {
		client := record.ToClient()
		client.Flow = flow
		return *client, nil
	}
	if !database.IsNotFound(err) {
		return model.Client{}, err
	}
	return model.Client{
		ID:      uuid.NewString(),
		Email:   email,
		Flow:    flow,
		Enable:  true,
		SubID:   random.NumLower(16),
		Comment: comment,
		Group:   relayGroup,
	}, nil
}

func (e *Engine) ensureBalancer(remark, strategy string, sortOrder int, members []int, report *Reporter) error {
	balancers, err := e.Balancers.List()
	if err != nil {
		return err
	}
	var target []*model.SubBalancer
	for _, b := range balancers {
		if slices.ContainsFunc(members, func(id int) bool { return slices.Contains(b.InboundIds, id) }) {
			target = append(target, b)
		}
	}
	if len(target) == 0 {
		for _, b := range balancers {
			if b.Remark == remark {
				target = append(target, b)
				break
			}
		}
	}
	if len(target) == 0 {
		created, err := e.Balancers.Create(&model.SubBalancer{
			Remark: remark, Strategy: strategy, InboundIds: members, SortOrder: sortOrder, Enabled: true, HideMembers: true,
		})
		if err != nil {
			return err
		}
		report.Log("balancer " + strconv.Quote(created.Remark) + " is created")
		return nil
	}
	for _, b := range target {
		for _, id := range members {
			if !slices.Contains(b.InboundIds, id) {
				b.InboundIds = append(b.InboundIds, id)
			}
		}
		b.HideMembers = true
		if _, err := e.Balancers.Update(b.Id, b, nil); err != nil {
			return err
		}
		report.Log("balancer " + strconv.Quote(b.Remark) + " is updated")
	}
	return nil
}
