package cascade

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

const (
	ru1Address = "198.51.100.11"
	nl1Address = "198.51.100.12"
	sp1Address = "198.51.100.13"

	relayNLID = "11111111-1111-4111-8111-111111111111"
	relaySPID = "22222222-2222-4222-8222-222222222222"
	aliceID   = "33333333-3333-4333-8333-333333333333"
	innerID   = "44444444-4444-4444-8444-444444444444"
)

type fakeNode struct {
	mu       sync.Mutex
	template string
	saves    int
	tested   []string
	onSave   func(next string)
	broken   string
}

func (f *fakeNode) GetXraySetting(context.Context) (*runtime.RemoteXraySetting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &runtime.RemoteXraySetting{Template: f.template, TestURL: "https://www.google.com/generate_204"}, nil
}

func (f *fakeNode) SaveXraySetting(_ context.Context, setting runtime.RemoteXraySetting) error {
	if f.onSave != nil {
		f.onSave(setting.Template)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.template = setting.Template
	f.saves++
	return nil
}

func (f *fakeNode) TestOutbound(_ context.Context, outbound, _ string) (*runtime.RemoteOutboundTest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tested = append(f.tested, outbound)
	if f.broken != "" && strings.Contains(outbound, f.broken) {
		return &runtime.RemoteOutboundTest{Success: false, Error: "timeout"}, nil
	}
	return &runtime.RemoteOutboundTest{Success: true, Delay: 40}, nil
}

func (f *fakeNode) parsed(t *testing.T) *Template {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	template, err := ParseTemplate(f.template)
	if err != nil {
		t.Fatalf("parse node template: %v", err)
	}
	return template
}

type world struct {
	t       *testing.T
	engine  *Engine
	nodes   map[string]*fakeNode
	byName  map[string]*model.Node
	access  int
	ruNL    *model.Inbound
	ruSP    *model.Inbound
	ruCDN   *model.Inbound
	nlRelay  *model.Inbound
	spRelay  *model.Inbound
	servers  map[string]*fakeNode
	deployed []string
}

const defaultTemplate = `{"inbounds":[{"listen":"127.0.0.1","port":62789,"protocol":"tunnel","tag":"api"}],"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"blocked","protocol":"blackhole"}],"routing":{"rules":[{"type":"field","inboundTag":["api"],"outboundTag":"api"},{"type":"field","ip":["geoip:private"],"outboundTag":"blocked"}]}}`

func outboundJSON(tag, address string, port int, id, publicKey string) string {
	return fmt.Sprintf(`{"tag":%q,"protocol":"vless","settings":{"address":%q,"port":%d,"id":%q,"flow":"xtls-rprx-vision","encryption":"none"},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverName":"zoom.us","fingerprint":"firefox","publicKey":%q,"shortId":"ab","spiderX":"/"}}}`, tag, address, port, id, publicKey)
}

func bridgeTemplate(ruID int) string {
	return fmt.Sprintf(`{"inbounds":[{"listen":"127.0.0.1","port":62789,"protocol":"tunnel","tag":"api"}],"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"blocked","protocol":"blackhole"},%s,%s],"routing":{"rules":[{"type":"field","inboundTag":["api"],"outboundTag":"api"},{"type":"field","ip":["geoip:private"],"outboundTag":"blocked"},{"type":"field","inboundTag":["in-10001-tcp","n%d-in-10001-tcp","in-8080-tcp"],"outboundTag":"to-nl1"},{"type":"field","inboundTag":["in-10002-tcp"],"outboundTag":"to-sp1"},{"type":"field","network":"tcp,udp","outboundTag":"blocked"}]}}`,
		outboundJSON("to-nl1", nl1Address, 10001, relayNLID, fakeKey("nl")),
		outboundJSON("to-sp1", sp1Address, 10002, relaySPID, fakeKey("sp")), ruID)
}

func realityStream(sni, keyName string) string {
	return fmt.Sprintf(`{"network":"tcp","security":"reality","tcpSettings":{"header":{"type":"none"}},"realitySettings":{"target":"%s:443","serverNames":[%q],"privateKey":%q,"shortIds":["ab","cd"],"settings":{"publicKey":%q,"fingerprint":"firefox"}}}`, sni, sni, fakeKey("private-"+keyName), fakeKey(keyName))
}

func fakeKey(name string) string {
	sum := sha256.Sum256([]byte(name))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func client(id, email, flow string) model.Client {
	return model.Client{ID: id, Email: email, Flow: flow, Enable: true, SubID: "sub-" + email}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))

	w := &world{t: t, nodes: map[string]*fakeNode{}, byName: map[string]*model.Node{}, servers: map[string]*fakeNode{}}
	w.engine = NewEngine(nil)
	w.engine.Resolve = nil
	w.engine.VerifyPause = time.Millisecond
	w.engine.MainPause = time.Millisecond
	w.engine.Direct = func(node *model.Node) (NodeAPI, error) {
		server, ok := w.servers[node.Address]
		if !ok {
			return nil, fmt.Errorf("no server at %s", node.Address)
		}
		return server, nil
	}
	w.engine.Deploy = func(_ context.Context, node *model.Node) error {
		w.deployed = append(w.deployed, node.Address)
		return nil
	}
	w.engine.NodeAPI = func(node *model.Node) (NodeAPI, error) {
		fake, ok := w.nodes[node.Name]
		if !ok {
			return nil, fmt.Errorf("no fake for node %s", node.Name)
		}
		return fake, nil
	}
	w.engine.Provision = func(_ context.Context, req ProvisionRequest, _ func(string)) (*ProvisionResult, error) {
		return &ProvisionResult{Address: req.Address, Port: req.PanelPort, BasePath: "/base/", Token: "token", Pin: strings.Repeat("ab", 32)}, nil
	}
	w.engine.Probe = func(context.Context, *model.Node, string) error { return nil }
	w.engine.WaitSynced = func(context.Context, []int) error { return nil }
	w.engine.Uninstall = func(context.Context, int, string, string, func(string)) error { return nil }

	access, err := (&SshAccessService{}).Create(&SshAccessInput{Name: "server", Username: "root", Secret: "password"})
	if err != nil {
		t.Fatalf("ssh access: %v", err)
	}
	w.access = access.Id

	ru := w.addNode("RU-1", ru1Address)
	nl := w.addNode("NL-1", nl1Address)
	sp := w.addNode("SP-1", sp1Address)
	w.nodes["RU-1"].template = bridgeTemplate(ru.Id)

	alice := client(aliceID, "alice", "xtls-rprx-vision")
	inner := client(innerID, "inner", "")
	w.nlRelay = w.addInbound(nl, "🇳🇱NL-1 вход каскада (RU-1→NL-1)", "", 10001, realityStream("zoom.us", "nl"), true, client(relayNLID, "relay-ru1-nl1", "xtls-rprx-vision"))
	w.spRelay = w.addInbound(sp, "🇪🇸SP-1 вход каскада (RU-1→SP-1)", "", 10002, realityStream("zoom.us", "sp"), false, client(relaySPID, "relay-ru1-sp1", "xtls-rprx-vision"))
	w.ruNL = w.addInbound(ru, "🇳🇱Нидерланды", "", 10001, realityStream("www.avito.ru", "ru-nl"), false, alice, inner)
	w.ruSP = w.addInbound(ru, "🇪🇸Испания", "", 10002, realityStream("avito.ru", "ru-sp"), false, alice, inner)
	w.ruCDN = w.addInbound(ru, "🇳🇱Нидерланды (БС)", "127.0.0.1", 8080, `{"network":"xhttp","security":"none","xhttpSettings":{"path":"/media"}}`, false, client(aliceID, "alice", ""))

	if err := database.GetDB().Model(&model.ClientInbound{}).Where("inbound_id = ?", w.ruSP.Id).Update("total_gb", int64(10<<30)).Error; err != nil {
		t.Fatalf("limit: %v", err)
	}
	w.addBalancer("🇳🇱Нидерланды", true, w.ruNL.Id)
	w.addBalancer("🇪🇸Испанияzzzz", false, w.ruSP.Id)

	main := fmt.Sprintf(`{"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"inner-nl","protocol":"vless","settings":{"address":%q,"port":10001,"id":%q,"encryption":"none"},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverName":"www.avito.ru","publicKey":%q,"shortId":"ab","fingerprint":"firefox"}}}],"routing":{"rules":[]}}`, ru1Address, innerID, fakeKey("ru-nl"))
	if err := database.GetDB().Where("key = ?", "xrayTemplateConfig").Delete(&model.Setting{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.Setting{Key: "xrayTemplateConfig", Value: main}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.Setting{Key: "panelOutbound", Value: "inner-nl"}).Error; err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) addNode(name, address string) *model.Node {
	w.t.Helper()
	node := &model.Node{Name: name, Scheme: "https", Address: address, Port: 2053, BasePath: "/", ApiToken: "token", Enable: true, TlsVerifyMode: "skip", Status: "online"}
	if err := w.engine.Nodes.Create(node); err != nil {
		w.t.Fatalf("create node %s: %v", name, err)
	}
	w.nodes[name] = &fakeNode{template: defaultTemplate}
	w.byName[name] = node
	return node
}

func (w *world) addInbound(node *model.Node, remark, listen string, port int, stream string, exclude bool, clients ...model.Client) *model.Inbound {
	w.t.Helper()
	settings, err := settingsWithClients(`{"decryption":"none","encryption":"none"}`, clients)
	if err != nil {
		w.t.Fatal(err)
	}
	nodeID := node.Id
	inbound, _, err := w.engine.Inbounds.AddInbound(&model.Inbound{
		UserId: 1, NodeID: &nodeID, Remark: remark, Enable: true, Listen: listen, Port: port, Protocol: model.VLESS,
		Settings: settings, StreamSettings: stream, Sniffing: `{"enabled":true}`, ExcludeFromSub: exclude, ShareAddrStrategy: "node",
	})
	if err != nil {
		w.t.Fatalf("create inbound %s: %v", remark, err)
	}
	return inbound
}

func (w *world) addBalancer(remark string, hide bool, ids ...int) {
	w.t.Helper()
	if _, err := w.engine.Balancers.Create(&model.SubBalancer{Remark: remark, Strategy: "leastLoad", InboundIds: ids, SortOrder: 1, Enabled: true, HideMembers: hide}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) run(job *Job, err error) *Job {
	w.t.Helper()
	if err != nil {
		w.t.Fatalf("start job: %v", err)
	}
	for i := 0; i < 600 && Jobs.Running(); i++ {
		sleepShort()
	}
	done := Jobs.Current()
	if done.ID != job.ID || done.Status != JobSuccess {
		w.t.Fatalf("job %s: status %s, error %s, log %v", job.Kind, done.Status, done.Error, done.Log)
	}
	return done
}

func sleepShort() {
	time.Sleep(50 * time.Millisecond)
}

func (w *world) node(name string) *model.Node {
	w.t.Helper()
	node, err := w.engine.findNode(name)
	if err != nil || node == nil {
		w.t.Fatalf("node %s not found: %v", name, err)
	}
	return node
}

func (w *world) inbound(nodeName string, port int) *model.Inbound {
	w.t.Helper()
	inbound, err := w.engine.inboundOn(w.node(nodeName).Id, port)
	if err != nil {
		w.t.Fatal(err)
	}
	return inbound
}

func (w *world) emails(inboundID int) []string {
	w.t.Helper()
	clients, err := w.engine.Clients.ListForInbound(nil, inboundID)
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, c := range clients {
		out = append(out, c.Email+":"+c.Flow)
	}
	sort.Strings(out)
	return out
}

func (w *world) balancers() map[string][]int {
	w.t.Helper()
	rows, err := w.engine.Balancers.List()
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string][]int{}
	for _, b := range rows {
		ids := slices.Clone(b.InboundIds)
		sort.Ints(ids)
		out[fmt.Sprintf("%s hide=%v", b.Remark, b.HideMembers)] = ids
	}
	return out
}

func (w *world) route(nodeName string, inbound *model.Inbound) string {
	w.t.Helper()
	nodeID := w.node(nodeName).Id
	return w.nodes[nodeName].parsed(w.t).DefaultRoute(inboundTags(nodeID, inbound.Tag), inbound.Port)
}

func (w *world) target(nodeName, tag string) VlessTarget {
	w.t.Helper()
	for _, target := range w.nodes[nodeName].parsed(w.t).VlessTargets() {
		if target.Tag == tag {
			return target
		}
	}
	w.t.Fatalf("outbound %s is missing on %s", tag, nodeName)
	return VlessTarget{}
}

func (w *world) uuid(email string) string {
	w.t.Helper()
	record, err := w.engine.Clients.GetRecordByEmail(nil, email)
	if err != nil {
		w.t.Fatalf("client %s: %v", email, err)
	}
	return record.UUID
}

func (w *world) exitRequest() AddRequest {
	w.nodes["FR-1"] = &fakeNode{template: defaultTemplate}
	return AddRequest{Role: RoleExit, TemplateNodeID: w.byName["SP-1"].Id, Name: "FR-1", ConnectionName: "🇫🇷Франция", SshAccessID: w.access, Address: "203.0.113.10"}
}

func (w *world) bridgeRequest() AddRequest {
	w.nodes["RU-2"] = &fakeNode{template: defaultTemplate}
	return AddRequest{Role: RoleBridge, TemplateNodeID: w.byName["RU-1"].Id, Name: "RU-2", SshAccessID: w.access, Address: "203.0.113.20"}
}

func (w *world) problemCodes() []string {
	w.t.Helper()
	overview, err := w.engine.Overview()
	if err != nil {
		w.t.Fatal(err)
	}
	var codes []string
	for _, p := range overview.Problems {
		codes = append(codes, p.Code)
	}
	sort.Strings(codes)
	return codes
}

func TestTopologyDiscoversCascadeAndReportsBalancerProblems(t *testing.T) {
	w := newWorld(t)
	overview, err := w.engine.Overview()
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, node := range overview.Nodes {
		roles[node.Name] = node.Role
	}
	want := map[string]string{"RU-1": RoleBridge, "NL-1": RoleExit, "SP-1": RoleExit}
	if fmt.Sprint(roles) != fmt.Sprint(want) {
		t.Fatalf("roles = %v, want %v", roles, want)
	}
	exits := map[int]string{}
	for _, inbound := range overview.Inbounds {
		exits[inbound.ID] = inbound.Exit
	}
	if exits[w.ruNL.Id] != "NL-1" || exits[w.ruSP.Id] != "SP-1" || exits[w.ruCDN.Id] != "NL-1" {
		t.Fatalf("exits = %v", exits)
	}
	got := w.problemCodes()
	expected := []string{ProblemBalancerName, ProblemBalancerShowMembers, ProblemFrontedNoHost, ProblemRelayVisible}
	if fmt.Sprint(got) != fmt.Sprint(expected) {
		t.Fatalf("problems = %v, want %v", got, expected)
	}
}

func TestFixRepairsBalancersAndRelayVisibility(t *testing.T) {
	w := newWorld(t)
	w.addBalancer("mixed", true, w.ruNL.Id, w.ruSP.Id, w.ruCDN.Id)
	if !slices.Contains(w.problemCodes(), ProblemBalancerMixedExits) {
		t.Fatal("a balancer that switches between exits is not reported")
	}
	if _, err := w.engine.Fix(); err != nil {
		t.Fatal(err)
	}
	got := w.balancers()
	if fmt.Sprint(got["🇪🇸Испания hide=true"]) != fmt.Sprint([]int{w.ruSP.Id}) {
		t.Fatalf("spain balancer is not repaired: %v", got)
	}
	if ids := got["mixed hide=true"]; slices.Contains(ids, w.ruSP.Id) {
		t.Fatalf("mixed balancer still switches exits: %v", ids)
	}
	if got, want := w.problemCodes(), []string{ProblemFrontedNoHost}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("problems after fix = %v, want %v", got, want)
	}
}

func TestAddExitNodeBuildsCascadeThroughBridges(t *testing.T) {
	w := newWorld(t)
	request := w.exitRequest()
	w.run(w.engine.Add(request))

	relay := w.inbound("FR-1", 10003)
	if relay == nil || !relay.ExcludeFromSub {
		t.Fatalf("exit entry inbound = %+v, want hidden inbound on 10003", relay)
	}
	if got, want := w.emails(relay.Id), []string{"relay-ru1-fr1:xtls-rprx-vision"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("exit clients = %v, want %v", got, want)
	}
	bridge := w.inbound("RU-1", 10003)
	if bridge == nil || bridge.Remark != "🇫🇷Франция" || bridge.StreamSettings == "" || bridge.ExcludeFromSub {
		t.Fatalf("bridge inbound = %+v", bridge)
	}
	if got, want := w.emails(bridge.Id), w.emails(w.ruSP.Id); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("bridge clients = %v, want the Spain clients %v", got, want)
	}
	var link model.ClientInbound
	database.GetDB().Where("inbound_id = ? AND total_gb > 0", bridge.Id).First(&link)
	if link.TotalGB != 10<<30 {
		t.Fatalf("connection limit is not copied: %+v", link)
	}

	target := w.target("RU-1", "to-fr1")
	if target.Address != "203.0.113.10" || target.Port != 10003 || target.ID != w.uuid("relay-ru1-fr1") || target.PublicKey != fakeKey("sp") {
		t.Fatalf("bridge outbound = %+v", target)
	}
	for inbound, want := range map[*model.Inbound]string{bridge: "to-fr1", w.ruSP: "to-sp1", w.ruNL: "to-nl1"} {
		if got := w.route("RU-1", inbound); got != want {
			t.Fatalf("route of %s = %s, want %s", inbound.Remark, got, want)
		}
	}
	balancers := w.balancers()
	if got := balancers["🇫🇷Франция hide=true"]; fmt.Sprint(got) != fmt.Sprint([]int{bridge.Id}) {
		t.Fatalf("balancers = %v", balancers)
	}
	if got := balancers["🇪🇸Испанияzzzz hide=false"]; fmt.Sprint(got) != fmt.Sprint([]int{w.ruSP.Id}) {
		t.Fatalf("spain balancer changed: %v", balancers)
	}
	if bridge.ExcludeFromSub {
		t.Fatal("a checked connection must appear in the subscription")
	}
	if len(w.nodes["RU-1"].tested) != 1 {
		t.Fatalf("the new path was not checked: %v", w.nodes["RU-1"].tested)
	}

	saves := w.nodes["RU-1"].saves
	template := w.nodes["RU-1"].template
	var inboundsBefore, clientsBefore int64
	database.GetDB().Model(&model.Inbound{}).Count(&inboundsBefore)
	database.GetDB().Model(&model.ClientRecord{}).Count(&clientsBefore)
	w.run(w.engine.Add(request))
	var inboundsAfter, clientsAfter int64
	database.GetDB().Model(&model.Inbound{}).Count(&inboundsAfter)
	database.GetDB().Model(&model.ClientRecord{}).Count(&clientsAfter)
	if inboundsAfter != inboundsBefore || clientsAfter != clientsBefore || len(w.balancers()) != 3 {
		t.Fatalf("repeated run duplicated objects: inbounds %d→%d, clients %d→%d", inboundsBefore, inboundsAfter, clientsBefore, clientsAfter)
	}
	if w.nodes["RU-1"].template != template {
		t.Fatalf("repeated run changed the bridge template after %d saves:\n%s", w.nodes["RU-1"].saves-saves, w.nodes["RU-1"].template)
	}
}

func TestAddBridgeNodeJoinsBalancersWithoutChangingExit(t *testing.T) {
	w := newWorld(t)
	request := w.bridgeRequest()
	w.run(w.engine.Add(request))

	nl := w.inbound("RU-2", 10001)
	sp := w.inbound("RU-2", 10002)
	cdn := w.inbound("RU-2", 8080)
	if nl == nil || sp == nil || cdn == nil {
		t.Fatalf("not every RU-1 connection is copied: %v %v %v", nl, sp, cdn)
	}
	if nl.Remark != w.ruNL.Remark || sp.Remark != w.ruSP.Remark || nl.StreamSettings != w.ruNL.StreamSettings {
		t.Fatalf("copies differ: %q %q", nl.Remark, sp.Remark)
	}
	if !cdn.ExcludeFromSub {
		t.Fatal("the CDN inbound copy must stay out of the subscription")
	}
	if got, want := w.emails(sp.Id), w.emails(w.ruSP.Id); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("clients = %v, want %v", got, want)
	}

	for exit, inbound := range map[string]*model.Inbound{"nl1": w.nlRelay, "sp1": w.spRelay} {
		email := "relay-ru2-" + exit
		if got := w.emails(inbound.Id); !slices.Contains(got, email+":xtls-rprx-vision") {
			t.Fatalf("exit %s does not accept %s: %v", exit, email, got)
		}
		if target := w.target("RU-2", "to-"+exit); target.ID != w.uuid(email) {
			t.Fatalf("RU-2 outbound to-%s uses %s, want its own relay id", exit, target.ID)
		}
	}
	if target := w.target("RU-1", "to-nl1"); target.ID != relayNLID {
		t.Fatalf("the template bridge outbound changed: %+v", target)
	}
	for inbound, want := range map[*model.Inbound]string{nl: "to-nl1", sp: "to-sp1", cdn: "to-nl1"} {
		if got := w.route("RU-2", inbound); got != want {
			t.Fatalf("RU-2 route of %s:%d = %s, want %s", inbound.Remark, inbound.Port, got, want)
		}
	}

	want := map[string][]int{
		"🇳🇱Нидерланды hide=true":  {w.ruNL.Id, nl.Id},
		"🇪🇸Испанияzzzz hide=true": {w.ruSP.Id, sp.Id},
	}
	if got := w.balancers(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("balancers = %v, want %v", got, want)
	}
	if slices.Contains(w.problemCodes(), ProblemBalancerMixedExits) || slices.Contains(w.problemCodes(), ProblemRouteMissing) {
		t.Fatalf("problems after adding a bridge: %v", w.problemCodes())
	}

	var before int64
	database.GetDB().Model(&model.ClientRecord{}).Count(&before)
	w.run(w.engine.Add(request))
	var after int64
	database.GetDB().Model(&model.ClientRecord{}).Count(&after)
	if after != before || fmt.Sprint(w.balancers()) != fmt.Sprint(want) {
		t.Fatalf("repeated run duplicated objects: clients %d→%d, balancers %v", before, after, w.balancers())
	}
}

func TestAddBridgePublishesOnlyCheckedConnections(t *testing.T) {
	w := newWorld(t)
	request := w.bridgeRequest()
	w.nodes["RU-2"].broken = "to-sp1"
	job, err := w.engine.Add(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 600 && Jobs.Running(); i++ {
		sleepShort()
	}
	if done := Jobs.Current(); done.ID != job.ID || done.Status != JobFailed {
		t.Fatalf("a connection that does not work must fail the job, status %s", done.Status)
	}
	nl := w.inbound("RU-2", 10001)
	sp := w.inbound("RU-2", 10002)
	if nl.ExcludeFromSub || !sp.ExcludeFromSub {
		t.Fatalf("published: nl=%v sp=%v, want only the working one", !nl.ExcludeFromSub, !sp.ExcludeFromSub)
	}
	want := map[string][]int{
		"🇳🇱Нидерланды hide=true":   {w.ruNL.Id, nl.Id},
		"🇪🇸Испанияzzzz hide=false": {w.ruSP.Id},
	}
	if got := w.balancers(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("balancers = %v, want %v", got, want)
	}

	w.nodes["RU-2"].broken = ""
	w.run(w.engine.Add(request))
	if w.inbound("RU-2", 10002).ExcludeFromSub || !slices.Contains(w.balancers()["🇪🇸Испанияzzzz hide=true"], sp.Id) {
		t.Fatalf("a repeated run must publish the repaired connection: %v", w.balancers())
	}
	if !w.inbound("RU-2", 8080).ExcludeFromSub {
		t.Fatal("the CDN inbound must stay hidden")
	}
}

func TestRemoveExitNodeCleansBridges(t *testing.T) {
	w := newWorld(t)
	w.run(w.engine.Remove(RemoveRequest{NodeID: w.byName["SP-1"].Id}))

	if node, _ := w.engine.findNode("SP-1"); node != nil {
		t.Fatal("node is still registered")
	}
	if w.inbound("RU-1", 10002) != nil {
		t.Fatal("the Spain inbound on the bridge is still there")
	}
	if w.inbound("RU-1", 10001) == nil || w.inbound("RU-1", 8080) == nil {
		t.Fatal("inbounds of the other exit are removed")
	}
	template := w.nodes["RU-1"].parsed(t)
	if template.Outbound("to-sp1") != nil || template.Outbound("to-nl1") == nil || strings.Contains(w.nodes["RU-1"].template, "to-sp1") {
		t.Fatalf("bridge routes are wrong:\n%s", w.nodes["RU-1"].template)
	}
	if _, err := w.engine.Clients.GetRecordByEmail(nil, "relay-ru1-sp1"); err == nil {
		t.Fatal("relay client of the removed exit is kept")
	}
	if _, err := w.engine.Clients.GetRecordByEmail(nil, "alice"); err != nil {
		t.Fatalf("a user client is removed: %v", err)
	}
	want := map[string][]int{"🇳🇱Нидерланды hide=true": {w.ruNL.Id}}
	if got := w.balancers(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("balancers = %v, want %v", got, want)
	}
}

func TestRemoveBridgeNodeMovesMainOutboundToAnotherBridge(t *testing.T) {
	w := newWorld(t)
	plan, err := w.engine.PlanRemove(RemoveRequest{NodeID: w.byName["RU-1"].Id})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Blockers) != 1 || plan.Blockers[0].Code != "mainOutbound" {
		t.Fatalf("removing the only bridge used by the panel must be blocked: %+v", plan.Blockers)
	}

	w.run(w.engine.Add(w.bridgeRequest()))
	nl := w.inbound("RU-2", 10001)
	sp := w.inbound("RU-2", 10002)
	w.run(w.engine.Remove(RemoveRequest{NodeID: w.byName["RU-1"].Id}))

	raw, err := w.engine.Settings.GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	var main struct {
		Outbounds []struct {
			Tag      string `json:"tag"`
			Settings struct {
				Address string `json:"address"`
			} `json:"settings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(raw), &main); err != nil {
		t.Fatal(err)
	}
	var address string
	for _, outbound := range main.Outbounds {
		if outbound.Tag == "inner-nl" {
			address = outbound.Settings.Address
		}
	}
	if address != "203.0.113.20" {
		t.Fatalf("main inner-nl points to %q, want RU-2", address)
	}
	want := map[string][]int{
		"🇳🇱Нидерланды hide=true":  {nl.Id},
		"🇪🇸Испанияzzzz hide=true": {sp.Id},
	}
	if got := w.balancers(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("balancers = %v, want %v", got, want)
	}
	for _, email := range []string{"relay-ru1-nl1", "relay-ru1-sp1"} {
		if _, err := w.engine.Clients.GetRecordByEmail(nil, email); err == nil {
			t.Fatalf("relay client %s of the removed bridge is kept", email)
		}
	}
	if got := w.emails(w.nlRelay.Id); fmt.Sprint(got) != fmt.Sprint([]string{"relay-ru2-nl1:xtls-rprx-vision"}) {
		t.Fatalf("NL entry clients = %v", got)
	}
}

func TestRemoveUndoesTheCascadeInReverseOrder(t *testing.T) {
	w := newWorld(t)
	var events []string
	present := func(port int, nodeName string) bool {
		node, _ := w.engine.findNode(nodeName)
		if node == nil {
			return false
		}
		ib, err := w.engine.inboundOn(node.Id, port)
		return err == nil && ib != nil
	}
	w.nodes["RU-1"].onSave = func(next string) {
		if strings.Contains(next, "to-sp1") {
			return
		}
		events = append(events, fmt.Sprintf("routes bridgeInbound=%v", present(10002, "RU-1")))
	}
	w.engine.WaitSynced = func(_ context.Context, ids []int) error {
		events = append(events, fmt.Sprintf("sync %d", len(ids)))
		return nil
	}
	w.engine.Uninstall = func(context.Context, int, string, string, func(string)) error {
		node, _ := w.engine.findNode("SP-1")
		events = append(events, fmt.Sprintf("uninstall registered=%v", node != nil))
		return nil
	}
	w.run(w.engine.Remove(RemoveRequest{NodeID: w.byName["SP-1"].Id, Uninstall: true, SshAccessID: w.access}))

	routes := slices.Index(events, "routes bridgeInbound=false")
	if routes < 1 || !strings.HasPrefix(events[routes-1], "sync ") {
		t.Fatalf("routes must be removed only after the bridge applied the inbound removal: %v", events)
	}
	if !slices.Contains(events, "uninstall registered=false") {
		t.Fatalf("the panel must be uninstalled after the node is unregistered: %v", events)
	}
	if len(w.nodes["RU-1"].tested) != 1 {
		t.Fatalf("the remaining cascade is not checked: %v", w.nodes["RU-1"].tested)
	}
}

func TestRemoveKeepsRoutesWhileTheBridgeStillServesTheConnection(t *testing.T) {
	w := newWorld(t)
	database.GetDB().Model(&model.Node{}).Where("id = ?", w.byName["RU-1"].Id).Update("status", "online")
	w.engine.WaitSynced = func(context.Context, []int) error {
		return errors.New("bridge did not apply")
	}
	w.run(w.engine.Remove(RemoveRequest{NodeID: w.byName["SP-1"].Id}))
	if w.nodes["RU-1"].parsed(t).Outbound("to-sp1") == nil {
		t.Fatal("removing the route while the inbound may still run would send its traffic out of the bridge IP")
	}
	if !slices.ContainsFunc(Jobs.Current().Warnings, func(n Note) bool { return n.Code == "routesNotRemoved" }) {
		t.Fatalf("warnings = %+v", Jobs.Current().Warnings)
	}
}

func TestRemoveCanBeRepeatedAfterAFailure(t *testing.T) {
	w := newWorld(t)
	w.engine.Uninstall = func(context.Context, int, string, string, func(string)) error { return nil }
	for _, id := range []int{w.ruSP.Id, w.spRelay.Id} {
		if _, err := w.engine.Inbounds.DelInbound(id); err != nil {
			t.Fatal(err)
		}
	}
	w.run(w.engine.Remove(RemoveRequest{NodeID: w.byName["SP-1"].Id}))
	if w.nodes["RU-1"].parsed(t).Outbound("to-sp1") != nil {
		t.Fatal("the outbound to the removed server is left on the bridge")
	}
	if _, err := w.engine.Clients.GetRecordByEmail(nil, "relay-ru1-sp1"); err == nil {
		t.Fatal("the relay client is left behind")
	}
}

func TestPlanBlocksConnectionNameOfAnotherExit(t *testing.T) {
	w := newWorld(t)
	request := w.exitRequest()
	request.ConnectionName = "🇳🇱Нидерланды"
	plan, err := w.engine.PlanAdd(request)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(plan.Blockers, func(n Note) bool { return n.Code == "connectionNameTaken" }) {
		t.Fatalf("reusing another exit's name would mix exits in one balancer: %+v", plan.Blockers)
	}
}

func TestRouteInboundGoesBeforeCatchAll(t *testing.T) {
	template, err := ParseTemplate(bridgeTemplate(1))
	if err != nil {
		t.Fatal(err)
	}
	tags := []string{"in-10003-tcp"}
	if got := template.DefaultRoute(tags, 10003); got != "blocked" {
		t.Fatalf("unrouted inbound goes to %s, want blocked", got)
	}
	template.RouteInbound(tags, 10003, "to-sp1")
	if got := template.DefaultRoute(tags, 10003); got != "to-sp1" {
		t.Fatalf("new rule is shadowed by the catch-all: %s", got)
	}
	if got := template.DefaultRoute([]string{"in-10001-tcp"}, 10001); got != "to-nl1" {
		t.Fatalf("existing route changed: %s", got)
	}
}

func TestSshSecretsAreEncryptedAtRest(t *testing.T) {
	newWorld(t)
	access, err := (&SshAccessService{}).Create(&SshAccessInput{Name: "s2", Host: "203.0.113.5", Username: "root", Secret: "hunter2-secret"})
	if err != nil {
		t.Fatal(err)
	}
	var stored model.SshAccess
	if err := database.GetDB().First(&stored, access.Id).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Secret, "hunter2") {
		t.Fatal("password is stored in clear text")
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), stored.Secret) {
		t.Fatal("the API view exposes the stored secret")
	}
	target, err := (&SshAccessService{}).Target(access.Id, "")
	if err != nil {
		t.Fatal(err)
	}
	if target.Secret != "hunter2-secret" || target.Address() != "203.0.113.5:22" {
		t.Fatalf("target = %s %q", target.Address(), target.Secret)
	}
	if _, err := (&SshAccessService{}).Update(access.Id, &SshAccessInput{Name: "s2", Username: "admin"}); err != nil {
		t.Fatal(err)
	}
	if target, err = (&SshAccessService{}).Target(access.Id, "203.0.113.6"); err != nil || target.Secret != "hunter2-secret" {
		t.Fatalf("blank password must keep the stored one: %v %v", target, err)
	}
}
