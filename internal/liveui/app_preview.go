package liveui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func (a *App) updateLoadingStageLocked(mode string) {
	ms := a.state.SessionFor(mode)
	if ms.ProbeLoading {
		ms.LoadingStage = "Inspecting media streams…"
		ms.LoadingPct = 25
		return
	}
	ms.LoadingStage = ""
	ms.LoadingPct = 100
}

func (a *App) cancelLoadingLocked(mode string) {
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
	ms.ProbeLoading = false
	ms.FilmstripLoading = false
	ms.ProxyLoading = false
	ms.PreviewLoaded = false
	ms.ProxyRequired = false
	ms.ProxyReason = ""
	ms.ProxyStage = ""
	ms.TryNativeOverride = false
	ms.LoadingStage = ""
	ms.LoadingFile = ""
	ms.LoadingPct = 0
	ms.IsPlaying = false
	ms.PlayEnded = false
	ms.PlayheadSec = 0
	ms.VideoReady = false
	ms.VideoErr = ""
	ms.Probe = nil
	ms.StripAsset = ""
	ms.PosterAsset = ""
	ms.ProxyAsset = ""
	a.state.StatusMsg = "Media loading canceled."
}

func (a *App) probeActiveFile(parentCtx context.Context, mode string) {
	m := normalizeMode(mode)
	a.mu.Lock()
	ms := a.state.SessionFor(m)
	if len(ms.InputFiles) == 0 || ms.ActiveFileIdx >= len(ms.InputFiles) {
		a.mu.Unlock()
		return
	}
	if !a.state.HasFFmpeg {
		ms.ProbeError = "FFmpeg is required to inspect media files. Click Download FFmpeg above."
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
		return
	}
	ctrl := a.workerCtrlLocked(m)
	if ctrl.probeCancel != nil {
		ctrl.probeCancel()
	}
	if ctrl.stripCancel != nil {
		ctrl.stripCancel()
		ctrl.stripCancel = nil
	}
	if ctrl.proxyCancel != nil {
		ctrl.proxyCancel()
		ctrl.proxyCancel = nil
	}
	pctx, cancel := context.WithCancel(pluginapi.WithLogger(parentCtx, a.loggerLocked()))
	ctrl.probeCancel = cancel
	ctrl.probeSeq++
	seq := ctrl.probeSeq

	filePath := ms.InputFiles[ms.ActiveFileIdx]
	ffBin := a.state.FFmpegPath
	fpBin := a.state.FFprobePath
	assetsDir := a.assetsDir
	ms.ProbeLoading = true
	ms.FilmstripLoading = false
	ms.PreviewLoaded = false
	ms.ProxyRequired = false
	ms.ProxyReason = ""
	ms.ProxyStage = ""
	ms.TryNativeOverride = false
	ms.ProbeError = ""
	a.state.ErrorMsg = ""
	ms.IsPlaying = false
	ms.PlayEnded = false
	ms.PlayheadSec = 0
	ms.SeekTargetSec = 0
	a.state.PlaySeq++
	a.state.SeekSeq++
	ms.VideoReady = false
	ms.VideoErr = ""
	ms.ProxyAsset = ""
	ms.StripAsset = ""
	ms.PosterAsset = ""
	ms.ProxyLoading = false
	ms.ProxyTried = false
	a.state.FullscreenOpen = false
	ms.LoadingFile = filepath.Base(filePath)
	a.updateLoadingStageLocked(m)
	a.state.StatusMsg = ""
	tree := RenderTree(a.state)
	a.mu.Unlock()
	a.renderTree(tree, true)

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		probe, err := engine.ProbeMedia(pctx, fpBin, ffBin, filePath)
		if pctx.Err() != nil {
			return
		}
		if err != nil {
			a.mu.Lock()
			curCtrl := a.workerCtrlLocked(m)
			curMS := a.state.SessionFor(m)
			if seq == curCtrl.probeSeq && !a.closed {
				curMS.ProbeLoading = false
				curMS.FilmstripLoading = false
				curMS.ProxyLoading = false
				a.updateLoadingStageLocked(m)
				curMS.ProbeError = err.Error()
				a.state.StatusMsg = ""
				t := RenderTree(a.state)
				a.mu.Unlock()
				a.renderTree(t, true)
				return
			}
			a.mu.Unlock()
			return
		}

		a.mu.Lock()
		curCtrl := a.workerCtrlLocked(m)
		if seq != curCtrl.probeSeq || a.closed {
			a.mu.Unlock()
			return
		}
		preview.CleanupAssets(assetsDir, "ff_"+m+"_")
		curMS := a.state.SessionFor(m)
		curMS.ProbeLoading = false
		curMS.Probe = probe
		curMS.StartSec = 0
		curMS.EndSec = probe.DurationSec
		curMS.StartText = FormatTimestamp(0)
		curMS.EndText = FormatTimestamp(probe.DurationSec)
		curMS.Clips = nil
		if a.state.Opts.AudioTrackIdx >= len(probe.AudioStreams) {
			a.state.Opts.AudioTrackIdx = -1
		}
		if len(curMS.InputFiles) < 2 && a.state.Opts.ConcatMode == "concat_files" {
			a.state.Opts.ConcatMode = "single"
		}
		a.state.StatusMsg = ""
		a.updateLoadingStageLocked(m)

		if a.state.TimelineFilmstrip && modeUsesTrimRange(m) && probe.HasVideo() && probe.DurationSec > 0 && assetsDir != "" {
			a.startFilmstripBuildLocked(parentCtx, m, seq, probe)
		}
		if shouldAutoPreview(a.state.VideoPreviewMode, m) {
			a.activatePreviewLocked(parentCtx, m)
		}
		initialTree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(initialTree, true)
	}()
}

func (a *App) startFilmstripBuildLocked(parentCtx context.Context, mode string, seq uint64, probe *engine.MediaProbe) {
	m := normalizeMode(mode)
	ms := a.state.SessionFor(m)
	if a.assetsDir == "" || !a.state.HasFFmpeg || probe == nil || !probe.HasVideo() || probe.DurationSec <= 0 {
		return
	}
	ctrl := a.workerCtrlLocked(m)
	if ctrl.stripCancel != nil {
		ctrl.stripCancel()
	}
	sctx, cancel := context.WithCancel(pluginapi.WithLogger(parentCtx, a.loggerLocked()))
	ctrl.stripCancel = cancel
	a.state.AssetRev++
	rev := a.state.AssetRev
	ms.FilmstripLoading = true

	ffBin := a.state.FFmpegPath
	assetsDir := a.assetsDir
	filePath := probe.Path
	dur := probe.DurationSec
	hwPlan := a.state.HWPlan
	trackW := ComputeTrackWidth(a.state.ViewportW)
	numTiles := clampIntRange(int(math.Round(float64(trackW)/110.0)), 8, 12)
	tileW := max(80, int(math.Round(float64(trackW)/float64(numTiles))))
	const tileH = 54

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		sName := fmt.Sprintf("ff_%s_strip_%d.jpg", m, rev)
		var stripAsset string
		if preview.BuildFilmstripWithHW(sctx, ffBin, filePath, dur, numTiles, tileW, tileH, hwPlan, filepath.Join(assetsDir, sName)) == nil {
			stripAsset = sName
		}
		if sctx.Err() != nil {
			return
		}
		a.mu.Lock()
		c2 := a.workerCtrlLocked(m)
		if seq != c2.probeSeq || a.closed {
			a.mu.Unlock()
			return
		}
		ms2 := a.state.SessionFor(m)
		ms2.StripAsset = stripAsset
		ms2.FilmstripLoading = false
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
	}()
}

func (a *App) activatePreviewLocked(parentCtx context.Context, mode string) {
	m := normalizeMode(mode)
	if a.state.VideoPreviewMode == VideoPreviewOff {
		return
	}
	ms := a.state.SessionFor(m)
	if ms.Probe == nil {
		return
	}
	ms.PreviewLoaded = true
	ms.VideoErr = ""
	ms.ProxyRequired = false
	ms.ProxyReason = ""
	if ms.ProxyAsset != "" || ms.TryNativeOverride || !preview.NeedsPreviewProxy(ms.Probe) || a.assetsDir == "" || !a.state.HasFFmpeg {
		return
	}
	ctrl := a.workerCtrlLocked(m)
	switch a.state.PreviewProxyPolicy {
	case ProxyPolicyOff:
		return
	case ProxyPolicyAuto:
		a.startProxyBuildLocked(parentCtx, m, ctrl.probeSeq, ms.Probe)
	case ProxyPolicyRemuxOnly:
		if preview.CanFastRemuxProxy(ms.Probe) {
			a.startProxyBuildLocked(parentCtx, m, ctrl.probeSeq, ms.Probe)
		} else {
			ms.ProxyRequired = true
			ms.ProxyReason = describeProxyRequirement(ms.Probe)
		}
	case ProxyPolicyManual:
		ms.ProxyRequired = true
		ms.ProxyReason = describeProxyRequirement(ms.Probe)
	}
}

func describeProxyRequirement(probe *engine.MediaProbe) string {
	if probe == nil {
		return "This format needs a lightweight MP4 preview proxy for OS playback."
	}
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(probe.Path), "."))
	if ext == "" {
		ext = "Media"
	}
	if probe.SizeBytes > preview.MaxRemuxProxyBytes {
		return fmt.Sprintf("%s (%s) exceeds the 240 MB fast-remux limit. Build a fast 480p proxy or export directly.", ext, formatBytesHuman(probe.SizeBytes))
	}
	if probe.HasVideo() {
		vc := strings.ToUpper(probe.VideoStreams[0].Codec)
		return fmt.Sprintf("%s (%s) needs a 480p H.264 preview proxy for smooth playback. You can still configure and export immediately.", ext, vc)
	}
	return fmt.Sprintf("%s audio needs a quick audio preview proxy, or you can export directly.", ext)
}

func (a *App) startProxyBuildLocked(parentCtx context.Context, mode string, seq uint64, probe *engine.MediaProbe) {
	m := normalizeMode(mode)
	ms := a.state.SessionFor(m)
	if a.assetsDir == "" || !a.state.HasFFmpeg || probe == nil || ms.ProxyLoading {
		return
	}
	ctrl := a.workerCtrlLocked(m)
	if ctrl.proxyCancel != nil {
		ctrl.proxyCancel()
	}
	xctx, cancel := context.WithCancel(pluginapi.WithLogger(parentCtx, a.loggerLocked()))
	ctrl.proxyCancel = cancel
	a.state.AssetRev++
	rev := a.state.AssetRev
	ms.ProxyRequired = false
	ms.ProxyReason = ""
	ms.ProxyLoading = true
	ms.ProxyTried = true
	hwPlan := a.state.HWPlan
	switch {
	case !probe.HasVideo():
		ms.ProxyStage = "Preparing audio preview…"
	case preview.CanFastRemuxProxy(probe):
		ms.ProxyStage = "Remuxing container for preview…"
	case hwPlan.Active():
		ms.ProxyStage = "Building 480p GPU preview proxy…"
	default:
		ms.ProxyStage = "Building 480p preview proxy…"
	}
	ffBin := a.state.FFmpegPath
	assetsDir := a.assetsDir
	filePath := probe.Path

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		proxyExt := ".mp4"
		if !probe.HasVideo() {
			proxyExt = ".flac"
		}
		proxyName := fmt.Sprintf("ff_%s_proxy_%d%s", m, rev, proxyExt)
		err := preview.BuildPlayableProxyWithHW(xctx, ffBin, filePath, probe, hwPlan, filepath.Join(assetsDir, proxyName))
		if xctx.Err() != nil {
			return
		}
		a.mu.Lock()
		c2 := a.workerCtrlLocked(m)
		if seq != c2.probeSeq || a.closed {
			a.mu.Unlock()
			return
		}
		ms2 := a.state.SessionFor(m)
		ms2.ProxyLoading = false
		ms2.ProxyStage = ""
		if err == nil {
			ms2.ProxyAsset = proxyName
			ms2.ProxyRequired = false
			ms2.ProxyReason = ""
			ms2.VideoErr = ""
		} else {
			ms2.ProxyRequired = true
			ms2.ProxyReason = "Preview proxy failed: " + err.Error()
			ms2.VideoErr = ms2.ProxyReason
		}
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
	}()
}
