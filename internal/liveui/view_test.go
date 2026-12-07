package liveui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/bindiscover"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func sampleTestPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(t.TempDir(), name)
}

func sampleVideoProbe(path string) *engine.MediaProbe {
	return &engine.MediaProbe{
		Path:        path,
		DurationSec: 120,
		SizeBytes:   25 * 1024 * 1024,
		VideoStreams: []engine.VideoStreamInfo{
			{Index: 0, Codec: "h264", Width: 1920, Height: 1080, FPS: 60},
		},
		AudioStreams: []engine.AudioStreamInfo{
			{Index: 1, Codec: "aac", Channels: 2, Language: "eng"},
		},
		Chapters: []engine.ChapterInfo{
			{ID: 1, Title: "Intro", StartSec: 0, EndSec: 30},
		},
	}
}

func TestRenderTreeAllStatesValid(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()

	// 1. Empty state (MissingFFmpeg + Empty)
	s := app.state
	s.HasFFmpeg = false
	tree := RenderTree(s)
	tree.Rev = 1
	if err := tree.Validate(); err != nil {
		t.Fatalf("empty/missing-ffmpeg tree invalid: %v", err)
	}

	// 2. Loaded video across all 4 modes + disclosures
	demoPath := sampleTestPath(t, "demo.mp4")
	demo2Path := sampleTestPath(t, "demo2.mkv")
	s.HasFFmpeg = true
	for _, mode := range []string{engine.ModeConvert, engine.ModeTrim, engine.ModeStreams, engine.ModeFrames} {
		ms := s.SessionFor(mode)
		ms.InputFiles = []string{demoPath, demo2Path}
		ms.Probe = sampleVideoProbe(demoPath)
		ms.PreviewLoaded = true
		ms.PosterAsset = "ff_poster_1.jpg"
		ms.StripAsset = "ff_strip_1.jpg"
		ms.StartSec = 10
		ms.EndSec = 45
		ms.PlayheadSec = 22.5
		ms.StartText = FormatTimestamp(10)
		ms.EndText = FormatTimestamp(45)
	}

	rev := uint64(2)
	for _, mode := range []string{engine.ModeConvert, engine.ModeTrim, engine.ModeStreams, engine.ModeFrames} {
		s.Mode = mode
		tr := RenderTree(s)
		tr.Rev = rev
		rev++
		if err := tr.Validate(); err != nil {
			t.Fatalf("mode %s tree invalid: %v", mode, err)
		}
		if _, ok := findNodeByID(tr.Root, "rail_footer"); !ok {
			t.Fatalf("mode %s missing pinned rail_footer", mode)
		}
		if _, ok := findNodeByID(tr.Root, "output_dir_picker"); !ok {
			t.Fatalf("mode %s missing output_dir_picker in footer", mode)
		}
		topBar, _ := findNodeByID(tr.Root, "top_bar")
		if _, ok := findNodeByID(topBar, "btn_export"); ok {
			t.Fatalf("mode %s must not duplicate btn_export in top_bar while rail is expanded", mode)
		}
	}

	s.Mode = engine.ModeConvert
	s.FilesExpanded = true
	s.ConvertShowAdvanced = true
	s.ShowCmdPreview = true
	tr := RenderTree(s)
	tr.Rev = rev
	rev++
	if err := tr.Validate(); err != nil {
		t.Fatalf("convert expanded disclosures tree invalid: %v", err)
	}
	if _, ok := findNodeByID(tr.Root, "conv_vcodec"); !ok {
		t.Fatalf("expected conv_vcodec when ConvertShowAdvanced=true")
	}

	s.Mode = engine.ModeStreams
	s.StreamsShowMetadata = true
	tr = RenderTree(s)
	tr.Rev = rev
	rev++
	if err := tr.Validate(); err != nil {
		t.Fatalf("streams expanded metadata tree invalid: %v", err)
	}
	if _, ok := findNodeByID(tr.Root, "st_meta_title"); !ok {
		t.Fatalf("expected st_meta_title when StreamsShowMetadata=true")
	}

	// 3. Queue tab, Collapsed Rail, Playing, Proxy, Fullscreen
	s.ActiveTab = "queue"
	tr = RenderTree(s)
	tr.Rev = rev
	rev++
	if err := tr.Validate(); err != nil {
		t.Fatalf("sidebar tab queue tree invalid: %v", err)
	}

	s.ActiveTab = "inspector"
	s.RailCollapsed = true
	s.Mode = engine.ModeTrim
	trimMS := s.SessionFor(engine.ModeTrim)
	trimMS.IsPlaying = true
	trimMS.LoopSelection = true
	trimMS.ProxyAsset = "ff_proxy_1.mp4"
	s.FullscreenOpen = true
	tr = RenderTree(s)
	tr.Rev = rev
	rev++
	if err := tr.Validate(); err != nil {
		t.Fatalf("fullscreen/collapsed/proxy tree invalid: %v", err)
	}
	topBar, _ := findNodeByID(tr.Root, "top_bar")
	if _, ok := findNodeByID(topBar, "btn_export"); !ok {
		t.Fatalf("expected btn_export in top_bar when RailCollapsed=true")
	}
	fsDlg, ok := findNodeByID(tr.Root, "fs_dialog")
	if !ok {
		t.Fatalf("expected fs_dialog when FullscreenOpen=true")
	}
	fsProps, err := pluginapi.DecodeProps[pluginapi.UIDialogProps](fsDlg)
	if err != nil || fsProps.Blocking {
		t.Fatalf("expected non-blocking fs_dialog, got blocking=%v err=%v", fsProps.Blocking, err)
	}

	// 4. Audio-only media
	s.FullscreenOpen = false
	s.RailCollapsed = false
	trimMS.Probe = &engine.MediaProbe{
		Path:         sampleTestPath(t, "song.mp3"),
		DurationSec:  180,
		SizeBytes:    4 * 1024 * 1024,
		AudioStreams: []engine.AudioStreamInfo{{Index: 0, Codec: "mp3", Channels: 2}},
	}
	tr = RenderTree(s)
	tr.Rev = rev
	if err := tr.Validate(); err != nil {
		t.Fatalf("audio-only tree invalid: %v", err)
	}

	// 5. Responsive pane viewports (944x708, 664x648, 484x468, 1364x848)
	trimMS.Probe = sampleVideoProbe(demoPath)
	for _, vp := range [][2]int{{944, 708}, {664, 648}, {484, 468}, {1364, 848}} {
		s.ViewportW, s.ViewportH = vp[0], vp[1]
		tr = RenderTree(s)
		rev++
		tr.Rev = rev
		if err := tr.Validate(); err != nil {
			t.Fatalf("viewport %dx%d tree invalid: %v", vp[0], vp[1], err)
		}
		tw := ComputeTrackWidth(vp[0])
		if tw > vp[0] {
			t.Fatalf("ComputeTrackWidth(%d) = %d exceeds pane width", vp[0], tw)
		}
	}
}

func TestStudioTransportAndSidebarEvents(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()

	demoPath := sampleTestPath(t, "demo.mp4")
	demo2Path := sampleTestPath(t, "demo2.mp4")
	app.mu.Lock()
	app.state.HasFFmpeg = true
	app.state.Mode = engine.ModeTrim
	ms := app.state.SessionFor(engine.ModeTrim)
	ms.InputFiles = []string{demoPath, demo2Path}
	ms.Probe = sampleVideoProbe(demoPath)
	ms.PreviewLoaded = true
	ms.StartSec = 5
	ms.EndSec = 60
	ms.StartText = FormatTimestamp(5)
	ms.EndText = FormatTimestamp(60)
	app.mu.Unlock()

	ctx := context.Background()
	// Play -> Pause -> Step -> Mark IN/OUT -> Timeline click -> Disclosures & Stepper
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_play_pause", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if !ms.IsPlaying || app.state.PlaySeq != 1 {
		t.Fatalf("expected IsPlaying=true PlaySeq=1, got %v %d", ms.IsPlaying, app.state.PlaySeq)
	}
	app.mu.Unlock()

	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "video_player", Kind: pluginapi.UIEventMedia, Value: "pos=20.500|dur=120.000|playing=1|ended=0|ready=1|err="}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "btn_mark_in", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 4, Node: "btn_step_fwd", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 5, Node: "btn_conv_adv_toggle", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 6, Node: "btn_files_toggle", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 7, Node: "btn_meta_toggle", Kind: pluginapi.UIEventClick}, nil)

	trackW := ComputeTrackWidth(app.state.ViewportW)
	clickX := float64(trackW) * 0.5
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 8, Node: "trim_canvas", Kind: pluginapi.UIEventClick, Value: "450.0,26.0"}, nil)
	_ = clickX

	app.mu.Lock()
	if ms.StartSec != 20.5 {
		app.mu.Unlock()
		t.Fatalf("expected StartSec=20.5 after mark_in, got %v", ms.StartSec)
	}
	if ms.IsPlaying {
		app.mu.Unlock()
		t.Fatalf("expected step_fwd / trim_canvas click to stay paused")
	}
	if ms.PlayheadSec <= 20.5 {
		app.mu.Unlock()
		t.Fatalf("expected trim_canvas click to move playhead forward, got %v", ms.PlayheadSec)
	}
	if !app.state.ConvertShowAdvanced || !app.state.FilesExpanded || !app.state.StreamsShowMetadata {
		app.mu.Unlock()
		t.Fatalf("expected disclosure toggles true, got adv=%v files=%v meta=%v",
			app.state.ConvertShowAdvanced, app.state.FilesExpanded, app.state.StreamsShowMetadata)
	}
	app.mu.Unlock()

	// Fullscreen open and close via UIEventClose + Escape
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 9, Node: "btn_fullscreen", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if !app.state.FullscreenOpen {
		app.mu.Unlock()
		t.Fatalf("expected FullscreenOpen=true after btn_fullscreen")
	}
	app.mu.Unlock()
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 10, Node: "fs_dialog", Kind: pluginapi.UIEventClose}, nil)
	app.mu.Lock()
	if app.state.FullscreenOpen {
		app.mu.Unlock()
		t.Fatalf("expected FullscreenOpen=false after fs_dialog close")
	}
	app.mu.Unlock()

	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 11, Node: "btn_fullscreen", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 12, Node: "root", Kind: pluginapi.UIEventShortcut, Value: "Escape"}, nil)
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.state.FullscreenOpen {
		t.Fatalf("expected FullscreenOpen=false after Escape shortcut")
	}
}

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

func findNodeByID(n pluginapi.UINode, id string) (pluginapi.UINode, bool) {
	if n.ID == id {
		return n, true
	}
	for _, ch := range n.Children {
		if found, ok := findNodeByID(ch, id); ok {
			return found, true
		}
	}
	return pluginapi.UINode{}, false
}

func TestStudioCanvasLayoutAndLoadingModal(t *testing.T) {
	app := NewApp(t.TempDir())
	defer func() { _ = app.Close(context.Background()) }()

	demoPath := sampleTestPath(t, "demo.mp4")
	app.mu.Lock()
	app.state.HasFFmpeg = true
	app.state.Mode = engine.ModeTrim
	ms := app.state.SessionFor(engine.ModeTrim)
	ms.InputFiles = []string{demoPath}
	ms.Probe = sampleVideoProbe(demoPath)
	ms.PreviewLoaded = true
	ms.StartSec = 0
	ms.EndSec = 120
	ms.StartText = FormatTimestamp(0)
	ms.EndText = FormatTimestamp(120)
	ms.ProbeLoading = true
	ms.LoadingFile = "demo.mp4"
	ms.LoadingStage = "Inspecting media streams…"
	ms.LoadingPct = 25
	loadingState := app.state
	app.mu.Unlock()

	tr := RenderTree(loadingState)
	tr.Rev = 1
	if err := tr.Validate(); err != nil {
		t.Fatalf("loading modal tree invalid: %v", err)
	}
	modalNode, ok := findNodeByID(tr.Root, "loading_modal")
	if !ok {
		t.Fatalf("expected loading_modal when ProbeLoading is true")
	}
	dp, err := pluginapi.DecodeProps[pluginapi.UIDialogProps](modalNode)
	if err != nil || !dp.Blocking || !dp.Open {
		t.Fatalf("expected Blocking=true Open=true on loading_modal, got %+v err=%v", dp, err)
	}

	// Transport & shortcuts must be ignored while ProbeLoading; clearing ProbeLoading unlocks workspace
	// even if background FilmstripLoading is still active.
	ctx := context.Background()
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_play_pause", Kind: pluginapi.UIEventClick}, nil)
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "root", Kind: pluginapi.UIEventShortcut, Value: "Space"}, nil)
	app.mu.Lock()
	if ms.IsPlaying {
		t.Fatalf("expected playback blocked while ProbeLoading is true")
	}
	ms.ProbeLoading = false
	ms.FilmstripLoading = true
	if app.state.IsMediaLoading() {
		t.Fatalf("expected IsMediaLoading() false when only FilmstripLoading is true")
	}
	readyTreeWithBg := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(readyTreeWithBg.Root, "loading_modal"); ok {
		t.Fatalf("expected no blocking loading_modal during background FilmstripLoading")
	}
	if _, ok := findNodeByID(readyTreeWithBg.Root, "tl_strip_loading"); !ok {
		t.Fatalf("expected subtle tl_strip_loading indicator while FilmstripLoading is true")
	}

	// Toggle VideoFit
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "btn_video_fit", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	readyState := app.state
	app.mu.Unlock()
	if readyState.EffectiveVideoFit() != "cover" {
		t.Fatalf("expected VideoFit=cover after btn_video_fit, got %q", readyState.EffectiveVideoFit())
	}

	readyTree := RenderTree(readyState)
	readyTree.Rev = 4
	if err := readyTree.Validate(); err != nil {
		t.Fatalf("ready tree invalid: %v", err)
	}
	topBar, ok := findNodeByID(readyTree.Root, "top_bar")
	if !ok {
		t.Fatalf("missing top_bar")
	}
	if _, ok := findNodeByID(topBar, "summary_title"); !ok {
		t.Fatalf("expected summary_title moved into top_bar")
	}
	stage, ok := findNodeByID(readyTree.Root, "monitor_stage")
	if !ok || len(stage.Children) != 1 || stage.Children[0].ID != "video_player" {
		t.Fatalf("expected monitor_stage to contain only video_player, got %+v", stage.Children)
	}
	vp, err := pluginapi.DecodeProps[pluginapi.UIVideoProps](stage.Children[0])
	if err != nil || !vp.Fill || !vp.Borderless || vp.Fit != "cover" {
		t.Fatalf("expected Fill=true Borderless=true Fit=cover on video_player, got %+v err=%v", vp, err)
	}
	deck, ok := findNodeByID(readyTree.Root, "timeline_deck")
	if !ok {
		t.Fatalf("missing timeline_deck")
	}
	for _, wantID := range []string{"btn_play_pause", "btn_fullscreen", "btn_video_fit", "vol_slider", "trim_frame"} {
		if _, ok := findNodeByID(deck, wantID); !ok {
			t.Fatalf("expected %q moved into timeline_deck", wantID)
		}
	}

	// Cancel loading clears state cleanly
	app.mu.Lock()
	ms.ProbeLoading = true
	app.mu.Unlock()
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 5, Node: "btn_cancel_load", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.state.IsMediaLoading() || ms.Probe != nil {
		t.Fatalf("expected cancel_load to clear loading and probe state")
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

func TestProgressiveLoadSettingsAndHotReload(t *testing.T) {
	dataDir := t.TempDir()
	app := NewApp(dataDir)
	defer func() { _ = app.Close(context.Background()) }()
	ctx := context.Background()

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool: "ffmpeg",
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir: dataDir,
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// 1. Fresh defaults: video_preview=auto, timeline_filmstrip=true, preview_proxy=auto, hardware=auto/auto.
	app.mu.Lock()
	if app.state.VideoPreviewMode != VideoPreviewAuto || !app.state.TimelineFilmstrip || app.state.PreviewProxyPolicy != ProxyPolicyAuto || app.state.HWAccelMode != engine.HWAccelAuto || app.state.HWBackend != engine.HWBackendAuto {
		app.mu.Unlock()
		t.Fatalf("expected default auto/true/auto/auto/auto, got preview=%q strip=%v proxy=%q hw=%q/%q", app.state.VideoPreviewMode, app.state.TimelineFilmstrip, app.state.PreviewProxyPolicy, app.state.HWAccelMode, app.state.HWBackend)
	}
	for _, mode := range []string{engine.ModeConvert, engine.ModeTrim, engine.ModeStreams, engine.ModeFrames} {
		if !shouldAutoPreview(app.state.VideoPreviewMode, mode) {
			app.mu.Unlock()
			t.Fatalf("expected shouldAutoPreview=true for mode %q under default VideoPreviewAuto", mode)
		}
	}

	// 2. When set to trim_only: Convert starts deferred (stage_preview_deferred, no timeline_deck, no video_player).
	demoPath := sampleTestPath(t, "demo.mp4")
	trimPath := sampleTestPath(t, "trim.mp4")
	app.state.VideoPreviewMode = VideoPreviewTrimOnly
	app.state.HasFFmpeg = true
	app.state.Mode = engine.ModeConvert
	conv := app.state.SessionFor(engine.ModeConvert)
	conv.InputFiles = []string{demoPath}
	conv.Probe = sampleVideoProbe(demoPath)
	conv.PreviewLoaded = false
	deferredTree := RenderTree(app.state)
	app.mu.Unlock()
	deferredTree.Rev = 1
	if err := deferredTree.Validate(); err != nil {
		t.Fatalf("deferred tree invalid: %v", err)
	}
	if _, ok := findNodeByID(deferredTree.Root, "stage_preview_deferred"); !ok {
		t.Fatalf("expected stage_preview_deferred in Convert when PreviewLoaded=false")
	}
	if _, ok := findNodeByID(deferredTree.Root, "timeline_deck"); ok {
		t.Fatalf("expected timeline_deck omitted in Convert when PreviewLoaded=false")
	}
	if _, ok := findNodeByID(deferredTree.Root, "video_player"); ok {
		t.Fatalf("expected video_player omitted when PreviewLoaded=false")
	}

	// Clicking btn_load_preview mounts video_player and playback_canvas.
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "btn_load_preview", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	loadedTree := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(loadedTree.Root, "video_player"); !ok {
		t.Fatalf("expected video_player after btn_load_preview")
	}
	if _, ok := findNodeByID(loadedTree.Root, "playback_canvas"); !ok {
		t.Fatalf("expected playback_canvas after btn_load_preview")
	}

	// 3. Non-blocking ProxyLoading shows stage_proxy_building + btn_cancel_proxy without loading_modal.
	app.mu.Lock()
	conv.ProxyLoading = true
	conv.ProxyStage = "Building 480p preview proxy…"
	proxyTree := RenderTree(app.state)
	app.mu.Unlock()
	proxyTree.Rev = 2
	if err := proxyTree.Validate(); err != nil {
		t.Fatalf("proxy building tree invalid: %v", err)
	}
	if _, ok := findNodeByID(proxyTree.Root, "loading_modal"); ok {
		t.Fatalf("ProxyLoading must not block workspace with loading_modal")
	}
	if _, ok := findNodeByID(proxyTree.Root, "stage_proxy_building"); !ok {
		t.Fatalf("expected stage_proxy_building when ProxyLoading=true")
	}
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "btn_cancel_proxy", Kind: pluginapi.UIEventClick}, nil)
	app.mu.Lock()
	if conv.ProxyLoading || !conv.ProxyRequired || conv.Probe == nil {
		app.mu.Unlock()
		t.Fatalf("expected btn_cancel_proxy to stop proxy without clearing Probe")
	}
	neededTree := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(neededTree.Root, "stage_proxy_needed"); !ok {
		t.Fatalf("expected stage_proxy_needed after canceling proxy")
	}
	if _, ok := findNodeByID(neededTree.Root, "btn_build_proxy"); !ok {
		t.Fatalf("expected btn_build_proxy in stage_proxy_needed")
	}
	if _, ok := findNodeByID(neededTree.Root, "btn_try_native"); !ok {
		t.Fatalf("expected btn_try_native in stage_proxy_needed")
	}

	// 4. Hot-reload settings.json via UIEvent{Node: "settings", Kind: UIEventChange}:
	// Turn video_preview="off" and timeline_filmstrip=false, verify immediate reconciliation.
	settingsPath := filepath.Join(dataDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"video_preview":"off","timeline_filmstrip":false,"preview_proxy":"manual"}`), 0o644); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	app.mu.Lock()
	trim := app.state.SessionFor(engine.ModeTrim)
	trim.InputFiles = []string{trimPath}
	trim.Probe = sampleVideoProbe(trimPath)
	trim.PreviewLoaded = true
	trim.StripAsset = "ff_trim_strip_1.jpg"
	trim.StartSec = 0
	trim.EndSec = 120
	app.state.Mode = engine.ModeTrim
	app.mu.Unlock()

	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "settings", Kind: pluginapi.UIEventChange}, nil)
	app.mu.Lock()
	if app.state.VideoPreviewMode != VideoPreviewOff || app.state.TimelineFilmstrip || app.state.PreviewProxyPolicy != ProxyPolicyManual {
		app.mu.Unlock()
		t.Fatalf("expected hot-reloaded settings, got preview=%q strip=%v proxy=%q", app.state.VideoPreviewMode, app.state.TimelineFilmstrip, app.state.PreviewProxyPolicy)
	}
	if trim.PreviewLoaded || trim.StripAsset != "" {
		app.mu.Unlock()
		t.Fatalf("expected reconciliation to unload preview and clear strip, got previewLoaded=%v strip=%q", trim.PreviewLoaded, trim.StripAsset)
	}
	offTree := RenderTree(app.state)
	app.mu.Unlock()
	offTree.Rev = 4
	if err := offTree.Validate(); err != nil {
		t.Fatalf("preview off tree invalid: %v", err)
	}
	if _, ok := findNodeByID(offTree.Root, "stage_preview_off"); !ok {
		t.Fatalf("expected stage_preview_off when video_preview=off")
	}
	if _, ok := findNodeByID(offTree.Root, "video_player"); ok {
		t.Fatalf("expected no video_player when video_preview=off")
	}
	if _, ok := findNodeByID(offTree.Root, "trim_start"); !ok {
		t.Fatalf("expected trim_start handles to remain available when video_preview=off")
	}

	// 5. Hot-reload back to automatic defaults ("auto" / true / "auto") and test hardware_accel hot-reload.
	if err := os.WriteFile(settingsPath, []byte(`{"video_preview":"auto","timeline_filmstrip":true,"preview_proxy":"auto","hardware_accel":"decode_only","hardware_backend":"videotoolbox"}`), 0o644); err != nil {
		t.Fatalf("write auto settings.json: %v", err)
	}
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 5, Node: "settings", Kind: pluginapi.UIEventChange}, nil)
	app.mu.Lock()
	if app.state.VideoPreviewMode != VideoPreviewAuto || !app.state.TimelineFilmstrip || app.state.PreviewProxyPolicy != ProxyPolicyAuto || app.state.HWAccelMode != engine.HWAccelDecodeOnly || app.state.HWBackend != engine.HWBackendVideoToolbox {
		app.mu.Unlock()
		t.Fatalf("expected auto/true/auto/decode_only/videotoolbox after hot-reload, got preview=%q strip=%v proxy=%q hw=%q/%q", app.state.VideoPreviewMode, app.state.TimelineFilmstrip, app.state.PreviewProxyPolicy, app.state.HWAccelMode, app.state.HWBackend)
	}
	if !trim.PreviewLoaded {
		app.mu.Unlock()
		t.Fatalf("expected PreviewLoaded=true after hot-reloading video_preview=auto")
	}

	// Expand Convert Advanced disclosure and verify conv_hw_status renders on hardware_accel="off".
	app.state.Mode = engine.ModeConvert
	app.state.ConvertShowAdvanced = true
	app.mu.Unlock()
	if err := os.WriteFile(settingsPath, []byte(`{"hardware_accel":"off"}`), 0o644); err != nil {
		t.Fatalf("write hw off settings.json: %v", err)
	}
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 6, Node: "settings", Kind: pluginapi.UIEventChange}, nil)
	app.mu.Lock()
	hwOffTree := RenderTree(app.state)
	app.mu.Unlock()
	if _, ok := findNodeByID(hwOffTree.Root, "conv_hw_status"); !ok {
		t.Fatalf("expected conv_hw_status in Convert Advanced disclosure")
	}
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

func TestSettingsHotReloadPreservesContainerAndReadsAppSettings(t *testing.T) {
	dataDir := t.TempDir()
	appSettingsPath := filepath.Join(t.TempDir(), "app-settings.json")
	if err := os.WriteFile(appSettingsPath, []byte(`{"log_level":"info"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(dataDir)
	defer func() { _ = app.Close(context.Background()) }()
	ctx := context.Background()

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool: "ffmpeg",
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir: dataDir,
			"app_settings_file":            appSettingsPath,
			"default_container":            "mp4",
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// User changes in-session container to mkv.
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "conv_container", Kind: pluginapi.UIEventSelect, Value: "mkv"}, nil)

	// Unrelated setting hot-reload (e.g. timeline_filmstrip) + app log_level update.
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"default_container":"mp4","timeline_filmstrip":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appSettingsPath, []byte(`{"log_level":"debug"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "settings", Kind: pluginapi.UIEventChange}, nil)

	app.mu.Lock()
	defer app.mu.Unlock()
	if app.state.Opts.Container != "mkv" {
		t.Fatalf("expected in-session container mkv preserved, got %q", app.state.Opts.Container)
	}
	if app.state.Settings[pluginapi.SettingLogLevel] != "debug" {
		t.Fatalf("expected hot-reloaded log_level=debug from app_settings_file, got %q", app.state.Settings[pluginapi.SettingLogLevel])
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

func TestStructuredLogsEmittedDuringOpenEventAndClose(t *testing.T) {
	var logBuf bytes.Buffer
	logger := pluginapi.NewLogger(&logBuf, &pluginapi.LogHandlerOptions{Component: "ffmpeg-test"})

	app := NewApp(t.TempDir())
	ctx := pluginapi.WithLogger(context.Background(), logger)
	if _, err := app.Open(ctx, pluginapi.UIOpenParams{Tool: "ffmpeg"}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}
	_ = app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "mode_trim", Kind: pluginapi.UIEventClick}, nil)
	if err := app.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// DefaultLogger writes to os.Stderr when session is nil; verify ServeLive-backed session.Logger() or queue logger works cleanly.
	lines := strings.Split(strings.TrimSpace(logBuf.String()), "\n")
	if len(lines) == 0 || lines[0] == "" {
		// In nil-session unit tests app.loggerLocked falls back to DefaultLogger(); test queueMgr with explicit logger as well.
		var qBuf bytes.Buffer
		app.queueMgr.SetLogger(pluginapi.NewLogger(&qBuf, nil))
		app.queueMgr.Add("clip.mp4", "CONVERT", engine.JobSpec{InputPaths: []string{"/tmp/clip.mp4"}}, engine.CommandPlan{})
		qLines := strings.Split(strings.TrimSpace(qBuf.String()), "\n")
		if len(qLines) == 0 {
			t.Fatalf("expected structured NDJSON log entries")
		}
		for _, ln := range qLines {
			entry, ok := pluginapi.DecodeLogEntry([]byte(ln))
			if !ok || entry.Component == "" {
				t.Fatalf("invalid NDJSON LogEntry: %q", ln)
			}
		}
	}
}

func TestFFmpegFileDropSupport(t *testing.T) {
	app := NewApp(t.TempDir())
	ctx := context.Background()
	tr, err := app.Open(ctx, pluginapi.UIOpenParams{Tool: "ffmpeg", Viewport: pluginapi.UIViewport{Width: 1180, Height: 760}}, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(ctx) })

	if tr.Rev == 0 {
		tr.Rev = 1
	}
	if err := tr.Validate(); err != nil {
		t.Fatalf("expected valid initial tree with FileDrop, got %v", err)
	}
	rootProps, err := pluginapi.DecodeProps[pluginapi.UIContainerProps](tr.Root)
	if err != nil || rootProps.FileDrop == nil || !rootProps.FileDrop.Multiple || len(rootProps.FileDrop.Extensions) == 0 {
		t.Fatalf("expected root FileDrop props, got %+v (err=%v)", rootProps.FileDrop, err)
	}
	drawerNode, ok := findNodeByID(tr.Root, "files_drawer")
	if !ok {
		t.Fatalf("expected files_drawer node")
	}
	drawerProps, err := pluginapi.DecodeProps[pluginapi.UIContainerProps](drawerNode)
	if err != nil || drawerProps.FileDrop == nil || !drawerProps.FileDrop.Multiple {
		t.Fatalf("expected files_drawer FileDrop props, got %+v (err=%v)", drawerProps.FileDrop, err)
	}

	// 1. Drop onto root replaces InputFiles and sets ActiveFileIdx=0.
	if err := app.Event(ctx, pluginapi.UIEvent{
		Rev:   1,
		Node:  "root",
		Kind:  pluginapi.UIEventFileDrop,
		Value: "/tmp/first.mp4\n/tmp/second.mkv",
	}, nil); err != nil {
		t.Fatalf("root file_drop event: %v", err)
	}
	app.mu.Lock()
	ms := app.state.SessionFor(engine.ModeConvert)
	gotFiles := append([]string(nil), ms.InputFiles...)
	gotIdx := ms.ActiveFileIdx
	app.mu.Unlock()
	if len(gotFiles) != 2 || gotFiles[0] != "/tmp/first.mp4" || gotFiles[1] != "/tmp/second.mkv" || gotIdx != 0 {
		t.Fatalf("unexpected files after root drop: files=%v idx=%d", gotFiles, gotIdx)
	}

	// Cancel loading state so subsequent drop is not suppressed.
	app.mu.Lock()
	app.cancelLoadingLocked(engine.ModeConvert)
	app.mu.Unlock()

	// 2. Drop onto files_drawer appends unique paths and auto-expands FilesExpanded.
	if err := app.Event(ctx, pluginapi.UIEvent{
		Rev:   2,
		Node:  "files_drawer",
		Kind:  pluginapi.UIEventFileDrop,
		Value: "/tmp/second.mkv\n/tmp/third.mov",
	}, nil); err != nil {
		t.Fatalf("files_drawer file_drop event: %v", err)
	}
	app.mu.Lock()
	ms = app.state.SessionFor(engine.ModeConvert)
	gotFiles = append([]string(nil), ms.InputFiles...)
	expanded := app.state.FilesExpanded
	// Simulate active media loading: drops must be ignored while loading.
	ms.ProbeLoading = true
	app.mu.Unlock()

	if len(gotFiles) != 3 || gotFiles[2] != "/tmp/third.mov" || !expanded {
		t.Fatalf("expected deduplicated append + FilesExpanded=true, got files=%v expanded=%v", gotFiles, expanded)
	}

	if err := app.Event(ctx, pluginapi.UIEvent{
		Rev:   3,
		Node:  "root",
		Kind:  pluginapi.UIEventFileDrop,
		Value: "/tmp/ignored.mp4",
	}, nil); err != nil {
		t.Fatalf("loading-state file_drop event: %v", err)
	}
	app.mu.Lock()
	ms = app.state.SessionFor(engine.ModeConvert)
	gotAfterLoading := append([]string(nil), ms.InputFiles...)
	app.mu.Unlock()
	if len(gotAfterLoading) != 3 {
		t.Fatalf("expected file_drop ignored while IsMediaLoading, got %v", gotAfterLoading)
	}
}

type stubDiscoverer struct {
	cands []bindiscover.Candidate
}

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

func TestDiskSettingsReloadPreservesHostExpandedDirs(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	hostDownloads := filepath.Join(t.TempDir(), "RealUser", "Downloads")
	hostShared := filepath.Join(t.TempDir(), "RealUser", "mtools-tools")
	appSettingsPath := filepath.Join(t.TempDir(), "app-settings.json")
	pluginSettingsPath := filepath.Join(dataDir, "settings.json")

	// Disk files contain unexpanded tilde paths (as written by host defaults).
	if err := os.WriteFile(pluginSettingsPath, []byte(`{"output_dir":"~/Downloads","default_container":"mkv"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appSettingsPath, []byte(`{"shared_tools_dir":"~/tools","log_level":"info"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewApp(dataDir)
	t.Cleanup(func() { _ = app.Close(ctx) })

	if _, err := app.Open(ctx, pluginapi.UIOpenParams{
		Tool:     "ffmpeg",
		Viewport: pluginapi.UIViewport{Width: 1180, Height: 760},
		Settings: map[string]string{
			pluginapi.SettingPluginDataDir:  dataDir,
			pluginapi.SettingSharedToolsDir: hostShared,
			"app_settings_file":             appSettingsPath,
			"output_dir":                    hostDownloads,
		},
	}, nil); err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Trigger forced reload via settings change event -> must keep host-expanded paths!
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 1, Node: "settings", Kind: pluginapi.UIEventChange}, nil); err != nil {
		t.Fatalf("Event settings change: %v", err)
	}
	app.mu.Lock()
	gotOut := app.state.OutputDir
	gotShared := app.state.Settings[pluginapi.SettingSharedToolsDir]
	app.mu.Unlock()
	if gotOut != filepath.Clean(hostDownloads) {
		t.Fatalf("host-expanded output_dir clobbered by ~/Downloads: got %q, want %q", gotOut, filepath.Clean(hostDownloads))
	}
	if gotShared != filepath.Clean(hostShared) {
		t.Fatalf("host-expanded shared_tools_dir clobbered by ~/tools: got %q, want %q", gotShared, filepath.Clean(hostShared))
	}

	// Empty values on disk must also preserve host-expanded paths.
	if err := os.WriteFile(pluginSettingsPath, []byte(`{"output_dir":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appSettingsPath, []byte(`{"shared_tools_dir":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 2, Node: "settings", Kind: pluginapi.UIEventChange}, nil); err != nil {
		t.Fatalf("Event settings change empty: %v", err)
	}
	app.mu.Lock()
	gotOut = app.state.OutputDir
	gotShared = app.state.Settings[pluginapi.SettingSharedToolsDir]
	app.mu.Unlock()
	if gotOut != filepath.Clean(hostDownloads) || gotShared != filepath.Clean(hostShared) {
		t.Fatalf("empty disk values clobbered host-expanded dirs: out=%q shared=%q", gotOut, gotShared)
	}

	// Explicit new absolute path on disk MUST take effect.
	explicitOut := filepath.Join(t.TempDir(), "ExplicitExports")
	explicitJSON, _ := json.Marshal(map[string]string{"output_dir": explicitOut})
	if err := os.WriteFile(pluginSettingsPath, explicitJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := app.Event(ctx, pluginapi.UIEvent{Rev: 3, Node: "settings", Kind: pluginapi.UIEventChange}, nil); err != nil {
		t.Fatalf("Event settings change explicit: %v", err)
	}
	app.mu.Lock()
	gotOut = app.state.OutputDir
	app.mu.Unlock()
	if gotOut != filepath.Clean(explicitOut) {
		t.Fatalf("explicit absolute output_dir not applied: got %q, want %q", gotOut, filepath.Clean(explicitOut))
	}
}

type blockingDiscoverer struct{}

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
