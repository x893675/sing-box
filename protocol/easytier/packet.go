package easytier

import (
	"errors"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

// PacketConn 是叠加网里的一个 UDP 套接字。
//
// 内核那边它就是「绑定了一个本地端口」，收谁的数据由叠加网决定，
// 所以读要能把来源带出来（net.PacketConn 的语义），写则可以换目标。
type PacketConn struct {
	handle uint64
	local  address
	remote M.Socksaddr

	readMu  sync.Mutex
	writeMu sync.Mutex

	closed    atomic.Bool
	closeOnce sync.Once

	deadlineMu    sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time
}

func newPacketConn(handle uint64, remote M.Socksaddr) *PacketConn {
	return &PacketConn{
		handle: handle,
		local:  unspecified("udp"),
		remote: remote,
	}
}

func (c *PacketConn) Read(payload []byte) (int, error) {
	count, _, err := c.ReadFrom(payload)
	return count, err
}

func (c *PacketConn) ReadFrom(payload []byte) (int, net.Addr, error) {
	if len(payload) == 0 {
		return 0, nil, nil
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()
	for {
		if c.closed.Load() {
			return 0, nil, net.ErrClosed
		}
		timeout, expired := deadlineTimeout(c.loadReadDeadline())
		if expired {
			return 0, nil, os.ErrDeadlineExceeded
		}
		count, peer, err := udpRecvFrom(c.handle, payload, timeout)
		if err == nil {
			return count, M.SocksaddrFromNetIP(peer), nil
		}
		if c.closed.Load() {
			return 0, nil, net.ErrClosed
		}
		if errors.Is(err, ErrTimeout) {
			continue
		}
		return 0, nil, err
	}
}

func (c *PacketConn) Write(payload []byte) (int, error) {
	return c.WriteTo(payload, c.remote)
}

func (c *PacketConn) WriteTo(payload []byte, destination net.Addr) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	target := M.SocksaddrFromNet(destination)
	address, err := ipv4Of(target)
	if err != nil {
		return 0, err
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
	count, err := udpSend(c.handle, payload, address.Addr.String(), address.Port, timeout)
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

func (c *PacketConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		err = udpClose(c.handle)
	})
	return err
}

func (c *PacketConn) LocalAddr() net.Addr { return c.local }

func (c *PacketConn) SetDeadline(deadline time.Time) error {
	if err := c.SetReadDeadline(deadline); err != nil {
		return err
	}
	return c.SetWriteDeadline(deadline)
}

func (c *PacketConn) SetReadDeadline(deadline time.Time) error {
	c.deadlineMu.Lock()
	c.readDeadline = deadline
	c.deadlineMu.Unlock()
	return nil
}

func (c *PacketConn) SetWriteDeadline(deadline time.Time) error {
	c.deadlineMu.Lock()
	c.writeDeadline = deadline
	c.deadlineMu.Unlock()
	return nil
}

func (c *PacketConn) loadReadDeadline() time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.readDeadline
}

func (c *PacketConn) loadWriteDeadline() time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.writeDeadline
}

var _ net.PacketConn = (*PacketConn)(nil)
