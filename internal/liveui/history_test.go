package liveui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/job"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func TestHistoryUsesSettingPluginDataDirNotTempDir(t *testing.T) {
	ctx := context.Background()
	fallbackTemp := t.TempDir()
	realPluginData := t.TempDir()

	app := NewApp(fallbackTemp)
	t.Cleanup(func() { _ = app.Close(ctx) })

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool:     "ffmpeg",
		Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir: realPluginData,
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	outFile := filepath.Join(t.TempDir(), "export_1080p.mp4")
	app.recordQueueSuccess(
		queue.Item{
			ID:    "q1",
			Title: "source.mkv",
			Label: "CONVERT · MP4 (H.264)",
			Spec: engine.JobSpec{
				Mode:      engine.ModeConvert,
				OutputDir: filepath.Dir(outFile),
			},
		},
		pluginapi.RunResult{
			JobID:   "q1",
			Outputs: []string{outFile},
			Summary: "Converted to MP4 (H.264)",
		},
	)

	// Must NOT write into fallback temp dir.
	if _, err := os.Stat(filepath.Join(fallbackTemp, "history.json")); !os.IsNotExist(err) {
		t.Fatalf("history.json should not be written to fallback temp dir, err=%v", err)
	}

	histFile := filepath.Join(realPluginData, "history.json")
	raw, err := os.ReadFile(histFile)
	if err != nil {
		t.Fatalf("read realPluginData/history.json: %v", err)
	}

	// Verify exact JSON keys matching host diskHistoryEntry compatibility.
	var wire []map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal raw history.json: %v", err)
	}
	if len(wire) != 1 {
		t.Fatalf("expected 1 wire history record, got %d", len(wire))
	}
	rec := wire[0]
	for _, key := range []string{"id", "operation", "title", "summary", "output_file", "output_dir", "outputs", "completed_at"} {
		if _, ok := rec[key]; !ok {
			t.Errorf("missing expected JSON key %q in history record: %+v", key, rec)
		}
	}
	if rec["title"] != "export_1080p.mp4" || rec["output_file"] != outFile || rec["operation"] != "convert" {
		t.Errorf("unexpected wire record fields: %+v", rec)
	}

	// Verify readable via SDK job.NewHistoryStore[job.HistoryEntry].
	reloaded := job.NewHistoryStore[job.HistoryEntry](histFile).All()
	if len(reloaded) != 1 || reloaded[0].OutputFile != outFile || reloaded[0].FileCount != 1 {
		t.Fatalf("unexpected reloaded SDK HistoryStore entries: %+v", reloaded)
	}
}

func TestHistoryTabRenderEmptyPopulatedAndSafeReveal(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	app := NewApp(dataDir)
	t.Cleanup(func() { _ = app.Close(ctx) })

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool:     "ffmpeg",
		Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir: dataDir,
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Switch to History tab while empty -> V:empty state validates cleanly.
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "main_tabs", Kind: pluginapi.UIEventSelect, Value: "history"}, nil); err != nil {
		t.Fatalf("select history tab: %v", err)
	}
	app.mu.Lock()
	emptyState := app.state
	app.mu.Unlock()
	if emptyState.ActiveTab != "history" {
		t.Fatalf("expected ActiveTab=history, got %q", emptyState.ActiveTab)
	}
	emptyTree := RenderTree(emptyState)
	emptyTree.Rev = 2
	if err := emptyTree.Validate(); err != nil {
		t.Fatalf("empty history tab tree invalid: %v", err)
	}
	if _, ok := findNodeByID(emptyTree.Root, "hist_empty"); !ok {
		t.Fatalf("expected hist_empty node in empty history tab")
	}
	if _, ok := findNodeByID(emptyTree.Root, "hist_clear"); ok {
		t.Fatalf("expected no hist_clear button when history is empty")
	}

	// Record valid output + invalid/relative output + snapshot entry.
	validFile := filepath.Join(t.TempDir(), "trimmed.mp4")
	snapFile := filepath.Join(t.TempDir(), "clip_frame_12s.png")
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "ff-badpath",
		Operation:   "convert",
		Title:       "relative.mp4",
		Summary:     "Convert with invalid relative path",
		OutputFile:  "relative/not-abs.mp4",
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "ff-valid",
		Operation:   "trim",
		Title:       "trimmed.mp4",
		Summary:     "Trim · Lossless copy",
		OutputFile:  validFile,
		OutputDir:   filepath.Dir(validFile),
		Outputs:     []string{validFile},
		FileCount:   1,
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "ff-snap",
		Operation:   "snapshot",
		Title:       filepath.Base(snapFile),
		Summary:     "HD Frame Snapshot",
		OutputFile:  snapFile,
		OutputDir:   filepath.Dir(snapFile),
		Outputs:     []string{snapFile},
		FileCount:   1,
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})

	app.mu.Lock()
	popState := app.state
	app.mu.Unlock()
	popTree := RenderTree(popState)
	popTree.Rev = 3
	if err := popTree.Validate(); err != nil {
		t.Fatalf("populated history tab tree invalid: %v", err)
	}

	if _, ok := findNodeByID(popTree.Root, "hist_clear"); !ok {
		t.Fatalf("expected hist_clear button when history is non-empty")
	}
	if btn, ok := findNodeByID(popTree.Root, "hist_reveal_ff-valid"); !ok {
		t.Fatalf("expected hist_reveal_ff-valid button")
	} else {
		bp, err := pluginapi.DecodeProps[pluginapi.UIButtonProps](btn)
		if err != nil || bp.ShellAction != pluginapi.ShellActionReveal || bp.ShellPath != validFile {
			t.Fatalf("unexpected reveal props for ff-valid: %+v err=%v", bp, err)
		}
	}
	if btn, ok := findNodeByID(popTree.Root, "hist_reveal_ff-snap"); !ok {
		t.Fatalf("expected hist_reveal_ff-snap button")
	} else {
		bp, err := pluginapi.DecodeProps[pluginapi.UIButtonProps](btn)
		if err != nil || bp.ShellAction != pluginapi.ShellActionReveal || bp.ShellPath != snapFile {
			t.Fatalf("unexpected reveal props for ff-snap: %+v err=%v", bp, err)
		}
	}
	if _, ok := findNodeByID(popTree.Root, "hist_reveal_ff-badpath"); ok {
		t.Errorf("invalid relative OutputFile must not emit hist_reveal button")
	}
}

func TestHistoryDeleteClearAndCrossProcessSync(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	histFile := filepath.Join(dataDir, "history.json")

	app := NewApp(dataDir)
	t.Cleanup(func() { _ = app.Close(ctx) })

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool:     "ffmpeg",
		Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir: dataDir,
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	out1 := filepath.Join(t.TempDir(), "one.mp4")
	out2 := filepath.Join(t.TempDir(), "two.mp4")
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "Legacy ID #1",
		Operation:   "convert",
		Title:       "one.mp4",
		Summary:     "First export",
		OutputFile:  out1,
		OutputDir:   filepath.Dir(out1),
		Outputs:     []string{out1},
		FileCount:   1,
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "ff-keep",
		Operation:   "trim",
		Title:       "two.mp4",
		Summary:     "Second export",
		OutputFile:  out2,
		OutputDir:   filepath.Dir(out2),
		Outputs:     []string{out2},
		FileCount:   1,
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})

	// Delete the legacy-ID item via its sanitized Live UI button ID.
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "hist_del_legacy_id__1", Kind: pluginapi.UIEventClick}, nil); err != nil {
		t.Fatalf("delete legacy item: %v", err)
	}
	app.mu.Lock()
	remaining := append([]job.HistoryEntry(nil), app.state.History...)
	app.mu.Unlock()
	if len(remaining) != 1 || remaining[0].ID != "ff-keep" {
		t.Fatalf("expected only ff-keep remaining after delete, got %+v", remaining)
	}

	// Simulate external host Global History clearing history.json on disk.
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(histFile, []byte("[]"), 0o600); err != nil {
		t.Fatalf("simulate external global history clear: %v", err)
	}

	// Switching to History tab must reflect the external clear immediately.
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "main_tabs", Kind: pluginapi.UIEventSelect, Value: "history"}, nil); err != nil {
		t.Fatalf("switch to history tab: %v", err)
	}
	app.mu.Lock()
	afterExtClear := len(app.state.History)
	app.mu.Unlock()
	if afterExtClear != 0 {
		t.Fatalf("expected 0 history items after external clear, got %d", afterExtClear)
	}

	// Recording a new item must NOT resurrect previously cleared items!
	out3 := filepath.Join(t.TempDir(), "fresh.png")
	app.recordHistoryEntry(job.HistoryEntry{
		ID:          "ff-fresh",
		Operation:   "snapshot",
		Title:       "fresh.png",
		Summary:     "HD Frame Snapshot",
		OutputFile:  out3,
		OutputDir:   filepath.Dir(out3),
		Outputs:     []string{out3},
		FileCount:   1,
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})
	diskAfterAdd := job.NewHistoryStore[job.HistoryEntry](histFile).All()
	if len(diskAfterAdd) != 1 || diskAfterAdd[0].ID != "ff-fresh" {
		t.Fatalf("external clear was resurrected on subsequent add: %+v", diskAfterAdd)
	}

	// Clicking hist_clear clears both in-memory state and history.json on disk.
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "hist_clear", Kind: pluginapi.UIEventClick}, nil); err != nil {
		t.Fatalf("hist_clear: %v", err)
	}
	app.mu.Lock()
	afterClear := len(app.state.History)
	app.mu.Unlock()
	if afterClear != 0 {
		t.Fatalf("expected 0 items in state after hist_clear, got %d", afterClear)
	}
	diskAfterClear := job.NewHistoryStore[job.HistoryEntry](histFile).All()
	if len(diskAfterClear) != 0 {
		t.Fatalf("expected 0 items on disk after hist_clear, got %+v", diskAfterClear)
	}
}
