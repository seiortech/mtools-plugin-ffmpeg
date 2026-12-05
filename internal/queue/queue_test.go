package queue

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func TestQueueConcurrentRemoveClearDoesNotCorruptRunningItem(t *testing.T) {
	var mu sync.Mutex
	var forceFlags []bool
	mgr := NewManager(func(force bool) {
		mu.Lock()
		forceFlags = append(forceFlags, force)
		mu.Unlock()
	})
	var logBuf bytes.Buffer
	mgr.SetLogger(pluginapi.NewLogger(&logBuf, nil))

	id1 := mgr.Add("first.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/first.mp4"}}, engine.CommandPlan{})
	id2 := mgr.Add("second.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/second.mp4"}}, engine.CommandPlan{})
	id3 := mgr.Add("third.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/third.mp4"}}, engine.CommandPlan{})

	started2 := make(chan struct{})
	release2 := make(chan struct{})
	mgr.Start(context.Background(), 1, func(ctx context.Context, item Item, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		if item.ID == id1 {
			return pluginapi.RunResult{Outputs: []string{"/tmp/out1.mp4"}, Summary: "done 1"}, nil
		}
		if item.ID == id2 {
			close(started2)
			onProgress(pluginapi.Progress{Done: 42, Total: 100, Unit: "%", Message: "42%"})
			<-release2
			return pluginapi.RunResult{Outputs: []string{"/tmp/out2.mp4"}, Summary: "done 2"}, nil
		}
		return pluginapi.RunResult{Outputs: []string{"/tmp/out3.mp4"}, Summary: "done 3"}, nil
	})

	<-started2
	// Remove id3 (queued) and ClearCompleted (removes id1) while id2 is actively running!
	mgr.Remove(id3)
	mgr.ClearCompleted()
	close(release2)

	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := mgr.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	items, running := mgr.Snapshot()
	if running {
		t.Fatalf("expected queue stopped")
	}
	if len(items) != 1 || items[0].ID != id2 || items[0].Status != StatusDone || len(items[0].Outputs) != 1 || items[0].Outputs[0] != "/tmp/out2.mp4" {
		t.Fatalf("expected only id2 done with output, got %+v", items)
	}

	// Ensure progress emitted force=false and terminal transitions emitted force=true.
	mu.Lock()
	hasFalse := false
	hasTrue := false
	for _, f := range forceFlags {
		if f {
			hasTrue = true
		} else {
			hasFalse = true
		}
	}
	mu.Unlock()
	if !hasFalse || !hasTrue {
		t.Fatalf("expected both force=false (progress) and force=true (lifecycle) callbacks, got %v", forceFlags)
	}
}

func TestQueueWorkerPanicRecoveryAndRetry(t *testing.T) {
	mgr := NewManager(nil)
	var logBuf bytes.Buffer
	mgr.SetLogger(pluginapi.NewLogger(&logBuf, nil))

	id := mgr.Add("panic.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/panic.mp4"}}, engine.CommandPlan{})
	shouldPanic := true
	mgr.Start(context.Background(), 1, func(ctx context.Context, item Item, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		if shouldPanic {
			panic("boom")
		}
		return pluginapi.RunResult{Outputs: []string{"/tmp/ok.mp4"}, Summary: "ok"}, nil
	})

	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := mgr.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	items, _ := mgr.Snapshot()
	if len(items) != 1 || items[0].ID != id || items[0].Status != StatusFailed {
		t.Fatalf("expected panicked item marked StatusFailed, got %+v", items)
	}

	shouldPanic = false
	if n := mgr.RetryFailed(); n != 1 {
		t.Fatalf("expected 1 retried item, got %d", n)
	}
	mgr.Start(context.Background(), 1, func(ctx context.Context, item Item, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		return pluginapi.RunResult{Outputs: []string{"/tmp/ok.mp4"}, Summary: "ok"}, nil
	})
	if err := mgr.Wait(waitCtx); err != nil {
		t.Fatalf("Wait retry: %v", err)
	}
	items, _ = mgr.Snapshot()
	if items[0].Status != StatusDone {
		t.Fatalf("expected retried item StatusDone, got %+v", items[0])
	}
}

func TestQueueCancelActiveAndWait(t *testing.T) {
	mgr := NewManager(nil)
	mgr.Add("slow.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/slow.mp4"}}, engine.CommandPlan{})
	started := make(chan struct{})
	mgr.Start(context.Background(), 1, func(ctx context.Context, item Item, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		close(started)
		<-ctx.Done()
		return pluginapi.RunResult{}, ctx.Err()
	})

	<-started
	mgr.CancelActive()
	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := mgr.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	items, running := mgr.Snapshot()
	if running || len(items) != 1 || items[0].Status != StatusCanceled {
		t.Fatalf("expected canceled item and stopped queue, got running=%v items=%+v", running, items)
	}

	// Verify Wait honors pre-canceled context when active
	mgr.RetryFailed()
	block := make(chan struct{})
	mgr.Start(context.Background(), 1, func(ctx context.Context, item Item, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		<-block
		return pluginapi.RunResult{}, nil
	})
	expiredCtx, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if err := mgr.Wait(expiredCtx); !errors.Is(err, context.Canceled) {
		close(block)
		t.Fatalf("expected context.Canceled from Wait, got %v", err)
	}
	close(block)
	_ = mgr.Wait(context.Background())
}
