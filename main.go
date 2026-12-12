package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/liveui"
	"github.com/seiortech/mtools-sdk/job"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

type ffRunner struct {
	dataDir string
	app     *liveui.App
}

func (r *ffRunner) Inspect(ctx context.Context, params pluginapi.InspectParams) (pluginapi.InspectResult, error) {
	log := pluginapi.LoggerFromContext(ctx).With("component", "runner")
	ffPath, ffErr := engine.ResolveFFmpeg(params.Settings["ffmpeg_path"], r.dataDir, params.Settings)
	fpPath, fpErr := engine.ResolveFFprobe(params.Settings["ffprobe_path"], r.dataDir, params.Settings)

	ffStatus := pluginapi.HelperStatus{Found: ffErr == nil, Path: ffPath}
	if ffErr != nil {
		ffStatus.Message = "ffmpeg not found — click Download FFmpeg."
		log.Warn("ffmpeg helper not found")
	} else {
		ffStatus.Message = "ffmpeg ready (" + filepath.Base(ffPath) + ")"
		log.Debug("ffmpeg helper ready", "bin", filepath.Base(ffPath))
	}

	fpStatus := pluginapi.HelperStatus{Found: fpErr == nil, Path: fpPath}
	if fpErr != nil {
		fpStatus.Message = "ffprobe not found — optional (falls back to ffmpeg -i)."
		log.Debug("ffprobe helper not found")
	} else {
		fpStatus.Message = "ffprobe ready (" + filepath.Base(fpPath) + ")"
		log.Debug("ffprobe helper ready", "bin", filepath.Base(fpPath))
	}

	return pluginapi.InspectResult{
		HelperStatus: map[string]pluginapi.HelperStatus{
			"ffmpeg":  ffStatus,
			"ffprobe": fpStatus,
		},
	}, nil
}

func (r *ffRunner) Run(ctx context.Context, params pluginapi.RunParams, emit func(pluginapi.Progress) error) (pluginapi.RunResult, error) {
	log := pluginapi.LoggerFromContext(ctx).With("component", "runner", "action", params.Action)
	switch params.Action {
	case "fetch_ffmpeg":
		log.Info("fetching ffmpeg binary")
		_ = emit(pluginapi.Progress{JobID: params.JobID, Done: 5, Total: 100, Unit: "%", Message: "Downloading ffmpeg..."})
		targetDir := firstInput(params.Inputs, "output_dir")
		if targetDir == "" {
			targetDir = params.SharedToolsDir()
		}
		if targetDir == "" {
			targetDir = filepath.Join(r.dataDir, "bin")
		}
		dest, err := engine.EnsureFFmpegInDir(ctx, targetDir, func(done, total int64) {
			pct := 50.0
			if total > 0 {
				pct = float64(done) / float64(total) * 100
			}
			_ = emit(pluginapi.Progress{JobID: params.JobID, Done: pct, Total: 100, Unit: "%", Message: fmt.Sprintf("Downloading ffmpeg %.0f%%", pct)})
		})
		if err != nil {
			log.Error("fetch ffmpeg failed", "err", pluginapi.RedactString(err.Error()))
			return pluginapi.RunResult{JobID: params.JobID}, err
		}
		if r.app != nil {
			r.app.InvalidateBinaryCaches()
		}
		log.Info("ffmpeg installed", "dest", filepath.Base(dest))
		return pluginapi.RunResult{JobID: params.JobID, Outputs: []string{dest}, Summary: "Installed ffmpeg at " + dest}, nil

	case "fetch_ffprobe":
		log.Info("fetching ffprobe binary")
		_ = emit(pluginapi.Progress{JobID: params.JobID, Done: 5, Total: 100, Unit: "%", Message: "Downloading ffprobe..."})
		targetDir := firstInput(params.Inputs, "output_dir")
		if targetDir == "" {
			targetDir = params.SharedToolsDir()
		}
		if targetDir == "" {
			targetDir = filepath.Join(r.dataDir, "bin")
		}
		dest, err := engine.EnsureFFprobeInDir(ctx, targetDir, func(done, total int64) {
			pct := 50.0
			if total > 0 {
				pct = float64(done) / float64(total) * 100
			}
			_ = emit(pluginapi.Progress{JobID: params.JobID, Done: pct, Total: 100, Unit: "%", Message: fmt.Sprintf("Downloading ffprobe %.0f%%", pct)})
		})
		if err != nil {
			log.Error("fetch ffprobe failed", "err", pluginapi.RedactString(err.Error()))
			return pluginapi.RunResult{JobID: params.JobID}, err
		}
		if r.app != nil {
			r.app.InvalidateBinaryCaches()
		}
		log.Info("ffprobe installed", "dest", filepath.Base(dest))
		return pluginapi.RunResult{JobID: params.JobID, Outputs: []string{dest}, Summary: "Installed ffprobe at " + dest}, nil

	case "transcode":
		ffPath, err := engine.ResolveFFmpeg(params.Settings["ffmpeg_path"], r.dataDir, params.Settings)
		if err != nil {
			log.Error("transcode failed: missing ffmpeg")
			return pluginapi.RunResult{JobID: params.JobID}, err
		}
		inFile := strings.TrimSpace(firstInput(params.Inputs, "input_file"))
		if inFile == "" {
			log.Warn("transcode rejected: missing input_file")
			return pluginapi.RunResult{JobID: params.JobID}, engine.ErrNoInputFiles
		}
		outDir := firstInput(params.Inputs, "output_dir")
		if outDir == "" {
			outDir = params.Settings["output_dir"]
		}
		outDir = expandHomeDir(outDir)
		if outDir == "" {
			outDir = expandHomeDir("~/Downloads")
		}
		fpPath, _ := engine.ResolveFFprobe(params.Settings["ffprobe_path"], r.dataDir, params.Settings)
		var probe *engine.MediaProbe
		if p, perr := engine.ProbeMedia(ctx, fpPath, ffPath, inFile); perr == nil {
			probe = p
		} else if ctx.Err() != nil {
			return pluginapi.RunResult{JobID: params.JobID}, ctx.Err()
		}
		hwMode := engine.NormalizeHWAccelMode(params.Settings["hardware_accel"])
		hwBackend := engine.NormalizeHWBackend(params.Settings["hardware_backend"])
		hwCaps := engine.ProbeHWCapabilities(ctx, ffPath)
		hwPlan := engine.ResolveHWPlan(hwMode, hwBackend, hwCaps, runtime.GOOS)
		spec := engine.JobSpec{
			ID:         params.JobID,
			Mode:       engine.ModeConvert,
			InputPaths: []string{inFile},
			OutputDir:  outDir,
			HW:         hwPlan,
			Opts: engine.TranscodeOptions{
				Container:  params.Settings["default_container"],
				VideoCodec: "libx264",
				AudioCodec: "aac",
				CRF:        23,
				Overwrite:  params.Settings["overwrite_policy"] == "overwrite",
			},
		}
		plan, err := engine.BuildCommandPlan(spec, probe)
		if err != nil {
			log.Error("transcode plan failed", "err", pluginapi.RedactString(err.Error()))
			return pluginapi.RunResult{JobID: params.JobID}, err
		}
		log.Info("transcode started", "input", filepath.Base(inFile), "container", spec.Opts.Container)
		ffJob := engine.Job{FFmpegPath: ffPath, Plan: plan, Overwrite: spec.Opts.Overwrite}
		res, err := ffJob.Run(ctx, func(p pluginapi.Progress) {
			p.JobID = params.JobID
			_ = emit(p)
		})
		res.JobID = params.JobID
		if err != nil {
			if errors.Is(err, context.Canceled) {
				log.Info("transcode canceled", "input", filepath.Base(inFile))
			} else {
				log.Error("transcode failed", "input", filepath.Base(inFile), "err", pluginapi.RedactString(err.Error()))
			}
		} else {
			log.Info("transcode completed", "input", filepath.Base(inFile), "outputs", len(res.Outputs))
			if len(res.Outputs) > 0 {
				histDir := strings.TrimSpace(params.Settings[pluginapi.SettingPluginDataDir])
				if histDir == "" {
					histDir = r.dataDir
				}
				if histDir != "" {
					primaryOut := filepath.Clean(res.Outputs[0])
					cleanOuts := make([]string, 0, len(res.Outputs))
					for _, o := range res.Outputs {
						if trimmed := strings.TrimSpace(o); trimmed != "" {
							cleanOuts = append(cleanOuts, filepath.Clean(trimmed))
						}
					}
					summary := strings.TrimSpace(res.Summary)
					if summary == "" {
						summary = "Transcode · " + strings.ToUpper(spec.Opts.Container)
					}
					hs := job.NewHistoryStore[job.HistoryEntry](filepath.Join(filepath.Clean(histDir), "history.json"))
					if herr := hs.Add(job.HistoryEntry{
						ID:          fmt.Sprintf("ff-rpc-%d", time.Now().UnixNano()),
						Operation:   engine.ModeConvert,
						Title:       filepath.Base(primaryOut),
						Summary:     summary,
						OutputFile:  primaryOut,
						OutputDir:   filepath.Dir(primaryOut),
						Outputs:     cleanOuts,
						FileCount:   len(cleanOuts),
						Status:      "done",
						CompletedAt: time.Now().UTC(),
					}); herr != nil {
						log.Warn("failed to persist transcode history", "err", pluginapi.RedactString(herr.Error()))
					}
				}
			}
		}
		return res, err

	default:
		log.Warn("unknown runner action")
		return pluginapi.RunResult{JobID: params.JobID}, fmt.Errorf("unknown action: %s", params.Action)
	}
}

func expandHomeDir(p string) string {
	s := strings.TrimSpace(p)
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if s == "~" {
				return home
			}
			return filepath.Join(home, s[2:])
		}
	}
	return s
}

func firstInput(inputs map[string][]string, key string) string {
	vals := inputs[key]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

// pluginVersion is the plugin version matching manifest.json; release builds
// may inject it via -ldflags "-X main.pluginVersion=<X.Y.Z>".
var pluginVersion = "0.0.4"

func main() {
	dataDir := os.Getenv("MTOOLS_PLUGIN_DATA_DIR")
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "mtools-ffmpeg")
	}

	app := liveui.NewApp(dataDir)
	defer func() { _ = app.Close(context.Background()) }()

	runner := &ffRunner{dataDir: dataDir, app: app}
	identity := pluginapi.InitializeResult{
		Protocol: pluginapi.Protocol,
		PluginID: "com.mtools.ffmpeg",
		Version:  pluginVersion,
	}

	if err := pluginapi.ServeLive(context.Background(), os.Stdin, os.Stdout, identity, runner, app); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
