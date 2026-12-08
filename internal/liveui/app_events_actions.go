package liveui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func (a *App) handleInspectorOptionEventLocked(ev pluginapi.UIEvent, activeMode string) bool {
	s := &a.state
	ms := s.SessionFor(activeMode)
	switch ev.Node {
	// Convert controls
	case "conv_media_kind":
		s.ConvertMediaKind = ev.Value
		if ev.Value == "audio" && !engine.IsAudioOnlyContainer(s.Opts.Container) {
			s.Opts.Container = "mp3"
			s.Opts.AudioCodec = "libmp3lame"
		} else if ev.Value == "video" && engine.IsAudioOnlyContainer(s.Opts.Container) {
			s.Opts.Container = "mp4"
			s.Opts.VideoCodec = "libx264"
			s.Opts.AudioCodec = "aac"
		}
	case "conv_container":
		s.Opts.Container = ev.Value
		if engine.IsAudioOnlyContainer(ev.Value) {
			s.ConvertMediaKind = "audio"
		} else {
			s.ConvertMediaKind = "video"
		}
	case "conv_vcodec":
		s.Opts.VideoCodec = ev.Value
	case "conv_acodec":
		s.Opts.AudioCodec = ev.Value
	case "conv_abitrate":
		if v, err := strconv.Atoi(ev.Value); err == nil && v > 0 {
			s.Opts.AudioBitrateK = v
		}
	case "conv_quality_mode":
		s.Opts.QualityMode = ev.Value
	case "conv_crf":
		if v, err := strconv.ParseFloat(ev.Value, 64); err == nil {
			s.Opts.CRF = int(v)
		}
	case "conv_target_mb":
		if v, err := strconv.ParseFloat(ev.Value, 64); err == nil && v > 0 {
			s.Opts.TargetSizeMB = v
		}
	case "conv_vbitrate":
		if v, err := strconv.Atoi(ev.Value); err == nil && v > 0 {
			s.Opts.VideoBitrateK = v
		}
	case "conv_scale":
		if v, err := strconv.Atoi(ev.Value); err == nil && v >= 0 {
			s.Opts.ScaleHeight = v
		}
	case "conv_preset":
		s.Opts.EncoderPreset = ev.Value
	case "btn_toggle_cmd":
		s.ShowCmdPreview = !s.ShowCmdPreview

	// Trim & Playback controls
	case "trim_lossless":
		s.Opts.LosslessCut = ev.Value == "true"
	case "trim_concat_mode":
		s.Opts.ConcatMode = ev.Value
	case "trim_canvas", "playback_canvas":
		if ev.Kind == pluginapi.UIEventClick && ms.Probe != nil && ms.Probe.DurationSec > 0 {
			var xPx float64
			if _, err := fmt.Sscanf(ev.Value, "%f,", &xPx); err == nil {
				trackW := ComputeTrackWidth(s.ViewportW)
				a.seekToLocked(XToTime(xPx, ms.Probe.DurationSec, trackW))
			}
		}
	case "playhead":
		if ev.Kind == pluginapi.UIEventDragEnd && ms.Probe != nil && ms.Probe.DurationSec > 0 {
			var xPx float64
			_, _ = fmt.Sscanf(ev.Value, "%f,", &xPx)
			trackW := ComputeTrackWidth(s.ViewportW)
			a.seekToLocked(ApplyPlayheadDrag(xPx, ms.Probe.DurationSec, trackW))
		}
	case "trim_start", "trim_end":
		if ev.Kind == pluginapi.UIEventDragEnd && ms.Probe != nil && ms.Probe.DurationSec > 0 {
			var xPx float64
			_, _ = fmt.Sscanf(ev.Value, "%f,", &xPx)
			trackW := ComputeTrackWidth(s.ViewportW)
			ns, ne := ApplyHandleDrag(ev.Node, xPx, ms.StartSec, ms.EndSec, ms.Probe.DurationSec, trackW)
			ms.StartSec, ms.EndSec = ns, ne
			ms.StartText = FormatTimestamp(ns)
			ms.EndText = FormatTimestamp(ne)
			if ev.Node == "trim_start" {
				a.seekToLocked(ns)
			} else {
				a.seekToLocked(ne)
			}
		}
	case "trim_window":
		if ev.Kind == pluginapi.UIEventDragEnd && ms.Probe != nil && ms.Probe.DurationSec > 0 {
			var xPx float64
			_, _ = fmt.Sscanf(ev.Value, "%f,", &xPx)
			trackW := ComputeTrackWidth(s.ViewportW)
			ns, ne := ApplyWindowDrag(xPx-float64(HandleWidth)/2, ms.StartSec, ms.EndSec, ms.Probe.DurationSec, trackW)
			ms.StartSec, ms.EndSec = ns, ne
			ms.StartText = FormatTimestamp(ns)
			ms.EndText = FormatTimestamp(ne)
			a.seekToLocked(ns)
		}
	case "time_start_input":
		ms.StartText = ev.Value
		if sec, ok := ParseTimestamp(ev.Value); ok && ms.Probe != nil {
			if ms.Probe.DurationSec > 0 && sec > ms.Probe.DurationSec {
				sec = ms.Probe.DurationSec
			}
			if sec >= ms.EndSec {
				sec = max(0, ms.EndSec-0.5)
			}
			ms.StartSec = sec
			a.seekToLocked(sec)
		}
	case "time_end_input":
		ms.EndText = ev.Value
		if sec, ok := ParseTimestamp(ev.Value); ok && ms.Probe != nil {
			if ms.Probe.DurationSec > 0 && sec > ms.Probe.DurationSec {
				sec = ms.Probe.DurationSec
			}
			if sec <= ms.StartSec {
				sec = ms.StartSec + 0.5
			}
			ms.EndSec = sec
			a.seekToLocked(sec)
		}
	case "btn_start_minus":
		a.nudgeStartLocked(-1)
	case "btn_start_plus":
		a.nudgeStartLocked(+1)
	case "btn_end_minus":
		a.nudgeEndLocked(-1)
	case "btn_end_plus":
		a.nudgeEndLocked(+1)
	case "btn_trim_reset":
		ms.StartSec = 0
		if ms.Probe != nil && ms.Probe.DurationSec > 0 {
			ms.EndSec = ms.Probe.DurationSec
			ms.StartText = FormatTimestamp(0)
			ms.EndText = FormatTimestamp(ms.Probe.DurationSec)
		} else {
			ms.EndSec = 0
			ms.StartText = ""
			ms.EndText = ""
		}
		a.seekToLocked(0)
	case "btn_add_clip":
		a.addCurrentClipLocked()
	case "btn_split_chapters":
		a.splitChaptersLocked()

	// Streams controls
	case "st_mute_audio":
		s.Opts.MuteAudio = ev.Value == "true"
	case "st_audio_track":
		if idx, err := strconv.Atoi(ev.Value); err == nil {
			s.Opts.AudioTrackIdx = idx
		}
	case "st_ext_audio":
		s.Opts.ExternalAudioPath = firstPickedPath(ev.Value)
	case "st_loudnorm":
		s.Opts.Loudnorm = ev.Value == "true"
	case "st_sub_mode":
		s.Opts.SubMode = ev.Value
	case "st_ext_sub":
		s.Opts.ExternalSubPath = firstPickedPath(ev.Value)
	case "st_strip_meta":
		s.Opts.StripMetadata = ev.Value == "true"
	case "st_meta_title":
		s.Opts.MetaTitle = ev.Value
	case "st_meta_artist":
		s.Opts.MetaArtist = ev.Value

	// Frames controls
	case "fr_op":
		s.Opts.FramesOp = ev.Value
	case "fr_interval":
		if v, err := strconv.ParseFloat(ev.Value, 64); err == nil && v > 0 {
			s.Opts.FrameIntervalSec = v
		}
	case "fr_format":
		s.Opts.FrameFormat = ev.Value
	case "fr_sheet_grid":
		var c, r int
		if _, err := fmt.Sscanf(ev.Value, "%dx%d", &c, &r); err == nil && c >= 2 && r >= 2 {
			s.Opts.SheetCols, s.Opts.SheetRows = c, r
		}
	case "fr_gif_fps":
		if v, err := strconv.Atoi(ev.Value); err == nil && v > 0 {
			s.Opts.GIFFPS = v
		}
	case "fr_gif_width":
		if v, err := strconv.Atoi(ev.Value); err == nil && v > 0 {
			s.Opts.GIFWidth = v
		}

	case "output_dir_picker":
		if strings.TrimSpace(ev.Value) != "" {
			s.OutputDir = ev.Value
		}
	default:
		return false
	}
	return true
}

func (a *App) switchModeLocked(nextMode string) {
	s := &a.state
	next := normalizeMode(nextMode)
	cur := normalizeMode(s.Mode)
	if next == cur {
		return
	}
	a.loggerLocked().Debug("mode switched", "from", cur, "to", next)
	prevSess := s.SessionFor(cur)
	prevSess.IsPlaying = false
	s.FullscreenOpen = false
	s.Mode = next
	nextSess := s.SessionFor(next)
	nextSess.IsPlaying = false
	s.PlaySeq++
	if nextSess.Probe != nil {
		nextSess.SeekTargetSec = nextSess.PlayheadSec
		s.SeekSeq++
	}
}

func (a *App) clearSessionLocked(mode string) {
	ctrl := a.workerCtrlLocked(mode)
	if ctrl.probeCancel != nil {
		ctrl.probeCancel()
		ctrl.probeCancel = nil
	}
	if ctrl.stripCancel != nil {
		ctrl.stripCancel()
		ctrl.stripCancel = nil
	}
	if ctrl.proxyCancel != nil {
		ctrl.proxyCancel()
		ctrl.proxyCancel = nil
	}
	ctrl.probeSeq++
	ms := a.state.SessionFor(mode)
	rate := ms.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	vol := ms.Volume
	muted := ms.Muted
	fit := ms.VideoFit
	*ms = defaultModeSession()
	ms.PlaybackRate = rate
	ms.Volume = vol
	ms.Muted = muted
	if fit != "" {
		ms.VideoFit = fit
	}
}

func (a *App) handleShortcutLocked(ctx context.Context, spec string) bool {
	s := &a.state
	activeMode := normalizeMode(s.Mode)
	ms := s.SessionFor(activeMode)
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "escape":
		s.FullscreenOpen = false
		if s.DetectModalOpen {
			s.DetectModalOpen = false
			s.DetectCandidates = nil
			s.DetectSelectedIdx = 0
		}
	case "space", "k":
		a.togglePlayPauseLocked(ctx)
	case "j":
		a.seekToLocked(ms.PlayheadSec - 5)
	case "l":
		a.seekToLocked(ms.PlayheadSec + 5)
	case "i":
		if modeUsesTrimRange(activeMode) {
			a.markInAtPlayheadLocked()
		}
	case "o":
		if modeUsesTrimRange(activeMode) {
			a.markOutAtPlayheadLocked()
		}
	case "home":
		if modeUsesTrimRange(activeMode) {
			a.seekToLocked(ms.StartSec)
		}
	case "end":
		if modeUsesTrimRange(activeMode) {
			a.seekToLocked(ms.EndSec)
		}
	case ",":
		a.stepFrameLocked(-1)
	case ".":
		a.stepFrameLocked(+1)
	case "m":
		ms.Muted = !ms.Muted
	case "f":
		if ms.Probe != nil && ms.Probe.HasVideo() && ms.PreviewLoaded && !ms.ProxyLoading && !ms.ProxyRequired && s.VideoPreviewMode != VideoPreviewOff {
			s.FullscreenOpen = !s.FullscreenOpen
		}
	case "shift+l":
		if modeUsesTrimRange(activeMode) {
			ms.LoopSelection = !ms.LoopSelection
		}
	case "s":
		if ms.Probe != nil && ms.Probe.HasVideo() && s.HasFFmpeg {
			sec := ms.PlayheadSec
			a.mu.Unlock()
			a.saveHDFrameAsync(ctx, activeMode, sec, "frame")
			a.mu.Lock()
			return true
		}
	}
	return false
}

func (a *App) handleDynamicNodeLocked(ev pluginapi.UIEvent) bool {
	s := &a.state
	activeMode := normalizeMode(s.Mode)
	ms := s.SessionFor(activeMode)
	switch {
	case strings.HasPrefix(ev.Node, "preset_"):
		ApplyConvertPreset(s, strings.TrimPrefix(ev.Node, "preset_"))
	case strings.HasPrefix(ev.Node, "file_select_"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(ev.Node, "file_select_")); err == nil && idx >= 0 && idx < len(ms.InputFiles) {
			ms.ActiveFileIdx = idx
			return true
		}
	case strings.HasPrefix(ev.Node, "file_remove_"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(ev.Node, "file_remove_")); err == nil && idx >= 0 && idx < len(ms.InputFiles) {
			wasActive := idx == ms.ActiveFileIdx
			ms.InputFiles = append(ms.InputFiles[:idx], ms.InputFiles[idx+1:]...)
			if len(ms.InputFiles) < 2 && s.Opts.ConcatMode == "concat_files" {
				s.Opts.ConcatMode = "single"
			}
			if len(ms.InputFiles) == 0 {
				a.clearSessionLocked(activeMode)
				preview.CleanupAssets(a.assetsDir, "ff_"+activeMode+"_")
				return false
			}
			if idx < ms.ActiveFileIdx {
				ms.ActiveFileIdx--
			} else if ms.ActiveFileIdx >= len(ms.InputFiles) {
				ms.ActiveFileIdx = len(ms.InputFiles) - 1
			}
			return wasActive
		}
	case strings.HasPrefix(ev.Node, "clip_select_"):
		id := strings.TrimPrefix(ev.Node, "clip_select_")
		for _, cl := range ms.Clips {
			if cl.ID == id {
				ms.StartSec = cl.StartSec
				ms.EndSec = cl.EndSec
				ms.StartText = FormatTimestamp(cl.StartSec)
				ms.EndText = FormatTimestamp(cl.EndSec)
				a.seekToLocked(cl.StartSec)
				break
			}
		}
	case strings.HasPrefix(ev.Node, "clip_remove_"):
		id := strings.TrimPrefix(ev.Node, "clip_remove_")
		filtered := ms.Clips[:0]
		for _, cl := range ms.Clips {
			if cl.ID != id {
				filtered = append(filtered, cl)
			}
		}
		ms.Clips = filtered
	}
	return false
}
