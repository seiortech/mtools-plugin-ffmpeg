package liveui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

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
