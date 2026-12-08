package liveui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/seiortech/mtools-sdk/bindiscover"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func (s stubDiscoverer) Discover(_ context.Context, _ bindiscover.Spec) []bindiscover.Candidate {
	return append([]bindiscover.Candidate(nil), s.cands...)
}

func waitDetectDone(t *testing.T, app *App) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		busy := app.state.DetectingFFmpeg
		app.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for FFmpeg auto-detect worker to finish")
}

func createDummyExec(t *testing.T, dir, base string) string {
	t.Helper()
	name := base
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("dummy-exec"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAutoDetectFFmpegZeroOneAndMultipleCandidates(t *testing.T) {
	ctx := context.Background()

	t.Run("0 candidates shows clear V:empty guidance and valid tree", func(t *testing.T) {
		dataDir := t.TempDir()
		app := NewApp(dataDir)
		app.SetDiscoverer(stubDiscoverer{cands: nil})
		t.Cleanup(func() { _ = app.Close(ctx) })

		tr, err := app.Open(ctx, pluginapi.UIOpenParams{
			Tool:     "ffmpeg",
			Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
			Settings: map[string]string{
				pluginapi.SettingPluginDataDir: dataDir,
			},
		}, nil)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if tr.Rev == 0 {
			tr.Rev = 1
		}
		if err := tr.Validate(); err != nil {
			t.Fatalf("initial tree invalid: %v", err)
		}
		// Ensure distinct detect button IDs exist when !HasFFmpeg or in Settings tab.
		if _, ok := findNodeByID(tr.Root, "btn_detect_ffmpeg_settings"); !ok {
			t.Fatalf("expected btn_detect_ffmpeg_settings in Settings tab")
		}

		if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_detect_ffmpeg_settings", Kind: pluginapi.UIEventClick}, nil); err != nil {
			t.Fatalf("Event: %v", err)
		}
		waitDetectDone(t, app)

		app.mu.Lock()
		errMsg := app.state.ErrorMsg
		modalOpen := app.state.DetectModalOpen
		st := app.state
		app.mu.Unlock()

		if modalOpen {
			t.Fatalf("expected DetectModalOpen=false when 0 candidates found")
		}
		if !strings.Contains(errMsg, "No FFmpeg installation found") {
			t.Fatalf("expected clear empty guidance, got %q", errMsg)
		}
		afterTree := RenderTree(st)
		afterTree.Rev = 2
		if err := afterTree.Validate(); err != nil {
			t.Fatalf("tree after 0-candidate detect invalid: %v", err)
		}
	})

	t.Run("1 candidate auto-applies and persists ffmpeg_path + companion ffprobe_path without clobbering settings", func(t *testing.T) {
		dataDir := t.TempDir()
		settingsPath := filepath.Join(dataDir, "settings.json")
		if err := os.WriteFile(settingsPath, []byte(`{"default_container":"mkv","timeline_filmstrip":false}`), 0o600); err != nil {
			t.Fatal(err)
		}
		binDir := filepath.Join(t.TempDir(), "winget-bin")
		ffBin := createDummyExec(t, binDir, "ffmpeg")
		fpBin := createDummyExec(t, binDir, "ffprobe")

		app := NewApp(dataDir)
		app.SetDiscoverer(stubDiscoverer{
			cands: []bindiscover.Candidate{
				{Path: ffBin, CanonicalPath: ffBin, Source: bindiscover.SourceWinGet, Version: "7.1.1"},
			},
		})
		t.Cleanup(func() { _ = app.Close(ctx) })

		if _, err := app.Open(ctx, pluginapi.UIOpenParams{
			Tool:     "ffmpeg",
			Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
			Settings: map[string]string{
				pluginapi.SettingPluginDataDir: dataDir,
				"default_container":            "mkv",
			},
		}, nil); err != nil {
			t.Fatalf("Open: %v", err)
		}

		if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_detect_ffmpeg", Kind: pluginapi.UIEventClick}, nil); err != nil {
			t.Fatalf("Event: %v", err)
		}
		waitDetectDone(t, app)

		app.mu.Lock()
		gotHasFF := app.state.HasFFmpeg
		gotFF := app.state.FFmpegPath
		gotFP := app.state.FFprobePath
		gotVer := app.state.FFmpegVersion
		gotStatus := app.state.StatusMsg
		gotModal := app.state.DetectModalOpen
		app.mu.Unlock()

		if gotModal {
			t.Fatalf("expected modal to stay closed when 1 candidate found")
		}
		if !gotHasFF || gotFF != ffBin || gotFP != fpBin || gotVer != "7.1.1" {
			t.Fatalf("unexpected state after 1-candidate apply: has=%v ff=%q fp=%q ver=%q", gotHasFF, gotFF, gotFP, gotVer)
		}
		if !strings.Contains(gotStatus, "7.1.1") || !strings.Contains(gotStatus, "WinGet") {
			t.Fatalf("expected status to include version and source, got %q", gotStatus)
		}

		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatalf("read persisted settings.json: %v", err)
		}
		var saved map[string]any
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatalf("unmarshal settings.json: %v", err)
		}
		if saved["ffmpeg_path"] != ffBin {
			t.Errorf("saved ffmpeg_path = %v, want %q", saved["ffmpeg_path"], ffBin)
		}
		if saved["ffprobe_path"] != fpBin {
			t.Errorf("saved ffprobe_path = %v, want %q", saved["ffprobe_path"], fpBin)
		}
		if saved["default_container"] != "mkv" || saved["timeline_filmstrip"] != false {
			t.Errorf("existing settings keys were clobbered: %+v", saved)
		}
	})

	t.Run(">1 candidates opens modal with long paths and duplicate labels, supports select, apply, cancel, and Escape", func(t *testing.T) {
		dataDir := t.TempDir()
		deepDir := filepath.Join(t.TempDir(), strings.Repeat("winget_package_segment_", 6), "bin")
		bin1 := createDummyExec(t, deepDir, "ffmpeg")
		bin2Dir := filepath.Join(t.TempDir(), "scoop-bin")
		bin2 := createDummyExec(t, bin2Dir, "ffmpeg")
		fp2 := createDummyExec(t, bin2Dir, "ffprobe")

		app := NewApp(dataDir)
		app.SetDiscoverer(stubDiscoverer{
			cands: []bindiscover.Candidate{
				// Same version & source label to exercise duplicate label disambiguation + >128B path.
				{Path: bin1, CanonicalPath: bin1, Source: bindiscover.SourceWinGet, Version: "7.1.1"},
				{Path: bin2, CanonicalPath: bin2, Source: bindiscover.SourceWinGet, Version: "7.1.1"},
			},
		})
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

		// Trigger detect -> opens modal.
		if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_detect_ffmpeg_settings", Kind: pluginapi.UIEventClick}, nil); err != nil {
			t.Fatalf("Event detect: %v", err)
		}
		waitDetectDone(t, app)

		app.mu.Lock()
		st := app.state
		app.mu.Unlock()
		if !st.DetectModalOpen || len(st.DetectCandidates) != 2 || st.DetectSelectedIdx != 0 {
			t.Fatalf("expected DetectModalOpen=true with 2 candidates, got open=%v len=%d idx=%d", st.DetectModalOpen, len(st.DetectCandidates), st.DetectSelectedIdx)
		}

		modalTree := RenderTree(st)
		modalTree.Rev = 2
		if err := modalTree.Validate(); err != nil {
			t.Fatalf("modal tree with >128B path & duplicate labels failed Validate: %v", err)
		}
		dlgNode, ok := findNodeByID(modalTree.Root, "detect_binary_dialog")
		if !ok {
			t.Fatalf("expected detect_binary_dialog in rendered tree")
		}
		dp, err := pluginapi.DecodeProps[pluginapi.UIDialogProps](dlgNode)
		if err != nil || !dp.Open || dp.Blocking {
			t.Fatalf("expected dismissible open dialog, got dp=%+v err=%v", dp, err)
		}

		// Select second option via dropdown.
		if err := app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "detect_binary_select", Kind: pluginapi.UIEventSelect, Value: "1"}, nil); err != nil {
			t.Fatalf("select event: %v", err)
		}
		app.mu.Lock()
		selIdx := app.state.DetectSelectedIdx
		app.mu.Unlock()
		if selIdx != 1 {
			t.Fatalf("expected DetectSelectedIdx=1, got %d", selIdx)
		}

		// Apply chosen option.
		if err := app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "btn_detect_apply", Kind: pluginapi.UIEventClick}, nil); err != nil {
			t.Fatalf("apply event: %v", err)
		}
		app.mu.Lock()
		gotOpen := app.state.DetectModalOpen
		gotFF := app.state.FFmpegPath
		gotFP := app.state.FFprobePath
		app.mu.Unlock()
		if gotOpen {
			t.Fatalf("expected modal closed after apply")
		}
		if gotFF != bin2 || gotFP != fp2 {
			t.Fatalf("expected applied candidate bin2 (%q / %q), got ff=%q fp=%q", bin2, fp2, gotFF, gotFP)
		}

		// Re-open and test Cancel, UIEventClose, and Escape dismissal.
		dismissCases := []struct {
			name string
			ev   pluginapi.UIEvent
		}{
			{"Cancel button", pluginapi.UIEvent{Rev: 10, Node: "btn_detect_cancel", Kind: pluginapi.UIEventClick}},
			{"Dialog UIEventClose", pluginapi.UIEvent{Rev: 11, Node: "detect_binary_dialog", Kind: pluginapi.UIEventClose}},
			{"Escape shortcut", pluginapi.UIEvent{Rev: 12, Node: "root", Kind: pluginapi.UIEventShortcut, Value: "Escape"}},
		}
		for _, dc := range dismissCases {
			if err := app.Event(ctx, pluginapi.UIEvent{Rev: 9, Node: "btn_detect_ffmpeg_settings", Kind: pluginapi.UIEventClick}, nil); err != nil {
				t.Fatalf("%s reopen: %v", dc.name, err)
			}
			waitDetectDone(t, app)
			if err := app.Event(ctx, dc.ev, nil); err != nil {
				t.Fatalf("%s dismiss: %v", dc.name, err)
			}
			app.mu.Lock()
			stillOpen := app.state.DetectModalOpen
			app.mu.Unlock()
			if stillOpen {
				t.Errorf("%s failed to close detect modal", dc.name)
			}
		}
	})
}

func (blockingDiscoverer) Discover(ctx context.Context, _ bindiscover.Spec) []bindiscover.Candidate {
	<-ctx.Done()
	return nil
}

func TestAutoDetectFFmpegTimeoutUnfreezesUI(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	app := NewApp(dataDir)
	app.SetDiscoverer(blockingDiscoverer{})
	app.mu.Lock()
	app.detectTimeout = 30 * time.Millisecond
	app.mu.Unlock()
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

	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_detect_ffmpeg_settings", Kind: pluginapi.UIEventClick}, nil); err != nil {
		t.Fatalf("Event detect: %v", err)
	}
	// Capture render timestamp right after click before timeout fires.
	app.mu.Lock()
	beforeRender := app.lastRender
	app.mu.Unlock()

	waitDetectDone(t, app)

	// Give renderTree (called right after unlock) a brief window to finish.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		after := app.lastRender
		app.mu.Unlock()
		if !after.Equal(beforeRender) || after.After(beforeRender) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	app.mu.Lock()
	stillBusy := app.state.DetectingFFmpeg
	errMsg := app.state.ErrorMsg
	st := app.state
	app.mu.Unlock()

	if stillBusy {
		t.Fatalf("expected DetectingFFmpeg=false after timeout")
	}
	if !strings.Contains(strings.ToLower(errMsg), "timed out") {
		t.Fatalf("expected timeout guidance in ErrorMsg, got %q", errMsg)
	}
	tr := RenderTree(st)
	tr.Rev = 2
	if err := tr.Validate(); err != nil {
		t.Fatalf("tree after timeout invalid: %v", err)
	}
	btn, ok := findNodeByID(tr.Root, "btn_detect_ffmpeg_settings")
	if !ok {
		t.Fatalf("expected btn_detect_ffmpeg_settings after timeout")
	}
	bp, err := pluginapi.DecodeProps[pluginapi.UIButtonProps](btn)
	if err != nil || bp.Disabled || bp.Label != "Auto-Detect" {
		t.Fatalf("expected re-enabled Auto-Detect button after timeout, got %+v err=%v", bp, err)
	}
}
