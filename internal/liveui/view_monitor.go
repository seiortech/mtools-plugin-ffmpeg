package liveui

import (
	"fmt"
	"path/filepath"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

func renderPreviewOffCard(ms ModeSession, w int) pluginapi.UINode {
	return pluginapi.UINode{
		ID:   "stage_preview_off",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     20,
			Gap:         8,
			Width:       w,
			Align:       "center",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "stage_preview_off_title",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       filepath.Base(ms.Probe.Path),
					Variant:    "heading",
					SingleLine: true,
				}),
			},
			{
				ID:   "stage_preview_off_meta",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:        formatProbeMetaLine(ms.Probe),
					Variant:     "muted",
					TabularNums: true,
					Align:       "center",
				}),
			},
			{
				ID:   "stage_preview_off_hint",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    "Video preview is off in Settings.",
					Variant: "muted",
					Align:   "center",
				}),
			},
		},
	}
}

func renderPreviewDeferredCard(s State, ms ModeSession, w int) pluginapi.UINode {
	return pluginapi.UINode{
		ID:   "stage_preview_deferred",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     20,
			Gap:         10,
			Width:       w,
			Align:       "center",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "stage_deferred_title",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       filepath.Base(ms.Probe.Path),
					Variant:    "heading",
					SingleLine: true,
				}),
			},
			{
				ID:   "stage_deferred_meta",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:        formatProbeMetaLine(ms.Probe),
					Variant:     "muted",
					TabularNums: true,
					Align:       "center",
				}),
			},
			{
				ID:   "stage_deferred_hint",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    "Preview skipped for fast load.",
					Variant: "muted",
					Align:   "center",
				}),
			},
			{
				ID:   "btn_load_preview",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Load Video Preview",
					Icon:     "play",
					Variant:  "primary",
					Disabled: ms.Probe == nil,
				}),
			},
		},
	}
}

func renderProxyBuildingCard(ms ModeSession, w int) pluginapi.UINode {
	stage := nonEmptyStr(ms.ProxyStage, "Preparing preview proxy…")
	return pluginapi.UINode{
		ID:   "stage_proxy_building",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     20,
			Gap:         12,
			Width:       w,
			Align:       "center",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "stage_proxy_title",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       filepath.Base(ms.Probe.Path),
					Variant:    "heading",
					SingleLine: true,
				}),
			},
			{
				ID:   "stage_proxy_prog",
				Kind: pluginapi.UINodeProgress,
				Props: mustProps(pluginapi.UIProgressProps{
					Done:  0,
					Total: 0,
					Label: stage,
				}),
			},
			{
				ID:   "btn_cancel_proxy",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:   "Cancel Proxy",
					Variant: "secondary",
				}),
			},
		},
	}
}

func renderProxyNeededCard(s State, ms ModeSession, w int) pluginapi.UINode {
	reason := nonEmptyStr(ms.ProxyReason, "This format requires a lightweight MP4 preview proxy for OS playback.")
	var actions []pluginapi.UINode
	if s.PreviewProxyPolicy != ProxyPolicyOff {
		actions = append(actions, pluginapi.UINode{
			ID:   "btn_build_proxy",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "Build 480p Proxy",
				Icon:     "film",
				Variant:  "primary",
				Disabled: !s.HasFFmpeg,
			}),
		})
	}
	if ms.VideoErr == "" {
		actions = append(actions, pluginapi.UINode{
			ID:   "btn_try_native",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Try Native Player",
				Variant: "secondary",
			}),
		})
	}
	actions = append(actions, pluginapi.UINode{
		ID:   "btn_unload_preview",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:   "Hide Preview",
			Variant: "ghost",
		}),
	})

	return pluginapi.UINode{
		ID:   "stage_proxy_needed",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     20,
			Gap:         10,
			Width:       w,
			Align:       "center",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "stage_proxy_need_title",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       filepath.Base(ms.Probe.Path),
					Variant:    "heading",
					SingleLine: true,
				}),
			},
			{
				ID:   "stage_proxy_need_reason",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    reason,
					Variant: "muted",
					Align:   "center",
				}),
			},
			{
				ID:   "stage_proxy_need_acts",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:     8,
					Wrap:    true,
					Align:   "center",
					Justify: "center",
				}),
				Children: actions,
			},
		},
	}
}

func renderMonitorStage(s State, ms ModeSession) pluginapi.UINode {
	stacked := s.ViewportW > 0 && s.ViewportW < 680

	if ms.Probe == nil {
		availW := max(260, s.ViewportW-344)
		if stacked {
			availW = max(240, s.ViewportW-44)
		}
		emptyW := min(420, availW)
		emptyTitle, emptySub := modeEmptyCopy(s.Mode)
		return pluginapi.UINode{
			ID:   "monitor_stage",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:    "ground",
				Grow:       !stacked,
				FillHeight: !stacked,
				Padding:    14,
				Align:      "center",
				Justify:    "center",
			}),
			Children: []pluginapi.UINode{
				{
					ID:   "stage_empty",
					Kind: pluginapi.UINodeEmpty,
					Props: mustProps(pluginapi.UIEmptyProps{
						Title:       emptyTitle,
						Subtitle:    emptySub,
						Icon:        "film",
						IconSize:    36,
						ActionLabel: "Add Media",
						Width:       emptyW,
						BorderWidth: 2,
						PickFile: &pluginapi.UIFilePickerProps{
							Label:      "Select Media Files",
							Mode:       "open",
							Multiple:   true,
							Extensions: mediaExtensions,
						},
					}),
				},
			},
		}
	}

	cardW := stageCardWidth(s, stacked)
	p := ms.Probe
	if !p.HasVideo() {
		return pluginapi.UINode{
			ID:   "monitor_stage",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:    "ground",
				Grow:       !stacked,
				FillHeight: !stacked,
				Padding:    24,
				Align:      "center",
				Justify:    "center",
			}),
			Children: []pluginapi.UINode{renderAudioMonitorCard(s, ms, cardW)},
		}
	}
	var stageChild pluginapi.UINode
	pad := 0
	var align, justify string
	switch {
	case s.VideoPreviewMode == VideoPreviewOff:
		stageChild = renderPreviewOffCard(ms, cardW)
		pad, align, justify = 20, "center", "center"
	case !ms.PreviewLoaded:
		stageChild = renderPreviewDeferredCard(s, ms, cardW)
		pad, align, justify = 20, "center", "center"
	case s.FullscreenOpen:
		stageChild = pluginapi.UINode{
			ID:   "video_fs_placeholder",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Fill:    !stacked,
				Height:  240,
				Surface: "ground",
				Align:   "center",
				Justify: "center",
			}),
			Children: []pluginapi.UINode{
				{
					ID:   "video_fs_ph_txt",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:    "Playing in Fullscreen Monitor…",
						Variant: "muted",
					}),
				},
			},
		}
	case ms.ProxyLoading && ms.ProxyAsset == "":
		stageChild = renderProxyBuildingCard(ms, cardW)
		pad, align, justify = 20, "center", "center"
	case ms.ProxyRequired && ms.ProxyAsset == "" && !ms.TryNativeOverride:
		stageChild = renderProxyNeededCard(s, ms, cardW)
		pad, align, justify = 20, "center", "center"
	default:
		if stacked {
			vidH := min(360, max(220, (s.ViewportW*9)/16))
			stageChild = buildVideoPlayerNode(s, ms, 0, vidH, false)
		} else {
			stageChild = buildVideoPlayerNode(s, ms, 0, 0, true)
		}
	}

	return pluginapi.UINode{
		ID:   "monitor_stage",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:    "ground",
			Grow:       !stacked,
			FillHeight: !stacked,
			Padding:    pad,
			Gap:        0,
			Align:      align,
			Justify:    justify,
		}),
		Children: []pluginapi.UINode{stageChild},
	}
}

func buildVideoPlayerNode(s State, ms ModeSession, w, h int, fill bool) pluginapi.UINode {
	src := "file:" + ms.Probe.Path
	if ms.ProxyAsset != "" {
		src = "asset:" + ms.ProxyAsset
	}
	vol := ms.Volume
	rate := ms.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	var loop bool
	var loopStart, loopEnd float64
	var clampStart, clampEnd float64
	if modeUsesTrimRange(s.Mode) && ms.EndSec > ms.StartSec {
		clampStart = ms.StartSec
		clampEnd = ms.EndSec
		if ms.LoopSelection {
			loop = true
			loopStart = ms.StartSec
			loopEnd = ms.EndSec
		}
	}
	poster := ""
	if ms.PosterAsset != "" {
		poster = "asset:" + ms.PosterAsset
	}

	return pluginapi.UINode{
		ID:   "video_player",
		Kind: pluginapi.UINodeVideo,
		Props: mustProps(pluginapi.UIVideoProps{
			Src:        src,
			Fit:        ms.EffectiveVideoFit(),
			Surface:    "stage",
			Width:      w,
			Height:     h,
			Fill:       fill,
			Borderless: true,
			Playing:    ms.IsPlaying,
			PlaySeq:    s.PlaySeq,
			SeekSec:    ms.SeekTargetSec,
			SeekSeq:    s.SeekSeq,
			Rate:       rate,
			Volume:     &vol,
			Muted:      ms.Muted,
			Loop:       loop,
			LoopStart:  loopStart,
			LoopEnd:    loopEnd,
			ClampStart: clampStart,
			ClampEnd:   clampEnd,
			Poster:     poster,
		}),
	}
}

func renderAudioMonitorCard(s State, ms ModeSession, w int) pluginapi.UINode {
	if s.VideoPreviewMode == VideoPreviewOff {
		return renderPreviewOffCard(ms, w)
	}
	if !ms.PreviewLoaded {
		return renderPreviewDeferredCard(s, ms, w)
	}
	if ms.ProxyLoading && ms.ProxyAsset == "" {
		return renderProxyBuildingCard(ms, w)
	}
	if ms.ProxyRequired && ms.ProxyAsset == "" && !ms.TryNativeOverride {
		return renderProxyNeededCard(s, ms, w)
	}
	subText := fmt.Sprintf("Duration %s", FormatTimestamp(ms.Probe.DurationSec))
	if modeUsesTrimRange(s.Mode) {
		clipDur := max(0, ms.EndSec-ms.StartSec)
		subText = fmt.Sprintf("IN %s → OUT %s (Clip %s)", FormatTimestamp(ms.StartSec), FormatTimestamp(ms.EndSec), FormatTimestamp(clipDur))
	}
	kids := []pluginapi.UINode{
		{
			ID:   "audio_card_title",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:    "Audio Monitor",
				Variant: "heading",
			}),
		},
		{
			ID:   "audio_card_range",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:        subText,
				Variant:     "muted",
				TabularNums: true,
			}),
		},
	}
	// Keep a 1px video_player node mounted so OS audio playback works for audio-only files.
	if ms.Probe != nil && !s.FullscreenOpen {
		vp := buildVideoPlayerNode(s, ms, 1, 1, false)
		kids = append(kids, vp)
	}
	return pluginapi.UINode{
		ID:   "audio_only_card",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     20,
			Gap:         6,
			Width:       w,
			Height:      140,
			Align:       "center",
			Justify:     "center",
		}),
		Children: kids,
	}
}

func renderFullscreenTransportRow(s State, ms ModeSession) pluginapi.UINode {
	dur := 0.0
	if ms.Probe != nil {
		dur = ms.Probe.DurationSec
	}
	playLabel, playIcon := playButtonState(ms)
	isTrim := modeUsesTrimRange(s.Mode)
	kids := []pluginapi.UINode{
		{
			ID:   "fs_skip_back",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: "-5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3,
				Tooltip: "Back 5 seconds (J)",
			}),
		},
		{
			ID:   "fs_play_pause",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: playLabel, Icon: playIcon, Variant: "primary", Height: 30, PaddingX: 12, PaddingY: 4,
				Tooltip: "Play / Pause / Resume (Space or K)",
			}),
		},
		{
			ID:   "fs_skip_fwd",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: "+5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3,
				Tooltip: "Forward 5 seconds (L)",
			}),
		},
		{
			ID:   "fs_timecode",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:          fmt.Sprintf("%s / %s", FormatTimecodePrecise(ms.PlayheadSec), FormatTimecodePrecise(dur)),
				Variant:       "body",
				TabularNums:   true,
				FontWeight:    600,
				BindVideoTime: "video_player",
				BindDuration:  dur,
			}),
		},
	}
	if isTrim {
		kids = append(kids,
			pluginapi.UINode{
				ID:    "fs_mark_in",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "[ IN", Variant: "ghost", Tooltip: "Set IN point (I)"}),
			},
			pluginapi.UINode{
				ID:    "fs_mark_out",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "OUT ]", Variant: "ghost", Tooltip: "Set OUT point (O)"}),
			},
			pluginapi.UINode{
				ID:    "fs_loop_toggle",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "Loop", Icon: "repeat", Variant: "ghost", Selected: ms.LoopSelection, Tooltip: "Loop [IN, OUT] (Shift+L)"}),
			},
		)
	}
	kids = append(kids, pluginapi.UINode{
		ID:   "fs_snapshot_hd",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:    "Save HD Snapshot",
			Icon:     "camera",
			IconOnly: true,
			Variant:  "ghost",
			Width:    30,
			Height:   30,
			Disabled: !s.HasFFmpeg,
			Tooltip:  "Save HD Snapshot (S)",
		}),
	})
	return pluginapi.UINode{
		ID:   "fs_transport_row",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:     6,
			Align:   "center",
			Justify: "center",
			Wrap:    true,
		}),
		Children: kids,
	}
}

func playButtonState(ms ModeSession) (label, icon string) {
	switch {
	case ms.IsPlaying:
		return "Pause", "pause"
	case ms.PlayEnded:
		return "Replay", "play"
	case ms.PlayheadSec > 0.15:
		return "Resume", "play"
	default:
		return "Play", "play"
	}
}

func renderFullscreenDialog(s State, ms ModeSession) pluginapi.UINode {
	w := s.ViewportW - 80
	if w < 480 {
		w = 480
	}
	h := s.ViewportH - 220
	if h < 260 {
		h = 260
	}
	return pluginapi.UINode{
		ID:   "fs_dialog",
		Kind: pluginapi.UINodeDialog,
		Props: mustProps(pluginapi.UIDialogProps{
			Title:       filepath.Base(ms.Probe.Path),
			Subtitle:    formatProbeMetaLine(ms.Probe),
			Open:        true,
			Blocking:    false,
			Width:       4096,
			MaxWidth:    4096,
			BorderWidth: 2,
			Shadow:      [2]int{4, 4},
			Padding:     12,
		}),
		Children: []pluginapi.UINode{
			pluginapi.UINode{
				ID:   "fs_stage_col",
				Kind: pluginapi.UINodeColumn,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:     12,
					Grow:    true,
					Align:   "center",
					Justify: "center",
				}),
				Children: []pluginapi.UINode{
					buildVideoPlayerNode(s, ms, w, h, false),
					renderFullscreenTransportRow(s, ms),
				},
			},
		},
	}
}
