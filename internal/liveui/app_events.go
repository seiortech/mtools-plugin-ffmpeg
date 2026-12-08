package liveui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func (a *App) Event(ctx context.Context, ev pluginapi.UIEvent, session *pluginapi.UISession) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.session = session
	if session != nil {
		if a.assetsDir == "" {
			a.assetsDir = session.AssetsDir()
		}
		if a.queueMgr != nil {
			a.queueMgr.SetLogger(session.Logger())
		}
	}
	log := a.loggerLocked()
	if ev.Node == "settings" && ev.Kind == pluginapi.UIEventChange {
		a.reloadSettingsFromDiskLocked(true)
		a.refreshHelpersLocked(ctx)
		a.reconcileSessionsWithSettingsLocked(ctx)
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}
	a.reloadSettingsFromDiskLocked(false)
	a.refreshHelpersLocked(ctx)
	s := &a.state
	activeMode := normalizeMode(s.Mode)
	ms := s.SessionFor(activeMode)
	ctrl := a.workerCtrlLocked(activeMode)
	forceRender := true

	if ev.Node == "btn_cancel_load" {
		log.Info("media loading canceled", "mode", activeMode)
		a.cancelLoadingLocked(activeMode)
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "need_ffmpeg_btn" {
		a.startFFmpegDownloadLocked(ctx)
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "btn_cancel_ffmpeg_dl" {
		if a.dlCancel != nil {
			a.dlCancel()
			a.dlCancel = nil
		}
		s.FFmpegDownloading = false
		s.FFmpegDownloadPct = 0
		s.FFmpegDownloadMsg = ""
		s.StatusMsg = "FFmpeg download canceled."
		log.Info("FFmpeg download canceled by user")
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "btn_detect_ffmpeg" || ev.Node == "btn_detect_ffmpeg_settings" {
		a.startBinaryDetectLocked(ctx)
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "detect_binary_select" && ev.Kind == pluginapi.UIEventSelect {
		if idx, err := strconv.Atoi(strings.TrimSpace(ev.Value)); err == nil && idx >= 0 && idx < len(s.DetectCandidates) {
			s.DetectSelectedIdx = idx
		}
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "btn_detect_apply" {
		if s.DetectModalOpen && len(s.DetectCandidates) > 0 {
			idx := s.DetectSelectedIdx
			if idx < 0 || idx >= len(s.DetectCandidates) {
				idx = 0
			}
			chosen := s.DetectCandidates[idx]
			s.DetectModalOpen = false
			s.DetectCandidates = nil
			s.DetectSelectedIdx = 0
			a.applyDetectedFFmpegLocked(ctx, chosen)
		}
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ev.Node == "btn_detect_cancel" || (ev.Node == "detect_binary_dialog" && ev.Kind == pluginapi.UIEventClose) {
		s.DetectModalOpen = false
		s.DetectCandidates = nil
		s.DetectSelectedIdx = 0
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return nil
	}

	if ms.IsMediaLoading() {
		switch ev.Node {
		case "root":
			if ev.Kind == pluginapi.UIEventResize || ev.Kind == pluginapi.UIEventView {
				var w, h int
				if _, err := fmt.Sscanf(ev.Value, "%dx%d", &w, &h); err == nil && w > 0 {
					s.ViewportW, s.ViewportH = w, h
					tree := RenderTree(a.state)
					a.mu.Unlock()
					a.renderTree(tree, true)
					return nil
				}
			}
		case "main_split":
			if ev.Kind == pluginapi.UIEventResize {
				if w, err := strconv.Atoi(ev.Value); err == nil && w >= 240 && w <= 560 {
					s.RailWidth = float32(w)
				}
			}
		}
		a.mu.Unlock()
		return nil
	}

	switch ev.Node {
	case "root":
		switch ev.Kind {
		case pluginapi.UIEventResize, pluginapi.UIEventView:
			var w, h int
			if _, err := fmt.Sscanf(ev.Value, "%dx%d", &w, &h); err == nil && w > 0 {
				s.ViewportW, s.ViewportH = w, h
				forceRender = true
			}
		case pluginapi.UIEventShortcut:
			if a.handleShortcutLocked(ctx, ev.Value) {
				a.mu.Unlock()
				return nil
			}
		case pluginapi.UIEventFileDrop:
			paths := parsePickedPaths(ev.Value)
			if len(paths) > 0 {
				log.Info("media dropped", "mode", activeMode, "count", len(paths), "active", filepath.Base(paths[0]))
				ms.InputFiles = paths
				ms.ActiveFileIdx = 0
				s.ErrorMsg = ""
				a.mu.Unlock()
				a.probeActiveFile(ctx, activeMode)
				return nil
			}
		}

	case "main_split":
		if ev.Kind == pluginapi.UIEventResize {
			if w, err := strconv.Atoi(ev.Value); err == nil && w >= 240 && w <= 560 {
				s.RailWidth = float32(w)
				forceRender = false
			}
		}
	case "btn_rail_toggle", "btn_rail_expand":
		s.RailCollapsed = !s.RailCollapsed
	case "btn_deck_toggle", "btn_top_deck_toggle":
		s.DeckCollapsed = !s.DeckCollapsed

	case "mode_tabs":
		if ev.Kind == pluginapi.UIEventSelect && ev.Value != "" {
			a.switchModeLocked(ev.Value)
		}
	case "main_tabs":
		if ev.Kind == pluginapi.UIEventSelect && ev.Value != "" {
			switch ev.Value {
			case "queue":
				s.ActiveTab = "queue"
			case "history":
				s.ActiveTab = "history"
				s.History = a.loadHistoryLocked()
			default:
				s.ActiveTab = "inspector"
			}
		}
	case "btn_files_toggle":
		s.FilesExpanded = !s.FilesExpanded
	case "btn_conv_adv_toggle":
		s.ConvertShowAdvanced = !s.ConvertShowAdvanced
	case "btn_meta_toggle":
		s.StreamsShowMetadata = !s.StreamsShowMetadata
	case "btn_prev_media":
		if ms.ActiveFileIdx > 0 {
			ms.ActiveFileIdx--
			a.mu.Unlock()
			a.probeActiveFile(ctx, activeMode)
			return nil
		}
	case "btn_next_media":
		if ms.ActiveFileIdx < len(ms.InputFiles)-1 {
			ms.ActiveFileIdx++
			a.mu.Unlock()
			a.probeActiveFile(ctx, activeMode)
			return nil
		}

	case "btn_pick_media", "stage_empty":
		paths := parsePickedPaths(ev.Value)
		if len(paths) > 0 {
			log.Info("media selected", "mode", activeMode, "count", len(paths), "active", filepath.Base(paths[0]))
			ms.InputFiles = paths
			ms.ActiveFileIdx = 0
			s.ErrorMsg = ""
			a.mu.Unlock()
			a.probeActiveFile(ctx, activeMode)
			return nil
		}
	case "files_add":
		paths := parsePickedPaths(ev.Value)
		if len(paths) > 0 {
			hadNone := len(ms.InputFiles) == 0
			ms.InputFiles = appendUniquePaths(ms.InputFiles, paths)
			log.Info("media added", "mode", activeMode, "added", len(paths), "total", len(ms.InputFiles))
			if hadNone {
				ms.ActiveFileIdx = 0
				a.mu.Unlock()
				a.probeActiveFile(ctx, activeMode)
				return nil
			}
		}
	case "files_drawer":
		if ev.Kind == pluginapi.UIEventFileDrop {
			paths := parsePickedPaths(ev.Value)
			if len(paths) > 0 {
				hadNone := len(ms.InputFiles) == 0
				ms.InputFiles = appendUniquePaths(ms.InputFiles, paths)
				if len(ms.InputFiles) > 1 {
					s.FilesExpanded = true
				}
				s.ErrorMsg = ""
				log.Info("media dropped to files drawer", "mode", activeMode, "added", len(paths), "total", len(ms.InputFiles))
				if hadNone {
					ms.ActiveFileIdx = 0
					a.mu.Unlock()
					a.probeActiveFile(ctx, activeMode)
					return nil
				}
			}
		}
	case "btn_clear_files":
		log.Info("media cleared", "mode", activeMode)
		a.clearSessionLocked(activeMode)
		preview.CleanupAssets(a.assetsDir, "ff_"+activeMode+"_")

	case "active_file_select":
		if idx, err := strconv.Atoi(ev.Value); err == nil && idx >= 0 && idx < len(ms.InputFiles) {
			ms.ActiveFileIdx = idx
			a.mu.Unlock()
			a.probeActiveFile(ctx, activeMode)
			return nil
		}

	// Video Player Telemetry & Transport
	case "video_player":
		if ev.Kind == pluginapi.UIEventMedia {
			prevPlaying, prevEnded, prevReady, prevErr := ms.IsPlaying, ms.PlayEnded, ms.VideoReady, ms.VideoErr
			applyMediaTelemetry(ms, activeMode, ev.Value)
			stateChanged := ms.IsPlaying != prevPlaying || ms.PlayEnded != prevEnded || ms.VideoReady != prevReady || ms.VideoErr != prevErr
			if ms.VideoErr != "" && !ms.ProxyTried && s.HasFFmpeg && ms.Probe != nil {
				log.Warn("native video player error; evaluating proxy fallback",
					"mode", activeMode,
					"policy", s.PreviewProxyPolicy,
					"err", pluginapi.RedactString(ms.VideoErr),
				)
				switch s.PreviewProxyPolicy {
				case ProxyPolicyAuto:
					a.startProxyBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
					stateChanged = true
				case ProxyPolicyRemuxOnly:
					if preview.CanFastRemuxProxy(ms.Probe) {
						a.startProxyBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
					} else {
						ms.ProxyRequired = true
						ms.TryNativeOverride = false
						ms.ProxyReason = "Native player could not decode this file (" + ms.VideoErr + ")."
					}
					stateChanged = true
				case ProxyPolicyManual:
					ms.ProxyRequired = true
					ms.TryNativeOverride = false
					ms.ProxyReason = "Native player could not decode this file (" + ms.VideoErr + ")."
					stateChanged = true
				}
			}
			if !stateChanged {
				a.mu.Unlock()
				return nil
			}
			forceRender = true
		}
	case "btn_load_preview":
		if ms.Probe != nil && s.VideoPreviewMode != VideoPreviewOff {
			a.activatePreviewLocked(ctx, activeMode)
		}
	case "btn_unload_preview":
		if ctrl.proxyCancel != nil {
			ctrl.proxyCancel()
			ctrl.proxyCancel = nil
		}
		ms.PreviewLoaded = false
		ms.ProxyLoading = false
		ms.ProxyRequired = false
		ms.IsPlaying = false
		s.FullscreenOpen = false
		s.PlaySeq++
	case "btn_build_proxy":
		if ms.Probe != nil && s.HasFFmpeg && a.assetsDir != "" {
			ms.PreviewLoaded = true
			ms.TryNativeOverride = false
			a.startProxyBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
		}
	case "btn_cancel_proxy":
		if ctrl.proxyCancel != nil {
			ctrl.proxyCancel()
			ctrl.proxyCancel = nil
		}
		ms.ProxyLoading = false
		ms.ProxyRequired = true
		ms.ProxyReason = "Preview proxy canceled. You can still configure settings and export, or rebuild anytime."
	case "btn_try_native":
		if ctrl.proxyCancel != nil {
			ctrl.proxyCancel()
			ctrl.proxyCancel = nil
		}
		ms.ProxyLoading = false
		ms.ProxyRequired = false
		ms.TryNativeOverride = true
		ms.VideoErr = ""
	case "btn_video_fit":
		if ms.VideoFit == "cover" {
			ms.VideoFit = "contain"
		} else {
			ms.VideoFit = "cover"
		}
	case "btn_play_pause", "fs_play_pause":
		a.togglePlayPauseLocked(ctx)
	case "btn_jump_in", "fs_jump_in":
		if modeUsesTrimRange(activeMode) {
			a.seekToLocked(ms.StartSec)
		} else {
			a.seekToLocked(0)
		}
	case "btn_jump_out", "fs_jump_out":
		if modeUsesTrimRange(activeMode) {
			a.seekToLocked(ms.EndSec)
		} else if ms.Probe != nil {
			a.seekToLocked(ms.Probe.DurationSec)
		}
	case "btn_skip_back", "fs_skip_back":
		a.seekToLocked(ms.PlayheadSec - 5)
	case "btn_skip_fwd", "fs_skip_fwd":
		a.seekToLocked(ms.PlayheadSec + 5)
	case "btn_step_back":
		a.stepFrameLocked(-1)
	case "btn_step_fwd":
		a.stepFrameLocked(+1)
	case "btn_mark_in", "fs_mark_in":
		if modeUsesTrimRange(activeMode) {
			a.markInAtPlayheadLocked()
		}
	case "btn_mark_out", "fs_mark_out":
		if modeUsesTrimRange(activeMode) {
			a.markOutAtPlayheadLocked()
		}
	case "btn_loop_toggle", "fs_loop_toggle":
		if modeUsesTrimRange(activeMode) {
			ms.LoopSelection = !ms.LoopSelection
		}
	case "btn_speed_cycle":
		ms.PlaybackRate = nextPlaybackRate(ms.PlaybackRate)
	case "btn_mute_toggle":
		ms.Muted = !ms.Muted
	case "vol_slider":
		if v, err := strconv.ParseFloat(ev.Value, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			ms.Volume = min(1, max(0, v))
			if ms.Volume > 0 {
				ms.Muted = false
			}
			forceRender = false
		}
	case "btn_snapshot_hd", "fs_snapshot_hd":
		sec := ms.PlayheadSec
		a.mu.Unlock()
		a.saveHDFrameAsync(ctx, activeMode, sec, "frame")
		return nil
	case "btn_fullscreen":
		if ms.PreviewLoaded && !ms.ProxyLoading && !ms.ProxyRequired && s.VideoPreviewMode != VideoPreviewOff {
			s.FullscreenOpen = !s.FullscreenOpen
		}
	case "fs_dialog":
		if ev.Kind == pluginapi.UIEventClose {
			s.FullscreenOpen = false
		}

	// Modes
	case "mode_convert":
		a.switchModeLocked(engine.ModeConvert)
	case "mode_trim":
		a.switchModeLocked(engine.ModeTrim)
	case "mode_streams":
		a.switchModeLocked(engine.ModeStreams)
	case "mode_frames":
		a.switchModeLocked(engine.ModeFrames)

	// Queue & Export
	case "btn_export":
		a.mu.Unlock()
		a.enqueueCurrent(ctx, true)
		return nil
	case "btn_add_queue":
		a.mu.Unlock()
		a.enqueueCurrent(ctx, false)
		return nil
	case "btn_start_queue":
		a.mu.Unlock()
		a.startQueue(ctx)
		return nil
	case "btn_cancel_queue":
		a.mu.Unlock()
		a.queueMgr.CancelActive()
		return nil
	case "btn_retry_failed":
		a.mu.Unlock()
		n := a.queueMgr.RetryFailed()
		if n > 0 {
			a.mu.Lock()
			a.state.StatusMsg = fmt.Sprintf("Re-queued %d failed item(s)", n)
			a.mu.Unlock()
			a.startQueue(ctx)
		}
		return nil
	case "btn_clear_done":
		a.mu.Unlock()
		a.queueMgr.ClearCompleted()
		return nil
	case "hist_clear":
		if a.history != nil {
			if err := a.history.ClearAll(); err != nil {
				log.Warn("clear history failed", "err", pluginapi.RedactString(err.Error()))
				s.ErrorMsg = trLang(s.Lang, "Failed to clear history.", "Gagal menghapus riwayat.")
			} else {
				s.History = a.loadHistoryLocked()
				s.StatusMsg = trLang(s.Lang, "History cleared.", "Riwayat dibersihkan.")
				s.ErrorMsg = ""
			}
		}

	default:
		if a.handleInspectorOptionEventLocked(ev, activeMode) {
			break
		}
		if strings.HasPrefix(ev.Node, "hist_del_") {
			targetSafeID := strings.TrimPrefix(ev.Node, "hist_del_")
			if a.history != nil && targetSafeID != "" {
				if entryID := resolveHistoryEntryID(s.History, targetSafeID); entryID != "" {
					if err := a.history.Delete(entryID); err != nil {
						log.Warn("delete history entry failed", "err", pluginapi.RedactString(err.Error()))
						s.ErrorMsg = trLang(s.Lang, "Failed to remove history item.", "Gagal menghapus item riwayat.")
					} else {
						s.History = a.loadHistoryLocked()
						s.StatusMsg = trLang(s.Lang, "Removed item from history.", "Item dihapus dari riwayat.")
						s.ErrorMsg = ""
					}
				}
			}
			break
		}
		if strings.HasPrefix(ev.Node, "q_remove_") {
			id := strings.TrimPrefix(ev.Node, "q_remove_")
			a.mu.Unlock()
			a.queueMgr.Remove(id)
			return nil
		}
		if switchFile := a.handleDynamicNodeLocked(ev); switchFile {
			a.mu.Unlock()
			a.probeActiveFile(ctx, activeMode)
			return nil
		}
	}

	tree := RenderTree(a.state)
	a.mu.Unlock()
	a.renderTree(tree, forceRender)
	return nil
}
