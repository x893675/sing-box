package option

import "github.com/sagernet/sing/common/json/badoption"

// EasytierEndpointOptions 没有服务器地址：叠加网由隧道扩展里已经跑起来的
// EasyTier 内核维护，这个 endpoint 只负责把连接交给它（见 protocol/easytier）。
//
// Mesh 里是叠加网的完整配置，键名与 EasyTier 的 config.toml 一致。字段表在
// app 的 Swift 模型里（UI 表单、config.toml 生成、导入都要用它），这里只接住
// 对象本身：不写字段名，就不会有第二份会漂移的 schema。
type EasytierEndpointOptions struct {
	Mesh           map[string]any     `json:"mesh,omitempty"`
	ConnectTimeout badoption.Duration `json:"connect_timeout,omitempty"`
}
