package easytier

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

// idleReadSlice 是「没设 deadline 时也要醒一次」的等待上限。
//
// 阻塞在 C 里的读没法从外面打断，设了 deadline 的调用方改期后只能等上一次
// 等待自己到期才能被尊重。一分钟醒一次的开销可以忽略，总比永远不醒好。
const idleReadSlice = time.Minute

// address 把叠加网里的地址描述成 net.Addr。
type address struct {
	network string
	addr    M.Socksaddr
}

func (a address) Network() string { return a.network }
func (a address) String() string  { return a.addr.String() }

func unspecified(network string) address {
	return address{network: network, addr: M.SocksaddrFrom(netip.IPv4Unspecified(), 0)}
}

// deadlineTimeout 把 deadline 折算成这次等待该给多久。
// 第二个返回值表示「已经过期」，这时候调用方应该直接报超时。
func deadlineTimeout(deadline time.Time) (time.Duration, bool) {
	if deadline.IsZero() {
		return idleReadSlice, false
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return time.Millisecond, true
	}
	return remaining, false
}

// Conn 是叠加网里的一条 TCP 连接。
//
// 读和写各有一把锁：数据面那边两个方向是分开的，这里也分开，
// 免得一次阻塞在读上的调用把写也堵住。
type Conn struct {
	handle uint64
	local  address
	remote address

	readMu  sync.Mutex
	writeMu sync.Mutex

	closed    atomic.Bool
	closeOnce sync.Once

	deadlineMu    sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time
}

func newConn(handle uint64, remote M.Socksaddr, network string) *Conn {
	return &Conn{
		handle: handle,
		// 本地地址由内核分配，ABI 目前没有回传，只能给出「未指定」。
		local:  unspecified(network),
		remote: address{network: network, addr: remote},
	}
}

func (c *Conn) Read(payload []byte) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()
	for {
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		timeout, expired := deadlineTimeout(c.loadReadDeadline())
		if expired {
			return 0, os.ErrDeadlineExceeded
		}
		count, err := tcpRead(c.handle, payload, timeout)
		if err == nil {
			if count == 0 {
				return 0, io.EOF
			}
			return count, nil
		}
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		if errors.Is(err, ErrTimeout) {
			// 没到 deadline 就继续等下一次。
			continue
		}
		return 0, err
	}
}

func (c *Conn) Write(payload []byte) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	timeout, expired := deadlineTimeout(c.loadWriteDeadline())
	if expired {
		return 0, os.ErrDeadlineExceeded
	}
	count, err := tcpWrite(c.handle, payload, timeout)
	if err != nil {
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		if errors.Is(err, ErrTimeout) {
			return 0, os.ErrDeadlineExceeded
		}
		return 0, err
	}
	return count, nil
}

// CloseWrite 半关闭写方向：给对端 FIN，读方向继续。
//
// sing-box 在客户端半关闭之后会调用它（route/conn.go 的
// `finishConnectionCopy`）；没有实现的话那边退化成整条关闭，
// 已经发出去的请求就等不到响应了。
func (c *Conn) CloseWrite() error {
	if c.closed.Load() {
		return net.ErrClosed
	}
	return tcpShutdownWrite(c.handle)
}

func (c *Conn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		err = tcpClose(c.handle)
	})
	return err
}

func (c *Conn) LocalAddr() net.Addr  { return c.local }
func (c *Conn) RemoteAddr() net.Addr { return c.remote }

func (c *Conn) SetDeadline(deadline time.Time) error {
	if err := c.SetReadDeadline(deadline); err != nil {
		return err
	}
	return c.SetWriteDeadline(deadline)
}

func (c *Conn) SetReadDeadline(deadline time.Time) error {
	c.deadlineMu.Lock()
	c.readDeadline = deadline
	c.deadlineMu.Unlock()
	return nil
}

func (c *Conn) SetWriteDeadline(deadline time.Time) error {
	c.deadlineMu.Lock()
	c.writeDeadline = deadline
	c.deadlineMu.Unlock()
	return nil
}

func (c *Conn) loadReadDeadline() time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.readDeadline
}

func (c *Conn) loadWriteDeadline() time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.writeDeadline
}
