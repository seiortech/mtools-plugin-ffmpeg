package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

type Job struct {
	FFmpegPath string
	Plan       CommandPlan
	Overwrite  bool
}

// Run executes each CommandStep in Plan sequentially, emitting throttled progress and cleaning up partial files on cancel/failure.
func (j Job) Run(ctx context.Context, onProgress func(pluginapi.Progress)) (pluginapi.RunResult, error) {
	log := pluginapi.LoggerFromContext(ctx).With("component", "job")
	if strings.TrimSpace(j.FFmpegPath) == "" {
		log.Error("job aborted: missing ffmpeg executable")
		return pluginapi.RunResult{}, ErrMissingFFmpeg
	}
	if len(j.Plan.Steps) == 0 {
		log.Error("job aborted: no command steps")
		return pluginapi.RunResult{}, ErrNoInputFiles
	}

	var outputs []string
	totalSteps := len(j.Plan.Steps)

	for i, step := range j.Plan.Steps {
		if ctx.Err() != nil {
			log.Info("job canceled before step", "step", i+1, "total_steps", totalSteps)
			return pluginapi.RunResult{}, ctx.Err()
		}

		args := append([]string(nil), step.Args...)
		fbArgs := append([]string(nil), step.FallbackArgs...)
		finalOut := step.FinalOutput
		if step.MultiOutputDir != "" {
			targetDir := step.MultiOutputDir
			if !j.Overwrite {
				targetDir = UniqueOutputPath(targetDir)
			}
			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				log.Error("create output directory failed", "dir", filepath.Base(targetDir), "err", pluginapi.RedactString(err.Error()))
				return pluginapi.RunResult{}, err
			}
			if targetDir != step.MultiOutputDir && len(args) > 0 {
				pattern := filepath.Join(targetDir, filepath.Base(args[len(args)-1]))
				args[len(args)-1] = pattern
				if len(fbArgs) > 0 {
					fbArgs[len(fbArgs)-1] = pattern
				}
			}
			finalOut = targetDir
		} else {
			if err := os.MkdirAll(filepath.Dir(finalOut), 0o755); err != nil {
				log.Error("create output parent directory failed", "err", pluginapi.RedactString(err.Error()))
				return pluginapi.RunResult{}, err
			}
			if !j.Overwrite {
				finalOut = UniqueOutputPath(finalOut)
			}
		}

		var concatFile string
		if step.ConcatListContent != "" && step.ConcatInputPlaceholder != "" {
			tf, err := os.CreateTemp("", "mtools-ffconcat-*.txt")
			if err != nil {
				log.Error("create concat list failed", "err", pluginapi.RedactString(err.Error()))
				return pluginapi.RunResult{}, err
			}
			concatFile = tf.Name()
			_, werr := tf.WriteString(step.ConcatListContent)
			_ = tf.Close()
			if werr != nil {
				_ = os.Remove(concatFile)
				log.Error("write concat list failed", "err", pluginapi.RedactString(werr.Error()))
				return pluginapi.RunResult{}, werr
			}
			for k := range args {
				if args[k] == step.ConcatInputPlaceholder {
					args[k] = concatFile
				}
			}
		}

		cmdPreview := FormatCommandPreview(j.FFmpegPath, CommandPlan{Steps: []CommandStep{{Args: args}}})
		log.Info("job step started", "step", i+1, "total_steps", totalSteps, "output", filepath.Base(finalOut), "cmd_preview", cmdPreview)
		stepStart := time.Now()

		err, stderrTail := j.runStep(ctx, args, step, i, totalSteps, onProgress)
		if err != nil && ctx.Err() == nil && len(fbArgs) > 0 {
			log.Warn("hardware-accelerated step failed; retrying on CPU",
				"step", i+1,
				"total_steps", totalSteps,
				"err", pluginapi.RedactString(err.Error()),
				"stderr_tail", ExtractLastErrorLine(stderrTail),
			)
			if step.MultiOutputDir == "" && step.TempOutput != "" {
				_ = os.Remove(step.TempOutput)
			}
			if onProgress != nil {
				onProgress(pluginapi.Progress{
					Done:    (float64(i) * 100) / float64(totalSteps),
					Total:   100,
					Unit:    "%",
					Message: "Hardware acceleration failed — retrying on CPU…",
				})
			}
			if concatFile != "" && step.ConcatInputPlaceholder != "" {
				for k := range fbArgs {
					if fbArgs[k] == step.ConcatInputPlaceholder {
						fbArgs[k] = concatFile
					}
				}
			}
			err, stderrTail = j.runStep(ctx, fbArgs, step, i, totalSteps, onProgress)
		}
		if concatFile != "" {
			if rerr := os.Remove(concatFile); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				log.Warn("cleanup concat list failed", "err", pluginapi.RedactString(rerr.Error()))
			}
		}
		if err != nil {
			if step.MultiOutputDir == "" && step.TempOutput != "" {
				if rerr := os.Remove(step.TempOutput); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
					log.Warn("cleanup temp output failed", "err", pluginapi.RedactString(rerr.Error()))
				}
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				log.Info("job step canceled", "step", i+1, "total_steps", totalSteps, "duration_ms", time.Since(stepStart).Milliseconds())
			} else {
				log.Error("job step failed",
					"step", i+1,
					"total_steps", totalSteps,
					"duration_ms", time.Since(stepStart).Milliseconds(),
					"err", pluginapi.RedactString(err.Error()),
					"stderr_tail", ExtractLastErrorLine(stderrTail),
				)
			}
			return pluginapi.RunResult{}, err
		}

		if step.MultiOutputDir == "" && step.TempOutput != "" {
			if err := renameTempOutput(step.TempOutput, finalOut, j.Overwrite); err != nil {
				_ = os.Remove(step.TempOutput)
				log.Error("commit output file failed", "output", filepath.Base(finalOut), "err", pluginapi.RedactString(err.Error()))
				return pluginapi.RunResult{}, err
			}
		}

		var outBytes int64
		if info, serr := os.Stat(finalOut); serr == nil && !info.IsDir() {
			outBytes = info.Size()
		}
		log.Info("job step completed",
			"step", i+1,
			"total_steps", totalSteps,
			"output", filepath.Base(finalOut),
			"output_bytes", outBytes,
			"duration_ms", time.Since(stepStart).Milliseconds(),
		)
		outputs = append(outputs, finalOut)
	}

	return pluginapi.RunResult{
		Outputs: outputs,
		Summary: j.Plan.Summary,
	}, nil
}

func renameTempOutput(tempPath, finalPath string, overwrite bool) error {
	err := os.Rename(tempPath, finalPath)
	if err != nil && overwrite && runtime.GOOS == "windows" {
		if rerr := os.Remove(finalPath); rerr == nil || errors.Is(rerr, os.ErrNotExist) {
			return os.Rename(tempPath, finalPath)
		}
	}
	return err
}

func (j Job) runStep(
	ctx context.Context,
	args []string,
	step CommandStep,
	stepIdx, totalSteps int,
	onProgress func(pluginapi.Progress),
) (error, string) {
	cmd := exec.CommandContext(ctx, j.FFmpegPath, args...)
	PrepareCommand(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err, ""
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err, ""
	}
	if err := cmd.Start(); err != nil {
		return err, ""
	}

	stderrTail := NewTailBuffer(64 * 1024)
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		_, _ = io.Copy(stderrTail, stderr)
	}()

	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stdout)
		var st ProgressState
		var lastEmit time.Time
		for sc.Scan() {
			pct, detail, done, updated := ParseProgressKeyVal(sc.Text(), &st, step.DurationSec)
			if !updated || onProgress == nil {
				continue
			}
			overall := (float64(stepIdx)*100 + pct) / float64(totalSteps)
			if done || lastEmit.IsZero() || time.Since(lastEmit) >= 100*time.Millisecond {
				lastEmit = time.Now()
				msg := detail
				if totalSteps > 1 {
					msg = fmt.Sprintf("Clip %d/%d · %s", stepIdx+1, totalSteps, detail)
				}
				onProgress(pluginapi.Progress{
					Done:    overall,
					Total:   100,
					Unit:    "%",
					Message: msg,
				})
			}
		}
	}()

	wg.Wait()
	tail := stderrTail.String()
	if err := cmd.Wait(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr, tail
		}
		msg := ExtractLastErrorLine(tail)
		if msg == "" {
			msg = pluginapi.RedactString(err.Error())
		}
		return fmt.Errorf("ffmpeg failed: %s", msg), tail
	}
	return nil, tail
}

// UniqueOutputPath returns a non-colliding output path by appending _1, _2, ... or
// a timestamp suffix if 999 collisions exist.
func UniqueOutputPath(target string) string {
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		return target
	}
	ext := filepath.Ext(target)
	base := strings.TrimSuffix(target, ext)
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s_%d%s", base, i, ext)
		if _, err := os.Stat(cand); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
	return fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano(), ext)
}
