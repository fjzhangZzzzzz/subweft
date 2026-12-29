package validator_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fjzhangZzzzzz/subweft/internal/configuration"
	"github.com/fjzhangZzzzzz/subweft/internal/validator"
	"go.yaml.in/yaml/v3"
)

func TestDeviceCoreNestedGroups(t *testing.T) {
	t.Run(validator.Version, func(t *testing.T) {
		binary := os.Getenv("SUBWEFT_TEST_MIHOMO")
		if binary == "" {
			name := "mihomo"
			if runtime.GOOS == "windows" {
				name += ".exe"
			}
			binary, _ = filepath.Abs(filepath.Join("..", "..", "output", "tools", name))
			if _, err := os.Stat(binary); os.IsNotExist(err) {
				t.Skip("fetch pinned validator")
			}
		}
		sha, _ := validator.ExpectedSHA(runtime.GOOS, runtime.GOARCH)
		native, err := validator.New(binary, sha, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		exerciseNestedGroups(t, binary, native)
	})

	// Optional device compatibility check. This binary is never accepted by
	// the application validator or distributed with the product.
	if binary := os.Getenv("SUBWEFT_COMPAT_MIHOMO"); binary != "" {
		t.Run("v1.19.27", func(t *testing.T) {
			const windowsAMD64 = "77f8dee03001916c2b7c28c3094690bc5f78f0e8c2187f1488073214417dc44d"
			f, err := os.Open(binary)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			sum := sha256.New()
			if _, err := io.Copy(sum, f); err != nil || fmt.Sprintf("%x", sum.Sum(nil)) != windowsAMD64 {
				t.Fatal("expected the compatibility Windows amd64 artifact")
			}
			exerciseNestedGroups(t, binary, nil)
		})
	}
}

// These HTTP nodes answer CONNECT locally without forwarding any bytes.
// Distinct paths distinguish provider health checks from device requests.
type groupNode struct {
	port           int
	fail           atomic.Bool
	probes, visits atomic.Int32
}

func newGroupNode(t *testing.T, target string, delay time.Duration) *groupNode {
	n := &groupNode{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != target || n.fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		conn, stream, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		req, err := http.ReadRequest(stream.Reader)
		if err != nil {
			return
		}
		defer req.Body.Close()
		switch req.URL.Path {
		case "/probe":
			time.Sleep(delay)
			n.probes.Add(1)
		case "/visit":
			// Keep a successful loopback request above the controller's
			// millisecond resolution, even on fast CI machines.
			time.Sleep(15 * time.Millisecond)
			n.visits.Add(1)
		default:
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
	}))
	t.Cleanup(s.Close)
	n.port = s.Listener.Addr().(*net.TCPAddr).Port
	return n
}

func exerciseNestedGroups(t *testing.T, binary string, native *validator.Native) {
	var downloads, direct atomic.Int32
	var unavailable, removeManual, removeCandidates atomic.Bool
	var slow, fast, other *groupNode
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/visit" || r.URL.Path == "/probe" {
			direct.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		downloads.Add(1)
		if unavailable.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "proxies:")
		node := func(name string, n *groupNode) {
			fmt.Fprintf(w, " - {name: %s, type: http, server: 127.0.0.1, port: %d}\n", name, n.port)
		}
		switch r.URL.Path {
		case "/one":
			if !removeCandidates.Load() {
				node("pick-slow", slow)
			}
			node("pick-retired", other)
		case "/two":
			if !removeCandidates.Load() {
				node("pick-fast", fast)
			}
			if !removeManual.Load() {
				node("reserve", other)
			}
			node("pick-disabled", other)
		}
	}))
	t.Cleanup(origin.Close)
	target := origin.Listener.Addr().String()
	slow = newGroupNode(t, target, 300*time.Millisecond)
	fast = newGroupNode(t, target, 15*time.Millisecond)
	other = newGroupNode(t, target, time.Millisecond)
	origin.Start()
	probe := origin.URL + "/probe"
	tags := []string{"sample"}
	rendered, err := configuration.Render(configuration.Config{
		Base:     map[string]any{"mode": "rule", "dns": map[string]any{"enable": false}, "profile": map[string]any{"store-selected": true}},
		Fallback: "entry",
		TagNames: tags,
		Subscriptions: []configuration.Subscription{
			{ID: "s1", Name: "One", Tags: tags, Enabled: true, URL: origin.URL + "/one", Interval: 3600, HealthCheck: true, Prefix: "a-", Proxy: "DIRECT"},
			{ID: "s2", Name: "Two", Tags: tags, Enabled: true, URL: origin.URL + "/two", Interval: 3600, HealthCheck: true, Prefix: "b-", Proxy: "DIRECT"},
		},
		Groups: []configuration.Group{
			{ID: "entry", Name: "Entry", Type: "select", Members: []string{"auto", "manual"}},
			{ID: "auto", Name: "Automatic", Type: "url-test", Tags: tags, Members: []string{}, URL: probe, Interval: 600, Tolerance: 100, Filter: "(?i)^[ab]-pick-(?!disabled)", ExcludeFilter: "retired$"},
			{ID: "manual", Name: "Override", Type: "select", Tags: tags, Members: []string{"REJECT"}},
			{ID: "plain", Name: "Plain", Type: "select", Tags: tags, Members: []string{}},
			{ID: "all", Name: "All", Type: "url-test", Tags: tags, Members: []string{}, URL: probe, Interval: 300, Tolerance: 50},
		},
	}, false)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, append([]string{"-d", dir, "-f", file}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "APPDATA=" + dir, "LOCALAPPDATA=" + dir, "SystemRoot=" + os.Getenv("SystemRoot")}
		return cmd
	}
	if native != nil {
		err = (validator.Definition{Native: native}).Check(ctx, rendered)
	} else if err = os.WriteFile(file, rendered, 0600); err == nil {
		err = command("-t").Run()
	}
	if err != nil || downloads.Load() != 0 || direct.Load() != 0 {
		t.Fatal("definition check failed or contacted a provider", err)
	}

	// Only the disposable device gets a controller and a loopback replacement
	// for the service's provider health-check URL. Preserve every group as rendered.
	var cfg map[string]any
	if err := yaml.Unmarshal(rendered, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, raw := range cfg["proxy-providers"].(map[string]any) {
		raw.(map[string]any)["health-check"].(map[string]any)["url"] = probe
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	secret := rand.Text()
	cfg["external-controller"], cfg["secret"], cfg["log-level"] = addr, secret, "silent"
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := command()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()

	client := &http.Client{Transport: &http.Transport{}, Timeout: 6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	api := func(method, path string, body map[string]string, dst any) int {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal("device request failed", err)
		}
		defer resp.Body.Close()
		if dst != nil && resp.StatusCode == 200 {
			if err = json.NewDecoder(resp.Body).Decode(dst); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode
	}
	wait := func(label string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(18 * time.Second); time.Now().Before(deadline) && ctx.Err() == nil; {
			if ok() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("device did not converge", label)
	}
	group := func(name, selected string, members ...string) {
		t.Helper()
		wait(name, func() bool {
			var g struct {
				Now string
				All []string
			}
			return api("GET", "/proxies/"+name, nil, &g) == 200 && (selected == "" || g.Now == selected) && (members == nil || slices.Equal(g.All, members))
		})
	}
	put := func(path string, body map[string]string) {
		t.Helper()
		if status := api("PUT", path, body, nil); status != 204 {
			t.Fatal("device mutation failed", path, status)
		}
	}
	reload := func() { put("/configs?force=true", map[string]string{"path": file}) }
	visits := func() int32 { return other.visits.Load() + slow.visits.Load() + fast.visits.Load() }
	visit := func(want *groupNode) {
		t.Helper()
		before := visits()
		var count int32
		if want != nil {
			count = want.visits.Load()
		}
		status := api("GET", "/proxies/Entry/delay?timeout=2500&url="+url.QueryEscape(origin.URL+"/visit"), nil, nil)
		if direct.Load() != 0 {
			t.Fatal("device bypassed the selected group")
		}
		if want == nil {
			if status < 500 || before != visits() {
				t.Fatal("unexpected fallback", status)
			}
		} else if status != 200 || want.visits.Load() <= count || visits()-before != want.visits.Load()-count {
			t.Fatal("wrong route", status)
		}
	}

	wait("automatic provider health checks", func() bool { return slow.probes.Load() > 0 && fast.probes.Load() > 0 })
	all := []string{"a-pick-slow", "a-pick-retired", "b-pick-fast", "b-reserve", "b-pick-disabled"}
	group("Entry", "Automatic", "Automatic", "Override")
	group("Automatic", "b-pick-fast", "a-pick-slow", "b-pick-fast")
	group("Override", "REJECT", append([]string{"REJECT"}, all...)...)
	group("Plain", "", all...)
	group("All", "", all...)
	visit(fast)

	// Both eligible nodes fail. Healthy excluded nodes must never take over.
	slow.fail.Store(true)
	fast.fail.Store(true)
	if api("GET", "/group/Automatic/delay?timeout=2500&url="+url.QueryEscape(probe), nil, nil) != 504 {
		t.Fatal("expected every eligible probe to fail")
	}
	group("Entry", "Automatic")
	visit(nil)
	put("/proxies/Entry", map[string]string{"name": "Override"})
	visit(nil)
	put("/proxies/Override", map[string]string{"name": "b-reserve"})
	visit(other)
	reload()
	group("Entry", "Override")
	group("Override", "b-reserve")
	visit(other)

	unavailable.Store(true)
	if api("PUT", "/providers/proxies/Two", nil, nil) < 400 {
		t.Fatal("broken update succeeded")
	}
	group("Override", "b-reserve")
	unavailable.Store(false)
	removeManual.Store(true)
	put("/providers/proxies/Two", nil)
	group("Override", "REJECT")
	visit(nil)
	slow.fail.Store(false)
	fast.fail.Store(false)
	previous := slow.probes.Load()
	reload()
	wait("health checks after reload", func() bool { return slow.probes.Load() > previous })
	group("Entry", "Override")
	group("Override", "REJECT")
	visit(nil)
	put("/proxies/Entry", map[string]string{"name": "Automatic"})
	group("Automatic", "b-pick-fast")
	visit(fast)

	// Keep both feeds valid but remove every eligible node. The core caches
	// the previous fastest node briefly, so observe convergence before probing.
	removeCandidates.Store(true)
	put("/providers/proxies/One", nil)
	put("/providers/proxies/Two", nil)
	group("Automatic", "REJECT", "REJECT")
	group("Entry", "Automatic")
	visit(nil)
	group("Plain", "", "a-pick-retired", "b-pick-disabled")
	group("All", "", "a-pick-retired", "b-pick-disabled")
}
