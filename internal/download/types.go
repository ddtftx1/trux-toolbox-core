// types.go 定义下载模块的核心类型：构造选项、任务、状态、进度与事件。
package download

import (
	"errors"
	"net"
	"net/http"
)

// Options 是下载模块的构造参数，由 app 注入。
type Options struct {
	// Resolver 由 app 传入（internal/app.NewResolver，ENV E-04）；nil 时自建
	// 指向 8.8.8.8 的 resolver，禁止使用 net.DefaultResolver（C-05）。
	Resolver *net.Resolver
	// HomeDir 是主目录，供默认下载目录与冲突避让使用；为空时取 os.UserHomeDir()。
	HomeDir string
	// HTTPClient 可注入用于测试；nil 时使用自建 Transport（DialContext 走 Resolver）。
	HTTPClient *http.Client
}

// Status 是任务状态。
type Status int

const (
	// StatusPending 表示任务已创建、尚未开始。
	StatusPending Status = iota
	// StatusRunning 表示正在传输。
	StatusRunning
	// StatusPaused 表示用户暂停或 Ctrl+C 中断，临时文件保留。
	StatusPaused
	// StatusDone 表示下载完成并已落盘。
	StatusDone
	// StatusFailed 表示失败。
	StatusFailed
	// StatusCanceled 表示用户取消，临时文件已清理。
	StatusCanceled
)

// String 返回状态的中文标签。
func (s Status) String() string {
	switch s {
	case StatusPending:
		return statusPendingText
	case StatusRunning:
		return statusRunningText
	case StatusPaused:
		return statusPausedText
	case StatusDone:
		return statusDoneText
	case StatusFailed:
		return statusFailedText
	case StatusCanceled:
		return statusCanceledText
	default:
		return statusUnknownText
	}
}

// Task 是一个下载任务的对外快照。
type Task struct {
	ID     string
	URL    string
	Dest   string
	Total  int64
	Done   int64
	Status Status
	Err    error
	Speed  int64
}

// Progress 是一次进度快照，由引擎以约 10Hz 回调给 UI。
type Progress struct {
	Done  int64
	Total int64
	Speed int64
}

// eventKind 是引擎事件的种类。
type eventKind int

const (
	// eventState 表示任务状态变化。
	eventState eventKind = iota
	// eventProgress 表示进度刷新。
	eventProgress
	// eventLog 表示一条面向用户的日志。
	eventLog
)

// Event 是下载引擎发往 UI 的事件。
type Event struct {
	Kind    eventKind
	TaskID  string
	Status  Status
	Done    int64
	Total   int64
	Speed   int64
	Err     error
	Message string
}

// ErrETagMismatch 表示远端文件已变化（ETag / Last-Modified / 长度不一致），
// 需要用户确认后重新下载（SPEC DL-02）。
var ErrETagMismatch = errors.New(errETagMismatchText)
