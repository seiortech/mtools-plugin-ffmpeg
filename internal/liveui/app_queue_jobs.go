package liveui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/preview"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/job"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func (a *App) addCurrentClipLocked() {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || ms.EndSec <= ms.StartSec {
		return
	}
	ms.NextClipID++
	ms.Clips = append(ms.Clips, engine.ClipSegment{
		ID:       fmt.Sprintf("c%d", ms.NextClipID),
		Title:    fmt.Sprintf("Clip %d", ms.NextClipID),
		StartSec: ms.StartSec,
		EndSec:   ms.EndSec,
	})
	s.StatusMsg = fmt.Sprintf("Added Clip %d (%s–%s)", ms.NextClipID, FormatTimestamp(ms.StartSec), FormatTimestamp(ms.EndSec))
}

func (a *App) splitChaptersLocked() {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || len(ms.Probe.Chapters) == 0 {
		return
	}
	ms.Clips = nil
	for i, ch := range ms.Probe.Chapters {
		ms.NextClipID++
		end := ch.EndSec
		if end <= ch.StartSec {
			end = ms.Probe.DurationSec
		}
		ms.Clips = append(ms.Clips, engine.ClipSegment{
			ID:       fmt.Sprintf("ch%d_%d", i+1, ms.NextClipID),
			Title:    ch.Title,
			StartSec: ch.StartSec,
			EndSec:   end,
		})
	}
	s.StatusMsg = fmt.Sprintf("Split %d chapters into cut list", len(ms.Clips))
}

func (a *App) saveHDFrameAsync(ctx context.Context, mode string, sec float64, tag string) {
	a.mu.Lock()
	ms := a.state.SessionFor(mode)
	if !a.state.HasFFmpeg || ms.Probe == nil || !ms.Probe.HasVideo() {
		a.state.ErrorMsg = "FFmpeg and a loaded video are required for HD snapshots."
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
		return
	}
	ffBin := a.state.FFmpegPath
	filePath := ms.Probe.Path
	outDir := a.state.OutputDir
	if outDir == "" {
		outDir = expandHome("~/Downloads")
	}
	overwrite := a.state.Opts.Overwrite
	sctx := pluginapi.WithLogger(ctx, a.loggerLocked())
	a.state.StatusMsg = "Capturing HD frame..."
	t := RenderTree(a.state)
	a.mu.Unlock()
	a.renderTree(t, true)

	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		base := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
		name := fmt.Sprintf("%s_%s_%ds.png", base, tag, int(sec))
		outPath := filepath.Join(outDir, name)
		if !overwrite {
			outPath = engine.UniqueOutputPath(outPath)
			name = filepath.Base(outPath)
		}
		err := preview.SaveHDFrame(sctx, ffBin, filePath, sec, outPath)
		if err == nil {
			cleanOut := filepath.Clean(outPath)
			a.recordHistoryEntry(job.HistoryEntry{
				ID:          a.nextHistoryID(),
				Operation:   "snapshot",
				Title:       filepath.Base(cleanOut),
				Summary:     "HD Frame Snapshot",
				OutputFile:  cleanOut,
				OutputDir:   filepath.Dir(cleanOut),
				Outputs:     []string{cleanOut},
				FileCount:   1,
				Status:      "done",
				CompletedAt: time.Now().UTC(),
			})
		}
		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return
		}
		if err != nil {
			a.state.ErrorMsg = "HD frame capture failed: " + err.Error()
			a.state.StatusMsg = ""
		} else {
			a.state.StatusMsg = "Saved HD snapshot: " + name
		}
		tree := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(tree, true)
	}()
}

func (a *App) enqueueCurrent(ctx context.Context, startNow bool) {
	a.mu.Lock()
	spec, err := a.state.buildCurrentJobSpec()
	if err != nil {
		a.state.ErrorMsg = err.Error()
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
		return
	}
	plan, err := engine.BuildCommandPlan(spec, a.state.CurrentSession().Probe)
	if err != nil {
		a.state.ErrorMsg = err.Error()
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
		return
	}
	title := filepath.Base(spec.InputPaths[0])
	label := strings.ToUpper(a.state.Mode) + " · " + plan.Summary
	a.state.ErrorMsg = ""
	a.state.ActiveTab = "queue"
	a.state.RailCollapsed = false
	a.state.StatusMsg = "Queued: " + title
	a.mu.Unlock()

	a.queueMgr.Add(title, label, spec, plan)
	if startNow {
		a.startQueue(ctx)
	}
}

func (a *App) startQueue(ctx context.Context) {
	a.mu.Lock()
	ffBin := a.state.FFmpegPath
	hasFF := a.state.HasFFmpeg
	log := a.loggerLocked()
	if !hasFF || strings.TrimSpace(ffBin) == "" {
		a.state.ErrorMsg = "FFmpeg executable is missing — download or configure ffmpeg before starting the queue."
		t := RenderTree(a.state)
		a.mu.Unlock()
		a.renderTree(t, true)
		return
	}
	a.mu.Unlock()

	jctx := pluginapi.WithLogger(ctx, log)
	a.queueMgr.Start(jctx, 1, func(jobCtx context.Context, item queue.Item, onProg func(pluginapi.Progress)) (pluginapi.RunResult, error) {
		j := engine.Job{
			FFmpegPath: ffBin,
			Plan:       item.Plan,
			Overwrite:  item.Spec.Opts.Overwrite,
		}
		res, err := j.Run(jobCtx, func(p pluginapi.Progress) {
			p.JobID = item.ID
			onProg(p)
		})
		if err == nil {
			a.recordQueueSuccess(item, res)
		}
		return res, err
	})
}

func (a *App) initHistoryForDirLocked(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	// Preserve a custom injected repository (historyPath == "" && history != nil).
	if a.history != nil && a.historyPath == "" {
		return
	}
	target := filepath.Join(filepath.Clean(dir), "history.json")
	if a.history != nil && a.historyPath == target {
		return
	}
	a.history = job.NewHistoryStore[job.HistoryEntry](target)
	a.historyPath = target
}

func (a *App) loadHistoryLocked() []job.HistoryEntry {
	if a.history == nil {
		return nil
	}
	return a.history.All()
}

func (a *App) nextHistoryID() string {
	return fmt.Sprintf("ff-%d-%d", time.Now().UnixNano(), a.historySeq.Add(1))
}

func (a *App) recordHistoryEntry(entry job.HistoryEntry) {
	a.mu.Lock()
	repo := a.history
	log := a.loggerLocked()
	a.mu.Unlock()
	if repo == nil {
		return
	}
	if err := repo.Add(entry); err != nil {
		log.Warn("failed to persist history entry", "op", entry.Operation, "err", pluginapi.RedactString(err.Error()))
	}
	updated := repo.All()
	a.mu.Lock()
	if !a.closed {
		a.state.History = updated
	}
	a.mu.Unlock()
}

func (a *App) recordQueueSuccess(item queue.Item, res pluginapi.RunResult) {
	outputs := make([]string, 0, len(res.Outputs))
	for _, out := range res.Outputs {
		if p := strings.TrimSpace(out); p != "" {
			outputs = append(outputs, filepath.Clean(p))
		}
	}
	primaryOut := ""
	outDir := strings.TrimSpace(item.Spec.OutputDir)
	if len(outputs) > 0 {
		primaryOut = outputs[0]
		outDir = filepath.Dir(primaryOut)
	}
	op := normalizeMode(item.Spec.Mode)
	if op == engine.ModeFrames {
		switch strings.ToLower(strings.TrimSpace(item.Spec.Opts.FramesOp)) {
		case "gif", "webp":
			op = "gif"
		}
	}
	title := strings.TrimSpace(item.Title)
	if primaryOut != "" {
		title = filepath.Base(primaryOut)
	}
	if title == "" {
		title = op
	}
	summary := strings.TrimSpace(res.Summary)
	if summary == "" {
		summary = strings.TrimSpace(item.Label)
	}
	if summary == "" {
		if len(outputs) > 1 {
			summary = fmt.Sprintf("%s · %d files", strings.ToUpper(op), len(outputs))
		} else {
			summary = strings.ToUpper(op)
		}
	}
	a.recordHistoryEntry(job.HistoryEntry{
		ID:          a.nextHistoryID(),
		Operation:   op,
		Title:       title,
		Summary:     summary,
		OutputFile:  primaryOut,
		OutputDir:   outDir,
		Outputs:     outputs,
		FileCount:   len(outputs),
		Status:      "done",
		CompletedAt: time.Now().UTC(),
	})
}

func resolveHistoryEntryID(entries []job.HistoryEntry, targetSafeID string) string {
	// Match exact ID first, then fall back to the same sanitized unique ID sequence
	// generated by pluginapi.BuildHistorySection so legacy/unusual IDs delete reliably.
	for _, e := range entries {
		if e.ID == targetSafeID {
			return e.ID
		}
	}
	used := make(map[string]bool, len(entries))
	for i, e := range entries {
		safe := sanitizeHistoryIDSegment(e.ID, 32)
		if safe == "" {
			safe = fmt.Sprintf("item_%d", i)
		}
		cand := safe
		if used[cand] {
			for n := 2; n < 10000; n++ {
				suffix := "_" + strconv.Itoa(n)
				limit := 32 - len(suffix)
				prefix := safe
				if len(prefix) > limit {
					prefix = prefix[:limit]
				}
				cand = prefix + suffix
				if !used[cand] {
					break
				}
			}
		}
		used[cand] = true
		if cand == targetSafeID {
			return e.ID
		}
	}
	return ""
}

func sanitizeHistoryIDSegment(raw string, maxBytes int) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || maxBytes <= 0 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < maxBytes; i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' || ch == '.' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func (a *App) syncQueueAndRender(force bool) {
	items, running := a.queueMgr.Snapshot()
	a.renderMu.Lock()
	defer a.renderMu.Unlock()
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	sess := a.session
	if sess == nil {
		a.state.QueueItems = items
		a.state.QueueRunning = running
		a.mu.Unlock()
		return
	}
	now := time.Now()
	if !force && now.Sub(a.lastRender) < renderMinGap {
		a.state.QueueItems = items
		a.state.QueueRunning = running
		a.mu.Unlock()
		return
	}
	a.lastRender = now
	a.state.QueueItems = items
	a.state.QueueRunning = running
	tree := RenderTree(a.state)
	log := a.loggerLocked()
	a.mu.Unlock()
	if err := sess.Render(tree); err != nil {
		log.Error("live UI render failed", "err", pluginapi.RedactString(err.Error()))
	}
}

func (a *App) renderTree(tree pluginapi.UITree, force bool) {
	a.renderMu.Lock()
	defer a.renderMu.Unlock()
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	sess := a.session
	if sess == nil {
		a.mu.Unlock()
		return
	}
	now := time.Now()
	if !force && now.Sub(a.lastRender) < renderMinGap {
		a.mu.Unlock()
		return
	}
	a.lastRender = now
	log := a.loggerLocked()
	a.mu.Unlock()
	if err := sess.Render(tree); err != nil {
		log.Error("live UI render failed", "err", pluginapi.RedactString(err.Error()))
	}
}

func parsePickedPaths(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var list []string
		if err := json.Unmarshal([]byte(s), &list); err == nil {
			var out []string
			for _, p := range list {
				if tp := strings.TrimSpace(p); tp != "" {
					out = append(out, tp)
				}
			}
			return out
		}
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if tp := strings.TrimSpace(line); tp != "" {
			out = append(out, tp)
		}
	}
	return out
}

func firstPickedPath(raw string) string {
	list := parsePickedPaths(raw)
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func appendUniquePaths(existing, added []string) []string {
	seen := make(map[string]bool, len(existing))
	for _, p := range existing {
		seen[p] = true
	}
	for _, p := range added {
		if !seen[p] {
			seen[p] = true
			existing = append(existing, p)
		}
	}
	return existing
}

func isTildePath(p string) bool {
	p = strings.TrimSpace(p)
	return p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`)
}

// shouldKeepExpandedDir prevents a sidecar disk reload from overwriting a
// host-expanded absolute directory setting with an empty value or an unexpanded
// tilde path (sidecar HOME/USERPROFILE points to a private work directory).
func shouldKeepExpandedDir(existing, incoming string) bool {
	existing = strings.TrimSpace(existing)
	if existing == "" || !filepath.IsAbs(existing) {
		return false
	}
	incoming = strings.TrimSpace(incoming)
	return incoming == "" || isTildePath(incoming)
}

func expandHome(p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	if s == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Clean(home)
		}
		return s
	}
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, s[2:])
		}
	}
	return filepath.Clean(s)
}
