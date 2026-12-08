package liveui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func TestTimelineMath(t *testing.T) {
	ns, ne := ApplyHandleDrag("trim_start", 180, 0, 100, 100, 360)
	if ns <= 0 || ne != 100 {
		t.Fatalf("unexpected start drag result: ns=%v ne=%v", ns, ne)
	}
	ws, we := ApplyWindowDrag(100, 10, 30, 100, 400)
	if we-ws != 20 {
		t.Fatalf("expected preserved span 20s, got %v", we-ws)
	}
	pt := ApplyPlayheadDrag(200, 100, 400)
	if pt <= 49 || pt >= 53 {
		t.Fatalf("unexpected playhead drag result: %v", pt)
	}
	if got := FormatTimecodePrecise(65.4); got != "01:05.4" {
		t.Fatalf("FormatTimecodePrecise(65.4) = %q, want 01:05.4", got)
	}

	tlNode := BuildTimelineNode(600, 100, 10, 80, 40, "ff_trim_strip_1.jpg", []engine.ChapterInfo{{ID: 1, StartSec: 25}}, nil, true, false)
	if tlNode.ID != "trim_frame" || len(tlNode.Children) != 1 || tlNode.Children[0].ID != "trim_stack" {
		t.Fatalf("expected trim_frame wrapping trim_stack, got %q", tlNode.ID)
	}
	stackNode := tlNode.Children[0]
	canvasNode := stackNode.Children[0]
	cp, err := pluginapi.DecodeProps[pluginapi.UICanvasProps](canvasNode)
	if err != nil {
		t.Fatalf("decode trim_canvas props: %v", err)
	}
	if cp.BorderWidth != 0 || cp.Surface != "ground" {
		t.Fatalf("expected trim_canvas border_width=0 surface=ground inside trim_frame, got border=%d surface=%q", cp.BorderWidth, cp.Surface)
	}
	if cp.BindVideo != "video_player" || cp.BindDuration != 100 || cp.BindPos != 40 || cp.BindMin != 10 || cp.BindMax != 80 || cp.PlayheadWidth != 4 || !cp.Clickable {
		t.Fatalf("expected trim_canvas bound to video_player with BindMin=10 BindMax=80 PlayheadWidth=4, got %+v", cp)
	}
	if len(cp.Ops) == 0 || cp.Ops[0].Kind != "image" || cp.Ops[0].Fit != "fill" {
		t.Fatalf("expected first op to be full-bleed image with Fit=fill, got %+v", cp.Ops)
	}
	var scrimCount int
	for _, op := range cp.Ops {
		if op.Kind == "line" {
			t.Fatalf("expected vertical rect op instead of line for chapter markers")
		}
		if op.Token == "ink" {
			t.Fatalf("expected outside-range mask to use scrim instead of opaque ink")
		}
		if op.Token == "scrim" {
			scrimCount++
		}
	}
	if scrimCount != 2 {
		t.Fatalf("expected 2 scrim ops for trimmed [10,80] range, got %d", scrimCount)
	}
	winNode, hasWin := findNodeByID(stackNode, "trim_window")
	if !hasWin {
		t.Fatalf("expected trim_window on trimmed timeline")
	}
	wp, err := pluginapi.DecodeProps[pluginapi.UIDraggableProps](winNode)
	if err != nil || wp.Y != 0 || wp.Height != 10 {
		t.Fatalf("expected top-rail trim_window at Y=0 Height=10, got %+v err=%v", wp, err)
	}
	if _, hasPH := findNodeByID(stackNode, "playhead"); hasPH {
		t.Fatalf("expected separate playhead draggable removed in favor of trim_canvas scrubbing")
	}

	untrimmed := BuildTimelineNode(600, 100, 0, 100, 40, "", nil, nil, true, false)
	if _, hasWinUntrimmed := findNodeByID(untrimmed, "trim_window"); hasWinUntrimmed {
		t.Fatalf("expected untrimmed timeline to omit trim_window so full canvas scrubs freely")
	}
}

func TestModeSeparationDeckToggleAndPlayheadClamp(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()
	ctx := context.Background()

	// 1. Empty mode omits timeline_deck and btn_top_deck_toggle
	emptyTree := RenderTree(app.state)
	emptyTree.Rev = 1
	if _, hasDeck := findNodeByID(emptyTree.Root, "timeline_deck"); hasDeck {
		t.Fatalf("expected empty state to omit timeline_deck")
	}
	if _, hasTopToggle := findNodeByID(emptyTree.Root, "btn_top_deck_toggle"); hasTopToggle {
		t.Fatalf("expected empty state to omit btn_top_deck_toggle")
	}

	// 2. Load Video A in Convert and Video B in Trim & Merge
	convPath := sampleTestPath(t, "convert_a.mp4")
	trimPath := sampleTestPath(t, "trim_b.mp4")
	framesPath := sampleTestPath(t, "frames_c.mp4")
	app.mu.Lock()
	app.state.HasFFmpeg = true
	conv := app.state.SessionFor(engine.ModeConvert)
	conv.InputFiles = []string{convPath}
	conv.Probe = sampleVideoProbe(convPath)
	conv.PreviewLoaded = true
	conv.PlayheadSec = 12
	conv.IsPlaying = true

	trim := app.state.SessionFor(engine.ModeTrim)
	trim.InputFiles = []string{trimPath}
	trim.Probe = sampleVideoProbe(trimPath)
	trim.PreviewLoaded = true
	trim.StartSec = 20
	trim.EndSec = 50
	trim.PlayheadSec = 30
	trim.StartText = FormatTimestamp(20)
	trim.EndText = FormatTimestamp(50)

	frames := app.state.SessionFor(engine.ModeFrames)
	frames.InputFiles = []string{framesPath}
	frames.Probe = sampleVideoProbe(framesPath)
	frames.PreviewLoaded = true
	frames.StartSec = 10
	frames.EndSec = 40
	frames.PlayheadSec = 25
	app.mu.Unlock()

	// Convert renders playback_canvas only (no trim_start, trim_end, btn_add_clip)
	convTree := RenderTree(app.state)
	convTree.Rev = 2
	if err := convTree.Validate(); err != nil {
		t.Fatalf("convert tree invalid: %v", err)
	}
	if _, ok := findNodeByID(convTree.Root, "playback_canvas"); !ok {
		t.Fatalf("expected playback_canvas in convert mode")
	}
	for _, unexpected := range []string{"trim_canvas", "trim_start", "trim_end", "btn_add_clip"} {
		if _, ok := findNodeByID(convTree.Root, unexpected); ok {
			t.Fatalf("convert mode must not render %q", unexpected)
		}
	}

	// 3. Toggle deck collapse and expand via btn_deck_toggle
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "btn_deck_toggle", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if !app.state.DeckCollapsed {
		app.mu.Unlock()
		t.Fatalf("expected DeckCollapsed=true after btn_deck_toggle")
	}
	collapsedTree := RenderTree(app.state)
	app.mu.Unlock()
	collapsedTree.Rev = 3
	if err := collapsedTree.Validate(); err != nil {
		t.Fatalf("collapsed tree invalid: %v", err)
	}
	if _, ok := findNodeByID(collapsedTree.Root, "playback_canvas"); ok {
		t.Fatalf("collapsed deck must hide playback_canvas")
	}
	if _, ok := findNodeByID(collapsedTree.Root, "btn_play_pause"); !ok {
		t.Fatalf("collapsed deck must keep btn_play_pause")
	}
	if _, ok := findNodeByID(collapsedTree.Root, "btn_deck_toggle"); !ok {
		t.Fatalf("collapsed deck must keep btn_deck_toggle")
	}

	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "btn_deck_toggle", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if app.state.DeckCollapsed {
		app.mu.Unlock()
		t.Fatalf("expected DeckCollapsed=false after second btn_deck_toggle")
	}
	app.mu.Unlock()

	// 4. Switch to Audio & Subs -> must be empty (no shared video from Convert) and Convert must pause
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 4, Node: "mode_tabs", Kind: pluginapi.UIEventSelect, Value: engine.ModeStreams}, nil)
	app.mu.Lock()
	if conv.IsPlaying {
		app.mu.Unlock()
		t.Fatalf("expected Convert playback to pause when switching modes")
	}
	if app.state.CurrentSession().Probe != nil {
		app.mu.Unlock()
		t.Fatalf("expected Audio & Subs to start empty without Convert's video")
	}
	streamsTree := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(streamsTree.Root, "timeline_deck"); ok {
		t.Fatalf("expected empty Audio & Subs mode to omit timeline_deck")
	}

	// 5. Switch to GIF & Frames -> has trim_canvas without btn_add_clip
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 5, Node: "mode_tabs", Kind: pluginapi.UIEventSelect, Value: engine.ModeFrames}, nil)
	app.mu.Lock()
	framesTree := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(framesTree.Root, "trim_canvas"); !ok {
		t.Fatalf("expected trim_canvas in GIF & Frames mode")
	}
	if _, ok := findNodeByID(framesTree.Root, "btn_add_clip"); ok {
		t.Fatalf("GIF & Frames mode must not render btn_add_clip")
	}

	// 6. Switch to Trim & Merge -> verify strict playhead clamping in [20, 50]
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 6, Node: "mode_tabs", Kind: pluginapi.UIEventSelect, Value: engine.ModeTrim}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 7, Node: "btn_skip_back", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 8, Node: "btn_skip_back", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 9, Node: "btn_skip_back", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if trim.PlayheadSec != 20 {
		app.mu.Unlock()
		t.Fatalf("expected playhead clamped at StartSec=20, got %v", trim.PlayheadSec)
	}
	app.mu.Unlock()

	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 10, Node: "btn_jump_out", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 11, Node: "btn_skip_fwd", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if trim.PlayheadSec != 50 {
		app.mu.Unlock()
		t.Fatalf("expected playhead clamped at EndSec=50, got %v", trim.PlayheadSec)
	}
	// Clicking play at EndSec must replay from StartSec=20
	trim.PlayEnded = true
	app.mu.Unlock()
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 12, Node: "btn_play_pause", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if !trim.IsPlaying || trim.PlayheadSec != 20 {
		app.mu.Unlock()
		t.Fatalf("expected Replay at EndSec to restart from StartSec=20, got playing=%v pos=%v", trim.IsPlaying, trim.PlayheadSec)
	}
	app.mu.Unlock()

	// 7. Queue is shared across modes
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 13, Node: "btn_add_queue", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 14, Node: "mode_tabs", Kind: pluginapi.UIEventSelect, Value: engine.ModeConvert}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 15, Node: "btn_add_queue", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if len(app.state.QueueItems) != 2 {
		app.mu.Unlock()
		t.Fatalf("expected shared queue with 2 items across modes, got %d", len(app.state.QueueItems))
	}
	app.mu.Unlock()
}

func TestQueueRemoveAndRetryNoDeadlock(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()
	ctx := context.Background()

	id1 := app.queueMgr.Add("a.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/a.mp4"}}, engine.CommandPlan{})
	id2 := app.queueMgr.Add("b.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/b.mp4"}}, engine.CommandPlan{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "q_remove_" + id1, Kind: pluginapi.UIEventClick}, nil)
		_ = app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "btn_retry_failed", Kind: pluginapi.UIEventClick}, nil)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("deadlock in q_remove_ / btn_retry_failed")
	}

	items, _ := app.queueMgr.Snapshot()
	if len(items) != 1 || items[0].ID != id2 {
		t.Fatalf("expected only %s remaining, got %+v", id2, items)
	}
}

func TestFileRemoveBeforeActiveUpdatesIndex(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()

	onePath := sampleTestPath(t, "one.mp4")
	twoPath := sampleTestPath(t, "two.mp4")
	threePath := sampleTestPath(t, "three.mp4")
	app.mu.Lock()
	ms := app.state.SessionFor(engine.ModeConvert)
	ms.InputFiles = []string{onePath, twoPath, threePath}
	ms.ActiveFileIdx = 2
	ms.Probe = sampleVideoProbe(threePath)
	app.mu.Unlock()

	_ = app.Event(context.Background(), pluginapi.UIEvent{Rev: 1, Node: "file_remove_0", Kind: pluginapi.UIEventClick}, nil)

	app.mu.Lock()
	defer app.mu.Unlock()
	if ms.ActiveFileIdx != 1 || ms.InputFiles[ms.ActiveFileIdx] != threePath {
		t.Fatalf("expected ActiveFileIdx=1 pointing to %s, got idx=%d files=%v", threePath, ms.ActiveFileIdx, ms.InputFiles)
	}
}

func TestFrameIntervalOneSecondBannerAndDisabledControls(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()

	app.mu.Lock()
	app.state.HasFFmpeg = false
	app.state.ErrorMsg = "Something failed"
	app.state.Mode = engine.ModeFrames
	app.state.Opts.FramesOp = "extract_frames"
	app.state.Opts.FrameIntervalSec = 1
	app.state.QueueItems = []queue.Item{{ID: "ff1", Title: "a.mp4", Status: queue.StatusQueued}}
	tr := RenderTree(app.state)
	app.mu.Unlock()
	tr.Rev = 1
	if err := tr.Validate(); err != nil {
		t.Fatalf("tree invalid: %v", err)
	}

	needBtn, ok := findNodeByID(tr.Root, "need_ffmpeg_btn")
	if !ok {
		t.Fatalf("expected need_ffmpeg_btn")
	}
	bp, _ := pluginapi.DecodeProps[pluginapi.UIButtonProps](needBtn)
	if bp.HostAction != "" {
		t.Fatalf("expected need_ffmpeg_btn to omit unwired HostAction, got %q", bp.HostAction)
	}

	errBanner, ok := findNodeByID(tr.Root, "err_banner")
	if !ok {
		t.Fatalf("expected err_banner")
	}
	cp, _ := pluginapi.DecodeProps[pluginapi.UIContainerProps](errBanner)
	if cp.Surface != "paper" || cp.BorderToken != "danger" {
		t.Fatalf("expected dark-safe paper surface + danger border on err_banner, got surface=%q border=%q", cp.Surface, cp.BorderToken)
	}

	frInt, ok := findNodeByID(tr.Root, "fr_interval")
	if !ok {
		t.Fatalf("expected fr_interval")
	}
	sp, _ := pluginapi.DecodeProps[pluginapi.UISelectProps](frInt)
	if sp.Value != "1" {
		t.Fatalf("expected fr_interval value=1 preserved, got %q", sp.Value)
	}
}

func TestQueueAndFooterRevealSafeShellPathGuard(t *testing.T) {
	validOut := filepath.Join(t.TempDir(), "output.mp4")
	tooLongOut := filepath.Join(t.TempDir(), strings.Repeat("a", 1100)+".mp4")
	uncleanOut := validOut + string(filepath.Separator) + "."

	s := State{
		ViewportW: 1180,
		ViewportH: 760,
		ActiveTab: "queue",
		Mode:      engine.ModeConvert,
		HasFFmpeg: true,
		QueueItems: []queue.Item{
			{ID: "q_rel", Status: queue.StatusDone, Title: "Relative", Outputs: []string{"relative/out.mp4"}},
			{ID: "q_long", Status: queue.StatusDone, Title: "TooLong", Outputs: []string{tooLongOut}},
			{ID: "q_unclean", Status: queue.StatusDone, Title: "Unclean", Outputs: []string{uncleanOut}},
			{ID: "q_ok", Status: queue.StatusDone, Title: "Valid", Outputs: []string{validOut}},
		},
	}

	tr := RenderTree(s)
	tr.Rev = 1
	if err := tr.Validate(); err != nil {
		t.Fatalf("tree with invalid/unclean/long queue outputs must remain valid: %v", err)
	}

	if _, ok := findNodeByID(tr.Root, "q_reveal_q_rel"); ok {
		t.Errorf("relative output path must not emit q_reveal button")
	}
	if _, ok := findNodeByID(tr.Root, "q_reveal_q_long"); ok {
		t.Errorf(">1024B output path must not emit q_reveal button")
	}
	// Unclean path is normalized by SafeShellPath and rendered safely.
	if btn, ok := findNodeByID(tr.Root, "q_reveal_q_unclean"); !ok {
		t.Errorf("unclean absolute path should normalize via SafeShellPath")
	} else {
		bp, err := pluginapi.DecodeProps[pluginapi.UIButtonProps](btn)
		if err != nil || bp.ShellAction != pluginapi.ShellActionReveal || bp.ShellPath != validOut {
			t.Errorf("unexpected unclean reveal props: %+v err=%v", bp, err)
		}
	}
	if btn, ok := findNodeByID(tr.Root, "btn_reveal_last"); !ok {
		t.Errorf("expected btn_reveal_last for valid output")
	} else {
		bp, err := pluginapi.DecodeProps[pluginapi.UIButtonProps](btn)
		if err != nil || bp.ShellAction != pluginapi.ShellActionReveal || bp.ShellPath != validOut {
			t.Errorf("unexpected footer reveal props: %+v err=%v", bp, err)
		}
	}
}
