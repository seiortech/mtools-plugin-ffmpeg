package liveui

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/bindiscover"
	"github.com/seiortech/mtools-sdk/job"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

const (
	binaryCacheTTL = 5 * time.Second
	renderMinGap   = 80 * time.Millisecond

	VideoPreviewTrimOnly = "trim_only"
	VideoPreviewAuto     = "auto"
	VideoPreviewManual   = "manual"
	VideoPreviewOff      = "off"

	ProxyPolicyRemuxOnly = "remux_only"
	ProxyPolicyAuto      = "auto"
	ProxyPolicyManual    = "manual"
	ProxyPolicyOff       = "off"
)

func normalizeVideoPreviewMode(v string) string {
	switch strings.TrimSpace(v) {
	case VideoPreviewTrimOnly, VideoPreviewManual, VideoPreviewOff:
		return strings.TrimSpace(v)
	default:
		return VideoPreviewAuto
	}
}

func normalizeProxyPolicy(v string) string {
	switch strings.TrimSpace(v) {
	case ProxyPolicyRemuxOnly, ProxyPolicyManual, ProxyPolicyOff:
		return strings.TrimSpace(v)
	default:
		return ProxyPolicyAuto
	}
}

func shouldAutoPreview(videoPreviewMode, mode string) bool {
	switch normalizeVideoPreviewMode(videoPreviewMode) {
	case VideoPreviewTrimOnly:
		return modeUsesTrimRange(mode)
	case VideoPreviewManual, VideoPreviewOff:
		return false
	default:
		return true
	}
}

type cachedBin struct {
	path      string
	err       error
	checkedAt time.Time
}

type cachedHWCaps struct {
	ffPath  string
	caps    engine.HWCapabilities
	checked bool
}

type ModeSession struct {
	InputFiles        []string
	ActiveFileIdx     int
	ProbeLoading      bool
	FilmstripLoading  bool
	PreviewLoaded     bool
	ProxyRequired     bool
	ProxyReason       string
	ProxyStage        string
	TryNativeOverride bool
	LoadingStage      string
	LoadingFile       string
	LoadingPct        float64
	ProbeError        string
	Probe             *engine.MediaProbe
	StripAsset        string
	PosterAsset       string
	ProxyAsset        string
	ProxyLoading      bool
	ProxyTried        bool
	VideoFit          string // "contain" (default) or "cover"

	PlayheadSec   float64
	IsPlaying     bool
	PlayEnded     bool
	VideoReady    bool
	VideoErr      string
	SeekTargetSec float64
	PlaybackRate  float64
	Volume        float64
	Muted         bool
	LoopSelection bool

	StartSec   float64
	EndSec     float64
	StartText  string
	EndText    string
	Clips      []engine.ClipSegment
	NextClipID int
}

func defaultModeSession() ModeSession {
	return ModeSession{
		VideoFit:     "contain",
		PlaybackRate: 1.0,
		Volume:       1.0,
	}
}

func (ms ModeSession) IsMediaLoading() bool {
	return ms.ProbeLoading
}

func (ms ModeSession) EffectiveVideoFit() string {
	if ms.VideoFit == "cover" {
		return "cover"
	}
	return "contain"
}

type ModeSessions struct {
	Convert ModeSession
	Trim    ModeSession
	Streams ModeSession
	Frames  ModeSession
}

type State struct {
	ViewportW int
	ViewportH int
	ActiveTab string // "inspector", "files", "queue"
	Mode      string // convert, trim, streams, frames

	// Studio sidebar & progressive disclosures
	FilesExpanded       bool
	ConvertMediaKind    string // "video", "audio"
	ConvertShowAdvanced bool
	StreamsShowMetadata bool
	RailWidth           float32
	RailCollapsed       bool
	DeckCollapsed       bool
	ShowCmdPreview      bool
	FullscreenOpen      bool

	// Helpers & settings
	Lang               string
	Settings           map[string]string
	HasFFmpeg          bool
	HasFFprobe         bool
	FFmpegPath         string
	FFmpegVersion      string
	FFprobePath        string
	FFmpegDownloading  bool
	FFmpegDownloadPct  float64
	FFmpegDownloadMsg  string
	DetectingFFmpeg    bool
	DetectModalOpen    bool
	DetectCandidates   []bindiscover.Candidate
	DetectSelectedIdx  int
	OutputDir          string
	VideoPreviewMode   string
	TimelineFilmstrip  bool
	PreviewProxyPolicy string
	HWAccelMode        string
	HWBackend          string
	HWCaps             engine.HWCapabilities
	HWPlan             engine.HWPlan

	// Workspace-wide monotonic media asset & player sequences
	AssetRev uint64
	PlaySeq  uint64
	SeekSeq  uint64

	// Per-mode separated media, player, and trim sessions
	Sessions ModeSessions

	// Options
	ActivePreset string
	Opts         engine.TranscodeOptions

	// Shared Queue, History & Status
	QueueItems   []queue.Item
	QueueRunning bool
	History      []job.HistoryEntry
	StatusMsg    string
	ErrorMsg     string
}

func normalizeMode(mode string) string {
	switch mode {
	case engine.ModeTrim, engine.ModeStreams, engine.ModeFrames:
		return mode
	default:
		return engine.ModeConvert
	}
}

func modeUsesTrimRange(mode string) bool {
	return mode == engine.ModeTrim || mode == engine.ModeFrames
}

func modeUsesClips(mode string) bool {
	return mode == engine.ModeTrim
}

func (s *State) SessionFor(mode string) *ModeSession {
	switch normalizeMode(mode) {
	case engine.ModeTrim:
		return &s.Sessions.Trim
	case engine.ModeStreams:
		return &s.Sessions.Streams
	case engine.ModeFrames:
		return &s.Sessions.Frames
	default:
		return &s.Sessions.Convert
	}
}

func (s *State) ActiveSession() *ModeSession {
	return s.SessionFor(s.Mode)
}

func (s State) CurrentSession() ModeSession {
	switch normalizeMode(s.Mode) {
	case engine.ModeTrim:
		return s.Sessions.Trim
	case engine.ModeStreams:
		return s.Sessions.Streams
	case engine.ModeFrames:
		return s.Sessions.Frames
	default:
		return s.Sessions.Convert
	}
}

func (s State) IsMediaLoading() bool {
	return s.CurrentSession().IsMediaLoading()
}

func (s State) EffectiveVideoFit() string {
	return s.CurrentSession().EffectiveVideoFit()
}

func (s State) buildCurrentJobSpec() (engine.JobSpec, error) {
	ms := s.CurrentSession()
	if len(ms.InputFiles) == 0 {
		return engine.JobSpec{}, engine.ErrNoInputFiles
	}
	idx := ms.ActiveFileIdx
	if idx < 0 || idx >= len(ms.InputFiles) {
		idx = 0
	}
	inputs := []string{ms.InputFiles[idx]}
	if s.Mode == engine.ModeTrim && s.Opts.ConcatMode == "concat_files" && len(ms.InputFiles) >= 2 {
		inputs = append([]string(nil), ms.InputFiles...)
	}
	var startSec, endSec float64
	var clips []engine.ClipSegment
	if modeUsesTrimRange(s.Mode) {
		startSec = ms.StartSec
		endSec = ms.EndSec
	}
	if modeUsesClips(s.Mode) {
		clips = append([]engine.ClipSegment(nil), ms.Clips...)
	}
	return engine.JobSpec{
		Mode:       s.Mode,
		InputPaths: inputs,
		StartSec:   startSec,
		EndSec:     endSec,
		Clips:      clips,
		Opts:       s.Opts,
		OutputDir:  s.OutputDir,
		HW:         s.HWPlan,
	}, nil
}

type modeLoadCtrl struct {
	probeSeq    uint64
	probeCancel context.CancelFunc
	stripCancel context.CancelFunc
	proxyCancel context.CancelFunc
}

type App struct {
	dataDir string

	mu                 sync.Mutex
	renderMu           sync.Mutex
	workers            sync.WaitGroup
	closeOnce          sync.Once
	closed             bool
	state              State
	session            *pluginapi.UISession
	assetsDir          string
	settingsFile       string
	settingsModTime    time.Time
	appSettingsFile    string
	appSettingsModTime time.Time
	modeWorkers        map[string]*modeLoadCtrl
	dlCancel           context.CancelFunc
	detectCancel       context.CancelFunc
	detectTimeout      time.Duration
	hwProbeCancel      context.CancelFunc
	hwProbingPath      string
	lastRender         time.Time

	discoverer  bindiscover.Discoverer
	history     job.HistoryRepository[job.HistoryEntry]
	historyPath string
	historySeq  atomic.Uint64
	queueMgr    *queue.Manager
	ffCache     cachedBin
	fpCache     cachedBin
	hwCache     cachedHWCaps
}

// SetDiscoverer overrides the binary discovery backend (primarily for tests).
func (a *App) SetDiscoverer(d bindiscover.Discoverer) {
	a.mu.Lock()
	a.discoverer = d
	a.mu.Unlock()
}

// SetHistoryRepository injects a custom HistoryRepository (primarily for tests).
func (a *App) SetHistoryRepository(repo job.HistoryRepository[job.HistoryEntry]) {
	a.mu.Lock()
	a.history = repo
	a.historyPath = ""
	if repo != nil {
		a.state.History = repo.All()
	} else {
		a.state.History = nil
	}
	a.mu.Unlock()
}

var _ pluginapi.LiveUICloser = (*App)(nil)

func NewApp(dataDir string) *App {
	a := &App{
		dataDir: dataDir,
		modeWorkers: map[string]*modeLoadCtrl{
			engine.ModeConvert: {},
			engine.ModeTrim:    {},
			engine.ModeStreams: {},
			engine.ModeFrames:  {},
		},
		state: State{
			ViewportW:          944,
			ViewportH:          708,
			ActiveTab:          "inspector",
			Mode:               engine.ModeConvert,
			ConvertMediaKind:   "video",
			RailWidth:          320,
			VideoPreviewMode:   VideoPreviewAuto,
			TimelineFilmstrip:  true,
			PreviewProxyPolicy: ProxyPolicyAuto,
			HWAccelMode:        engine.HWAccelAuto,
			HWBackend:          engine.HWBackendAuto,
			Sessions: ModeSessions{
				Convert: defaultModeSession(),
				Trim:    defaultModeSession(),
				Streams: defaultModeSession(),
				Frames:  defaultModeSession(),
			},
			Opts: engine.TranscodeOptions{
				Container:        "mp4",
				VideoCodec:       "libx264",
				AudioCodec:       "aac",
				QualityMode:      "crf",
				CRF:              23,
				TargetSizeMB:     24,
				VideoBitrateK:    2500,
				AudioBitrateK:    192,
				EncoderPreset:    "medium",
				LosslessCut:      true,
				ConcatMode:       "single",
				AudioTrackIdx:    -1,
				SubMode:          "keep",
				FramesOp:         "gif",
				GIFFPS:           15,
				GIFWidth:         480,
				FrameIntervalSec: 2,
				FrameFormat:      "png",
				SheetCols:        4,
				SheetRows:        4,
			},
		},
	}
	ApplyConvertPreset(&a.state, "universal_mp4")
	a.queueMgr = queue.NewManager(func(force bool) {
		a.syncQueueAndRender(force)
	})
	a.initHistoryForDirLocked(dataDir)
	return a
}

func (a *App) loggerLocked() *slog.Logger {
	var base *slog.Logger
	if a.session != nil {
		base = a.session.Logger()
	} else {
		base = pluginapi.DefaultLogger()
	}
	return base.With("component", "liveui")
}

func (a *App) Open(ctx context.Context, params pluginapi.UIOpenParams, session *pluginapi.UISession) (pluginapi.UITree, error) {
	a.mu.Lock()
	a.session = session
	if session != nil {
		a.assetsDir = session.AssetsDir()
		if a.queueMgr != nil {
			a.queueMgr.SetLogger(session.Logger())
		}
	}
	if params.Viewport.Width > 0 {
		a.state.ViewportW = params.Viewport.Width
	}
	if params.Viewport.Height > 0 {
		a.state.ViewportH = params.Viewport.Height
	}
	if pDir := strings.TrimSpace(params.Settings[pluginapi.SettingPluginDataDir]); pDir != "" {
		a.dataDir = filepath.Clean(pDir)
		a.settingsFile = filepath.Join(a.dataDir, "settings.json")
	} else if a.dataDir != "" {
		a.settingsFile = filepath.Join(a.dataDir, "settings.json")
	}
	a.initHistoryForDirLocked(a.dataDir)
	a.appSettingsFile = strings.TrimSpace(params.Settings["app_settings_file"])
	if a.settingsFile != "" {
		if info, err := os.Stat(a.settingsFile); err == nil {
			a.settingsModTime = info.ModTime()
		}
	}
	if a.appSettingsFile != "" {
		if info, err := os.Stat(a.appSettingsFile); err == nil {
			a.appSettingsModTime = info.ModTime()
		}
	}
	a.state.Lang = normalizeLang(params.Lang, params.Settings["language"])
	a.applySettingsLocked(params.Settings, true)
	a.refreshHelpersLocked(ctx)
	a.state.History = a.loadHistoryLocked()
	log := a.loggerLocked()
	hasFF := a.state.HasFFmpeg
	hasFP := a.state.HasFFprobe
	vpW, vpH := a.state.ViewportW, a.state.ViewportH
	tree := RenderTree(a.state)
	a.mu.Unlock()

	log.Info("Live UI opened", "viewport_w", vpW, "viewport_h", vpH, "has_ffmpeg", hasFF, "has_ffprobe", hasFP)
	return tree, nil
}

func (a *App) workerCtrlLocked(mode string) *modeLoadCtrl {
	m := normalizeMode(mode)
	if a.modeWorkers == nil {
		a.modeWorkers = make(map[string]*modeLoadCtrl)
	}
	ctrl := a.modeWorkers[m]
	if ctrl == nil {
		ctrl = &modeLoadCtrl{}
		a.modeWorkers[m] = ctrl
	}
	return ctrl
}

func (a *App) Close(ctx context.Context) error {
	a.closeOnce.Do(func() {
		a.mu.Lock()
		a.closed = true
		log := a.loggerLocked()
		for _, ctrl := range a.modeWorkers {
			if ctrl == nil {
				continue
			}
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
		}
		if a.dlCancel != nil {
			a.dlCancel()
			a.dlCancel = nil
		}
		if a.detectCancel != nil {
			a.detectCancel()
			a.detectCancel = nil
		}
		if a.hwProbeCancel != nil {
			a.hwProbeCancel()
			a.hwProbeCancel = nil
		}
		assetsDir := a.assetsDir
		a.mu.Unlock()

		log.Info("Live UI closing")
		if a.queueMgr != nil {
			a.queueMgr.CancelActive()
		}

		waitCtx := ctx
		var cancel context.CancelFunc
		if waitCtx == nil {
			waitCtx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		} else if _, hasDeadline := waitCtx.Deadline(); !hasDeadline {
			waitCtx, cancel = context.WithTimeout(waitCtx, 2*time.Second)
		}
		if cancel != nil {
			defer cancel()
		}

		done := make(chan struct{})
		go func() {
			a.workers.Wait()
			if a.queueMgr != nil {
				_ = a.queueMgr.Wait(waitCtx)
			}
			close(done)
		}()
		select {
		case <-done:
		case <-waitCtx.Done():
			log.Warn("Live UI close timed out waiting for workers")
		}

		preview.CleanupAssets(assetsDir, "ff_")
		log.Info("Live UI closed")
	})
	return nil
}

func (a *App) InvalidateBinaryCaches() {
	a.mu.Lock()
	a.ffCache = cachedBin{}
	a.fpCache = cachedBin{}
	a.hwCache = cachedHWCaps{}
	a.hwProbingPath = ""
	a.refreshHelpersLocked(context.Background())
	a.mu.Unlock()
	a.syncQueueAndRender(true)
}
