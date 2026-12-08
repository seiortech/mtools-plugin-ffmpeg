package liveui

import (
	"fmt"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func renderTimelineDeck(s State, ms ModeSession) pluginapi.UINode {
	if s.DeckCollapsed {
		return renderCollapsedTimelineDeck(s, ms)
	}
	if modeUsesTrimRange(s.Mode) {
		return renderTrimDeck(s, ms)
	}
	return renderPlaybackDeck(s, ms)
}

func renderDeckTimeGroup(s State, ms ModeSession, includeClipBadge bool) pluginapi.UINode {
	dur := 0.0
	if ms.Probe != nil {
		dur = ms.Probe.DurationSec
	}
	kids := []pluginapi.UINode{
		{
			ID:   "mon_timecode",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:          fmt.Sprintf("%s / %s", FormatTimecodePrecise(ms.PlayheadSec), FormatTimecodePrecise(dur)),
				FontSize:      13,
				FontWeight:    700,
				TabularNums:   true,
				SingleLine:    true,
				BindVideoTime: "video_player",
				BindDuration:  dur,
			}),
		},
	}
	if includeClipBadge {
		clipDur := max(0, ms.EndSec-ms.StartSec)
		kids = append(kids, pluginapi.UINode{
			ID:   "tl_clip_badge",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:        "CLIP " + FormatTimestamp(clipDur),
				Variant:     "muted",
				FontSize:    12,
				TabularNums: true,
				SingleLine:  true,
			}),
		})
	}
	if ms.FilmstripLoading && ms.StripAsset == "" {
		kids = append(kids, pluginapi.UINode{
			ID:   "tl_strip_loading",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:       "Thumbnails…",
				Variant:    "muted",
				FontSize:   11,
				SingleLine: true,
			}),
		})
	}
	return pluginapi.UINode{
		ID:   "tl_time_grp",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         8,
			Align:       "center",
			NoFillWidth: true,
		}),
		Children: kids,
	}
}

func renderDeckToolsGroup(s State, ms ModeSession, includeLoop, includeHideBtn bool) pluginapi.UINode {
	dur := 0.0
	hasVideo := false
	if ms.Probe != nil {
		dur = ms.Probe.DurationSec
		hasVideo = ms.Probe.HasVideo()
	}
	disabled := ms.Probe == nil || dur <= 0 || s.VideoPreviewMode == VideoPreviewOff
	volIcon := "volume"
	if ms.Muted || ms.Volume <= 0.01 {
		volIcon = "volume-mute"
	}
	rate := ms.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	toolsKids := []pluginapi.UINode{
		{
			ID:   "btn_speed_cycle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    fmt.Sprintf("%.2g×", rate),
				Variant:  "ghost",
				Height:   28,
				PaddingX: 6,
				PaddingY: 3,
				Disabled: disabled,
				Tooltip:  "Cycle playback speed",
			}),
		},
		{
			ID:   "btn_mute_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Icon:     volIcon,
				IconOnly: true,
				Variant:  "ghost",
				Width:    28,
				Height:   28,
				Disabled: disabled,
				Tooltip:  "Mute / Unmute (M)",
			}),
		},
		{
			ID:   "vol_slider",
			Kind: pluginapi.UINodeSlider,
			Props: mustProps(pluginapi.UISliderProps{
				Min:      0,
				Max:      1,
				Step:     0.05,
				Value:    ms.Volume,
				Width:    84,
				Disabled: disabled,
			}),
		},
	}
	if includeLoop {
		toolsKids = append(toolsKids, pluginapi.UINode{
			ID:   "btn_loop_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "Loop",
				Icon:     "repeat",
				Variant:  "ghost",
				Selected: ms.LoopSelection,
				Height:   28,
				PaddingX: 8,
				PaddingY: 3,
				Disabled: disabled,
				Tooltip:  "Loop between IN and OUT (Shift+L)",
			}),
		})
	}
	if hasVideo {
		fitLabel := "Fill"
		if ms.EffectiveVideoFit() == "cover" {
			fitLabel = "Fit"
		}
		toolsKids = append(toolsKids,
			pluginapi.UINode{
				ID:   "btn_video_fit",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    fitLabel,
					Variant:  "ghost",
					Selected: ms.EffectiveVideoFit() == "cover",
					Height:   28,
					PaddingX: 8,
					PaddingY: 3,
					Disabled: disabled,
					Tooltip:  "Toggle Video Fill / Fit on canvas",
				}),
			},
			pluginapi.UINode{
				ID:   "btn_snapshot_hd",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Save HD Snapshot",
					Icon:     "camera",
					IconOnly: true,
					Variant:  "ghost",
					Width:    28,
					Height:   28,
					Disabled: !s.HasFFmpeg || disabled,
					Tooltip:  "Save HD PNG snapshot at playhead (S)",
				}),
			},
			pluginapi.UINode{
				ID:   "btn_fullscreen",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Fullscreen",
					Icon:     "maximize",
					IconOnly: true,
					Variant:  "ghost",
					Width:    28,
					Height:   28,
					Disabled: disabled || !ms.PreviewLoaded || ms.ProxyLoading || ms.ProxyRequired,
					Tooltip:  "Fullscreen Monitor (F)",
				}),
			},
		)
	}
	if includeHideBtn {
		tip := "Hide Player Deck"
		if modeUsesTrimRange(s.Mode) {
			tip = "Hide Timeline Deck"
		}
		toolsKids = append(toolsKids, pluginapi.UINode{
			ID:   "btn_deck_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    tip,
				Icon:     "chevron-down",
				IconOnly: true,
				Variant:  "ghost",
				Width:    28,
				Height:   28,
				Tooltip:  tip,
			}),
		})
	}
	return pluginapi.UINode{
		ID:   "tl_tools_grp",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         6,
			Align:       "center",
			NoFillWidth: true,
			Wrap:        true,
		}),
		Children: toolsKids,
	}
}

func renderCollapsedTimelineDeck(s State, ms ModeSession) pluginapi.UINode {
	playLabel, playIcon := playButtonState(ms)
	showLabel := "Show Player"
	if modeUsesTrimRange(s.Mode) {
		showLabel = "Show Timeline"
	}
	disabled := ms.Probe == nil || ms.Probe.DurationSec <= 0 || s.VideoPreviewMode == VideoPreviewOff
	return pluginapi.UINode{
		ID:   "timeline_deck",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSides: [4]int{2, 0, 0, 0},
			BorderToken: "ink",
			PaddingH:    16,
			PaddingV:    6,
			Gap:         10,
			Align:       "center",
			Justify:     "between",
			Wrap:        true,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "tl_collapsed_left",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         10,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_play_pause",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: playLabel, Icon: playIcon, Variant: "primary", Height: 28, PaddingX: 10, PaddingY: 3,
							Disabled: disabled,
							Tooltip:  "Play / Pause / Resume (Space or K)",
						}),
					},
					renderDeckTimeGroup(s, ms, modeUsesTrimRange(s.Mode)),
				},
			},
			{
				ID:   "btn_deck_toggle",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    showLabel,
					Icon:     "chevron-up",
					Variant:  "ghost",
					Height:   28,
					PaddingX: 10,
					PaddingY: 3,
					Tooltip:  showLabel,
				}),
			},
		},
	}
}

func renderPlaybackDeck(s State, ms ModeSession) pluginapi.UINode {
	dur := 0.0
	if ms.Probe != nil {
		dur = ms.Probe.DurationSec
	}
	disabled := ms.Probe == nil || dur <= 0 || s.VideoPreviewMode == VideoPreviewOff
	trackW := ComputeTrackWidth(s.ViewportW)
	playLabel, playIcon := playButtonState(ms)

	transportRow := pluginapi.UINode{
		ID:   "tl_transport_row",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Wrap:    true,
			Gap:     8,
			Align:   "center",
			Justify: "between",
		}),
		Children: []pluginapi.UINode{
			renderDeckTimeGroup(s, ms, false),
			{
				ID:   "btn_transport_row",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         4,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_skip_back",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "-5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
							Tooltip: "Back 5 seconds (J)",
						}),
					},
					{
						ID:   "btn_play_pause",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: playLabel, Icon: playIcon, Variant: "primary", Height: 30, PaddingX: 12, PaddingY: 4, Disabled: disabled,
							Tooltip: "Play / Pause / Resume (Space or K)",
						}),
					},
					{
						ID:   "btn_skip_fwd",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "+5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
							Tooltip: "Forward 5 seconds (L)",
						}),
					},
				},
			},
			renderDeckToolsGroup(s, ms, false, true),
		},
	}

	scrubBar := BuildPlaybackBarNode(trackW, dur, ms.PlayheadSec, disabled)

	return pluginapi.UINode{
		ID:   "timeline_deck",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSides: [4]int{2, 0, 0, 0},
			BorderToken: "ink",
			PaddingH:    20,
			PaddingV:    12,
			Gap:         8,
			Align:       "center",
		}),
		Children: []pluginapi.UINode{transportRow, scrubBar},
	}
}

func renderTrimDeck(s State, ms ModeSession) pluginapi.UINode {
	dur := 0.0
	var chapters []engine.ChapterInfo
	if ms.Probe != nil {
		dur = ms.Probe.DurationSec
		chapters = ms.Probe.Chapters
	}
	disabled := ms.Probe == nil || dur <= 0
	transportDisabled := disabled || s.VideoPreviewMode == VideoPreviewOff
	trackW := ComputeTrackWidth(s.ViewportW)
	includeClips := modeUsesClips(s.Mode)
	playLabel, playIcon := playButtonState(ms)

	transportRow := pluginapi.UINode{
		ID:   "tl_transport_row",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Wrap:    true,
			Gap:     8,
			Align:   "center",
			Justify: "between",
		}),
		Children: []pluginapi.UINode{
			renderDeckTimeGroup(s, ms, true),
			{
				ID:   "btn_transport_row",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         4,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_skip_back",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "-5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: transportDisabled,
							Tooltip: "Back 5 seconds (J)",
						}),
					},
					{
						ID:   "btn_step_back",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "Previous Frame", Icon: "step-back", IconOnly: true, Variant: "ghost", Width: 28, Height: 28, Disabled: transportDisabled,
							Tooltip: "Previous Frame (,)",
						}),
					},
					{
						ID:   "btn_play_pause",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: playLabel, Icon: playIcon, Variant: "primary", Height: 30, PaddingX: 12, PaddingY: 4, Disabled: transportDisabled,
							Tooltip: "Play / Pause / Resume (Space or K)",
						}),
					},
					{
						ID:   "btn_step_fwd",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "Next Frame", Icon: "step-forward", IconOnly: true, Variant: "ghost", Width: 28, Height: 28, Disabled: transportDisabled,
							Tooltip: "Next Frame (.)",
						}),
					},
					{
						ID:   "btn_skip_fwd",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "+5s", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: transportDisabled,
							Tooltip: "Forward 5 seconds (L)",
						}),
					},
				},
			},
			renderDeckToolsGroup(s, ms, true, true),
		},
	}

	var midKids []pluginapi.UINode
	if includeClips {
		midKids = append(midKids, pluginapi.UINode{
			ID:   "btn_add_clip",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "+ Clip",
				Variant:  "secondary",
				Height:   28,
				PaddingX: 8,
				PaddingY: 3,
				Disabled: disabled,
			}),
		})
		if len(chapters) > 0 {
			midKids = append(midKids, pluginapi.UINode{
				ID:   "btn_split_chapters",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    fmt.Sprintf("Split %d Chapters", len(chapters)),
					Variant:  "ghost",
					Height:   28,
					PaddingX: 8,
					PaddingY: 3,
					Disabled: disabled,
				}),
			})
		}
	}
	midKids = append(midKids, pluginapi.UINode{
		ID:   "btn_trim_reset",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:    "Reset",
			Variant:  "ghost",
			Height:   28,
			PaddingX: 8,
			PaddingY: 3,
			Disabled: disabled,
		}),
	})

	controlsRow := pluginapi.UINode{
		ID:   "tl_controls",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Wrap:    true,
			Gap:     8,
			Align:   "center",
			Justify: "between",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "tl_in_grp",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         4,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_mark_in",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "[ IN", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
							Tooltip: "Set IN point at playhead (I)",
						}),
					},
					{
						ID:   "time_start_input",
						Kind: pluginapi.UINodeTextInput,
						Props: mustProps(pluginapi.UITextInputProps{
							Value:       ms.StartText,
							Placeholder: "00:00",
							Width:       68,
							Disabled:    disabled,
						}),
					},
				},
			},
			{
				ID:   "tl_mid_grp",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         6,
					Align:       "center",
					NoFillWidth: true,
					Wrap:        true,
				}),
				Children: midKids,
			},
			{
				ID:   "tl_out_grp",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         4,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "time_end_input",
						Kind: pluginapi.UINodeTextInput,
						Props: mustProps(pluginapi.UITextInputProps{
							Value:       ms.EndText,
							Placeholder: "00:00",
							Width:       68,
							Disabled:    disabled,
						}),
					},
					{
						ID:   "btn_mark_out",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "OUT ]", Variant: "ghost", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
							Tooltip: "Set OUT point at playhead (O)",
						}),
					},
				},
			},
		},
	}

	stripFrame := BuildTimelineNode(trackW, dur, ms.StartSec, ms.EndSec, ms.PlayheadSec, ms.StripAsset, chapters, ms.Clips, includeClips, disabled)
	deckKids := []pluginapi.UINode{transportRow, stripFrame, controlsRow}

	if includeClips && len(ms.Clips) > 0 {
		clipChips := make([]pluginapi.UINode, 0, len(ms.Clips)*2)
		for _, cl := range ms.Clips {
			clipChips = append(clipChips,
				pluginapi.UINode{
					ID:   "clip_select_" + cl.ID,
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:   fmt.Sprintf("%s (%s–%s)", cl.Title, FormatTimestamp(cl.StartSec), FormatTimestamp(cl.EndSec)),
						Variant: "ghost",
						Height:  28,
					}),
				},
				pluginapi.UINode{
					ID:   "clip_remove_" + cl.ID,
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:   "×",
						Variant: "ghost",
						Height:  28,
					}),
				},
			)
		}
		deckKids = append(deckKids, pluginapi.UINode{
			ID:       "clips_chip_row",
			Kind:     pluginapi.UINodeRow,
			Props:    mustProps(pluginapi.UIContainerProps{Wrap: true, Gap: 4}),
			Children: clipChips,
		})
	}

	return pluginapi.UINode{
		ID:   "timeline_deck",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSides: [4]int{2, 0, 0, 0},
			BorderToken: "ink",
			PaddingH:    20,
			PaddingV:    14,
			Gap:         10,
			Align:       "center",
		}),
		Children: deckKids,
	}
}

func crfShortTier(crf int) string {
	switch {
	case crf <= 18:
		return "High Quality"
	case crf <= 23:
		return "Balanced"
	case crf <= 28:
		return "Compact"
	default:
		return "Smallest"
	}
}

func statusVariant(st queue.Status) string {
	switch st {
	case queue.StatusDone:
		return "success"
	case queue.StatusFailed:
		return "danger"
	case queue.StatusRunning:
		return "accent"
	default:
		return "muted"
	}
}

func formatBytesHuman(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const mb = 1024 * 1024
	const kb = 1024
	if b >= mb {
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	}
	if b >= kb {
		return fmt.Sprintf("%.0f KB", float64(b)/float64(kb))
	}
	return fmt.Sprintf("%d B", b)
}

func nonEmptyStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func clampIntDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func clampFloatDefault(v, def float64) float64 {
	if v <= 0 {
		return def
	}
	return v
}
