package liveui

import (
	"context"
	"strconv"
	"strings"
)

func (a *App) togglePlayPauseLocked(ctx context.Context) {
	s := &a.state
	activeMode := normalizeMode(s.Mode)
	ms := s.SessionFor(activeMode)
	if ms.Probe == nil || s.VideoPreviewMode == VideoPreviewOff {
		return
	}
	if !ms.PreviewLoaded {
		a.activatePreviewLocked(ctx, activeMode)
		if ms.ProxyLoading || ms.ProxyRequired {
			return
		}
	}
	if !ms.IsPlaying {
		if modeUsesTrimRange(s.Mode) && ms.EndSec > ms.StartSec {
			if ms.PlayEnded || ms.PlayheadSec < ms.StartSec-0.05 || ms.PlayheadSec >= ms.EndSec-0.05 {
				a.seekToLocked(ms.StartSec)
			}
		} else if ms.PlayEnded {
			a.seekToLocked(0)
		}
		ms.PlayEnded = false
		ms.IsPlaying = true
		s.PlaySeq++
		return
	}
	ms.IsPlaying = false
	s.PlaySeq++
}

func (a *App) seekToLocked(sec float64) {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil {
		return
	}
	dur := ms.Probe.DurationSec
	if sec < 0 {
		sec = 0
	}
	if dur > 0 && sec > dur {
		sec = dur
	}
	upperBound := dur
	if modeUsesTrimRange(s.Mode) && ms.EndSec > ms.StartSec {
		if sec < ms.StartSec {
			sec = ms.StartSec
		}
		if sec > ms.EndSec {
			sec = ms.EndSec
		}
		upperBound = ms.EndSec
	}
	ms.PlayheadSec = sec
	ms.SeekTargetSec = sec
	s.SeekSeq++
	if upperBound <= 0 || sec < upperBound-0.05 {
		ms.PlayEnded = false
	}
}

func (a *App) stepFrameLocked(dir int) {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil {
		return
	}
	if ms.IsPlaying {
		ms.IsPlaying = false
		s.PlaySeq++
	}
	step := 0.04 // 25fps fallback
	if ms.Probe.HasVideo() && ms.Probe.VideoStreams[0].FPS > 0 {
		step = 1.0 / ms.Probe.VideoStreams[0].FPS
	}
	a.seekToLocked(ms.PlayheadSec + float64(dir)*step)
}

func (a *App) markInAtPlayheadLocked() {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || ms.Probe.DurationSec <= 0 {
		return
	}
	ns := max(0, min(ms.PlayheadSec, ms.EndSec-0.5))
	ms.StartSec = ns
	ms.StartText = FormatTimestamp(ns)
}

func (a *App) markOutAtPlayheadLocked() {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || ms.Probe.DurationSec <= 0 {
		return
	}
	ne := min(ms.Probe.DurationSec, max(ms.PlayheadSec, ms.StartSec+0.5))
	ms.EndSec = ne
	ms.EndText = FormatTimestamp(ne)
}

func (a *App) nudgeStartLocked(delta float64) {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || ms.Probe.DurationSec <= 0 {
		return
	}
	ns := ms.StartSec + delta
	if ns < 0 {
		ns = 0
	}
	if ns > ms.EndSec-0.5 {
		ns = max(0, ms.EndSec-0.5)
	}
	ms.StartSec = ns
	ms.StartText = FormatTimestamp(ns)
	a.seekToLocked(ns)
}

func (a *App) nudgeEndLocked(delta float64) {
	s := &a.state
	ms := s.ActiveSession()
	if ms.Probe == nil || ms.Probe.DurationSec <= 0 {
		return
	}
	ne := ms.EndSec + delta
	if ne > ms.Probe.DurationSec {
		ne = ms.Probe.DurationSec
	}
	if ne < ms.StartSec+0.5 {
		ne = min(ms.Probe.DurationSec, ms.StartSec+0.5)
	}
	ms.EndSec = ne
	ms.EndText = FormatTimestamp(ne)
	a.seekToLocked(ne)
}

func applyMediaTelemetry(ms *ModeSession, mode, raw string) {
	for _, part := range strings.Split(raw, "|") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch k {
		case "pos":
			if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
				if modeUsesTrimRange(mode) && ms.EndSec > ms.StartSec {
					if f < ms.StartSec {
						f = ms.StartSec
					} else if f > ms.EndSec {
						f = ms.EndSec
					}
				}
				ms.PlayheadSec = f
			}
		case "playing":
			ms.IsPlaying = v == "1"
		case "ended":
			ms.PlayEnded = v == "1"
		case "ready":
			ms.VideoReady = v == "1"
		case "err":
			ms.VideoErr = v
		}
	}
}

func clampIntRange(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func nextPlaybackRate(cur float64) float64 {
	switch {
	case cur < 0.75:
		return 1.0
	case cur < 1.25:
		return 1.5
	case cur < 1.75:
		return 2.0
	default:
		return 0.5
	}
}
