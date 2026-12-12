package easytier

import (
	"net/netip"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

func TestIPv4OfRejectsWhatTheDataPlaneCannotDial(t *testing.T) {
	// 域名不会走到这里（TUN 的目的地来自报文头），但一旦来了就得明确拒绝，
	// 而不是把域名当地址塞给 ABI。
	if _, err := ipv4Of(M.ParseSocksaddr("example.com:443")); err == nil {
		t.Fatal("a domain destination must be rejected")
	}
	if _, err := ipv4Of(M.ParseSocksaddr("[2001:db8::1]:443")); err == nil {
		t.Fatal("IPv6 is not supported by the data plane")
	}
	if _, err := ipv4Of(M.Socksaddr{}); err == nil {
		t.Fatal("an empty destination must be rejected")
	}

	// 4-in-6 要还原成 IPv4：sing-box 经常用映射形式表示 IPv4 目的地。
	address, err := ipv4Of(M.ParseSocksaddr("10.126.126.1:8000"))
	if err != nil {
		t.Fatalf("IPv4 destination: %v", err)
	}
	if address.Addr != netip.MustParseAddr("10.126.126.1") || address.Port != 8000 {
		t.Fatalf("unexpected address %v", address)
	}

	mapped := M.SocksaddrFrom(netip.MustParseAddr("::ffff:10.126.126.2"), 53)
	address, err = ipv4Of(mapped)
	if err != nil {
		t.Fatalf("4-in-6 destination: %v", err)
	}
	if address.Addr != netip.MustParseAddr("10.126.126.2") {
		t.Fatalf("4-in-6 should unmap to IPv4, got %v", address.Addr)
	}
}

func TestDeadlineTimeout(t *testing.T) {
	timeout, expired := deadlineTimeout(time.Time{})
	if expired {
		t.Fatal("no deadline never expires")
	}
	if timeout != idleReadSlice {
		t.Fatalf("no deadline should wait for %v, got %v", idleReadSlice, timeout)
	}

	timeout, expired = deadlineTimeout(time.Now().Add(-time.Second))
	if !expired {
		t.Fatal("a past deadline reports expiry")
	}
	if timeout <= 0 {
		// 非正的超时在 ABI 里是「不限时」，等于永远不返回。
		t.Fatalf("an expired deadline must never translate to an infinite wait, got %v", timeout)
	}

	timeout, expired = deadlineTimeout(time.Now().Add(time.Hour))
	if expired {
		t.Fatal("a future deadline is not expired")
	}
	if timeout > time.Hour {
		t.Fatalf("timeout %v overshoots the deadline", timeout)
	}
}
