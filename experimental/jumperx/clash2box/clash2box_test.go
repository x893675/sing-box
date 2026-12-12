package clash2box

import (
	"encoding/json"
	"testing"
)

const sampleClash = `
proxies:
  - name: vmess-1
    type: vmess
    server: 1.2.3.4
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    tls: true
    servername: example.com
    network: ws
    ws-opts:
      path: /ray
      headers:
        Host: example.com
  - name: trojan-1
    type: trojan
    server: 5.6.7.8
    port: 443
    password: secret
    sni: example.com
    skip-cert-verify: true
  - name: hy2-1
    type: hysteria2
    server: 9.9.9.9
    port: 443
    password: pw
    sni: example.com
  - name: naive-1
    type: naive
    server: 1.1.1.1
    port: 443
    username: u
    password: p
  - name: vmess-1
    type: vmess
    server: 2.2.2.2
    port: 8443
    uuid: 11111111-2222-3333-4444-555555555555
proxy-groups:
  - name: PROXY
    type: select
    proxies: [vmess-1, naive-1, PROXY-SUB, ONLY-NAIVE, DIRECT, REJECT]
  - name: PROXY-SUB
    type: url-test
    proxies: [vmess-1, trojan-1, hy2-1]
  - name: ONLY-NAIVE
    type: select
    proxies: [naive-1]
`

func TestConvertKeepsUsableNodesAndReportsTheRest(t *testing.T) {
	result, err := Convert([]byte(sampleClash))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	tags := tagsOf(t, result.Nodes)
	if len(tags) != 3 {
		t.Fatalf("expected 3 converted nodes, got %v", tags)
	}
	for _, want := range []string{"vmess-1", "trojan-1", "hy2-1"} {
		if !tags[want] {
			t.Fatalf("missing node %s in %v", want, tags)
		}
	}

	// 不支持的协议必须出现在 skipped 里，而且带上名字和类型：
	// 导入完只少了几个节点时，用户得知道少的是哪几个。
	reasons := skippedOf(result)
	if reasons["naive-1"] != reasonUnsupported {
		t.Fatalf("naive-1 should be reported as unsupported, got %v", reasons)
	}
	if reasons["vmess-1"] != reasonDuplicate {
		t.Fatalf("a repeated node name should be reported as duplicate, got %v", reasons)
	}

	groups := groupsOf(result)
	proxy, ok := groups["PROXY"]
	if !ok {
		t.Fatal("PROXY group is missing")
	}
	// naive-1 没转出来，ONLY-NAIVE 全悬空被丢掉，两者都不能留在成员里。
	want := []string{"vmess-1", "PROXY-SUB", "direct", "block"}
	if len(proxy.Members) != len(want) {
		t.Fatalf("PROXY members = %v, want %v", proxy.Members, want)
	}
	for index, member := range want {
		if proxy.Members[index] != member {
			t.Fatalf("PROXY members = %v, want %v", proxy.Members, want)
		}
	}
	if proxy.Type != "selector" {
		t.Fatalf("select should map to selector, got %s", proxy.Type)
	}

	sub, ok := groups["PROXY-SUB"]
	if !ok {
		t.Fatal("PROXY-SUB is missing")
	}
	if sub.Type != "urltest" {
		t.Fatalf("url-test should map to urltest, got %s", sub.Type)
	}

	if _, exists := groups["ONLY-NAIVE"]; exists {
		t.Fatal("a group whose members all failed to convert must be dropped")
	}
	if reasons["ONLY-NAIVE"] != reasonEmptyGroup {
		t.Fatalf("dropping ONLY-NAIVE should be reported, got %v", reasons)
	}
}

func TestConvertRejectsConfigWithoutProxies(t *testing.T) {
	if _, err := Convert([]byte("proxy-groups: []\n")); err == nil {
		t.Fatal("a config without proxies is not an importable config")
	}
}

func TestResultJSONShape(t *testing.T) {
	result, err := Convert([]byte(sampleClash))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	text, err := result.JSON()
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	var decoded struct {
		Nodes   []map[string]any `json:"nodes"`
		Groups  []Group          `json:"groups"`
		Skipped []Skipped        `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded.Nodes) != 3 || len(decoded.Groups) != 2 || len(decoded.Skipped) != 3 {
		t.Fatalf("unexpected shape: %d nodes, %d groups, %d skipped",
			len(decoded.Nodes), len(decoded.Groups), len(decoded.Skipped))
	}
	// 节点字段必须原样保留，app 不解构它们。
	first := decoded.Nodes[0]
	if first["type"] != "vmess" {
		t.Fatalf("node type lost in encoding: %v", first)
	}
}

func tagsOf(t *testing.T, nodes []json.RawMessage) map[string]bool {
	t.Helper()
	tags := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		var decoded struct {
			Tag string `json:"tag"`
		}
		if err := json.Unmarshal(node, &decoded); err != nil {
			t.Fatalf("decode node: %v", err)
		}
		tags[decoded.Tag] = true
	}
	return tags
}

func skippedOf(result Result) map[string]string {
	reasons := make(map[string]string, len(result.Skipped))
	for _, skipped := range result.Skipped {
		reasons[skipped.Name] = skipped.Reason
	}
	return reasons
}

func groupsOf(result Result) map[string]Group {
	groups := make(map[string]Group, len(result.Groups))
	for _, group := range result.Groups {
		groups[group.Tag] = group
	}
	return groups
}
