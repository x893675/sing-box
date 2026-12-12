//go:build !cgo || !ios

package easytier

import (
	"net/netip"
	"time"
)

// 没有 cgo 就没有数据面。保留同样的内部签名，让包在没有 cgo 的平台上
// 依然能编译（配置解析、schema 生成、`go vet` 都要过）。

func tcpConnect(string, uint16, time.Duration) (uint64, error) { return 0, ErrUnsupported }

func tcpRead(uint64, []byte, time.Duration) (int, error) { return 0, ErrUnsupported }

func tcpWrite(uint64, []byte, time.Duration) (int, error) { return 0, ErrUnsupported }

func tcpShutdownWrite(uint64) error { return ErrUnsupported }

func tcpClose(uint64) error { return ErrUnsupported }

func udpBind(uint16, time.Duration) (uint64, error) { return 0, ErrUnsupported }

func udpSend(uint64, []byte, string, uint16, time.Duration) (int, error) { return 0, ErrUnsupported }

func udpRecvFrom(uint64, []byte, time.Duration) (int, netip.AddrPort, error) {
	return 0, netip.AddrPort{}, ErrUnsupported
}

func udpClose(uint64) error { return ErrUnsupported }
