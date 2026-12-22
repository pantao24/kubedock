package cd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// ExecPodOptions configures an interactive or streamed exec session into a Kubernetes Pod container.
type ExecPodOptions struct {
	Namespace         string
	PodName           string
	Container         string
	Shell             string // "auto" (default), "sh", or "bash"
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	TTY               bool
	TerminalSizeQueue remotecommand.TerminalSizeQueue
}

// ResolveExecShellCommand maps an allowlisted shell selector to an explicit exec argv.
// Arbitrary command strings are intentionally rejected to keep cluster exec strictly auditable.
func ResolveExecShellCommand(shell string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "", "auto":
		return []string{"/bin/sh", "-c", "if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}, nil
	case "sh", "/bin/sh":
		return []string{"/bin/sh"}, nil
	case "bash", "/bin/bash":
		return []string{"/bin/bash"}, nil
	default:
		return nil, fmt.Errorf("不支持的终端 Shell 类型 %q（仅支持 auto / sh / bash）", shell)
	}
}

// TerminalSizeChannel implements remotecommand.TerminalSizeQueue safely for WebSocket resize events.
type TerminalSizeChannel struct {
	mu     sync.Mutex
	closed bool
	ch     chan remotecommand.TerminalSize
}

func NewTerminalSizeChannel() *TerminalSizeChannel {
	return &TerminalSizeChannel{ch: make(chan remotecommand.TerminalSize, 8)}
}

func (q *TerminalSizeChannel) Push(cols, rows uint16) {
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	if cols > 500 {
		cols = 500
	}
	if rows > 200 {
		rows = 200
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	sz := remotecommand.TerminalSize{Width: cols, Height: rows}
	select {
	case q.ch <- sz:
	default:
		// Drop oldest resize so the newest terminal dimensions always win.
		select {
		case <-q.ch:
		default:
		}
		select {
		case q.ch <- sz:
		default:
		}
	}
}

func (q *TerminalSizeChannel) Next() *remotecommand.TerminalSize {
	sz, ok := <-q.ch
	if !ok {
		return nil
	}
	return &sz
}

func (q *TerminalSizeChannel) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.ch)
	}
}

// StreamPodLogs opens a live (or bounded) Kubernetes Pod log stream for SSE forwarding.
func (d *K8sDeployer) StreamPodLogs(ctx context.Context, namespace, podName, container string, tailLines int64, follow, previous, timestamps bool) (io.ReadCloser, error) {
	ns := strings.TrimSpace(namespace)
	pod := strings.TrimSpace(podName)
	if ns == "" || pod == "" {
		return nil, errors.New("命名空间和 Pod 名称不能为空")
	}
	if tailLines <= 0 {
		tailLines = 200
	}
	if tailLines > 2000 {
		tailLines = 2000
	}
	opts := &corev1.PodLogOptions{
		Container:  strings.TrimSpace(container),
		TailLines:  &tailLines,
		Follow:     follow,
		Previous:   previous,
		Timestamps: timestamps,
	}
	stream, err := d.client.CoreV1().Pods(ns).GetLogs(pod, opts).Stream(ctx)
	if err != nil {
		return nil, fmt.Errorf("打开容器日志流失败：%w", err)
	}
	return stream, nil
}

// ExecPod attaches an interactive TTY exec stream to a running Pod container via client-go SPDY.
func (d *K8sDeployer) ExecPod(ctx context.Context, opts ExecPodOptions) error {
	ns := strings.TrimSpace(opts.Namespace)
	pod := strings.TrimSpace(opts.PodName)
	if ns == "" || pod == "" {
		return errors.New("命名空间和 Pod 名称不能为空")
	}
	if isProtectedSystemNamespace(ns) {
		return fmt.Errorf("安全保护：禁止进入系统核心命名空间 %s 的容器终端", ns)
	}
	cmd, err := ResolveExecShellCommand(opts.Shell)
	if err != nil {
		return err
	}
	if d.restConfig == nil {
		return errors.New("当前集群连接缺少 REST 配置，无法建立 Pod Exec 会话")
	}

	execCfg := rest.CopyConfig(d.restConfig)
	// Long-lived interactive terminal streams must not inherit short unary request timeouts.
	execCfg.Timeout = 0

	req := d.client.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(pod).
		Namespace(ns).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: strings.TrimSpace(opts.Container),
			Command:   cmd,
			Stdin:     opts.Stdin != nil,
			Stdout:    opts.Stdout != nil,
			Stderr:    opts.Stderr != nil && !opts.TTY,
			TTY:       opts.TTY,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(execCfg, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("初始化容器终端执行器失败：%w", err)
	}
	streamOpts := remotecommand.StreamOptions{
		Stdin:             opts.Stdin,
		Stdout:            opts.Stdout,
		Stderr:            opts.Stderr,
		Tty:               opts.TTY,
		TerminalSizeQueue: opts.TerminalSizeQueue,
	}
	if opts.TTY {
		streamOpts.Stderr = nil
	}
	return executor.StreamWithContext(ctx, streamOpts)
}
