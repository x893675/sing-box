//go:build cgo && ios

package easytier

/*
#include <stdint.h>
#include <stddef.h>
#include <stdlib.h>

// 符号由 appex 链接的 libeasytier_ios.a 提供；这里只写声明。
// 阻塞语义、超时单位和错误约定见 Rust 侧 data_plane.rs 的文件头。
uint64_t et_dp_tcp_connect(const char *host, uint16_t port, uint64_t timeout_ms);
int32_t  et_dp_tcp_write(uint64_t handle, const uint8_t *buffer, size_t length, uint64_t timeout_ms);
int32_t  et_dp_tcp_read(uint64_t handle, uint8_t *buffer, size_t length, uint64_t timeout_ms);
int32_t  et_dp_tcp_shutdown_write(uint64_t handle);
int32_t  et_dp_tcp_close(uint64_t handle);

uint64_t et_dp_udp_bind(uint16_t port, uint64_t timeout_ms);
int32_t  et_dp_udp_send(uint64_t handle, const uint8_t *buffer, size_t length, const char *host, uint16_t port, uint64_t timeout_ms);
int32_t  et_dp_udp_recv_from(uint64_t handle, uint8_t *buffer, size_t length, uint32_t *peer_ip, uint16_t *peer_port, uint64_t timeout_ms);
int32_t  et_dp_udp_close(uint64_t handle);

int32_t  et_dp_last_error(char *buffer, size_t capacity);
int32_t  et_dp_last_error_kind(void);
*/
import "C"

import (
	"fmt"
	"net/netip"
	"runtime"
	"time"
	"unsafe"
)

// pin 把一次 C 调用和紧随其后的错误读取钉在同一个 OS 线程上。
//
// 错误是线程局部的（Rust 那边用 thread_local），而 Go 不保证同一个 goroutine
// 的两次 cgo 调用落在同一个线程上。少了这一步，读到的可能是别人的错误。
func pin(body func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	body()
}

func lastError() error {
	var buffer [512]C.char
	written := C.et_dp_last_error(&buffer[0], C.size_t(len(buffer)))
	message := "unknown data plane error"
	if written > 0 {
		message = C.GoString(&buffer[0])
	}
	switch C.et_dp_last_error_kind() {
	case C.int32_t(errorKindTimeout):
		return fmt.Errorf("%w: %s", ErrTimeout, message)
	case C.int32_t(errorKindClosed):
		return fmt.Errorf("%w: %s", ErrClosed, message)
	default:
		return fmt.Errorf("easytier data plane: %s", message)
	}
}

// timeoutMillis 把 Go 的时长翻译成 ABI 的超时：<= 0 表示不限时。
func timeoutMillis(timeout time.Duration) C.uint64_t {
	if timeout <= 0 {
		return C.uint64_t(^uint64(0))
	}
	millis := timeout.Milliseconds()
	if millis <= 0 {
		millis = 1
	}
	return C.uint64_t(millis)
}

func tcpConnect(host string, port uint16, timeout time.Duration) (uint64, error) {
	cHost := C.CString(host)
	defer C.free(unsafe.Pointer(cHost))
	var (
		handle C.uint64_t
		err    error
	)
	pin(func() {
		handle = C.et_dp_tcp_connect(cHost, C.uint16_t(port), timeoutMillis(timeout))
		if handle == 0 {
			err = lastError()
		}
	})
	return uint64(handle), err
}

func tcpRead(handle uint64, payload []byte, timeout time.Duration) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	var (
		count C.int32_t
		err   error
	)
	pin(func() {
		count = C.et_dp_tcp_read(C.uint64_t(handle), (*C.uint8_t)(unsafe.Pointer(&payload[0])), C.size_t(len(payload)), timeoutMillis(timeout))
		if count < 0 {
			err = lastError()
		}
	})
	return int(count), err
}

func tcpWrite(handle uint64, payload []byte, timeout time.Duration) (int, error) {
	if len(payload) == 0 {
		return 0, nil
	}
	var (
		count C.int32_t
		err   error
	)
	pin(func() {
		count = C.et_dp_tcp_write(C.uint64_t(handle), (*C.uint8_t)(unsafe.Pointer(&payload[0])), C.size_t(len(payload)), timeoutMillis(timeout))
		if count < 0 {
			err = lastError()
		}
	})
	return int(count), err
}

func tcpShutdownWrite(handle uint64) error {
	var err error
	pin(func() {
		if C.et_dp_tcp_shutdown_write(C.uint64_t(handle)) < 0 {
			err = lastError()
		}
	})
	return err
}

func tcpClose(handle uint64) error {
	var err error
	pin(func() {
		if C.et_dp_tcp_close(C.uint64_t(handle)) < 0 {
			err = lastError()
		}
	})
	return err
}

func udpBind(port uint16, timeout time.Duration) (uint64, error) {
	var (
		handle C.uint64_t
		err    error
	)
	pin(func() {
		handle = C.et_dp_udp_bind(C.uint16_t(port), timeoutMillis(timeout))
		if handle == 0 {
			err = lastError()
		}
	})
	return uint64(handle), err
}

func udpSend(handle uint64, payload []byte, host string, port uint16, timeout time.Duration) (int, error) {
	cHost := C.CString(host)
	defer C.free(unsafe.Pointer(cHost))
	var (
		count C.int32_t
		err   error
	)
	pin(func() {
		count = C.et_dp_udp_send(
			C.uint64_t(handle),
			(*C.uint8_t)(unsafe.Pointer(&payload[0])),
			C.size_t(len(payload)),
			cHost,
			C.uint16_t(port),
			timeoutMillis(timeout),
		)
		if count < 0 {
			err = lastError()
		}
	})
	return int(count), err
}

func udpRecvFrom(handle uint64, payload []byte, timeout time.Duration) (int, netip.AddrPort, error) {
	if len(payload) == 0 {
		return 0, netip.AddrPort{}, nil
	}
	var (
		count    C.int32_t
		peerIP   C.uint32_t
		peerPort C.uint16_t
		err      error
	)
	pin(func() {
		count = C.et_dp_udp_recv_from(
			C.uint64_t(handle),
			(*C.uint8_t)(unsafe.Pointer(&payload[0])),
			C.size_t(len(payload)),
			&peerIP,
			&peerPort,
			timeoutMillis(timeout),
		)
		if count < 0 {
			err = lastError()
		}
	})
	if err != nil {
		return 0, netip.AddrPort{}, err
	}
	// 内核回传的是网络字节序的 4 字节地址。
	ip := uint32(peerIP)
	peer := netip.AddrFrom4([4]byte{byte(ip >> 24), byte(ip >> 16), byte(ip >> 8), byte(ip)})
	return int(count), netip.AddrPortFrom(peer, uint16(peerPort)), nil
}

func udpClose(handle uint64) error {
	var err error
	pin(func() {
		if C.et_dp_udp_close(C.uint64_t(handle)) < 0 {
			err = lastError()
		}
	})
	return err
}
