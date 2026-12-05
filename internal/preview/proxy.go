package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

// NeedsPreviewProxy reports whether the probed media file uses a container or codec
// that the host OS media framework cannot play directly and benefits from a fast MP4 proxy.
func NeedsPreviewProxy(probe *engine.MediaProbe) bool {
	if probe == nil {
		return false
	}
	ext := strings.ToLower(filepath.Ext(probe.Path))
	if !probe.HasVideo() {
		switch ext {
		case ".wav", ".mp3", ".ogg", ".oga", ".flac":
			return false
		default:
			return true
		}
	}

	switch ext {
	case ".mkv", ".webm", ".avi", ".flv", ".ts", ".m2ts", ".mts", ".vob", ".ogv", ".wmv":
		return true
	}

	vc := strings.ToLower(probe.VideoStreams[0].Codec)
	switch vc {
	case "h264", "avc", "avc1":
		return false
	case "hevc", "h265", "hev1", "hvc1":
		return runtime.GOOS == "linux"
	case "prores", "prores_ks":
		return runtime.GOOS != "darwin"
	default:
		return true
	}
}

// MaxRemuxProxyBytes caps stream-copy remux proxies safely below the host's
// 256 MiB Live UI video asset limit so container overhead stays within bounds.
const MaxRemuxProxyBytes int64 = 240 << 20

// CanFastRemuxProxy reports whether probe can be remuxed (or audio-only transcoded)
// without a full video re-encode and within the host's 256 MiB video asset cap.
func CanFastRemuxProxy(probe *engine.MediaProbe) bool {
	if probe == nil || probe.SizeBytes > MaxRemuxProxyBytes {
		return false
	}
	if !probe.HasVideo() {
		return true
	}
	vc := strings.ToLower(probe.VideoStreams[0].Codec)
	return vc == "h264" || vc == "avc" || vc == "avc1" || ((vc == "hevc" || vc == "h265" || vc == "hev1" || vc == "hvc1") && runtime.GOOS != "linux")
}

// BuildProxyArgs returns deterministic FFmpeg arguments to create a playable MP4/FLAC proxy.
func BuildProxyArgs(filePath string, probe *engine.MediaProbe, outPath string) []string {
	args := []string{"-nostdin", "-y", "-hide_banner", "-i", filePath}

	if probe != nil && !probe.HasVideo() {
		return append(args, "-vn", "-c:a", "flac", "-compression_level", "1", "-sample_fmt", "s16", "-ar", "44100", "-ac", "2", outPath)
	}

	canCopyVideo := false
	canCopyAudio := true
	isHEVC := false
	if probe != nil && probe.HasVideo() && probe.SizeBytes <= MaxRemuxProxyBytes {
		vc := strings.ToLower(probe.VideoStreams[0].Codec)
		isHEVC = vc == "hevc" || vc == "h265" || vc == "hev1" || vc == "hvc1"
		if vc == "h264" || vc == "avc" || vc == "avc1" || (isHEVC && runtime.GOOS != "linux") {
			canCopyVideo = true
		}
	}
	if probe != nil && probe.HasAudio() {
		ac := strings.ToLower(probe.AudioStreams[0].Codec)
		if ac != "aac" && ac != "mp3" {
			canCopyAudio = false
		}
	}

	if canCopyVideo && canCopyAudio {
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy")
		if isHEVC {
			args = append(args, "-tag:v", "hvc1")
		}
		return append(args, outPath)
	}
	if canCopyVideo && !canCopyAudio {
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "copy", "-c:a", "aac", "-b:a", "128k")
		if isHEVC {
			args = append(args, "-tag:v", "hvc1")
		}
		return append(args, outPath)
	}

	return append(args,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-vf", "scale=-2:trunc(min(ih\\,480)/2)*2",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-crf", "30",
		"-threads", "4",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-b:a", "128k",
		outPath,
	)
}

// BuildHardwareProxyArgs returns macOS VideoToolbox 480p arguments when full video transcoding is needed.
func BuildHardwareProxyArgs(filePath string, probe *engine.MediaProbe, outPath string) ([]string, bool) {
	if runtime.GOOS != "darwin" {
		return nil, false
	}
	return BuildHardwareProxyArgsWithHW(filePath, probe, engine.HWPlan{
		Mode:        engine.HWAccelAuto,
		Backend:     engine.HWBackendVideoToolbox,
		H264Encoder: "h264_videotoolbox",
	}, outPath)
}

// BuildHardwareProxyArgsWithHW builds hardware-decoded and/or hardware-encoded 480p proxy arguments.
func BuildHardwareProxyArgsWithHW(filePath string, probe *engine.MediaProbe, hw engine.HWPlan, outPath string) ([]string, bool) {
	if probe == nil || !probe.HasVideo() || CanFastRemuxProxy(probe) || hw.Mode == engine.HWAccelOff {
		return nil, false
	}
	hwPrefix := engine.DecodeInputPrefix(hw)
	hasEnc := hw.Mode == engine.HWAccelAuto && hw.H264Encoder != ""
	if len(hwPrefix) == 0 && !hasEnc {
		return nil, false
	}

	args := []string{"-nostdin", "-y", "-hide_banner"}
	args = append(args, hwPrefix...)
	args = append(args, "-i", filePath, "-map", "0:v:0", "-map", "0:a:0?")
	if hasEnc {
		args = engine.AppendVideoEncoderArgs(args, hw.H264Encoder, "mp4", 26, "ultrafast", 480, 1500, 0, 0, hw)
	} else {
		args = append(args,
			"-vf", "scale=-2:trunc(min(ih\\,480)/2)*2",
			"-c:v", "libx264",
			"-preset", "ultrafast",
			"-crf", "30",
			"-threads", "4",
			"-pix_fmt", "yuv420p",
		)
	}
	args = append(args, "-c:a", "aac", "-b:a", "128k", outPath)
	return args, true
}

// BuildPlayableProxy creates a temporary playable MP4 proxy atomically at outPath.
func BuildPlayableProxy(ctx context.Context, ffmpegBin, filePath string, probe *engine.MediaProbe, outPath string) error {
	var hw engine.HWPlan
	if runtime.GOOS == "darwin" {
		hw = engine.HWPlan{
			Mode:        engine.HWAccelAuto,
			Backend:     engine.HWBackendVideoToolbox,
			H264Encoder: "h264_videotoolbox",
		}
	}
	return BuildPlayableProxyWithHW(ctx, ffmpegBin, filePath, probe, hw, outPath)
}

// BuildPlayableProxyWithHW creates a temporary playable MP4 proxy atomically at outPath,
// trying hardware acceleration when configured and falling back to CPU on failure.
func BuildPlayableProxyWithHW(ctx context.Context, ffmpegBin, filePath string, probe *engine.MediaProbe, hw engine.HWPlan, outPath string) error {
	log := pluginapi.LoggerFromContext(ctx).With("component", "preview")
	if strings.TrimSpace(ffmpegBin) == "" {
		return errors.New("ffmpeg executable is missing")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	ext := filepath.Ext(outPath)
	if ext == "" {
		ext = ".mp4"
	}
	tmp := outPath + ".tmp" + ext
	baseFile := filepath.Base(filePath)
	start := time.Now()

	strategy := "cpu_480p"
	switch {
	case probe != nil && !probe.HasVideo():
		strategy = "audio_flac"
	case CanFastRemuxProxy(probe):
		strategy = "fast_remux"
	case hw.Active():
		strategy = "hw_480p"
	}
	log.Info("preview proxy build started", "file", baseFile, "strategy", strategy)

	commitProxy := func(usedStrategy string) error {
		if err := os.Rename(tmp, outPath); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		var sz int64
		if info, err := os.Stat(outPath); err == nil {
			sz = info.Size()
		}
		if sz > 256<<20 {
			log.Warn("preview proxy exceeds 256 MiB host video asset cap", "file", baseFile, "size_bytes", sz)
		}
		log.Info("preview proxy ready",
			"file", baseFile,
			"strategy", usedStrategy,
			"size_bytes", sz,
			"duration_ms", time.Since(start).Milliseconds(),
		)
		return nil
	}

	if hwArgs, ok := BuildHardwareProxyArgsWithHW(filePath, probe, hw, tmp); ok {
		hwCmd := exec.CommandContext(pctx, ffmpegBin, hwArgs...)
		engine.PrepareCommand(hwCmd)
		hwErrTail := engine.NewTailBuffer(32 * 1024)
		hwCmd.Stderr = hwErrTail
		if err := hwCmd.Run(); err == nil {
			return commitProxy("hw_480p")
		}
		_ = os.Remove(tmp)
		if pctx.Err() != nil {
			log.Info("preview proxy canceled", "file", baseFile, "strategy", "hw_480p")
			return fmt.Errorf("preview proxy failed: %w", pctx.Err())
		}
		log.Warn("hardware preview proxy failed; falling back to CPU",
			"file", baseFile,
			"stderr_tail", engine.ExtractLastErrorLine(hwErrTail.String()),
		)
		strategy = "cpu_480p"
	}

	args := BuildProxyArgs(filePath, probe, tmp)
	cmd := exec.CommandContext(pctx, ffmpegBin, args...)
	engine.PrepareCommand(cmd)
	errTail := engine.NewTailBuffer(32 * 1024)
	cmd.Stderr = errTail
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		if pctx.Err() != nil {
			log.Info("preview proxy canceled", "file", baseFile, "strategy", strategy)
			return fmt.Errorf("preview proxy failed: %w", pctx.Err())
		}
		tailMsg := engine.ExtractLastErrorLine(errTail.String())
		log.Error("preview proxy failed",
			"file", baseFile,
			"strategy", strategy,
			"err", pluginapi.RedactString(err.Error()),
			"stderr_tail", tailMsg,
		)
		if tailMsg != "" {
			return fmt.Errorf("preview proxy failed: %s", tailMsg)
		}
		return fmt.Errorf("preview proxy failed: %w", err)
	}
	return commitProxy(strategy)
}
