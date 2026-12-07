package engine

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/seiortech/mtools-sdk/bindiscover"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

const (
	ffbinariesBaseURL     = "https://github.com/ffbinaries/ffbinaries-prebuilt/releases/download/v6.1/"
	maxBinaryArchiveBytes = 256 << 20
)

var (
	ErrMissingFFmpeg       = errors.New("ffmpeg executable is missing")
	ErrMissingFFprobe      = errors.New("ffprobe executable is missing")
	ErrUnsupportedPlatform = errors.New("unsupported platform for automatic binary download")
	ErrArchiveTooLarge     = errors.New("downloaded binary archive exceeds size limit")
	ErrUnsafeArchive       = errors.New("downloaded archive contains unsafe entry")
)

var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&http.Transport{}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	},
}

// ResolveFFmpeg resolves ffmpeg via settings, shared tools dir, plugin data dir, or system PATH.
func ResolveFFmpeg(customPath, dataDir string, settings map[string]string) (string, error) {
	return resolveBinary(customPath, dataDir, "ffmpeg", settings, ErrMissingFFmpeg)
}

// ResolveFFprobe resolves ffprobe via settings, shared tools dir, plugin data dir, or system PATH.
func ResolveFFprobe(customPath, dataDir string, settings map[string]string) (string, error) {
	return resolveBinary(customPath, dataDir, "ffprobe", settings, ErrMissingFFprobe)
}

// DiscoverFFmpeg scans for all installed ffmpeg executables across configured path,
// shared tools, plugin data, PATH, and OS package managers with version probing.
func DiscoverFFmpeg(ctx context.Context, configuredPath, sharedToolsDir, dataDir string) []bindiscover.Candidate {
	return DiscoverFFmpegWith(ctx, bindiscover.Default(), configuredPath, sharedToolsDir, dataDir)
}

// DiscoverFFmpegWith runs FFmpeg discovery using the supplied Discoverer (for tests).
func DiscoverFFmpegWith(ctx context.Context, d bindiscover.Discoverer, configuredPath, sharedToolsDir, dataDir string) []bindiscover.Candidate {
	if d == nil {
		d = bindiscover.Default()
	}
	return d.Discover(ctx, bindiscover.Spec{
		Names:          []string{"ffmpeg"},
		ConfiguredPath: strings.TrimSpace(configuredPath),
		SharedToolsDir: strings.TrimSpace(sharedToolsDir),
		PluginDataDir:  strings.TrimSpace(dataDir),
		VersionArgs:    []string{"-version"},
		ProbeVersion:   true,
	})
}

// FindCompanionFFprobe checks whether an executable ffprobe binary exists in the
// same directory as ffmpegPath, returning its clean absolute path or "".
func FindCompanionFFprobe(ffmpegPath string) string {
	ff := strings.TrimSpace(ffmpegPath)
	if ff == "" || !filepath.IsAbs(ff) {
		return ""
	}
	binName := "ffprobe"
	if runtime.GOOS == "windows" {
		binName = "ffprobe.exe"
	}
	cand := filepath.Clean(filepath.Join(filepath.Dir(ff), binName))
	info, err := os.Stat(cand)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ""
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return ""
	}
	return cand
}

func resolveBinary(customPath, dataDir, baseName string, settings map[string]string, missingErr error) (string, error) {
	if resolved, ok := pluginapi.NewSharedTools(settings).Resolve(customPath, pluginapi.SharedToolSpec{
		FileName:     baseName,
		IsExecutable: true,
		CheckPATH:    true,
	}); ok {
		return resolved, nil
	}
	if p := strings.TrimSpace(customPath); p != "" {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	binName := baseName
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	if strings.TrimSpace(dataDir) != "" {
		localBin := filepath.Join(dataDir, "bin", binName)
		if info, err := os.Stat(localBin); err == nil && !info.IsDir() {
			return localBin, nil
		}
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p, nil
	}
	return "", missingErr
}

// FFmpegAssetURL returns the standalone ffbinaries archive URL for ffmpeg on the current OS/arch.
func FFmpegAssetURL() (string, error) {
	return ffbinaryURL("ffmpeg")
}

// FFprobeAssetURL returns the standalone ffbinaries archive URL for ffprobe on the current OS/arch.
func FFprobeAssetURL() (string, error) {
	return ffbinaryURL("ffprobe")
}

func ffbinaryURL(tool string) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		return ffbinariesBaseURL + tool + "-6.1-macos-64.zip", nil
	case "linux":
		if runtime.GOARCH == "arm64" {
			return ffbinariesBaseURL + tool + "-6.1-linux-arm64.zip", nil
		}
		return ffbinariesBaseURL + tool + "-6.1-linux-64.zip", nil
	case "windows":
		return ffbinariesBaseURL + tool + "-6.1-win-64.zip", nil
	default:
		return "", ErrUnsupportedPlatform
	}
}

// EnsureFFmpegInDir downloads and extracts ffmpeg directly into targetDir using HTTP Range resume.
func EnsureFFmpegInDir(ctx context.Context, targetDir string, onProgress func(done, total int64)) (string, error) {
	return ensureToolInDir(ctx, "ffmpeg", targetDir, onProgress)
}

// EnsureFFprobeInDir downloads and extracts ffprobe directly into targetDir using HTTP Range resume.
func EnsureFFprobeInDir(ctx context.Context, targetDir string, onProgress func(done, total int64)) (string, error) {
	return ensureToolInDir(ctx, "ffprobe", targetDir, onProgress)
}

func ensureToolInDir(ctx context.Context, tool, targetDir string, onProgress func(done, total int64)) (string, error) {
	log := pluginapi.LoggerFromContext(ctx).With("component", "binary", "tool", tool)
	assetURL, err := ffbinaryURL(tool)
	if err != nil {
		log.Error("unsupported platform for binary download", "os", runtime.GOOS, "arch", runtime.GOARCH)
		return "", err
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		log.Debug("downloading macos-64 binary for Apple Silicon (runs under Rosetta)")
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		log.Error("create target binary dir failed", "err", pluginapi.RedactString(err.Error()))
		return "", err
	}
	zipDest := filepath.Join(targetDir, tool+".zip")
	log.Info("binary download started", "target_dir", filepath.Base(targetDir))
	start := time.Now()
	if err := downloadFileResumable(ctx, httpClient, assetURL, zipDest, 0o644, onProgress); err != nil {
		log.Error("binary download failed", "duration_ms", time.Since(start).Milliseconds(), "err", pluginapi.RedactString(err.Error()))
		return "", err
	}
	defer os.Remove(zipDest)

	binName := tool
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	dest := filepath.Join(targetDir, binName)
	if err := extractSingleBinaryFromZip(zipDest, binName, dest); err != nil {
		log.Error("binary extraction failed", "err", pluginapi.RedactString(err.Error()))
		return "", err
	}
	log.Info("binary installed", "dest", filepath.Base(dest), "duration_ms", time.Since(start).Milliseconds())
	return dest, nil
}

func downloadFileResumable(ctx context.Context, client *http.Client, rawURL, dest string, mode os.FileMode, onProgress func(done, total int64)) error {
	log := pluginapi.LoggerFromContext(ctx).With("component", "binary")
	if client == nil {
		client = httpClient
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	partPath := dest + ".part"

	backoffs := []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			wait := backoffs[min(attempt-1, len(backoffs)-1)]
			log.Warn("retrying binary download", "attempt", attempt+1, "backoff_ms", wait.Milliseconds())
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				_ = os.Remove(partPath)
				return ctx.Err()
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			_ = os.Remove(partPath)
			return ctx.Err()
		}
		var offset int64
		if info, err := os.Stat(partPath); err == nil {
			offset = info.Size()
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			resp.Body.Close()
			log.Warn("HTTP 416 range not satisfiable; resetting partial download")
			_ = os.Remove(partPath)
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode == http.StatusOK && offset > 0 {
			offset = 0
		} else if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}

		if resp.ContentLength > 0 && offset+resp.ContentLength > maxBinaryArchiveBytes {
			resp.Body.Close()
			_ = os.Remove(partPath)
			return ErrArchiveTooLarge
		}

		flags := os.O_CREATE | os.O_WRONLY
		if offset > 0 && resp.StatusCode == http.StatusPartialContent {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
			offset = 0
		}

		f, err := os.OpenFile(partPath, flags, mode)
		if err != nil {
			resp.Body.Close()
			return err
		}

		total := resp.ContentLength
		if total > 0 && offset > 0 {
			total += offset
		}
		written := offset
		buf := make([]byte, 128*1024)
		var lastEmit time.Time
		copyErr := func() error {
			defer f.Close()
			defer resp.Body.Close()
			for {
				n, rerr := resp.Body.Read(buf)
				if n > 0 {
					if written+int64(n) > maxBinaryArchiveBytes {
						return ErrArchiveTooLarge
					}
					if _, werr := f.Write(buf[:n]); werr != nil {
						return werr
					}
					written += int64(n)
					now := time.Now()
					if onProgress != nil && (lastEmit.IsZero() || now.Sub(lastEmit) >= 100*time.Millisecond) {
						lastEmit = now
						onProgress(written, total)
					}
				}
				if rerr == io.EOF {
					return nil
				}
				if rerr != nil {
					return rerr
				}
			}
		}()

		if copyErr == nil {
			if onProgress != nil {
				onProgress(written, total)
			}
			if err := os.Chmod(partPath, mode); err != nil {
				_ = os.Remove(partPath)
				return err
			}
			if err := os.Rename(partPath, dest); err != nil {
				_ = os.Remove(partPath)
				return err
			}
			return nil
		}
		if errors.Is(copyErr, ErrArchiveTooLarge) {
			_ = os.Remove(partPath)
			return copyErr
		}
		lastErr = copyErr
		if ctx.Err() != nil {
			_ = os.Remove(partPath)
			return ctx.Err()
		}
	}
	return lastErr
}

func extractSingleBinaryFromZip(zipPath, targetName, destPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		if filepath.Base(f.Name) != targetName || f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink %s", ErrUnsafeArchive, targetName)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.CreateTemp(filepath.Dir(destPath), targetName+".tmp-*")
		if err != nil {
			rc.Close()
			return err
		}
		tmp := out.Name()
		n, copyErr := io.Copy(out, io.LimitReader(rc, maxBinaryArchiveBytes+1))
		_ = rc.Close()
		if copyErr == nil && n > maxBinaryArchiveBytes {
			copyErr = ErrArchiveTooLarge
		}
		if copyErr == nil {
			copyErr = out.Chmod(0o755)
		}
		if copyErr == nil {
			copyErr = out.Sync()
		}
		if cerr := out.Close(); copyErr == nil && cerr != nil {
			copyErr = cerr
		}
		if copyErr != nil {
			_ = os.Remove(tmp)
			return copyErr
		}
		if err := renameTempOutput(tmp, destPath, true); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		return nil
	}
	return fmt.Errorf("%s not found in downloaded archive", targetName)
}
