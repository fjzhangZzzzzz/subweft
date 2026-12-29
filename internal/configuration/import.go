package configuration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/fjzhangZzzzzz/subweft/internal/domain"
	"github.com/fjzhangZzzzzz/subweft/internal/storage"
	"go.yaml.in/yaml/v3"
)

// ImportPreview accepts only the explicitly supported configuration subset.
// Local files, manual proxies and unknown fields are rejected, never discarded.
func ImportPreview(data string) (Config, error) {
	c := Default()
	if len(data) > 4<<20 {
		return c, domain.Invalid("import_too_large", "import")
	}
	var root map[string]any
	decoder := yaml.NewDecoder(strings.NewReader(data))
	if decoder.Decode(&root) != nil || root == nil {
		return c, domain.Invalid("invalid_yaml", "import")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return c, domain.Invalid("multiple_yaml_documents", "import")
	}
	allowed := map[string]bool{}
	for _, k := range []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port", "allow-lan", "bind-address", "ipv6", "mode", "log-level", "unified-delay", "tcp-concurrent", "find-process-mode", "global-client-fingerprint", "dns", "tun", "sniffer", "profile", "routing-mark", "interface-name", "geodata-mode", "geodata-loader", "geo-auto-update", "geo-update-interval", "keep-alive-interval", "keep-alive-idle", "disable-keep-alive", "hosts", "proxy-providers", "proxy-groups", "rule-providers", "rules"} {
		allowed[k] = true
	}
	for k, v := range root {
		if v == nil {
			return c, domain.Invalid("invalid_import_type", k)
		}
		if !allowed[k] {
			return c, domain.Invalid("unsupported_import_field", k)
		}
		if k != "proxy-providers" && k != "proxy-groups" && k != "rule-providers" && k != "rules" {
			c.Base[k] = v
		}
	}
	if e := typedFields(root, map[string]string{
		"mixed-port": "int", "port": "int", "socks-port": "int", "redir-port": "int", "tproxy-port": "int",
		"allow-lan": "bool", "ipv6": "bool", "unified-delay": "bool", "tcp-concurrent": "bool", "geodata-mode": "bool", "geo-auto-update": "bool", "disable-keep-alive": "bool",
		"bind-address": "string", "mode": "string", "log-level": "string", "find-process-mode": "string", "global-client-fingerprint": "string", "geodata-loader": "string", "interface-name": "string",
		"routing-mark": "int", "geo-update-interval": "int", "keep-alive-interval": "int", "keep-alive-idle": "int",
		"dns": "map", "tun": "map", "sniffer": "map", "profile": "map", "hosts": "map",
	}); e != nil {
		return c, e
	}
	if dns, ok := root["dns"].(map[string]any); ok {
		if e := typedFields(dns, map[string]string{"enable": "bool", "enhanced-mode": "string", "nameserver": "list"}); e != nil {
			return c, e
		}
	}
	if mode, ok := c.Base["mode"].(string); !ok || mode != "rule" {
		return c, domain.Invalid("rule_mode_required", "mode")
	}
	// No deployment-owned download URLs or file paths may be hidden in the base.
	raw, _ := json.Marshal(c.Base)
	for _, key := range []string{`"geox-url"`, `"external-ui"`, `"external-controller"`, `"certificate"`, `"private-key"`, `"path"`} {
		if strings.Contains(string(raw), key) {
			return c, domain.Invalid("unsupported_import_field", "base")
		}
	}
	providers, ok := root["proxy-providers"].(map[string]any)
	if root["proxy-providers"] != nil && !ok {
		return c, domain.Invalid("invalid_import", "proxy-providers")
	}
	if len(providers) > maxSubscriptions {
		return c, domain.Invalid("configuration_limit", "config")
	}
	for name, raw := range providers {
		p, ok := raw.(map[string]any)
		if !ok {
			return c, domain.Invalid("invalid_import", "proxy-providers")
		}
		if e := keys(p, "type", "url", "interval", "path", "proxy", "health-check", "override"); e != nil {
			return c, e
		}
		if e := typedFields(p, map[string]string{"type": "string", "url": "string", "path": "string", "proxy": "string", "interval": "int"}); e != nil {
			return c, e
		}
		if p["type"] != "http" {
			return c, domain.Invalid("http_provider_required", "proxy-providers")
		}
		s := Subscription{ID: domain.NewID(), Name: name, Tags: []string{}, Enabled: true, Interval: 3600}
		s.URL, _ = p["url"].(string)
		if x, ok := p["interval"]; ok {
			n, ok := x.(int)
			if !ok {
				return c, domain.Invalid("invalid_import", "interval")
			}
			s.Interval = n
		}
		if x, ok := p["proxy"].(string); ok {
			s.Proxy = x
		}
		if o, exists := p["override"]; exists {
			v, ok := o.(map[string]any)
			if !ok {
				return c, domain.Invalid("invalid_import", "override")
			}
			if e := keys(v, "additional-prefix"); e != nil {
				return c, e
			}
			if e := typedFields(v, map[string]string{"additional-prefix": "string"}); e != nil {
				return c, e
			}
			s.Prefix, _ = v["additional-prefix"].(string)
		}
		if h, exists := p["health-check"]; exists {
			v, ok := h.(map[string]any)
			if !ok {
				return c, domain.Invalid("invalid_import", "health-check")
			}
			if e := keys(v, "enable", "url", "interval"); e != nil {
				return c, e
			}
			if e := typedFields(v, map[string]string{"enable": "bool", "url": "string", "interval": "int"}); e != nil {
				return c, e
			}
			s.HealthCheck, _ = v["enable"].(bool)
			if v["url"] != nil && v["url"] != "https://www.gstatic.com/generate_204" {
				return c, domain.Invalid("unsupported_health_check_url", "health-check.url")
			}
			if v["interval"] != nil && v["interval"] != 300 {
				return c, domain.Invalid("unsupported_health_check_interval", "health-check.interval")
			}
		}
		c.Subscriptions = append(c.Subscriptions, s)
	}
	groups, ok := root["proxy-groups"].([]any)
	if root["proxy-groups"] != nil && !ok {
		return c, domain.Invalid("invalid_import", "proxy-groups")
	}
	targets, err := importGroups(&c, groups, providers)
	if err != nil {
		return c, err
	}
	for i := range c.Subscriptions {
		p := c.Subscriptions[i].Proxy
		if p == "" {
			continue
		}
		if targets[p] == "" {
			return c, domain.Invalid("unknown_proxy", "proxy")
		}
		c.Subscriptions[i].Proxy = targets[p]
	}
	setIDs := map[string]string{}
	sets, ok := root["rule-providers"].(map[string]any)
	if root["rule-providers"] != nil && !ok {
		return c, domain.Invalid("invalid_import", "rule-providers")
	}
	for name, raw := range sets {
		p, ok := raw.(map[string]any)
		if !ok {
			return c, domain.Invalid("invalid_import", "rule-providers")
		}
		if e := keys(p, "type", "behavior", "format", "url", "path", "interval", "payload"); e != nil {
			return c, e
		}
		if e := typedFields(p, map[string]string{"type": "string", "behavior": "string", "format": "string", "url": "string", "path": "string", "interval": "int"}); e != nil {
			return c, e
		}
		behavior, _ := p["behavior"].(string)
		if behavior != "domain" && behavior != "ipcidr" {
			return c, domain.Invalid("unsupported_behavior", "behavior")
		}
		if p["format"] != nil && p["format"] != "yaml" {
			return c, domain.Invalid("yaml_required", "format")
		}
		item := RuleSet{ID: domain.NewID(), Name: name, Entries: []Entry{}}
		switch p["type"] {
		case "http":
			item.Kind = "http"
			item.URL, _ = p["url"].(string)
			item.Behavior = behavior
			item.Interval = 86400
			if n, ok := p["interval"].(int); ok {
				item.Interval = n
			}
			if p["payload"] != nil {
				return c, domain.Invalid("unsupported_payload", "payload")
			}
		case "inline":
			item.Kind = "local"
			if p["url"] != nil || p["path"] != nil || p["interval"] != nil {
				return c, domain.Invalid("unexpected_remote_fields", "rule-providers")
			}
			entries, ok := p["payload"].([]any)
			if !ok {
				return c, domain.Invalid("invalid_payload", "payload")
			}
			for _, v := range entries {
				text, ok := v.(string)
				if !ok {
					return c, domain.Invalid("invalid_payload", "payload")
				}
				kind := "domain"
				if behavior == "ipcidr" {
					kind = "ip"
				} else if strings.HasPrefix(text, "+.") {
					kind = "suffix"
					text = strings.TrimPrefix(text, "+.")
				}
				item.Entries = append(item.Entries, Entry{ID: domain.NewID(), Type: kind, Value: text})
			}
		default:
			return c, domain.Invalid("unsupported_rule_provider", "rule-providers")
		}
		setIDs[name] = item.ID
		c.RuleSets = append(c.RuleSets, item)
	}
	rules, ok := root["rules"].([]any)
	if !ok {
		return c, domain.Invalid("rules_required", "rules")
	}
	fallback := false
	for i, v := range rules {
		text, ok := v.(string)
		if !ok {
			return c, domain.Invalid("invalid_rule", "rules")
		}
		p := strings.Split(text, ",")
		if len(p) == 2 && p[0] == "MATCH" {
			if i != len(rules)-1 || targets[p[1]] == "" {
				return c, domain.Invalid("invalid_fallback", "rules")
			}
			c.Fallback = targets[p[1]]
			fallback = true
			continue
		}
		if len(p) < 3 || len(p) > 4 || targets[p[2]] == "" || len(p) == 4 && p[3] != "no-resolve" {
			return c, domain.Invalid("invalid_rule", "rules")
		}
		r := Rule{ID: domain.NewID(), Type: p[0], Value: p[1], Target: targets[p[2]], NoResolve: len(p) == 4}
		if r.Type == "RULE-SET" {
			if setIDs[r.Value] == "" {
				return c, domain.Invalid("unknown_ruleset", "rules")
			}
			r.Value = setIDs[r.Value]
		}
		c.Rules = append(c.Rules, r)
	}
	if !fallback {
		return c, domain.Invalid("fallback_required", "rules")
	}
	if err := ValidateFields(c); err != nil {
		return c, err
	}
	return c, validateGroupCycle(c, nil)
}

func importGroups(c *Config, groups []any, providers map[string]any) (map[string]string, error) {
	if len(groups) > maxGroups {
		return nil, domain.Invalid("configuration_limit", "config")
	}
	targets := map[string]string{"DIRECT": "DIRECT", "REJECT": "REJECT"}
	uses := make([][]string, len(groups))
	for i, raw := range groups {
		g, ok := raw.(map[string]any)
		if !ok {
			return nil, domain.Invalid("invalid_import", "proxy-groups")
		}
		if e := keys(g, "name", "type", "use", "proxies", "url", "interval", "tolerance", "filter", "exclude-filter", "empty-fallback"); e != nil {
			return nil, e
		}
		if e := typedFields(g, map[string]string{
			"name": "string", "type": "string", "url": "string", "interval": "int", "tolerance": "int",
			"use": "list", "proxies": "list", "filter": "string", "exclude-filter": "string", "empty-fallback": "string",
		}); e != nil {
			return nil, e
		}
		item := Group{ID: domain.NewID(), Tags: []string{}, Members: []string{}, URL: "https://www.gstatic.com/generate_204", Interval: 300, Tolerance: 50}
		item.Name, _ = g["name"].(string)
		item.Type, _ = g["type"].(string)
		if v, ok := g["filter"].(string); ok {
			item.Filter = GroupFilter(v)
		}
		if v, ok := g["exclude-filter"].(string); ok {
			item.ExcludeFilter = GroupFilter(v)
		}
		if targets[item.Name] != "" {
			return nil, domain.Invalid("invalid_or_duplicate_name", "groups.name")
		}
		if fallback, exists := g["empty-fallback"]; exists && (!item.filtered() || fallback != "REJECT") {
			return nil, domain.Invalid("unsupported_empty_fallback", "proxy-groups.empty-fallback")
		}
		use, _ := g["use"].([]any)
		seen := map[string]bool{}
		for _, v := range use {
			n, ok := v.(string)
			if !ok {
				return nil, domain.Invalid("invalid_import_type", "proxy-groups.use")
			}
			if _, exists := providers[n]; !exists {
				return nil, domain.Invalid("unknown_provider", "proxy-groups.use")
			}
			if seen[n] {
				return nil, domain.Invalid("duplicate_provider", "proxy-groups.use")
			}
			seen[n] = true
			uses[i] = append(uses[i], n)
		}
		proxies, _ := g["proxies"].([]any)
		if item.filtered() && len(use) == 0 {
			return nil, domain.Invalid("filter_requires_subscription_only", "proxy-groups")
		}
		if len(proxies) > maxMembers {
			return nil, domain.Invalid("invalid_members", "proxy-groups.proxies")
		}
		for _, v := range proxies {
			n, ok := v.(string)
			if !ok {
				return nil, domain.Invalid("invalid_import_type", "proxy-groups.proxies")
			}
			item.Members = append(item.Members, n)
		}
		if v, ok := g["url"].(string); ok {
			item.URL = v
		}
		if interval, ok := g["interval"].(int); ok {
			item.Interval = interval
		}
		if tolerance, ok := g["tolerance"].(int); ok {
			item.Tolerance = tolerance
		}
		targets[item.Name] = item.ID
		c.Groups = append(c.Groups, item)
	}
	// Resolve forward references only after all group names have been registered.
	for _, g := range c.Groups {
		for j, name := range g.Members {
			if targets[name] == "" {
				return nil, domain.Invalid("unknown_proxy", "proxy-groups.proxies")
			}
			g.Members[j] = targets[name]
		}
	}
	return targets, importGroupSources(c, uses)
}

// Every rendered use list follows the same subscription order. Preserve each
// adjacent pair from the import, breaking ties deterministically by name.
func importGroupSources(c *Config, uses [][]string) error {
	next := map[string][]string{}
	incoming := map[string]int{}
	partial := false
	for _, names := range uses {
		if len(names) > 0 && len(names) < len(c.Subscriptions) {
			partial = true
		}
		for i := 1; i < len(names); i++ {
			next[names[i-1]] = append(next[names[i-1]], names[i])
			incoming[names[i]]++
		}
	}

	sort.Slice(c.Subscriptions, func(i, j int) bool { return c.Subscriptions[i].Name < c.Subscriptions[j].Name })
	ordered := make([]Subscription, 0, len(c.Subscriptions))
	tags := map[string]string{}
	for len(ordered) < len(c.Subscriptions) {
		var selected *Subscription
		for i := range c.Subscriptions {
			if incoming[c.Subscriptions[i].Name] == 0 {
				selected = &c.Subscriptions[i]
				break
			}
		}
		if selected == nil {
			return domain.Invalid("conflicting_provider_order", "proxy-groups.use")
		}
		incoming[selected.Name] = -1 // Already emitted.
		for _, name := range next[selected.Name] {
			incoming[name]--
		}
		if partial {
			tag := fmt.Sprintf("导入来源 %d", len(ordered)+1)
			selected.Tags = []string{tag}
			tags[selected.Name] = tag
			c.TagNames = append(c.TagNames, tag)
		}
		ordered = append(ordered, *selected)
	}
	c.Subscriptions = ordered
	for i, names := range uses {
		if partial {
			for _, name := range names {
				c.Groups[i].Tags = append(c.Groups[i].Tags, tags[name])
			}
		} else if len(names) > 0 {
			c.Groups[i].Tags = []string{SystemUnclassifiedTag}
		}
	}
	return nil
}

func keys(m map[string]any, allowed ...string) error {
	for k := range m {
		found := false
		for _, v := range allowed {
			if k == v {
				found = true
			}
		}
		if !found {
			return domain.Invalid("unsupported_import_field", k)
		}
	}
	return nil
}
func (s *Service) Import(ctx context.Context, revision int, content string) (Draft, error) {
	c, e := ImportPreview(content)
	if e != nil {
		return Draft{}, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, e := s.document(ctx)
	if e != nil {
		return Draft{}, e
	}
	if d.Draft.Revision != revision {
		return Draft{}, domain.ErrConflict
	}
	if d.Active != 0 || len(d.Draft.Config.TagNames) > 0 || len(d.Draft.Config.Subscriptions)+len(d.Draft.Config.Groups)+len(d.Draft.Config.RuleSets)+len(d.Draft.Config.Rules) > 0 {
		return Draft{}, domain.Invalid("initial_import_only", "import")
	}
	d.Draft = Draft{Revision: revision + 1, Config: c}
	e = storage.Save(ctx, s.Store, "configuration", &d.Meta, &d, "")
	if e == nil {
		s.checked = nil
	}
	return d.Draft, e
}
func ImportSummary(c Config) string {
	summary := fmt.Sprintf("%d 个订阅、%d 个策略组、%d 个规则集、%d 条分流规则。基础配置随草稿保存，导入不会发布。", len(c.Subscriptions), len(c.Groups), len(c.RuleSets), len(c.Rules))
	if len(c.TagNames) > 0 {
		summary += "为保留各组的订阅范围，已为每个订阅生成可编辑的来源标签。"
	}
	for _, g := range c.Groups {
		if g.filtered() {
			summary += "启用节点过滤的组将统一使用 empty-fallback: REJECT，筛选后没有候选时拒绝访问。"
			break
		}
	}
	return summary
}

// Optional fields must retain their declared types; null is not an omitted field.
func typedFields(m map[string]any, fields map[string]string) error {
	for k, kind := range fields {
		v, exists := m[k]
		if !exists {
			continue
		}
		valid := false
		switch kind {
		case "string":
			_, valid = v.(string)
		case "int":
			_, valid = v.(int)
		case "bool":
			_, valid = v.(bool)
		case "map":
			_, valid = v.(map[string]any)
		case "list":
			_, valid = v.([]any)
		}
		if !valid {
			return domain.Invalid("invalid_import_type", k)
		}
	}
	return nil
}
