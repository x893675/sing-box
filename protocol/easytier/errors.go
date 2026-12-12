package easytier

import "errors"

// ABI 的错误类别，和 Rust 侧 data_plane.rs 的 ERROR_* 一一对应。
const (
	errorKindTimeout = 1
	errorKindClosed  = 2
)

var (
	// ErrTimeout 表示这次等待超时了，不是连接坏了：调用方可以接着等。
	ErrTimeout = errors.New("easytier data plane: timed out")
	// ErrClosed 表示句柄已经关闭。
	ErrClosed = errors.New("easytier data plane: handle is closed")
	// ErrUnsupported 表示这个构建没有数据面（非 iOS，或者没有 cgo）。
	ErrUnsupported = errors.New("easytier data plane is unavailable in this build")
)
