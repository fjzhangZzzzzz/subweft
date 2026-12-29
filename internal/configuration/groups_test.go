package configuration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fjzhangZzzzzz/subweft/internal/storage"
	"go.yaml.in/yaml/v3"
)

func TestV3GroupUpgradeEditPublishAndRestore(t *testing.T) {
	ctx := context.Background()
	s, _, _ := setup(t, &checker{})
	d, _, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := fixture()
	old.Groups[0].Members = nil
	old.Groups[0].Builtins = []string{"REJECT", "DIRECT"}
	old.Groups = append(old.Groups, Group{ID: "old", Name: "旧组", Type: "select", Tags: []string{"高质量"}})
	d.SchemaVersion = 3
	d.Draft.Config = Clone(old)
	d.Releases = []StoredRelease{{Release: Release{Number: 1, Config: old}, Content: "prior artifact"}}
	d.Active = 1
	if err = storage.Save(ctx, s.Store, "configuration", &d.Meta, &d, ""); err != nil {
		t.Fatal(err)
	}
	if err = s.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	doc, _, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	draft := doc.Draft
	if !slices.Equal(draft.Config.Groups[0].Members, []string{"REJECT", "DIRECT"}) || draft.Config.Groups[1].Members == nil {
		t.Fatal("legacy member order or empty member list lost")
	}
	device, err := s.SaveDevice(ctx, Device{Name: "sample"}, "save")
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.DeviceToken(ctx, device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := s.Download(ctx, token); err != nil || string(data) != "prior artifact" {
		t.Fatal("active content changed on upgrade", err)
	}
	result, err := s.Check(ctx, draft.Revision)
	if err != nil || !result.Publishable || strings.Contains(result.YAML, "fallback:") || !strings.Contains(result.YAML, "proxies:") {
		t.Fatal("legacy rendering changed", err)
	}
	if _, err = s.Publish(ctx, draft.Revision, ""); err == nil || err.Error() != "no_changes" {
		t.Fatal("migration alone should not cause a change", err)
	}
	draft.Config.Groups[0].Name = "新版"
	draft, err = s.Save(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Check(ctx, draft.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Publish(ctx, draft.Revision, ""); err != nil {
		t.Fatal(err)
	}
	restored, err := s.Restore(ctx, draft.Revision, 1)
	if err != nil || !slices.Equal(restored.Config.Groups[0].Members, old.Groups[0].Builtins) {
		t.Fatal("restored members lost", err)
	}
	stored, err := storage.Load[Document](ctx, s.Store, "configuration", "single")
	if err != nil || stored.Releases[1].Content != "prior artifact" || stored.Releases[1].Config.Groups[0].Members != nil {
		t.Fatal("old snapshot changed", err)
	}
}

func TestGroupCycleIncludesFetchProxy(t *testing.T) {
	c := fixture()
	c.Groups = append(c.Groups, Group{ID: "other", Name: "入口", Type: "select", Members: []string{"g1"}})
	c.Subscriptions[0].Proxy = "other"
	problems := Problems(c)
	if len(problems) == 0 || !strings.Contains(problems[0].Message, "入口") || !strings.Contains(problems[0].Message, c.Subscriptions[0].Name) || !strings.Contains(problems[0].Message, "→") {
		t.Fatal("missing dependency path")
	}
	s, _, _ := setup(t, &checker{})
	if _, err := s.Save(context.Background(), Draft{Revision: 1, Config: c}); err == nil || err.Error() != "group_cycle" {
		t.Fatal("circular draft accepted", err)
	}
	c.Subscriptions[0].Enabled = false
	c.Groups[0].Members = []string{"REJECT"}
	if _, err := Render(c, false); err != nil {
		t.Fatal("disabled source introduced a cycle", err)
	}
}

func TestOrderedGroupsAndScopedFilters(t *testing.T) {
	c := Default()
	c.Subscriptions = []Subscription{
		{ID: "s1", Name: "One", URL: "https://one.example.com", Enabled: true, Interval: 3600},
		{ID: "s2", Name: "Two", URL: "https://two.example.com", Enabled: true, Interval: 3600},
	}
	tags := []string{SystemUnclassifiedTag}
	c.Groups = []Group{
		{ID: "top", Name: "Parent", Type: "select", Members: []string{"auto", "manual"}},
		{ID: "manual", Name: "Manual", Type: "select", Members: []string{"REJECT"}, Tags: tags},
		{ID: "auto", Name: "Probe", Type: "url-test", Tags: tags, Filter: "(?i)^(?!retired)node", ExcludeFilter: "paused`old", URL: "https://probe.example.com", Interval: 600, Tolerance: 100},
		{ID: "plain", Name: "Plain", Type: "select", Tags: tags},
		{ID: "mixed", Name: "Mixed", Type: "select", Members: []string{"plain", "DIRECT", "manual"}, Tags: tags},
	}
	c.Fallback = "top"
	c.Groups[2].Name = "Renamed"
	check := func(order []any) {
		t.Helper()
		data, err := Render(c, false)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Groups []map[string]any `yaml:"proxy-groups"`
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		g := doc.Groups
		if g[0]["use"] != nil || !slices.Equal(g[0]["proxies"].([]any), order) {
			t.Fatal("parent order or references changed")
		}
		if !slices.Equal(g[1]["proxies"].([]any), []any{"REJECT"}) || !slices.Equal(g[4]["proxies"].([]any), []any{"Plain", "DIRECT", "Manual"}) {
			t.Fatal("explicit member order lost")
		}
		for i, group := range g {
			if i != 0 && !slices.Equal(group["use"].([]any), []any{"One", "Two"}) {
				t.Fatal("shared source changed", i)
			}
			if i != 2 && (group["filter"] != nil || group["exclude-filter"] != nil || group["empty-fallback"] != nil) {
				t.Fatal("filter leaked", i)
			}
		}
		if g[2]["filter"] != "(?i)^(?!retired)node" || g[2]["exclude-filter"] != "paused`old" || g[2]["empty-fallback"] != "REJECT" || g[2]["interval"] != 600 || g[2]["tolerance"] != 100 {
			t.Fatal("filtered group settings missing")
		}
	}
	check([]any{"Renamed", "Manual"})
	slices.Reverse(c.Groups[0].Members)
	check([]any{"Manual", "Renamed"})
}

func TestDraftChecksGroupFilterSyntaxAndScope(t *testing.T) {
	c := fixture()
	s, _, _ := setup(t, &checker{})
	ctx := context.Background()
	draft := Draft{Revision: 1, Config: c}
	g := &c.Groups[0]
	for _, tc := range []struct{ include, exclude, want string }{
		{"(", "", "invalid_group_filter"},
		{"", "ok`[", "invalid_group_exclude_filter"},
		{"x`", "", "invalid_group_filter"},
		{"  ", "", "invalid_group_filter"},
		{"", strings.Repeat("字", 513), "invalid_group_exclude_filter"},
		{"x\ny", "", "invalid_group_filter"},
	} {
		g.Filter, g.ExcludeFilter = GroupFilter(tc.include), GroupFilter(tc.exclude)
		if _, err := s.Save(ctx, draft); err == nil || err.Error() != tc.want {
			t.Fatalf("expected %s, got %v", tc.want, err)
		}
	}
	g.Filter, g.ExcludeFilter = "", "(?i)skip"
	g.Members = []string{"DIRECT"}
	if _, err := s.Save(ctx, draft); err == nil || err.Error() != "filter_requires_subscription_only" {
		t.Fatal("allowed filter over explicit members", err)
	}
	g.Members = nil
	if _, err := s.Save(ctx, draft); err == nil || err.Error() != "group_schema_required" {
		t.Fatal("legacy editor can drop members", err)
	}
	g.Members = []string{}
	saved, err := s.Save(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := s.Check(ctx, saved.Revision)
	if err != nil || !checked.Publishable || !strings.Contains(checked.YAML, "empty-fallback: REJECT") {
		t.Fatal("missing exclusion-only guard", err)
	}
	saved.Config.Subscriptions[0].Enabled = false
	saved, err = s.Save(ctx, saved)
	if err != nil {
		t.Fatal(err)
	}
	checked, err = s.Check(ctx, saved.Revision)
	if err != nil || checked.Publishable || len(checked.Problems) == 0 {
		t.Fatal("generated fallback concealed a static empty group", err)
	}
}

func TestRepairLegacyDraftOneFetchCycleAtATime(t *testing.T) {
	ctx := context.Background()
	s, _, _ := setup(t, &checker{})
	doc, _, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	doc.SchemaVersion = 3
	old := Default()
	old.TagNames = []string{"One", "Two"}
	for _, name := range old.TagNames {
		old.Subscriptions = append(old.Subscriptions, Subscription{ID: "s" + name, Name: "Source" + name, Enabled: true, URL: "https://example.org/sub", Interval: 3600, Proxy: "g" + name, Tags: []string{name}})
		old.Groups = append(old.Groups, Group{ID: "g" + name, Name: name, Type: "select", Tags: []string{name}})
	}
	doc.Draft.Config = old
	if err = storage.Save(ctx, s.Store, "configuration", &doc.Meta, &doc, ""); err != nil {
		t.Fatal(err)
	}
	upgraded, _, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	draft := upgraded.Draft
	draft.Config.Subscriptions[0].Proxy = "DIRECT"
	draft, err = s.Save(ctx, draft)
	if err != nil {
		t.Fatal("could not remove the first cycle", err)
	}
	checked, err := s.Check(ctx, draft.Revision)
	if err != nil || checked.Publishable || len(checked.Problems) == 0 || checked.Problems[0].Field != "groups.gTwo" {
		t.Fatal("remaining loop must block publishing and point to the affected group", err)
	}
	draft.Config.Groups[0].Members = []string{"gOne"}
	if _, err = s.Save(ctx, draft); err == nil {
		t.Fatal("accepted a new cycle in an invalid draft")
	}
	draft.Config.Groups[0].Members = []string{}
	draft.Config.Subscriptions[1].Proxy = ""
	draft, err = s.Save(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	checked, err = s.Check(ctx, draft.Revision)
	if err != nil || !checked.Publishable {
		t.Fatal("repaired draft failed validation", err)
	}
}

func TestInvalidReferencesBlockRenderingAndPreserveGroupSemantics(t *testing.T) {
	c := Default()
	c.Subscriptions = []Subscription{{ID: "s", Name: "Source", URL: "https://one.example.org", Enabled: true, Interval: 3600}}
	c.Groups = []Group{{ID: "g", Name: "Source", Type: "select", Tags: []string{SystemUnclassifiedTag}, Filter: "^sample"}}
	c.Fallback = "g"
	data, err := Render(c, false)
	if err != nil || !strings.Contains(string(data), "empty-fallback: REJECT") || strings.Contains(string(data), "exclude-filter:") {
		t.Fatal("inclusion-only provider group rejected or changed", err)
	}
	c.Groups[0].Filter = ""
	c.Groups[0].Members = []string{"DIRECT"}
	if _, err = Render(c, false); err == nil {
		t.Fatal("explicit group would create a duplicate native provider name")
	}
	c.Groups[0].Name = "Entry"
	for _, members := range [][]string{{"missing"}, {"s"}, {"g"}, {"DIRECT", "DIRECT"}} {
		c.Groups[0].Members = members
		if _, err = Render(c, false); err == nil {
			t.Fatal("invalid group reference was accepted")
		}
	}
	c.Groups[0].Members = []string{"child"}
	c.Groups = append(c.Groups, Group{ID: "child", Name: "Child", Type: "select", Members: []string{}})
	if _, err = Render(c, false); err == nil {
		t.Fatal("empty child concealed by nonempty parent")
	}
}
