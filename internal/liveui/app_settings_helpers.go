package liveui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-sdk/bindiscover"
	"github.com/seiortech/mtools-sdk/pluginapi"
	"github.com/seiortech/mtools-sdk/settings"
)

func (a *App) applySettingsLocked(settings map[string]string, isInitial bool) {
	prev := a.state.Settings
	a.state.Settings = settings
	if lang := strings.TrimSpace(settings["language"]); lang != "" && lang != "global" {
		a.state.Lang = normalizeLang(lang, "")
	}
	if isInitial || settings["output_dir"] != prev["output_dir"] || strings.TrimSpace(a.state.OutputDir) == "" {
		outDir := expandHome(settings["output_dir"])
		if outDir == "" {
			outDir = expandHome("~/Downloads")
		}
		a.state.OutputDir = outDir
	}
	if c := strings.TrimSpace(settings["default_container"]); c != "" {
		if isInitial || c != strings.TrimSpace(prev["default_container"]) {
			a.state.Opts.Container = c
			if engine.IsAudioOnlyContainer(c) {
				a.state.ConvertMediaKind = "audio"
			} else {
				a.state.ConvertMediaKind = "video"
			}
		}
	}
	a.state.Opts.Overwrite = settings["overwrite_policy"] == "overwrite"
	a.state.VideoPreviewMode = normalizeVideoPreviewMode(settings["video_preview"])
	a.state.TimelineFilmstrip = strings.TrimSpace(settings["timeline_filmstrip"]) != "false"
	a.state.PreviewProxyPolicy = normalizeProxyPolicy(settings["preview_proxy"])
	a.state.HWAccelMode = engine.NormalizeHWAccelMode(settings["hardware_accel"])
	a.state.HWBackend = engine.NormalizeHWBackend(settings["hardware_backend"])
}

func (a *App) reloadSettingsFromDiskLocked(force bool) bool {
	merged := make(map[string]string, len(a.state.Settings)+8)
	for k, v := range a.state.Settings {
		merged[k] = v
	}

	changed := false
	if a.settingsFile != "" {
		if info, err := os.Stat(a.settingsFile); err == nil {
			if force || a.settingsModTime.IsZero() || !info.ModTime().Equal(a.settingsModTime) {
				if data, rerr := os.ReadFile(a.settingsFile); rerr == nil {
					var loaded map[string]any
					if json.Unmarshal(data, &loaded) == nil {
						for k, v := range loaded {
							switch tv := v.(type) {
							case string:
								if k == "output_dir" && shouldKeepExpandedDir(merged[k], tv) {
									continue
								}
								merged[k] = tv
							case bool:
								merged[k] = strconv.FormatBool(tv)
							}
						}
						a.settingsModTime = info.ModTime()
						changed = true
					}
				}
			}
		}
	}

	if a.appSettingsFile != "" {
		if info, err := os.Stat(a.appSettingsFile); err == nil {
			if force || a.appSettingsModTime.IsZero() || !info.ModTime().Equal(a.appSettingsModTime) {
				if data, rerr := os.ReadFile(a.appSettingsFile); rerr == nil {
					var appLoaded map[string]any
					if json.Unmarshal(data, &appLoaded) == nil {
						if lvl, ok := appLoaded[pluginapi.SettingLogLevel].(string); ok && strings.TrimSpace(lvl) != "" {
							merged[pluginapi.SettingLogLevel] = strings.TrimSpace(lvl)
						}
						if stDir, ok := appLoaded[pluginapi.SettingSharedToolsDir].(string); ok {
							trimmed := strings.TrimSpace(stDir)
							if !shouldKeepExpandedDir(merged[pluginapi.SettingSharedToolsDir], trimmed) {
								merged[pluginapi.SettingSharedToolsDir] = trimmed
							}
						}
						a.appSettingsModTime = info.ModTime()
						changed = true
					}
				}
			}
		}
	}

	if !changed {
		return false
	}

	if merged["ffmpeg_path"] != a.state.Settings["ffmpeg_path"] ||
		merged[pluginapi.SettingSharedToolsDir] != a.state.Settings[pluginapi.SettingSharedToolsDir] {
		a.ffCache = cachedBin{}
		a.hwCache = cachedHWCaps{}
		a.hwProbingPath = ""
		a.state.FFmpegVersion = ""
	}
	if merged["ffprobe_path"] != a.state.Settings["ffprobe_path"] ||
		merged[pluginapi.SettingSharedToolsDir] != a.state.Settings[pluginapi.SettingSharedToolsDir] {
		a.fpCache = cachedBin{}
	}
	if lvl := merged[pluginapi.SettingLogLevel]; lvl != "" && a.session != nil {
		a.session.SetLogLevel(lvl)
	}
	a.applySettingsLocked(merged, false)
	a.loggerLocked().Info("settings reloaded",
		"video_preview", a.state.VideoPreviewMode,
		"filmstrip", a.state.TimelineFilmstrip,
		"proxy_policy", a.state.PreviewProxyPolicy,
		"hw_accel", a.state.HWAccelMode,
		"hw_backend", a.state.HWBackend,
		"log_level", merged[pluginapi.SettingLogLevel],
	)
	return true
}

func (a *App) reconcileSessionsWithSettingsLocked(ctx context.Context) {
	allModes := []string{engine.ModeConvert, engine.ModeTrim, engine.ModeStreams, engine.ModeFrames}
	activeMode := normalizeMode(a.state.Mode)
	for _, m := range allModes {
		ms := a.state.SessionFor(m)
		ctrl := a.workerCtrlLocked(m)
		if a.state.VideoPreviewMode == VideoPreviewOff {
			if ctrl.proxyCancel != nil {
				ctrl.proxyCancel()
				ctrl.proxyCancel = nil
			}
			ms.PreviewLoaded = false
			ms.ProxyLoading = false
			ms.ProxyRequired = false
			ms.IsPlaying = false
			if m == activeMode {
				a.state.FullscreenOpen = false
				a.state.PlaySeq++
			}
		}
		if !a.state.TimelineFilmstrip {
			if ctrl.stripCancel != nil {
				ctrl.stripCancel()
				ctrl.stripCancel = nil
			}
			ms.FilmstripLoading = false
			ms.StripAsset = ""
		}
	}

	ms := a.state.SessionFor(activeMode)
	ctrl := a.workerCtrlLocked(activeMode)
	if ms.Probe == nil || ms.ProbeLoading {
		return
	}
	if a.state.TimelineFilmstrip && modeUsesTrimRange(activeMode) && ms.Probe.HasVideo() && ms.Probe.DurationSec > 0 && ms.StripAsset == "" && !ms.FilmstripLoading && a.assetsDir != "" && a.state.HasFFmpeg {
		a.startFilmstripBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
	}
	if shouldAutoPreview(a.state.VideoPreviewMode, activeMode) && !ms.PreviewLoaded {
		a.activatePreviewLocked(ctx, activeMode)
	}
	if ms.PreviewLoaded && ms.ProxyRequired && !ms.ProxyLoading && ms.ProxyAsset == "" {
		switch a.state.PreviewProxyPolicy {
		case ProxyPolicyOff:
			ms.ProxyRequired = false
			ms.TryNativeOverride = true
		case ProxyPolicyAuto:
			if a.assetsDir != "" && a.state.HasFFmpeg {
				a.startProxyBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
			}
		case ProxyPolicyRemuxOnly:
			if preview.CanFastRemuxProxy(ms.Probe) && a.assetsDir != "" && a.state.HasFFmpeg {
				a.startProxyBuildLocked(ctx, activeMode, ctrl.probeSeq, ms.Probe)
			}
		}
	}
}

func (a *App) refreshHelpersLocked(ctx context.Context) {
	now := time.Now()
	if a.ffCache.checkedAt.IsZero() || now.Sub(a.ffCache.checkedAt) > binaryCacheTTL {
		p, err := engine.ResolveFFmpeg(a.state.Settings["ffmpeg_path"], a.dataDir, a.state.Settings)
		a.ffCache = cachedBin{path: p, err: err, checkedAt: now}
	}
	if a.fpCache.checkedAt.IsZero() || now.Sub(a.fpCache.checkedAt) > binaryCacheTTL {
		p, err := engine.ResolveFFprobe(a.state.Settings["ffprobe_path"], a.dataDir, a.state.Settings)
		a.fpCache = cachedBin{path: p, err: err, checkedAt: now}
	}
	a.state.HasFFmpeg = a.ffCache.err == nil
	a.state.FFmpegPath = a.ffCache.path
	a.state.HasFFprobe = a.fpCache.err == nil
	a.state.FFprobePath = a.fpCache.path
	if a.state.HasFFmpeg {
		if a.hwCache.checked && a.hwCache.ffPath == a.state.FFmpegPath {
			a.state.HWCaps = a.hwCache.caps
		} else {
			a.state.HWCaps = engine.HWCapabilities{}
			a.startHWProbeLocked(ctx, a.state.FFmpegPath)
		}
	} else {
		a.state.HWCaps = engine.HWCapabilities{}
		a.hwProbingPath = ""
	}
	a.state.HWPlan = engine.ResolveHWPlan(a.state.HWAccelMode, a.state.HWBackend, a.state.HWCaps, runtime.GOOS)
}

func (a *App) startHWProbeLocked(parentCtx context.Context, ffPath string) {
	if a.closed || strings.TrimSpace(ffPath) == "" || a.hwProbingPath == ffPath {
		return
	}
	if a.hwProbeCancel != nil {
		a.hwProbeCancel()
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	hctx, cancel := context.WithCancel(pluginapi.WithLogger(parentCtx, a.loggerLocked()))
	a.hwProbeCancel = cancel
	a.hwProbingPath = ffPath

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		caps := engine.ProbeHWCapabilities(hctx, ffPath)
		if hctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.closed || a.state.FFmpegPath != ffPath {
			a.mu.Unlock()
			return
		}
		a.hwCache = cachedHWCaps{
			ffPath:  ffPath,
			caps:    caps,
			checked: true,
		}
		a.hwProbingPath = ""
		a.state.HWCaps = caps
		a.state.HWPlan = engine.ResolveHWPlan(a.state.HWAccelMode, a.state.HWBackend, caps, runtime.GOOS)
		a.loggerLocked().Info("hardware plan resolved", "summary", a.state.HWPlan.SummaryLabel)
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
	}()
}

func (a *App) startFFmpegDownloadLocked(parentCtx context.Context) {
	if a.closed || a.state.FFmpegDownloading {
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	var targetDir string
	if a.session != nil {
		targetDir = a.session.SharedToolsDir()
	}
	if strings.TrimSpace(targetDir) == "" {
		targetDir = strings.TrimSpace(a.state.Settings[pluginapi.SettingSharedToolsDir])
	}
	if strings.TrimSpace(targetDir) == "" && a.dataDir != "" {
		targetDir = filepath.Join(a.dataDir, "bin")
	}
	if strings.TrimSpace(targetDir) == "" {
		a.state.ErrorMsg = "Unable to determine a directory to install ffmpeg."
		return
	}
	if a.dlCancel != nil {
		a.dlCancel()
	}
	dctx, cancel := context.WithCancel(pluginapi.WithLogger(parentCtx, a.loggerLocked()))
	a.dlCancel = cancel
	a.state.FFmpegDownloading = true
	a.state.FFmpegDownloadPct = 5
	a.state.FFmpegDownloadMsg = "Downloading ffmpeg…"
	a.state.ErrorMsg = ""
	a.loggerLocked().Info("FFmpeg download started from banner", "target_dir", filepath.Base(targetDir))

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		var lastPush time.Time
		dest, err := engine.EnsureFFmpegInDir(dctx, targetDir, func(done, total int64) {
			pct := 50.0
			if total > 0 {
				pct = (float64(done) / float64(total)) * 100
			}
			now := time.Now()
			if !lastPush.IsZero() && now.Sub(lastPush) < 250*time.Millisecond {
				return
			}
			lastPush = now
			a.mu.Lock()
			if !a.state.FFmpegDownloading || a.closed {
				a.mu.Unlock()
				return
			}
			a.state.FFmpegDownloadPct = pct
			a.state.FFmpegDownloadMsg = fmt.Sprintf("Downloading ffmpeg %.0f%%…", pct)
			t := RenderTree(a.state)
			a.mu.Unlock()
			a.renderTree(t, false)
		})

		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return
		}
		a.state.FFmpegDownloading = false
		a.state.FFmpegDownloadPct = 0
		a.state.FFmpegDownloadMsg = ""
		if err != nil {
			if dctx.Err() != nil {
				a.state.StatusMsg = "FFmpeg download canceled."
			} else {
				a.loggerLocked().Error("FFmpeg banner download failed", "err", pluginapi.RedactString(err.Error()))
				a.state.ErrorMsg = "FFmpeg download failed: " + err.Error()
			}
			t := RenderTree(a.state)
			a.mu.Unlock()
			a.renderTree(t, true)
			return
		}
		a.loggerLocked().Info("FFmpeg installed from banner", "dest", filepath.Base(dest))
		a.ffCache = cachedBin{}
		a.hwCache = cachedHWCaps{}
		a.hwProbingPath = ""
		a.refreshHelpersLocked(parentCtx)
		a.state.StatusMsg = "Installed ffmpeg: " + filepath.Base(dest)
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
	}()
}

func (a *App) effectiveSharedToolsDirLocked() string {
	if a.session != nil {
		if d := strings.TrimSpace(a.session.SharedToolsDir()); d != "" {
			return d
		}
	}
	return strings.TrimSpace(a.state.Settings[pluginapi.SettingSharedToolsDir])
}

func (a *App) startBinaryDetectLocked(parentCtx context.Context) {
	if a.closed || a.state.DetectingFFmpeg {
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if a.detectCancel != nil {
		a.detectCancel()
	}
	timeout := a.detectTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dctx, cancel := context.WithTimeout(pluginapi.WithLogger(parentCtx, a.loggerLocked()), timeout)
	a.detectCancel = cancel

	configuredPath := strings.TrimSpace(a.state.Settings["ffmpeg_path"])
	sharedDir := a.effectiveSharedToolsDirLocked()
	dataDir := a.dataDir
	disc := a.discoverer

	a.state.DetectingFFmpeg = true
	a.state.ErrorMsg = ""
	a.state.StatusMsg = ""
	a.loggerLocked().Info("FFmpeg binary auto-detect started")

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()

		cands := engine.DiscoverFFmpegWith(dctx, disc, configuredPath, sharedDir, dataDir)

		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return
		}
		a.state.DetectingFFmpeg = false
		if parentCtx.Err() != nil {
			a.mu.Unlock()
			return
		}
		switch len(cands) {
		case 0:
			if errors.Is(dctx.Err(), context.DeadlineExceeded) {
				a.loggerLocked().Warn("FFmpeg auto-detect timed out")
				a.state.ErrorMsg = trLang(
					a.state.Lang,
					"FFmpeg auto-detect timed out. Click Download FFmpeg to install automatically, or set a custom path in Tool Settings.",
					"Deteksi otomatis FFmpeg habis waktu. Klik Unduh FFmpeg untuk memasang otomatis, atau atur lokasi kustom di Pengaturan Alat.",
				)
			} else {
				a.loggerLocked().Info("FFmpeg auto-detect found 0 binaries")
				a.state.ErrorMsg = trLang(
					a.state.Lang,
					"No FFmpeg installation found. Click Download FFmpeg to install automatically, or set a custom path in Tool Settings.",
					"Instalasi FFmpeg tidak ditemukan. Klik Unduh FFmpeg untuk memasang otomatis, atau atur lokasi kustom di Pengaturan Alat.",
				)
			}
		case 1:
			a.loggerLocked().Info("FFmpeg auto-detect found 1 binary", "source", string(cands[0].Source), "version", cands[0].Version)
			a.applyDetectedFFmpegLocked(parentCtx, cands[0])
		default:
			a.loggerLocked().Info("FFmpeg auto-detect found multiple binaries", "count", len(cands))
			a.state.DetectCandidates = cands
			a.state.DetectSelectedIdx = 0
			a.state.DetectModalOpen = true
		}
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
	}()
}

func (a *App) applyDetectedFFmpegLocked(ctx context.Context, cand bindiscover.Candidate) {
	ffPath := filepath.Clean(strings.TrimSpace(cand.Path))
	if ffPath == "" {
		return
	}
	companionFP := engine.FindCompanionFFprobe(ffPath)
	updateFP := false
	if companionFP != "" {
		curFP := strings.TrimSpace(a.state.Settings["ffprobe_path"])
		if curFP == "" {
			updateFP = true
		} else if info, err := os.Stat(curFP); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			updateFP = true
		}
	}

	var saveErr error
	if a.settingsFile != "" {
		store, err := settings.NewJSONSettingsStore(a.settingsFile, nil)
		if err != nil {
			saveErr = err
		} else {
			store.Set("ffmpeg_path", ffPath)
			if updateFP {
				store.Set("ffprobe_path", companionFP)
			}
			saveErr = store.Save()
			if saveErr == nil {
				if info, serr := os.Stat(a.settingsFile); serr == nil {
					a.settingsModTime = info.ModTime()
				}
			}
		}
	}

	nextSettings := make(map[string]string, len(a.state.Settings)+2)
	for k, v := range a.state.Settings {
		nextSettings[k] = v
	}
	nextSettings["ffmpeg_path"] = ffPath
	if updateFP {
		nextSettings["ffprobe_path"] = companionFP
	}
	a.state.Settings = nextSettings
	a.state.FFmpegVersion = strings.TrimSpace(cand.Version)

	a.ffCache = cachedBin{}
	a.fpCache = cachedBin{}
	a.hwCache = cachedHWCaps{}
	a.hwProbingPath = ""
	a.refreshHelpersLocked(ctx)

	verLabel := strings.TrimSpace(cand.Version)
	srcLabel := cand.Source.Label()
	prefix := trLang(a.state.Lang, "Selected FFmpeg", "FFmpeg dipilih")
	if verLabel != "" {
		a.state.StatusMsg = fmt.Sprintf("%s %s (%s)", prefix, verLabel, srcLabel)
	} else {
		a.state.StatusMsg = fmt.Sprintf("%s (%s)", prefix, srcLabel)
	}
	if saveErr != nil {
		a.loggerLocked().Warn("failed to persist detected ffmpeg_path", "err", pluginapi.RedactString(saveErr.Error()))
		a.state.ErrorMsg = trLang(
			a.state.Lang,
			"FFmpeg applied for this session, but saving settings.json failed.",
			"FFmpeg diterapkan untuk sesi ini, tetapi gagal menyimpan settings.json.",
		)
	} else {
		a.state.ErrorMsg = ""
	}
}

func normalizeLang(primary, override string) string {
	for _, raw := range []string{override, primary} {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" || s == "global" {
			continue
		}
		if strings.HasPrefix(s, "id") {
			return "id"
		}
		return "en"
	}
	return "en"
}

func trLang(lang, en, id string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "id") {
		return id
	}
	return en
}
