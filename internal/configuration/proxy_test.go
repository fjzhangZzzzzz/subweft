package configuration

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestSubscriptionProxyRoundTrip(t *testing.T) {
	for _, proxy := range []string{"", "DIRECT", "REJECT", "route"} {
		t.Run("proxy="+proxy, func(t *testing.T) {
			c := Config{TagNames: []string{"高质量"}, Fallback: "DIRECT", Subscriptions: []Subscription{{ID: "source", Name: "Source", URL: "https://example.com/sub", Tags: []string{"高质量"}, Enabled: true, Interval: 3600, Proxy: proxy}}, Groups: []Group{{ID: "route", Name: "Route", Type: "select", Members: []string{"DIRECT"}}}}
			data, err := Render(c, false)
			if err != nil {
				t.Fatal(err)
			}
			check := func(data []byte) {
				t.Helper()
				var root map[string]any
				if err := yaml.Unmarshal(data, &root); err != nil {
					t.Fatal(err)
				}
				provider := root["proxy-providers"].(map[string]any)["Source"].(map[string]any)
				value, present := provider["proxy"]
				if proxy == "" {
					if present {
						t.Fatal("unspecified proxy must be omitted")
					}
					return
				}
				expected := proxy
				if proxy == "route" {
					expected = "Route"
				}
				if value != expected {
					t.Fatal("explicit routing changed")
				}
			}
			check(data)
			imported, err := ImportPreview(string(data))
			if err != nil {
				t.Fatal(err)
			}
			if len(imported.Groups[0].Tags) != 0 {
				t.Fatal("a group without use must not acquire any sources")
			}
			data, err = Render(imported, false)
			if err != nil {
				t.Fatal(err)
			}
			check(data)
			c.Subscriptions[0].Proxy = "missing"
			if _, err := Render(c, false); err == nil {
				t.Fatal("unknown explicit proxy accepted")
			}
			c.Groups[0].Members = []string{}
			c.Groups[0].Tags = []string{"高质量"}
			c.Subscriptions[0].Proxy = "route"
			if _, err := Render(c, false); err == nil {
				t.Fatal("explicit circular proxy dependency accepted")
			}
		})
	}
}
