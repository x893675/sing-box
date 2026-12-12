// Package clash2box 把 Clash 配置里的节点和策略组转成 sing-box 的出站。
//
// 只做「节点」这一层，不生成完整配置：clash2singbox 自带的模板是 sing-box
// 1.7 时代的写法（geosite/geoip/fakeip、inbound 里的 sniff），在 1.14 上
// 根本过不了校验。规则、DNS、TUN 由 app 自己的模型生成。
//
// 另一个刻意的选择：不认识的节点**跳过而不是报错**。真实订阅里常有 naive、
// SSR、snell 这类本工程编不进去的协议，一个节点不支持就整份配置导不进来，
// 体验上等于「订阅坏了」。
package clash2box

import (
	"encoding/json"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/xmdhs/clash2singbox/convert"
	"github.com/xmdhs/clash2singbox/model"
	"github.com/xmdhs/clash2singbox/model/clash"
	"gopkg.in/yaml.v3"
)

// Result 是导入的直接产物。
type Result struct {
	// Nodes 是节点对应的 sing-box 出站对象，字段原样保留：
	// app 不解构它们，只是把它们塞进 outbounds。
	Nodes []json.RawMessage `json:"nodes"`
	// Endpoints 是 sing-box 1.11 起从出站里拆出去的 endpoint 类型（目前只有 wireguard）。
	Endpoints []json.RawMessage `json:"endpoints,omitempty"`
	// Groups 是 proxy-groups 转成的策略组。
	Groups []Group `json:"groups,omitempty"`
	// Skipped 记录被跳过的节点/策略组，导入后要能告诉用户少了什么。
	Skipped []Skipped `json:"skipped,omitempty"`
}

type Group struct {
	Tag     string   `json:"tag"`
	Type    string   `json:"type"`
	Members []string `json:"members"`
}

type Skipped struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

// 跳过原因。
const (
	reasonUnsupported = "unsupported protocol"
	reasonDuplicate   = "duplicate name"
	reasonEmptyGroup  = "no usable members"
)

// Convert 解析 Clash 配置，返回节点与策略组。解析失败才算错误；
// 个别节点不支持只会出现在 Skipped 里。
func Convert(content []byte) (Result, error) {
	var source clash.Clash
	if err := yaml.Unmarshal(content, &source); err != nil {
		return Result{}, E.Cause(err, "parse clash config")
	}
	if len(source.Proxies) == 0 {
		return Result{}, E.New("clash config has no proxies")
	}

	// Clash2sing 把不支持的协议聚合成一条 error 返回，但仍然给出能转的节点。
	outbounds, endpoints, _ := convert.Clash2sing(source, model.SINGLATEST)

	var result Result
	// 重名会让整份配置起不来（tag 必须唯一），而 Clash 不禁止重名：保留第一个，其余报告。
	seen := make(map[string]bool, len(outbounds))
	for _, outbound := range outbounds {
		if seen[outbound.Tag] {
			continue
		}
		encoded, err := json.Marshal(outbound)
		if err != nil {
			return Result{}, E.Cause(err, "encode ", outbound.Tag)
		}
		result.Nodes = append(result.Nodes, encoded)
		seen[outbound.Tag] = true
	}
	for _, endpoint := range endpoints {
		if endpoint.Tag != "" && seen[endpoint.Tag] {
			continue
		}
		encoded, err := json.Marshal(endpoint)
		if err != nil {
			return Result{}, E.Cause(err, "encode endpoint")
		}
		result.Endpoints = append(result.Endpoints, encoded)
		if endpoint.Tag != "" {
			seen[endpoint.Tag] = true
		}
	}

	// 逐个节点对账：转出来了、重名、还是根本不支持的协议。
	claimed := make(map[string]bool, len(seen))
	for _, proxy := range source.Proxies {
		if !seen[proxy.Name] {
			result.Skipped = append(result.Skipped, Skipped{
				Name:   proxy.Name,
				Type:   proxy.Type,
				Reason: reasonUnsupported,
			})
			continue
		}
		if claimed[proxy.Name] {
			result.Skipped = append(result.Skipped, Skipped{
				Name:   proxy.Name,
				Type:   proxy.Type,
				Reason: reasonDuplicate,
			})
			continue
		}
		claimed[proxy.Name] = true
	}

	// direct / block 不在节点里，但也算合法成员。
	seen["direct"] = true
	seen["block"] = true

	result.Groups, result.Skipped = buildGroups(source.ProxyGroup, seen, result.Skipped)
	result.Groups, result.Skipped = settleGroups(result.Groups, seen, result.Skipped)
	return result, nil
}

// JSON 是给 Swift 的形状：一次序列化，绑定时只传字符串。
func (r Result) JSON() (string, error) {
	encoded, err := json.Marshal(r)
	if err != nil {
		return "", E.Cause(err, "encode clash result")
	}
	return string(encoded), nil
}

// buildGroups 把 proxy-groups 映射成 selector / urltest。
//
// 成员必须指向真实存在的 tag：Clash 里很常见「组引用了某个转不出来的节点」，
// 原样搬过去会让 sing-box 启动时直接报 tag not found，所以悬空成员一律丢掉。
func buildGroups(groups []clash.ProxyGroup, nodes map[string]bool, skipped []Skipped) ([]Group, []Skipped) {
	known := make(map[string]bool, len(groups))
	for _, group := range groups {
		known[group.Name] = true
	}

	var result []Group
	for _, group := range groups {
		kind := ""
		switch group.Type {
		case "select", "load-balance":
			kind = "selector"
		case "url-test", "fallback":
			kind = "urltest"
		case "relay":
			// clash2singbox 已经把它们展开成链式出站，不再有组的概念。
			continue
		default:
			skipped = append(skipped, Skipped{Name: group.Name, Type: group.Type, Reason: reasonUnsupported})
			continue
		}

		var members []string
		seen := make(map[string]bool, len(group.Proxies))
		for _, member := range group.Proxies {
			tag := member
			switch member {
			case "DIRECT":
				tag = "direct"
			case "REJECT":
				tag = "block"
			case "PASS":
				// relay 专用的直通标记，没有对应出站。
				continue
			}
			if !nodes[tag] && !known[tag] {
				continue
			}
			if seen[tag] {
				continue
			}
			seen[tag] = true
			members = append(members, tag)
		}
		result = append(result, Group{Tag: group.Name, Type: kind, Members: members})
	}
	return result, skipped
}

// settleGroups 反复剔除指向「已经被丢掉的组」的成员，直到不再变化。
//
// 组可以互相引用，成组的时候还不知道对方会不会因为空掉而被丢；留下悬空引用
// 会让 sing-box 启动时报 tag not found。
func settleGroups(groups []Group, nodes map[string]bool, skipped []Skipped) ([]Group, []Skipped) {
	current := groups
	for {
		alive := make(map[string]bool, len(current))
		for _, group := range current {
			alive[group.Tag] = true
		}

		var kept []Group
		dropped := 0
		for _, group := range current {
			var members []string
			for _, member := range group.Members {
				if nodes[member] || alive[member] {
					members = append(members, member)
				}
			}
			if len(members) == 0 {
				skipped = append(skipped, Skipped{Name: group.Tag, Type: group.Type, Reason: reasonEmptyGroup})
				dropped++
				continue
			}
			group.Members = members
			kept = append(kept, group)
		}
		if dropped == 0 {
			return kept, skipped
		}
		current = kept
	}
}
