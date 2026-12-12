package easytier

import "errors"

// ABI 的错误类别，和 Rust 侧 data_plane.rs 的 ERROR_* 一一对应。
const (
	errorKindTimeout = 1
	errorKindClosed  = 2
)

var (
	// ErrTimeout 表示这次等待超时了，不是连接坏了。
	ErrTimeout = errors.New("easytier data plane: timed out")
	// ErrClosed 表示句柄已经关闭。
	ErrClosed = errors.New("easytier data plane: handle is closed")
	// ErrUnsupported 表示这个构建没有数据面（非 cgo 平台）。
	ErrUnsupported = errors.New("easytier data plane is unavailable in this build")

	// errTimeout / errClosed 是内部别名，保留 ErrTimeout 作为对外名字。
	errTimeout = ErrTimeout
	errClosed  = ErrClosed
)
