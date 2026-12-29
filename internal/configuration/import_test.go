package configuration

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestImportPreservesRoutingAndRejectsUnsupportedInputs(t *testing.T) {
	yaml, err := Render(fixture(), false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ImportPreview(string(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Subscriptions) != 1 || len(c.RuleSets) != 2 || len(c.Rules) != 2 || c.Rules[0].NoResolve || !c.Rules[1].NoResolve {
		t.Fatal("mixed providers must preserve domain then IP routing and no-resolve")
	}
	if _, err = Render(c, false); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{
		string(yaml) + "\n---\nrules: [MATCH,REJECT]\n",
		string(yaml) + "\nproxies: []\n",
		strings.Replace(string(yaml), "interval: 3600", "interval: wrong", 1),
		strings.Replace(string(yaml), "enable: false", "enable: wrong", 1),
		strings.Replace(string(yaml), "additional-prefix: \"\"", "additional-prefix: 123", 1),
		strings.Replace(string(yaml), "proxy: DIRECT", "proxy: true", 1),
		strings.Replace(string(yaml), "mixed-port: 7890", "mixed-port: wrong", 1),
	} {
		if _, err := ImportPreview(input); err == nil {
			t.Fatal("unsupported input must be rejected")
		}
	}
}

func TestInitialImportAndRestoreKeepSecretsOnServer(t *testing.T) {
	s, _, _ := setup(t, &checker{})
	ctx := context.Background()
	doc, _, _ := s.Read(ctx)
	yaml, _ := Render(fixture(), false)
	draft, err := s.Import(ctx, doc.Draft.Revision, string(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Import(ctx, draft.Revision, string(yaml)); err == nil {
		t.Fatal("second import accepted")
	}
	if _, err = s.Check(ctx, draft.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Publish(ctx, draft.Revision, "initial"); err != nil {
		t.Fatal(err)
	}
	before := Clone(draft.Config)
	draft.Config.Subscriptions[0].URL = "https://replacement.example.com/subscription"
	draft, err = s.Save(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	oldYAML, _ := RenderDiff(before, draft.Config, "旧值")
	newYAML, _ := RenderDiff(draft.Config, before, "新值")
	if string(oldYAML) == string(newYAML) || strings.Contains(string(newYAML), "replacement.example.com") || strings.Contains(string(oldYAML), "subscription.example.com") {
		t.Fatal("secret diff must distinguish sides without URLs")
	}
	draft, err = s.Restore(ctx, draft.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Config.Subscriptions[0].URL != before.Subscriptions[0].URL {
		t.Fatal("restore did not restore original secret")
	}
}

const importSources = `mode: rule
proxy-providers:
  A: {type: http, url: 'https://a.example.com/source'}
  B: {type: http, url: 'https://b.example.com/source'}
  C: {type: http, url: 'https://c.example.com/source'}
rules:
  - MATCH,Root
proxy-groups:
`

func TestImportGroupReferencesAndSourceOrder(t *testing.T) {
	data := importSources + `  - {name: Root, type: select, proxies: [Auto, Manual, REJECT]}
  - name: Auto
    type: url-test
    use: [C, A]
    filter: '(?i)^candidate-(?!legacy)'
    exclude-filter: 'maintenance'
    url: https://probe.example.com/
    interval: 600
    tolerance: 100
  - {name: Manual, type: select, proxies: [REJECT], use: [A, B]}
  - {name: All, type: select, proxies: [Root, DIRECT], use: [C, A, B]}
`
	c, err := ImportPreview(data)
	if err != nil {
		t.Fatal(err)
	}
	root := c.Groups[0]
	if len(root.Tags) != 0 || !slices.Equal(root.Members, []string{c.Groups[1].ID, c.Groups[2].ID, "REJECT"}) || c.Fallback != root.ID {
		t.Fatal("forward references must use stable IDs and keep their order without adding sources")
	}
	if len(c.TagNames) == 0 || !strings.Contains(ImportSummary(c), "empty-fallback: REJECT") {
		t.Fatal("preview must disclose filtering safeguards and preserve provider subsets with editable tags")
	}
	c.Groups[1].Name = "Renamed"
	type renderedGroup struct {
		Use       []string
		Proxies   []string
		Filter    string
		Exclude   string `yaml:"exclude-filter"`
		Fallback  string `yaml:"empty-fallback"`
		Interval  int
		Tolerance int
	}
	want := []renderedGroup{
		{Proxies: []string{"Renamed", "Manual", "REJECT"}},
		{Use: []string{"C", "A"}, Filter: "(?i)^candidate-(?!legacy)", Exclude: "maintenance", Fallback: "REJECT", Interval: 600, Tolerance: 100},
		{Use: []string{"A", "B"}, Proxies: []string{"REJECT"}},
		{Use: []string{"C", "A", "B"}, Proxies: []string{"Root", "DIRECT"}},
	}
	for pass := range 2 {
		data, err := Render(c, false)
		if err != nil {
			t.Fatal(err)
		}
		var rendered struct {
			Groups []renderedGroup `yaml:"proxy-groups"`
		}
		if err = yaml.Unmarshal(data, &rendered); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(rendered.Groups, want) {
			t.Fatalf("import changed group membership, filters or safeguards on pass %d", pass+1)
		}
		c, err = ImportPreview(string(data))
		if err != nil {
			t.Fatal("the rendered group configuration should be importable", err)
		}
	}
}

func TestImportAllSourcesAndEmptyUse(t *testing.T) {
	c, err := ImportPreview(importSources + `  - {name: Root, type: select, proxies: [Leaf], use: []}
  - {name: Leaf, type: select, use: [B, C, A], exclude-filter: 'old', empty-fallback: REJECT}
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TagNames) > 0 || len(c.Groups[0].Tags) > 0 || !slices.Equal(c.Groups[1].Tags, []string{SystemUnclassifiedTag}) {
		t.Fatal("only groups using all sources should match the unclassified tag")
	}
	if c.Subscriptions[0].Name != "B" || c.Subscriptions[1].Name != "C" || c.Subscriptions[2].Name != "A" {
		t.Fatal("the use order must take precedence over provider name order")
	}
}

func TestImportRejectsUnsupportedGroupSemantics(t *testing.T) {
	for _, fields := range []string{
		"proxies: [Unknown]", "proxies: [Root]", "proxies: [DIRECT, DIRECT]", "proxies: [false]", "proxies: null",
		"use: [A, A]", "use: [Unknown]", "use: [1]", "use: null", "use: A",
		"use: [A], filter: false", "use: [A], filter: null", "use: [A], exclude-filter: [x]", "use: [A], filter: '('",
		"filter: x", "use: [A], proxies: [DIRECT], filter: x", "use: [A], proxies: [REJECT], exclude-filter: x",
		"use: [A], empty-fallback: REJECT", "use: [A], filter: x, empty-fallback: DIRECT",
		"use: [A], filter: x, empty-fallback: null", "use: [A], default-selected: x",
	} {
		if _, err := ImportPreview(importSources + "  - {name: Root, type: select, " + fields + "}\n"); err == nil {
			t.Errorf("accepted unsupported fields %s", fields)
		}
	}
	for _, input := range []string{
		importSources + `  - {name: Root, type: select, use: [B, A]}
  - {name: Other, type: select, use: [A, C]}
  - {name: Last, type: select, use: [C, B]}
`,
		importSources + `  - {name: Root, type: select, proxies: [Leaf]}
  - {name: Leaf, type: select, proxies: [Root]}
`,
		strings.Replace(importSources, "type: http", "type: http, proxy: Root", 1) + `  - {name: Root, type: select, proxies: [Leaf]}
  - {name: Leaf, type: select, use: [A]}
`,
	} {
		if _, err := ImportPreview(input); err == nil {
			t.Error("import accepted a cycle or conflicting provider order")
		}
	}
}

func TestImportDocumentedExample(t *testing.T) {
	data, err := os.ReadFile("../../docs/examples/editor.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := ImportPreview(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Render(c, false); err != nil {
		t.Fatal(err)
	}
}
