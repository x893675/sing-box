// Package easytier 是 sing-box 侧的 EasyTier 出站。
//
// 它没有传输层：连接由扩展里已经跑起来的 EasyTier 内核直接拨进叠加网，
// 中间只隔着一套 C ABI（et_dp_*，实现在 Rust 的 easytier-bridge 里）。
// 所以这里既不需要服务器地址，也不走 sing-box 的 dialer 链。
package easytier

import (
	"context"
	"net"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/bufio"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[option.EasytierOutboundOptions](registry, C.TypeEasytier, NewOutbound)
}

var (
	_ adapter.Outbound = (*Outbound)(nil)
	// 半关闭：客户端 shutdown(SHUT_WR) 之后还得能读响应，见 Conn.CloseWrite。
	_ N.WriteCloser = (*Conn)(nil)
)

// defaultConnectTimeout 是数据面拨号没设超时时用的上限。
const defaultConnectTimeout = 10 * time.Second

type Outbound struct {
	outbound.Adapter
	logger         logger.ContextLogger
	connectTimeout time.Duration
}

func NewOutbound(_ context.Context, _ adapter.Router, logger log.ContextLogger, tag string, options option.EasytierOutboundOptions) (adapter.Outbound, error) {
	connectTimeout := time.Duration(options.ConnectTimeout)
	if connectTimeout <= 0 {
		connectTimeout = defaultConnectTimeout
	}
	return &Outbound{
		// 两个网络都要报：UDP 是这条路线相对 SOCKS 中转的主要收益。
		Adapter:        outbound.NewAdapter(C.TypeEasytier, tag, []string{N.NetworkTCP, N.NetworkUDP}, nil),
		logger:         logger,
		connectTimeout: connectTimeout,
	}, nil
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	switch N.NetworkName(network) {
	case N.NetworkTCP:
		address, err := ipv4Of(destination)
		if err != nil {
			return nil, err
		}
		o.logger.InfoContext(ctx, "outbound connection to ", destination)
		handle, err := tcpConnect(address.Addr.String(), address.Port, o.connectTimeoutFor(ctx))
		if err != nil {
			return nil, E.Cause(err, "connect ", destination)
		}
		return newConn(handle, destination, N.NetworkTCP), nil
	case N.NetworkUDP:
		packetConn, err := o.ListenPacket(ctx, destination)
		if err != nil {
			return nil, err
		}
		return bufio.NewBindPacketConn(packetConn, destination), nil
	default:
		return nil, E.New("unsupported network: ", network)
	}
}

func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	o.logger.InfoContext(ctx, "outbound packet connection to ", destination)
	handle, err := udpBind(0, o.connectTimeoutFor(ctx))
	if err != nil {
		return nil, E.Cause(err, "bind udp for ", destination)
	}
	return newPacketConn(handle, destination), nil
}

// connectTimeoutFor 把 ctx 的 deadline 也算进去：C 调用一旦进入就没法从外面
// 打断，能做的只有把它自己带的超时设对。
func (o *Outbound) connectTimeoutFor(ctx context.Context) time.Duration {
	timeout := o.connectTimeout
	if deadline, loaded := ctx.Deadline(); loaded {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			// 已经过期了，交给 ABI 立刻失败。
			return time.Millisecond
		}
		if remaining < timeout {
			timeout = remaining
		}
	}
	return timeout
}

// ipv4Of 取目的地地址。数据面只认 IPv4 字面量（见 Rust 侧 ABI 注释），
// 域名不会走到这里：TUN 入站的 destination 来自报文头，本来就是地址。
func ipv4Of(destination M.Socksaddr) (M.Socksaddr, error) {
	if destination.IsDomain() {
		return M.Socksaddr{}, E.New("easytier outbound requires an IP destination, got domain ", destination.Fqdn)
	}
	if !destination.IsValid() {
		return M.Socksaddr{}, E.New("invalid destination")
	}
	address := destination.Addr.Unmap()
	if !address.Is4() {
		return M.Socksaddr{}, E.New("easytier outbound only supports IPv4, got ", address)
	}
	return M.SocksaddrFrom(address, destination.Port), nil
}
