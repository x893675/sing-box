package option

import "github.com/sagernet/sing/common/json/badoption"

// EasytierOutboundOptions 里没有服务器地址：叠加网由隧道扩展里已经跑起来的
// EasyTier 内核维护，这个出站只负责把连接交给它（见 protocol/easytier）。
type EasytierOutboundOptions struct {
	ConnectTimeout badoption.Duration `json:"connect_timeout,omitempty"`
}
