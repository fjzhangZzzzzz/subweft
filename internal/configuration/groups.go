package configuration

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"github.com/fjzhangZzzzzz/subweft/internal/domain"
)

// GroupFilter allows omission but rejects explicit null, which would silently
// turn off a filter when a client replaces the entire draft.
type GroupFilter string

func (f *GroupFilter) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return domain.Invalid("invalid_group_filter", "groups")
	}
	return json.Unmarshal(data, (*string)(f))
}

func (g Group) filtered() bool { return g.Filter != "" || g.ExcludeFilter != "" }

// Mihomo compiles each backtick-delimited part separately with regexp2.
// Never execute the expressions here: node names exist only on the device.
func (f GroupFilter) valid() bool {
	value := string(f)
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 512 || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	for part := range strings.SplitSeq(value, "`") {
		if strings.TrimSpace(part) == "" {
			return false
		}
		if _, err := regexp2.Compile(part, regexp2.None); err != nil {
			return false
		}
	}
	return true
}

type groupGraph struct {
	roots  []string
	edges  map[string][]string
	labels map[string]string
}

// Only dependencies that the configuration actually declares are knowable.
// An omitted download proxy is routed by the client. Never infer it from MATCH.
func dependencies(c Config) groupGraph {
	graph := groupGraph{edges: map[string][]string{}, labels: map[string]string{}}
	for _, g := range c.Groups {
		key := "groups." + g.ID
		graph.roots = append(graph.roots, key)
		graph.labels[key] = "策略组「" + g.Name + "」"
	}
	for _, s := range c.Subscriptions {
		target := "groups." + s.Proxy
		if s.Enabled && graph.labels[target] != "" {
			key := "subscriptions." + s.ID
			graph.labels[key] = "订阅「" + s.Name + "」"
			graph.edges[key] = []string{target}
		}
	}
	for _, g := range c.Groups {
		key := "groups." + g.ID
		for _, id := range g.Members {
			if target := "groups." + id; graph.labels[target] != "" {
				graph.edges[key] = append(graph.edges[key], target)
			}
		}
		for _, s := range c.Subscriptions {
			if source := "subscriptions." + s.ID; graph.labels[source] != "" && tagsMatch(s, g.Tags) {
				graph.edges[key] = append(graph.edges[key], source)
			}
		}
	}
	return graph
}

func (g groupGraph) cycle() *Problem {
	// Remember finished vertices so a shared subgraph is traversed only once.
	done := map[string]bool{}
	active := map[string]int{}
	var path []string
	var visit func(string) *Problem
	visit = func(id string) *Problem {
		if done[id] {
			return nil
		}
		if i, ok := active[id]; ok {
			return &Problem{Field: id, Message: strings.Join(append(path[i:], g.labels[id]), " → ")}
		}
		active[id] = len(path)
		path = append(path, g.labels[id])
		for _, next := range g.edges[id] {
			if cycle := visit(next); cycle != nil {
				return cycle
			}
		}
		path = path[:len(path)-1]
		delete(active, id)
		done[id] = true
		return nil
	}
	for _, id := range g.roots {
		if cycle := visit(id); cycle != nil {
			return cycle
		}
	}
	return nil
}

// V3 allowed multiple independent download loops in an unpublished draft.
// Permit stepwise repair only when the remaining graph is a strict subgraph.
// No edit can introduce a cycle this way, and rendering still requires a DAG.
func (g groupGraph) onlyRemovesEdges(old groupGraph) bool {
	for id, targets := range g.edges {
		for _, to := range targets {
			if !slices.Contains(old.edges[id], to) {
				return false
			}
		}
	}
	for id, targets := range old.edges {
		if len(targets) > len(g.edges[id]) {
			return true
		}
	}
	return false
}

func validateGroupCycle(c Config, previous *Config) error {
	graph := dependencies(c)
	if cycle := graph.cycle(); cycle != nil {
		if previous != nil && graph.onlyRemovesEdges(dependencies(*previous)) {
			return nil
		}
		return &domain.Error{Code: "group_cycle", Field: "groups.members", Detail: cycle.Message}
	}
	return nil
}
