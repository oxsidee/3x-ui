package cascade

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Template struct {
	root map[string]any
}

type VlessTarget struct {
	Tag       string
	Address   string
	Port      int
	ID        string
	Flow      string
	PublicKey string
	ShortID   string
	SNI       string
}

func ParseTemplate(raw string) (*Template, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var root map[string]any
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse xray template: %w", err)
	}
	if root == nil {
		return nil, errors.New("xray template is empty")
	}
	return &Template{root: root}, nil
}

func (t *Template) String() (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(t.root); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

func (t *Template) Clone() (*Template, error) {
	raw, err := t.String()
	if err != nil {
		return nil, err
	}
	return ParseTemplate(raw)
}

func objects(value any) []map[string]any {
	list, _ := value.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func asString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

func asInt(value any) int {
	n, err := strconv.Atoi(asString(value))
	if err != nil {
		return 0
	}
	return n
}

func asStrings(value any) []string {
	switch v := value.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := asString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	case string:
		if v == "" {
			return nil
		}
		return strings.Split(v, ",")
	}
	return nil
}

func object(parent map[string]any, key string) map[string]any {
	child, _ := parent[key].(map[string]any)
	return child
}

func (t *Template) Outbounds() []map[string]any {
	return objects(t.root["outbounds"])
}

func (t *Template) Outbound(tag string) map[string]any {
	for _, outbound := range t.Outbounds() {
		if asString(outbound["tag"]) == tag {
			return outbound
		}
	}
	return nil
}

func (t *Template) DefaultOutboundTag() string {
	outbounds := t.Outbounds()
	if len(outbounds) == 0 {
		return ""
	}
	return asString(outbounds[0]["tag"])
}

func vlessTargetOf(outbound map[string]any) (VlessTarget, bool) {
	if asString(outbound["protocol"]) != "vless" {
		return VlessTarget{}, false
	}
	settings := object(outbound, "settings")
	if settings == nil {
		return VlessTarget{}, false
	}
	target := VlessTarget{Tag: asString(outbound["tag"])}
	if vnext := objects(settings["vnext"]); len(vnext) > 0 {
		target.Address = asString(vnext[0]["address"])
		target.Port = asInt(vnext[0]["port"])
		if users := objects(vnext[0]["users"]); len(users) > 0 {
			target.ID = asString(users[0]["id"])
			target.Flow = asString(users[0]["flow"])
		}
	} else {
		target.Address = asString(settings["address"])
		target.Port = asInt(settings["port"])
		target.ID = asString(settings["id"])
		target.Flow = asString(settings["flow"])
	}
	if stream := object(outbound, "streamSettings"); stream != nil {
		if reality := object(stream, "realitySettings"); reality != nil {
			target.PublicKey = asString(reality["publicKey"])
			if target.PublicKey == "" {
				target.PublicKey = asString(reality["password"])
			}
			target.ShortID = asString(reality["shortId"])
			target.SNI = asString(reality["serverName"])
		}
	}
	return target, target.Address != "" && target.Port > 0
}

func (t *Template) VlessTargets() []VlessTarget {
	var targets []VlessTarget
	for _, outbound := range t.Outbounds() {
		if target, ok := vlessTargetOf(outbound); ok {
			targets = append(targets, target)
		}
	}
	return targets
}

func setVlessTarget(outbound map[string]any, target VlessTarget) {
	outbound["tag"] = target.Tag
	settings := object(outbound, "settings")
	if settings == nil {
		settings = map[string]any{}
		outbound["settings"] = settings
	}
	if vnext := objects(settings["vnext"]); len(vnext) > 0 {
		vnext[0]["address"] = target.Address
		vnext[0]["port"] = target.Port
		if users := objects(vnext[0]["users"]); len(users) > 0 {
			users[0]["id"] = target.ID
			users[0]["flow"] = target.Flow
		}
	} else {
		settings["address"] = target.Address
		settings["port"] = target.Port
		settings["id"] = target.ID
		settings["flow"] = target.Flow
	}
	stream := object(outbound, "streamSettings")
	if stream == nil {
		return
	}
	reality := object(stream, "realitySettings")
	if reality == nil {
		return
	}
	if target.PublicKey != "" {
		if _, legacy := reality["password"]; legacy && asString(reality["publicKey"]) == "" {
			reality["password"] = target.PublicKey
		} else {
			reality["publicKey"] = target.PublicKey
		}
	}
	reality["shortId"] = target.ShortID
	if target.SNI != "" {
		reality["serverName"] = target.SNI
	}
}

func (t *Template) UpsertOutbound(source map[string]any, target VlessTarget) error {
	raw, err := json.Marshal(source)
	if err != nil {
		return err
	}
	copyTemplate, err := ParseTemplate(string(raw))
	if err != nil {
		return err
	}
	outbound := copyTemplate.root
	setVlessTarget(outbound, target)
	list, _ := t.root["outbounds"].([]any)
	for i, item := range list {
		if existing, ok := item.(map[string]any); ok && asString(existing["tag"]) == target.Tag {
			list[i] = outbound
			return nil
		}
	}
	t.root["outbounds"] = append(list, outbound)
	return nil
}

func (t *Template) routing() map[string]any {
	routing := object(t.root, "routing")
	if routing == nil {
		routing = map[string]any{}
		t.root["routing"] = routing
	}
	return routing
}

func (t *Template) Rules() []map[string]any {
	return objects(t.routing()["rules"])
}

func (t *Template) setRules(rules []map[string]any) {
	list := make([]any, 0, len(rules))
	for _, rule := range rules {
		list = append(list, rule)
	}
	t.routing()["rules"] = list
}

var ruleConditionKeys = []string{
	"domain", "domains", "ip", "port", "sourcePort", "source", "sourceIP", "user",
	"protocol", "attrs", "localIP", "process", "vlessRoute", "webhook",
}

func portListContains(list string, port int) bool {
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		from, to, ranged := strings.Cut(part, "-")
		if !ranged {
			to = from
		}
		low, errLow := strconv.Atoi(strings.TrimSpace(from))
		high, errHigh := strconv.Atoi(strings.TrimSpace(to))
		if errLow == nil && errHigh == nil && port >= low && port <= high {
			return true
		}
	}
	return false
}

func isSet(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

func ruleEnabled(rule map[string]any) bool {
	enabled, ok := rule["enabled"].(bool)
	return !ok || enabled
}

func ruleCatches(rule map[string]any, tags []string, port int) bool {
	if !ruleEnabled(rule) {
		return false
	}
	for _, key := range ruleConditionKeys {
		if isSet(rule[key]) {
			return false
		}
	}
	matched := false
	if inboundTags := asStrings(rule["inboundTag"]); len(inboundTags) > 0 {
		if !slices.ContainsFunc(inboundTags, func(tag string) bool { return slices.Contains(tags, tag) }) {
			return false
		}
		matched = true
	}
	if isSet(rule["localPort"]) {
		if !portListContains(asString(rule["localPort"]), port) {
			return false
		}
		matched = true
	}
	if isSet(rule["network"]) {
		network := strings.Join(asStrings(rule["network"]), ",")
		if !strings.Contains(network, "tcp") {
			return false
		}
		matched = true
	}
	return matched
}

func (t *Template) DefaultRoute(tags []string, port int) string {
	for _, rule := range t.Rules() {
		if ruleCatches(rule, tags, port) {
			return asString(rule["outboundTag"])
		}
	}
	return t.DefaultOutboundTag()
}

func onlyHas(rule map[string]any, allowed ...string) bool {
	for key, value := range rule {
		if slices.Contains([]string{"type", "enabled", "outboundTag", "ruleTag", "remark"}, key) || !isSet(value) {
			continue
		}
		if !slices.Contains(allowed, key) {
			return false
		}
	}
	return true
}

func (t *Template) UnrouteInbound(tags []string, port int) {
	var kept []map[string]any
	for _, rule := range t.Rules() {
		inboundTags := asStrings(rule["inboundTag"])
		switch {
		case len(inboundTags) > 0 && onlyHas(rule, "inboundTag"):
			rest := slices.DeleteFunc(slices.Clone(inboundTags), func(tag string) bool { return slices.Contains(tags, tag) })
			if len(rest) == 0 {
				continue
			}
			if len(rest) != len(inboundTags) {
				rule["inboundTag"] = rest
			}
		case isSet(rule["localPort"]) && onlyHas(rule, "localPort") && asString(rule["localPort"]) == strconv.Itoa(port):
			continue
		case len(inboundTags) > 0 && isSet(rule["localPort"]) && onlyHas(rule, "inboundTag", "localPort"):
			if asString(rule["localPort"]) == strconv.Itoa(port) || slices.ContainsFunc(inboundTags, func(tag string) bool { return slices.Contains(tags, tag) }) {
				continue
			}
		}
		kept = append(kept, rule)
	}
	t.setRules(kept)
}

func (t *Template) RouteInbound(tags []string, port int, outboundTag string) {
	t.UnrouteInbound(tags, port)
	rules := t.Rules()
	position := len(rules)
	for i, rule := range rules {
		if asString(rule["outboundTag"]) != "api" && ruleCatches(rule, tags, port) {
			position = i
			break
		}
	}
	added := []map[string]any{
		{"type": "field", "inboundTag": tags, "outboundTag": outboundTag},
		{"type": "field", "localPort": strconv.Itoa(port), "outboundTag": outboundTag},
	}
	t.setRules(slices.Insert(rules, position, added...))
}

func (t *Template) RemoveOutbound(tag string) {
	list, _ := t.root["outbounds"].([]any)
	t.root["outbounds"] = slices.DeleteFunc(list, func(item any) bool {
		outbound, ok := item.(map[string]any)
		return ok && asString(outbound["tag"]) == tag
	})
	t.setRules(slices.DeleteFunc(t.Rules(), func(rule map[string]any) bool {
		return asString(rule["outboundTag"]) == tag
	}))
}

func (t *Template) RenameOutbound(from, to string) bool {
	outbound := t.Outbound(from)
	if outbound == nil || t.Outbound(to) != nil {
		return false
	}
	outbound["tag"] = to
	for _, rule := range t.Rules() {
		if asString(rule["outboundTag"]) == from {
			rule["outboundTag"] = to
		}
	}
	return true
}

func (t *Template) RenameInboundTags(rename map[string]string) {
	for _, rule := range t.Rules() {
		tags := asStrings(rule["inboundTag"])
		if len(tags) == 0 {
			continue
		}
		next := make([]string, 0, len(tags))
		changed := false
		for _, tag := range tags {
			if replacement, ok := rename[tag]; ok {
				tag = replacement
				changed = true
			}
			if !slices.Contains(next, tag) {
				next = append(next, tag)
			}
		}
		if changed {
			rule["inboundTag"] = next
		}
	}
}
