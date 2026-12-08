package liveui

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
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
