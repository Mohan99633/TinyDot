//go:build linux

package backend

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type residentLlama struct {
	executable string
	keepAlive  time.Duration
	mu         sync.Mutex
	child      *residentProcess
	idle       *time.Timer
	closed     bool
}

type residentProcess struct {
	artifact string
	dir      string
	cmd      *exec.Cmd
	done     chan struct{}
	client   *http.Client
}

// NewResidentLlama constructs an opt-in llama-server worker. It starts the
// process on the first request and returns a shutdown function for the daemon.
func NewResidentLlama(executable string, keepAlive time.Duration) (TextWorker, func(), error) {
	path, err := exec.LookPath(executable)
	if err != nil {
		return nil, nil, fmt.Errorf("locate llama-server: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	worker := &residentLlama{executable: path, keepAlive: keepAlive}
	return worker, worker.close, nil
}

func (l *residentLlama) Generate(ctx context.Context, request TextRequest) (TextResult, error) {
	if err := request.Validate(); err != nil {
		return TextResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, textExecutionTimeout)
	defer cancel()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return TextResult{}, errors.New("resident text worker is closed")
	}
	if err := ctx.Err(); err != nil {
		return TextResult{}, err
	}
	if l.idle != nil {
		l.idle.Stop()
		l.idle = nil
	}
	if l.child != nil {
		select {
		case <-l.child.done:
			l.stopLocked()
		default:
			if l.child.artifact != request.Artifact {
				l.stopLocked()
			}
		}
	}
	if l.child == nil {
		if err := l.startLocked(ctx, request.Artifact); err != nil {
			return TextResult{}, err
		}
	}
	result, err := residentCompletion(ctx, l.child.client, request)
	if contextErr := ctx.Err(); contextErr != nil {
		l.stopLocked()
		return TextResult{}, contextErr
	}
	// A valid terminal event can end a generation without producing text.
	if err != nil && !errors.Is(err, errEmptyCompletion) {
		l.stopLocked()
		return TextResult{}, err
	}
	var timer *time.Timer
	timer = time.AfterFunc(l.keepAlive, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.idle == timer {
			l.stopLocked()
		}
	})
	l.idle = timer
	return result, err
}

// KeepArtifact removes an idle worker for another artifact before RAM is
// sampled. An empty artifact evicts any loaded model.
func (l *residentLlama) KeepArtifact(artifact string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.child != nil && l.child.artifact != artifact {
		l.stopLocked()
		return true
	}
	return false
}

func (l *residentLlama) UnloadArtifact(artifact string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.child == nil || (artifact != "" && l.child.artifact != artifact) {
		return false
	}
	l.stopLocked()
	return true
}

func (l *residentLlama) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.stopLocked()
}

func (l *residentLlama) stopLocked() {
	if l.idle != nil {
		l.idle.Stop()
		l.idle = nil
	}
	if child := l.child; child != nil {
		_ = child.cmd.Process.Kill()
		<-child.done
		child.client.CloseIdleConnections()
		_ = os.RemoveAll(child.dir)
		l.child = nil
	}
}

func (l *residentLlama) startLocked(ctx context.Context, artifact string) error {
	dir, err := os.MkdirTemp("", "td-llama-")
	if err != nil {
		return err
	}
	const socket = "worker.sock"
	cmd := exec.Command(l.executable, "--host", socket, "-m", artifact,
		"-c", strconv.Itoa(LlamaContextTokens), "-t", strconv.Itoa(min(4, runtime.GOMAXPROCS(0))), "-ngl", "0",
		"-ctk", "f16", "-ctv", "f16", "--parallel", "1", "--cache-ram", "0", "--no-cache-prompt",
		"--offline", "--no-warmup", "--no-webui", "--no-slots", "--log-disable")
	cmd.Dir = dir
	cmd.Env = llamaWorkerEnv(dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("start llama-server: %w", err)
	}
	dialer := net.Dialer{}
	child := &residentProcess{
		artifact: artifact, dir: dir, cmd: cmd, done: make(chan struct{}),
		client: &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return dialer.DialContext(ctx, "unix", filepath.Join(dir, socket))
				},
				// The resident process keeps the model loaded across connections.
				// A fresh socket avoids reusing one the worker is closing.
				DisableKeepAlives:      true,
				MaxConnsPerHost:        1,
				MaxResponseHeaderBytes: 32 << 10,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	l.child = child
	go func() {
		_ = cmd.Wait()
		close(child.done)
	}()
	if err := child.waitReady(ctx); err != nil {
		l.stopLocked()
		return err
	}
	return nil
}

func (p *residentProcess) waitReady(ctx context.Context) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		probe, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		req, err := http.NewRequestWithContext(probe, http.MethodGet, residentWorkerURL+"/health", nil)
		if err != nil {
			cancel()
			return err
		}
		resp, err := p.client.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		cancel()
		if err == nil && resp.StatusCode == http.StatusOK {
			return nil
		}
		select {
		case <-p.done:
			return errors.New("llama-server exited while loading the model")
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
