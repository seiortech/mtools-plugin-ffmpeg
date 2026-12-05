package liveui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

var mediaExtensions = []string{"mp4", "mkv", "mov", "webm", "avi", "m4v", "ts", "flv", "mp3", "m4a", "wav", "flac", "opus", "aac", "ogg"}

// RenderTree builds the Video Editor Studio Bauhaus × Sage Garden UITree for the current State.
func RenderTree(s State) pluginapi.UITree {
	ms := s.CurrentSession()
	rootChildren := make([]pluginapi.UINode, 0, 6)

	rootChildren = append(rootChildren, renderTopBar(s, ms))

	if !s.HasFFmpeg {
		rootChildren = append(rootChildren, renderNeedBanner(
			s,
			"need_ffmpeg",
			"FFmpeg not found — required for probing, preview proxies, trimming, converting, and snapshots.",
			"Download FFmpeg",
		))
	}

	if s.ErrorMsg != "" {
		rootChildren = append(rootChildren, renderBanner("err_banner", s.ErrorMsg, "danger"))
	} else if ms.ProbeError != "" {
		rootChildren = append(rootChildren, renderBanner("probe_err_banner", ms.ProbeError, "danger"))
	} else if s.StatusMsg != "" {
		rootChildren = append(rootChildren, renderBanner("status_banner", s.StatusMsg, "field_support"))
	}

	splitW := s.RailWidth
	if splitW <= 0 {
		splitW = 300
	}
	if s.RailCollapsed {
		splitW = 48
	} else if s.ViewportW >= 680 {
		maxAllowed := float32(s.ViewportW) * 0.40
		if maxAllowed >= 250 && splitW > maxAllowed {
			splitW = maxAllowed
		}
	}

	rootChildren = append(rootChildren, pluginapi.UINode{
		ID:   "main_split",
		Kind: pluginapi.UINodeSplit,
		Props: mustProps(pluginapi.UISplitProps{
			Axis:               "h",
			Size:               splitW,
			Min:                250,
			Max:                420,
			DefaultSize:        300,
			Collapsible:        true,
			Collapsed:          s.RailCollapsed,
			ResetOnDoubleClick: true,
		}),
		Children: []pluginapi.UINode{
			renderMonitorStage(s, ms),
			renderInspectorSidebar(s, ms),
		},
	})

	if shouldShowBottomDeck(s, ms) {
		rootChildren = append(rootChildren, renderTimelineDeck(s, ms))
	}

	if ms.IsMediaLoading() {
		rootChildren = append(rootChildren, renderLoadingModal(ms))
	} else if s.FullscreenOpen && ms.Probe != nil && ms.Probe.HasVideo() && ms.PreviewLoaded && !ms.ProxyLoading && !ms.ProxyRequired && s.VideoPreviewMode != VideoPreviewOff {
		rootChildren = append(rootChildren, renderFullscreenDialog(s, ms))
	}

	return pluginapi.UITree{
		Root: pluginapi.UINode{
			ID:   "root",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:   "ground",
				Gap:       0,
				Fill:      true,
				Shortcuts: []string{"Space", "k", "j", "l", "i", "o", "Home", "End", ",", ".", "m", "s", "f", "Shift+l", "Escape"},
			}),
			Children: rootChildren,
		},
	}
}

func renderTopBar(s State, ms ModeSession) pluginapi.UINode {
	modeTabs := pluginapi.UINode{
		ID:   "mode_tabs",
		Kind: pluginapi.UINodeTabs,
		Props: mustProps(pluginapi.UITabsProps{
			Active:  nonEmptyStr(s.Mode, engine.ModeConvert),
			Compact: true,
			Tabs: []pluginapi.SurfaceOption{
				{Label: "Convert", Value: engine.ModeConvert},
				{Label: "Trim & Merge", Value: engine.ModeTrim},
				{Label: "Audio & Subs", Value: engine.ModeStreams},
				{Label: "GIF & Frames", Value: engine.ModeFrames},
			},
		}),
	}

	leftGroup := pluginapi.UINode{
		ID:   "topbar_left",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         6,
			Align:       "center",
			NoFillWidth: true,
		}),
		Children: []pluginapi.UINode{modeTabs},
	}

	var titleKids []pluginapi.UINode
	if ms.Probe != nil {
		metaLine := formatProbeMetaLine(ms.Probe)
		titleKids = []pluginapi.UINode{
			{
				ID:   "summary_title",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       filepath.Base(ms.Probe.Path),
					FontSize:   13,
					FontWeight: 700,
					Align:      "center",
					SingleLine: true,
					Tooltip:    ms.Probe.Path + " · " + metaLine,
				}),
			},
			{
				ID:   "summary_meta",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:        metaLine,
					Variant:     "muted",
					FontSize:    11,
					Align:       "center",
					TabularNums: true,
					SingleLine:  true,
				}),
			},
		}
	} else {
		titleKids = []pluginapi.UINode{
			{
				ID:   "summary_empty",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       "No media loaded",
					Variant:    "muted",
					FontSize:   12,
					Align:      "center",
					SingleLine: true,
				}),
			},
		}
	}
	titleGroup := pluginapi.UINode{
		ID:   "topbar_title",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:      1,
			PaddingH: 8,
			Align:    "center",
			Grow:     true,
		}),
		Children: titleKids,
	}

	canExport := s.HasFFmpeg && ms.Probe != nil && (s.Mode != engine.ModeFrames || ms.Probe.HasVideo())
	toggleIcon := "collapse-right"
	if s.RailCollapsed {
		toggleIcon = "collapse-left"
	}

	rightKids := []pluginapi.UINode{
		{
			ID:   "btn_pick_media",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "Add Media",
				Icon:     "plus",
				Variant:  "secondary",
				Height:   30,
				PaddingX: 10,
				PaddingY: 4,
				PickFile: &pluginapi.UIFilePickerProps{
					Label:      "Select Media Files",
					Mode:       "open",
					Multiple:   true,
					Extensions: mediaExtensions,
				},
			}),
		},
		{
			ID:   "btn_add_queue",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "+ Queue",
				Variant:  "secondary",
				Height:   30,
				PaddingX: 10,
				PaddingY: 4,
				Disabled: !canExport,
			}),
		},
		{
			ID:   "btn_export",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "Export",
				Variant:  "primary",
				Height:   30,
				PaddingX: 12,
				PaddingY: 4,
				Disabled: !canExport,
			}),
		},
	}
	if shouldShowBottomDeck(s, ms) {
		deckIcon := "chevron-down"
		deckTip := "Hide Player Deck"
		if s.DeckCollapsed {
			deckIcon = "chevron-up"
			deckTip = "Show Player Deck"
		}
		rightKids = append(rightKids, pluginapi.UINode{
			ID:   "btn_top_deck_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Icon:     deckIcon,
				IconOnly: true,
				Variant:  "secondary",
				Selected: !s.DeckCollapsed,
				Width:    30,
				Height:   30,
				Tooltip:  deckTip,
			}),
		})
	}
	rightKids = append(rightKids, pluginapi.UINode{
		ID:   "btn_rail_toggle",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Icon:     toggleIcon,
			IconOnly: true,
			Variant:  "secondary",
			Width:    30,
			Height:   30,
			Tooltip:  "Toggle Inspector Sidebar",
		}),
	})

	rightControls := pluginapi.UINode{
		ID:   "topbar_right",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         6,
			Align:       "center",
			NoFillWidth: true,
		}),
		Children: rightKids,
	}

	return pluginapi.UINode{
		ID:   "top_bar",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSides: [4]int{0, 0, 2, 0},
			BorderToken: "ink",
			PaddingH:    10,
			PaddingV:    6,
			Gap:         8,
			Align:       "center",
			Justify:     "between",
			Wrap:        true,
		}),
		Children: []pluginapi.UINode{leftGroup, titleGroup, rightControls},
	}
}

func formatProbeMetaLine(p *engine.MediaProbe) string {
	if p == nil {
		return ""
	}
	parts := []string{FormatTimestamp(p.DurationSec), formatBytesHuman(p.SizeBytes)}
	if p.HasVideo() {
		vs := p.VideoStreams[0]
		parts = append(parts, fmt.Sprintf("%dx%d %s", vs.Width, vs.Height, strings.ToUpper(vs.Codec)))
		if vs.FPS > 0 {
			parts = append(parts, fmt.Sprintf("%.0ffps", vs.FPS))
		}
	}
	if p.HasAudio() {
		as := p.AudioStreams[0]
		parts = append(parts, fmt.Sprintf("%s %dch", strings.ToUpper(as.Codec), as.Channels))
	}
	return strings.Join(parts, " · ")
}

func renderLoadingModal(ms ModeSession) pluginapi.UINode {
	done := ms.LoadingPct
	if done < 0 {
		done = 0
	} else if done > 100 {
		done = 100
	}
	stage := nonEmptyStr(ms.LoadingStage, "Preparing media…")
	return pluginapi.UINode{
		ID:   "loading_modal",
		Kind: pluginapi.UINodeDialog,
		Props: mustProps(pluginapi.UIDialogProps{
			Title:       "Loading media…",
			Subtitle:    ms.LoadingFile,
			Open:        true,
			Blocking:    true,
			Width:       420,
			BorderWidth: 3,
			Shadow:      [2]int{6, 6},
			Padding:     20,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "loading_prog",
				Kind: pluginapi.UINodeProgress,
				Props: mustProps(pluginapi.UIProgressProps{
					Done:  done,
					Total: 100,
					Label: stage,
				}),
			},
			{
				ID:   "loading_modal_acts",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Justify: "end",
					Align:   "center",
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_cancel_load",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label:   "Cancel",
							Variant: "secondary",
						}),
					},
				},
			},
		},
	}
}

func renderNeedBanner(s State, id, msg, btnLabel string) pluginapi.UINode {
	var children []pluginapi.UINode
	if s.FFmpegDownloading {
		pct := s.FFmpegDownloadPct
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		children = []pluginapi.UINode{
			{
				ID:   id + "_prog",
				Kind: pluginapi.UINodeProgress,
				Props: mustProps(pluginapi.UIProgressProps{
					Done:  pct,
					Total: 100,
					Label: nonEmptyStr(s.FFmpegDownloadMsg, "Downloading ffmpeg…"),
				}),
			},
			{
				ID:   "btn_cancel_ffmpeg_dl",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:   "Cancel",
					Variant: "secondary",
				}),
			},
		}
	} else {
		children = []pluginapi.UINode{
			{
				ID:   id + "_txt",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    msg,
					Variant: "body",
					Grow:    true,
				}),
			},
			{
				ID:   id + "_btn",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:   btnLabel,
					Variant: "primary",
				}),
			},
		}
	}
	return pluginapi.UINode{
		ID:   id,
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "field_support",
			BorderSides: [4]int{0, 0, 2, 0},
			BorderToken: "ink",
			PaddingH:    14,
			PaddingV:    8,
			Gap:         12,
			Align:       "center",
			Justify:     "between",
		}),
		Children: children,
	}
}

func renderBanner(id, msg, surface string) pluginapi.UINode {
	bg := surface
	borderSides := [4]int{0, 0, 2, 0}
	borderTok := "ink"
	displayMsg := msg
	if surface == "danger" {
		bg = "paper"
		borderSides = [4]int{0, 0, 2, 4}
		borderTok = "danger"
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(displayMsg)), "error") {
			displayMsg = "Error: " + displayMsg
		}
	}
	return pluginapi.UINode{
		ID:   id,
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     bg,
			BorderSides: borderSides,
			BorderToken: borderTok,
			PaddingH:    14,
			PaddingV:    6,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   id + "_txt",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    displayMsg,
					Variant: "body",
				}),
			},
		},
	}
}

func modeEmptyCopy(mode string) (string, string) {
	switch normalizeMode(mode) {
	case engine.ModeTrim:
		return "Trim & Merge", "Load a video or audio file to set IN/OUT cuts on the filmstrip, or add multiple files to merge."
	case engine.ModeStreams:
		return "Audio & Subs", "Load a media file to swap audio tracks, normalize loudness, mux or burn subtitles, and edit metadata."
	case engine.ModeFrames:
		return "GIF & Frames", "Load a video to pick a scene range and export animated GIF/WebP, image sequences, or contact sheets."
	default:
		return "Convert & Compress", "Load a video or audio file to preview playback and convert formats, codecs, or target file size."
	}
}

func shouldShowBottomDeck(s State, ms ModeSession) bool {
	return ms.Probe != nil && (modeUsesTrimRange(s.Mode) || ms.PreviewLoaded)
}

func stageCardWidth(s State, stacked bool) int {
	availW := maxInt(260, s.ViewportW-344)
	if stacked {
		availW = maxInt(240, s.ViewportW-44)
	}
	return minInt(460, availW)
}

func renderPreviewOffCard(ms ModeSession, w int) pluginapi.UINode {
	return pluginapi.UINode{
		ID:   "stage_preview_off",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			BorderSize:  3,
			BorderToken: "ink",
			Shadow:      [2]int{5, 5},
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
					Text:    "Video preview is turned off in Settings for instant loading. Configure options on the right and click Export.",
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
			BorderSize:  3,
			BorderToken: "ink",
			Shadow:      [2]int{5, 5},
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
					Text:    "Fast Load active — video player skipped until needed. You can export immediately or load the preview below.",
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
			BorderSize:  3,
			BorderToken: "ink",
			Shadow:      [2]int{5, 5},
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
			BorderSize:  3,
			BorderToken: "ink",
			Shadow:      [2]int{5, 5},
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
		availW := maxInt(260, s.ViewportW-344)
		if stacked {
			availW = maxInt(240, s.ViewportW-44)
		}
		emptyW := minInt(420, availW)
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
						ActionLabel: "Select Media Files…",
						Width:       emptyW,
						BorderWidth: 3,
						Shadow:      [2]int{5, 5},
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
			vidH := minInt(360, maxInt(220, (s.ViewportW*9)/16))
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
		clipDur := maxFloat(0, ms.EndSec-ms.StartSec)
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
			Surface: "ground",
			Border:  true,
			Padding: 20,
			Gap:     6,
			Width:   w,
			Height:  140,
			Align:   "center",
			Justify: "center",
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
	kids := make([]pluginapi.UINode, 0, 10)
	if isTrim {
		kids = append(kids, pluginapi.UINode{
			ID:   "fs_jump_in",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Icon: "skip-back", IconOnly: true, Variant: "secondary", Width: 28, Height: 28,
				Tooltip: "Jump to IN (Home)",
			}),
		})
	}
	kids = append(kids,
		pluginapi.UINode{
			ID:   "fs_skip_back",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: "-5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3,
				Tooltip: "Back 5 seconds (J)",
			}),
		},
		pluginapi.UINode{
			ID:   "fs_play_pause",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: playLabel, Icon: playIcon, Variant: "primary", Height: 30, PaddingX: 12, PaddingY: 4,
				Tooltip: "Play / Pause / Resume (Space or K)",
			}),
		},
		pluginapi.UINode{
			ID:   "fs_skip_fwd",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label: "+5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3,
				Tooltip: "Forward 5 seconds (L)",
			}),
		},
	)
	if isTrim {
		kids = append(kids, pluginapi.UINode{
			ID:   "fs_jump_out",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Icon: "skip-forward", IconOnly: true, Variant: "secondary", Width: 28, Height: 28,
				Tooltip: "Jump to OUT (End)",
			}),
		})
	}
	kids = append(kids, pluginapi.UINode{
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
	})
	if isTrim {
		kids = append(kids,
			pluginapi.UINode{
				ID:    "fs_mark_in",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "[ IN", Variant: "secondary"}),
			},
			pluginapi.UINode{
				ID:    "fs_mark_out",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "OUT ]", Variant: "secondary"}),
			},
			pluginapi.UINode{
				ID:    "fs_loop_toggle",
				Kind:  pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{Label: "Loop", Icon: "repeat", Variant: "secondary", Selected: ms.LoopSelection}),
			},
		)
	}
	kids = append(kids, pluginapi.UINode{
		ID:    "fs_snapshot_hd",
		Kind:  pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{Label: "HD", Icon: "camera", Variant: "secondary", Disabled: !s.HasFFmpeg}),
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
	subtitle := "Press Space to Play/Pause · Esc to Exit Fullscreen"
	if modeUsesTrimRange(s.Mode) {
		subtitle = "Press Space to Play/Pause · I/O to Mark IN/OUT · Esc to Exit Fullscreen"
	}
	return pluginapi.UINode{
		ID:   "fs_dialog",
		Kind: pluginapi.UINodeDialog,
		Props: mustProps(pluginapi.UIDialogProps{
			Title:       filepath.Base(ms.Probe.Path),
			Subtitle:    subtitle,
			Open:        true,
			Width:       4096,
			MaxWidth:    4096,
			BorderWidth: 3,
			Shadow:      [2]int{6, 6},
			Padding:     14,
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

func renderInspectorSidebar(s State, ms ModeSession) pluginapi.UINode {
	if s.RailCollapsed {
		return pluginapi.UINode{
			ID:   "inspector_collapsed",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Width:       48,
				FillHeight:  true,
				PaddingV:    12,
				Gap:         12,
				Align:       "center",
				Surface:     "paper",
				BorderSides: [4]int{0, 0, 0, 2},
				BorderToken: "ink",
			}),
			Children: []pluginapi.UINode{
				{
					ID:   "btn_rail_expand",
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Icon:     "collapse-left",
						IconOnly: true,
						Variant:  "ghost",
						Width:    32,
						Height:   32,
						Tooltip:  "Expand Inspector",
					}),
				},
				{
					ID:   "rail_col_ic",
					Kind: pluginapi.UINodeIcon,
					Props: mustProps(pluginapi.UIIconProps{
						Name: "sliders",
						Size: 18,
						Tone: "accent",
					}),
				},
				{
					ID:   "rail_col_cnt",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:        fmt.Sprintf("%d", len(s.QueueItems)),
						FontSize:    12,
						FontWeight:  700,
						TabularNums: true,
					}),
				},
			},
		}
	}

	activeTab := s.ActiveTab
	if activeTab != "queue" && activeTab != "files" {
		activeTab = "inspector"
	}

	tabsNode := pluginapi.UINode{
		ID:   "main_tabs",
		Kind: pluginapi.UINodeTabs,
		Props: mustProps(pluginapi.UITabsProps{
			Active:  activeTab,
			Compact: true,
			Tabs: []pluginapi.SurfaceOption{
				{Label: "Inspector", Value: "inspector"},
				{Label: fmt.Sprintf("Files (%d)", len(ms.InputFiles)), Value: "files"},
				{Label: fmt.Sprintf("Queue (%d)", len(s.QueueItems)), Value: "queue"},
			},
		}),
	}

	children := []pluginapi.UINode{tabsNode}
	switch activeTab {
	case "queue":
		children = append(children, renderQueuePanel(s))
	case "files":
		children = append(children, renderFilesPanel(ms))
	default:
		children = append(children, renderInspectorPanel(s, ms))
	}

	stacked := s.ViewportW > 0 && s.ViewportW < 680
	sidebarKind := pluginapi.UINodeScroll
	borderSides := [4]int{0, 0, 0, 2}
	if stacked {
		sidebarKind = pluginapi.UINodeColumn
		borderSides = [4]int{2, 0, 0, 0}
	}

	return pluginapi.UINode{
		ID:   "inspector_sidebar",
		Kind: sidebarKind,
		Props: mustProps(pluginapi.UIContainerProps{
			FillHeight:  !stacked,
			Surface:     "paper",
			BorderSides: borderSides,
			BorderToken: "ink",
			Padding:     10,
			Gap:         10,
		}),
		Children: children,
	}
}

func renderFilesPanel(ms ModeSession) pluginapi.UINode {
	hdr := pluginapi.UINode{
		ID:   "files_hdr_row",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:     6,
			Align:   "center",
			Justify: "between",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "files_add",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:   "+ Add Files",
					Variant: "secondary",
					PickFile: &pluginapi.UIFilePickerProps{
						Label:      "Add Media Files",
						Mode:       "open",
						Multiple:   true,
						Extensions: mediaExtensions,
					},
				}),
			},
			{
				ID:   "btn_clear_files",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Clear",
					Variant:  "ghost",
					Disabled: len(ms.InputFiles) == 0,
				}),
			},
		},
	}

	if len(ms.InputFiles) == 0 {
		return pluginapi.UINode{
			ID:   "files_panel",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{Gap: 10}),
			Children: []pluginapi.UINode{
				hdr,
				{
					ID:   "files_empty",
					Kind: pluginapi.UINodeEmpty,
					Props: mustProps(pluginapi.UIEmptyProps{
						Title:    "No files loaded",
						Subtitle: "Add one or more media files for this mode.",
					}),
				},
			},
		}
	}

	kids := []pluginapi.UINode{hdr}
	for i, path := range ms.InputFiles {
		selected := i == ms.ActiveFileIdx
		surface := "ground"
		borderTok := "ink"
		if selected {
			surface = "field_support"
			borderTok = "accent"
		}
		kids = append(kids, pluginapi.UINode{
			ID:   fmt.Sprintf("file_row_%d", i),
			Kind: pluginapi.UINodeRow,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:     surface,
				Border:      true,
				BorderToken: borderTok,
				Padding:     6,
				Gap:         6,
				Align:       "center",
			}),
			Children: []pluginapi.UINode{
				{
					ID:   fmt.Sprintf("file_select_%d", i),
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:    fmt.Sprintf("%d. %s", i+1, filepath.Base(path)),
						Variant:  "ghost",
						Selected: selected,
						Grow:     true,
						Tooltip:  path,
					}),
				},
				{
					ID:   fmt.Sprintf("file_remove_%d", i),
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Icon:     "trash",
						IconOnly: true,
						Variant:  "danger",
						Width:    28,
						Height:   28,
						Tooltip:  "Remove file",
					}),
				},
			},
		})
	}

	return pluginapi.UINode{
		ID:       "files_panel",
		Kind:     pluginapi.UINodeColumn,
		Props:    mustProps(pluginapi.UIContainerProps{Gap: 8}),
		Children: kids,
	}
}

func renderInspectorPanel(s State, ms ModeSession) pluginapi.UINode {
	var children []pluginapi.UINode

	switch s.Mode {
	case engine.ModeTrim:
		children = renderTrimInspector(s, ms)
	case engine.ModeStreams:
		children = renderStreamsInspector(s, ms)
	case engine.ModeFrames:
		children = renderFramesInspector(s, ms)
	default:
		children = renderConvertInspector(s, ms)
	}

	return pluginapi.UINode{
		ID:       "inspector_panel",
		Kind:     pluginapi.UINodeColumn,
		Props:    mustProps(pluginapi.UIContainerProps{Gap: 10}),
		Children: children,
	}
}

func renderConvertInspector(s State, ms ModeSession) []pluginapi.UINode {
	subTab := s.ConvertSubTab
	if subTab != "format" && subTab != "quality" && subTab != "output" {
		subTab = "presets"
	}

	nodes := []pluginapi.UINode{
		{
			ID:   "conv_subtabs",
			Kind: pluginapi.UINodeTabs,
			Props: mustProps(pluginapi.UITabsProps{
				Active:  subTab,
				Compact: true,
				Tabs: []pluginapi.SurfaceOption{
					{Label: "Presets", Value: "presets"},
					{Label: "Format", Value: "format"},
					{Label: "Quality", Value: "quality"},
					{Label: "Output", Value: "output"},
				},
			}),
		},
	}

	switch subTab {
	case "presets":
		for _, p := range ConvertPresets {
			selected := s.ActivePreset == p.ID
			surface := "ground"
			borderTok := "ink"
			if selected {
				surface = "field_support"
				borderTok = "accent"
			}
			nodes = append(nodes, pluginapi.UINode{
				ID:   "preset_card_" + p.ID,
				Kind: pluginapi.UINodeColumn,
				Props: mustProps(pluginapi.UIContainerProps{
					Surface:     surface,
					Border:      true,
					BorderToken: borderTok,
					Padding:     8,
					Gap:         4,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "preset_hdr_" + p.ID,
						Kind: pluginapi.UINodeRow,
						Props: mustProps(pluginapi.UIContainerProps{
							Justify: "between",
							Align:   "center",
							Gap:     6,
						}),
						Children: []pluginapi.UINode{
							{
								ID:   "preset_" + p.ID,
								Kind: pluginapi.UINodeButton,
								Props: mustProps(pluginapi.UIButtonProps{
									Label:    p.Label,
									Variant:  "secondary",
									Selected: selected,
								}),
							},
							{
								ID:   "preset_tag_" + p.ID,
								Kind: pluginapi.UINodeText,
								Props: mustProps(pluginapi.UITextProps{
									Text:     p.Tag,
									Variant:  "muted",
									FontSize: 11,
								}),
							},
						},
					},
					{
						ID:   "preset_desc_" + p.ID,
						Kind: pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{
							Text:     p.Description,
							Variant:  "muted",
							FontSize: 12,
						}),
					},
				},
			})
		}

	case "format":
		mediaKind := nonEmptyStr(s.ConvertMediaKind, "video")
		if engine.IsAudioOnlyContainer(s.Opts.Container) {
			mediaKind = "audio"
		}
		nodes = append(nodes, pluginapi.UINode{
			ID:   "conv_media_kind",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Output Type",
				Value: mediaKind,
				Style: "chips",
				Options: []pluginapi.SurfaceOption{
					{Label: "Video + Audio", Value: "video"},
					{Label: "Audio Only", Value: "audio"},
				},
			}),
		})

		containerOpts := []pluginapi.SurfaceOption{
			{Label: "MP4 (Universal)", Value: "mp4"},
			{Label: "MKV (Matroska)", Value: "mkv"},
			{Label: "WebM (Web)", Value: "webm"},
			{Label: "MOV (QuickTime)", Value: "mov"},
		}
		if mediaKind == "audio" {
			containerOpts = []pluginapi.SurfaceOption{
				{Label: "MP3 (Audio)", Value: "mp3"},
				{Label: "M4A (AAC Audio)", Value: "m4a"},
				{Label: "FLAC (Lossless)", Value: "flac"},
				{Label: "WAV (PCM Audio)", Value: "wav"},
				{Label: "Opus (Compact)", Value: "opus"},
			}
		}

		nodes = append(nodes, pluginapi.UINode{
			ID:   "conv_container",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label:   "Container",
				Value:   s.Opts.Container,
				Style:   "dropdown",
				Options: containerOpts,
			}),
		})

		if mediaKind == "video" {
			nodes = append(nodes, pluginapi.UINode{
				ID:   "conv_vcodec",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Video Codec",
					Value: s.Opts.VideoCodec,
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "H.264 (libx264)", Value: "libx264"},
						{Label: "H.265 / HEVC (libx265)", Value: "libx265"},
						{Label: "AV1 (libsvtav1)", Value: "libsvtav1"},
						{Label: "VP9 (libvpx-vp9)", Value: "libvpx-vp9"},
						{Label: "ProRes (prores_ks)", Value: "prores_ks"},
						{Label: "Stream Copy (No Re-encode)", Value: "copy"},
					},
				}),
			})
			if warn, ok := engine.ValidateCodecContainer(s.Opts.Container, s.Opts.VideoCodec, s.Opts.AudioCodec); !ok {
				nodes = append(nodes, pluginapi.UINode{
					ID:   "conv_compat_warn",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:    warn,
						Variant: "danger",
					}),
				})
			}
			if s.HWPlan.SummaryLabel != "" {
				nodes = append(nodes, pluginapi.UINode{
					ID:   "conv_hw_status",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:     "Hardware: " + s.HWPlan.SummaryLabel,
						Variant:  "muted",
						FontSize: 12,
					}),
				})
			}
		}

		cLower := strings.ToLower(strings.TrimSpace(s.Opts.Container))
		fixedAudioCodec := cLower == "mp3" || cLower == "flac" || cLower == "wav" || cLower == "opus"
		isCopyAll := mediaKind == "video" && s.Opts.VideoCodec == "copy"
		effACodec := nonEmptyStr(s.Opts.AudioCodec, "aac")
		losslessAudio := cLower == "flac" || cLower == "wav" || effACodec == "flac" || effACodec == "copy"

		if !fixedAudioCodec && !isCopyAll {
			nodes = append(nodes, pluginapi.UINode{
				ID:   "conv_acodec",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Audio Codec",
					Value: effACodec,
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "AAC (Standard)", Value: "aac"},
						{Label: "MP3 (libmp3lame)", Value: "libmp3lame"},
						{Label: "Opus (libopus)", Value: "libopus"},
						{Label: "FLAC (Lossless)", Value: "flac"},
						{Label: "Stream Copy", Value: "copy"},
					},
				}),
			})
		}
		if !losslessAudio && !isCopyAll {
			nodes = append(nodes, pluginapi.UINode{
				ID:   "conv_abitrate",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Audio Bitrate",
					Value: strconv.Itoa(clampIntDefault(s.Opts.AudioBitrateK, 192)),
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "128 kbps (Compact)", Value: "128"},
						{Label: "192 kbps (Balanced)", Value: "192"},
						{Label: "256 kbps (High)", Value: "256"},
						{Label: "320 kbps (Studio)", Value: "320"},
					},
				}),
			})
		}

	case "quality":
		audioOnly := engine.IsAudioOnlyContainer(s.Opts.Container)
		isCopy := s.Opts.VideoCodec == "copy"
		if audioOnly || isCopy {
			msg := "Audio-only container selected — adjust audio bitrate in the Format tab."
			if isCopy && !audioOnly {
				msg = "Stream Copy mode copies video frames losslessly without re-encoding."
			}
			nodes = append(nodes, pluginapi.UINode{
				ID:   "qual_copy_note",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    msg,
					Variant: "muted",
				}),
			})
		} else {
			nodes = append(nodes, pluginapi.UINode{
				ID:   "conv_quality_mode",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Rate Control",
					Value: s.Opts.QualityMode,
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "Constant Quality (CRF)", Value: "crf"},
						{Label: "Target Max Size (MB)", Value: "target_mb"},
						{Label: "Target Bitrate (kbps)", Value: "bitrate"},
					},
				}),
			})
			switch s.Opts.QualityMode {
			case "target_mb":
				nodes = append(nodes, pluginapi.UINode{
					ID:   "conv_target_mb",
					Kind: pluginapi.UINodeSelect,
					Props: mustProps(pluginapi.UISelectProps{
						Label: "Target Max File Size",
						Value: fmt.Sprintf("%.0f", s.Opts.TargetSizeMB),
						Style: "dropdown",
						Options: []pluginapi.SurfaceOption{
							{Label: "10 MB (Web / Email)", Value: "10"},
							{Label: "24 MB (Discord Free)", Value: "24"},
							{Label: "50 MB (Discord Nitro)", Value: "50"},
							{Label: "100 MB", Value: "100"},
						},
					}),
				})
			case "bitrate":
				nodes = append(nodes, pluginapi.UINode{
					ID:   "conv_vbitrate",
					Kind: pluginapi.UINodeSelect,
					Props: mustProps(pluginapi.UISelectProps{
						Label: "Video Bitrate",
						Value: strconv.Itoa(s.Opts.VideoBitrateK),
						Style: "dropdown",
						Options: []pluginapi.SurfaceOption{
							{Label: "1500 kbps", Value: "1500"},
							{Label: "2500 kbps", Value: "2500"},
							{Label: "5000 kbps", Value: "5000"},
							{Label: "10000 kbps", Value: "10000"},
						},
					}),
				})
			default:
				crf := float64(s.Opts.CRF)
				if crf < 14 || crf > 36 {
					crf = 23
				}
				nodes = append(nodes,
					pluginapi.UINode{
						ID:   "conv_crf",
						Kind: pluginapi.UINodeSlider,
						Props: mustProps(pluginapi.UISliderProps{
							Label:       "CRF Quality (lower = sharper)",
							Min:         14,
							Max:         36,
							Step:        1,
							Value:       crf,
							ValueSuffix: " CRF",
						}),
					},
					pluginapi.UINode{
						ID:   "conv_crf_hint",
						Kind: pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{
							Text:     crfQualityHint(int(crf)),
							Variant:  "muted",
							FontSize: 12,
						}),
					},
				)
			}

			nodes = append(nodes,
				pluginapi.UINode{
					ID:   "conv_scale",
					Kind: pluginapi.UINodeSelect,
					Props: mustProps(pluginapi.UISelectProps{
						Label: "Resolution Scale",
						Value: strconv.Itoa(s.Opts.ScaleHeight),
						Style: "dropdown",
						Options: []pluginapi.SurfaceOption{
							{Label: "Original Resolution", Value: "0"},
							{Label: "4K (2160p)", Value: "2160"},
							{Label: "1080p (Full HD)", Value: "1080"},
							{Label: "720p (HD)", Value: "720"},
							{Label: "480p (SD)", Value: "480"},
						},
					}),
				},
				pluginapi.UINode{
					ID:   "conv_preset",
					Kind: pluginapi.UINodeSelect,
					Props: mustProps(pluginapi.UISelectProps{
						Label: "Encoder Speed",
						Value: s.Opts.EncoderPreset,
						Style: "dropdown",
						Options: []pluginapi.SurfaceOption{
							{Label: "Ultrafast", Value: "ultrafast"},
							{Label: "Fast", Value: "fast"},
							{Label: "Medium (Balanced)", Value: "medium"},
							{Label: "Slow (Better Compression)", Value: "slow"},
						},
					}),
				},
			)
		}

	case "output":
		nodes = append(nodes, renderOutputSection(s, ms)...)
	}

	return nodes
}

func renderOutputSection(s State, ms ModeSession) []pluginapi.UINode {
	nodes := []pluginapi.UINode{
		{
			ID:   "output_dir_picker",
			Kind: pluginapi.UINodeDirPicker,
			Props: mustProps(pluginapi.UIDirPickerProps{
				Label: "Output Folder",
				Value: s.OutputDir,
			}),
		},
	}

	if ms.Probe != nil {
		clipDur := ms.Probe.DurationSec
		if modeUsesTrimRange(s.Mode) && ms.EndSec > ms.StartSec {
			clipDur = ms.EndSec - ms.StartSec
		}
		estBytes, compatLabel, compatOK := engine.EstimateOutputBytes(ms.Probe, s.Mode, s.Opts, clipDur)
		estLine := compatLabel
		if estBytes > 0 {
			estLine = fmt.Sprintf("Est. %s · %s", formatBytesHuman(estBytes), compatLabel)
		}
		estVariant := "body"
		if !compatOK {
			estVariant = "danger"
		}
		nodes = append(nodes, pluginapi.UINode{
			ID:   "output_est_card",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface: "ground",
				Border:  true,
				Padding: 10,
				Gap:     4,
			}),
			Children: []pluginapi.UINode{
				{
					ID:   "output_est_hdr",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:       "Export Estimate",
						FontSize:   12,
						FontWeight: 700,
					}),
				},
				{
					ID:   "output_est_val",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:        estLine,
						Variant:     estVariant,
						TabularNums: true,
					}),
				},
			},
		})
	}

	cmdToggleLabel := "Show FFmpeg Command ▾"
	if s.ShowCmdPreview {
		cmdToggleLabel = "Hide FFmpeg Command ▴"
	}
	nodes = append(nodes, pluginapi.UINode{
		ID:   "btn_toggle_cmd",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:     cmdToggleLabel,
			Variant:   "ghost",
			FillWidth: true,
		}),
	})
	if s.ShowCmdPreview && ms.Probe != nil {
		if spec, err := s.buildCurrentJobSpec(); err == nil {
			cmdText := ""
			cmdVariant := "body"
			if plan, perr := engine.BuildCommandPlan(spec, ms.Probe); perr == nil {
				cmdText = engine.FormatCommandPreview(s.FFmpegPath, plan)
			} else {
				cmdText = perr.Error()
				cmdVariant = "danger"
			}
			nodes = append(nodes, pluginapi.UINode{
				ID:   "cmd_preview_box",
				Kind: pluginapi.UINodeColumn,
				Props: mustProps(pluginapi.UIContainerProps{
					Surface: "ground",
					Border:  true,
					Padding: 8,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "cmd_preview_txt",
						Kind: pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{
							Text:     cmdText,
							Variant:  cmdVariant,
							FontSize: 12,
						}),
					},
				},
			})
		}
	}
	return nodes
}

func renderTrimInspector(s State, ms ModeSession) []pluginapi.UINode {
	concatOpts := []pluginapi.SurfaceOption{
		{Label: "Single Clip / Cut List", Value: "single"},
	}
	if len(ms.InputFiles) >= 2 {
		concatOpts = append(concatOpts, pluginapi.SurfaceOption{
			Label: fmt.Sprintf("Merge %d Queued Files", len(ms.InputFiles)),
			Value: "concat_files",
		})
	}

	nodes := []pluginapi.UINode{
		{
			ID:    "sec_trim_lbl",
			Kind:  pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{Text: "Trim & Merge Options", Variant: "heading"}),
		},
		{
			ID:   "trim_lossless",
			Kind: pluginapi.UINodeToggle,
			Props: mustProps(pluginapi.UIToggleProps{
				Label:   "Lossless Keyframe Cut (-c copy)",
				Checked: s.Opts.LosslessCut,
			}),
		},
		{
			ID:   "trim_concat_mode",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label:   "Export Behavior",
				Value:   nonEmptyStr(s.Opts.ConcatMode, "single"),
				Style:   "dropdown",
				Options: concatOpts,
			}),
		},
		{
			ID:   "trim_info_txt",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:     "Click or drag on the filmstrip below, or press I / O during playback to mark IN and OUT.",
				Variant:  "muted",
				FontSize: 12,
			}),
		},
	}
	return append(nodes, renderOutputSection(s, ms)...)
}

func renderStreamsInspector(s State, ms ModeSession) []pluginapi.UINode {
	subTab := s.StreamsSubTab
	if subTab != "subtitles" && subTab != "metadata" {
		subTab = "audio"
	}

	nodes := []pluginapi.UINode{
		{
			ID:   "streams_subtabs",
			Kind: pluginapi.UINodeTabs,
			Props: mustProps(pluginapi.UITabsProps{
				Active:  subTab,
				Compact: true,
				Tabs: []pluginapi.SurfaceOption{
					{Label: "Audio", Value: "audio"},
					{Label: "Subtitles", Value: "subtitles"},
					{Label: "Metadata", Value: "metadata"},
				},
			}),
		},
	}

	switch subTab {
	case "audio":
		audioTrackOpts := []pluginapi.SurfaceOption{
			{Label: "Keep All Audio Tracks", Value: "-1"},
		}
		if ms.Probe != nil {
			for i, a := range ms.Probe.AudioStreams {
				lbl := fmt.Sprintf("Track %d (%s", i+1, strings.ToUpper(a.Codec))
				if a.Language != "" {
					lbl += " · " + a.Language
				}
				lbl += ")"
				audioTrackOpts = append(audioTrackOpts, pluginapi.SurfaceOption{
					Label: lbl,
					Value: strconv.Itoa(i),
				})
			}
		}
		nodes = append(nodes, pluginapi.UINode{
			ID:   "st_mute_audio",
			Kind: pluginapi.UINodeToggle,
			Props: mustProps(pluginapi.UIToggleProps{
				Label:   "Mute / Remove Audio (-an)",
				Checked: s.Opts.MuteAudio,
			}),
		})
		if !s.Opts.MuteAudio {
			nodes = append(nodes,
				pluginapi.UINode{
					ID:   "st_audio_track",
					Kind: pluginapi.UINodeSelect,
					Props: mustProps(pluginapi.UISelectProps{
						Label:   "Audio Track",
						Value:   strconv.Itoa(s.Opts.AudioTrackIdx),
						Style:   "dropdown",
						Options: audioTrackOpts,
					}),
				},
				pluginapi.UINode{
					ID:   "st_ext_audio",
					Kind: pluginapi.UINodeFilePicker,
					Props: mustProps(pluginapi.UIFilePickerProps{
						Label:      "Replace Audio",
						Value:      s.Opts.ExternalAudioPath,
						Mode:       "open",
						Extensions: []string{"mp3", "m4a", "wav", "flac", "aac", "ogg"},
					}),
				},
				pluginapi.UINode{
					ID:   "st_loudnorm",
					Kind: pluginapi.UINodeToggle,
					Props: mustProps(pluginapi.UIToggleProps{
						Label:   "Normalize Loudness (EBU R128)",
						Checked: s.Opts.Loudnorm,
					}),
				},
			)
		}

	case "subtitles":
		nodes = append(nodes, pluginapi.UINode{
			ID:   "st_sub_mode",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Subtitle Mode",
				Value: nonEmptyStr(s.Opts.SubMode, "keep"),
				Style: "dropdown",
				Options: []pluginapi.SurfaceOption{
					{Label: "Keep Existing Subtitles", Value: "keep"},
					{Label: "Strip All Subtitles (-sn)", Value: "strip"},
					{Label: "Soft-Mux External Subtitle", Value: "soft_mux"},
					{Label: "Burn-In External Subtitle", Value: "burn"},
				},
			}),
		})
		if s.Opts.SubMode == "soft_mux" || s.Opts.SubMode == "burn" {
			nodes = append(nodes, pluginapi.UINode{
				ID:   "st_ext_sub",
				Kind: pluginapi.UINodeFilePicker,
				Props: mustProps(pluginapi.UIFilePickerProps{
					Label:      "Subtitle File",
					Value:      s.Opts.ExternalSubPath,
					Mode:       "open",
					Extensions: []string{"srt", "vtt", "ass"},
				}),
			})
		}

	case "metadata":
		nodes = append(nodes,
			pluginapi.UINode{
				ID:   "st_strip_meta",
				Kind: pluginapi.UINodeToggle,
				Props: mustProps(pluginapi.UIToggleProps{
					Label:   "Strip Container Metadata",
					Checked: s.Opts.StripMetadata,
				}),
			},
			pluginapi.UINode{
				ID:   "st_meta_title",
				Kind: pluginapi.UINodeTextInput,
				Props: mustProps(pluginapi.UITextInputProps{
					Value:       s.Opts.MetaTitle,
					Placeholder: "Title metadata (optional)",
				}),
			},
			pluginapi.UINode{
				ID:   "st_meta_artist",
				Kind: pluginapi.UINodeTextInput,
				Props: mustProps(pluginapi.UITextInputProps{
					Value:       s.Opts.MetaArtist,
					Placeholder: "Artist metadata (optional)",
				}),
			},
		)
	}

	return append(nodes, renderOutputSection(s, ms)...)
}

func renderFramesInspector(s State, ms ModeSession) []pluginapi.UINode {
	op := nonEmptyStr(s.Opts.FramesOp, "gif")
	nodes := []pluginapi.UINode{
		{
			ID:    "sec_frames_lbl",
			Kind:  pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{Text: "GIF, Frames & Contact Sheet", Variant: "heading"}),
		},
		{
			ID:   "fr_op",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Output Mode",
				Value: op,
				Style: "dropdown",
				Options: []pluginapi.SurfaceOption{
					{Label: "Animated GIF (2-Pass Palette)", Value: "gif"},
					{Label: "Animated WebP", Value: "webp"},
					{Label: "Extract Image Sequence", Value: "extract_frames"},
					{Label: "Thumbnail Contact Sheet", Value: "contact_sheet"},
				},
			}),
		},
	}

	switch op {
	case "extract_frames":
		nodes = append(nodes,
			pluginapi.UINode{
				ID:   "fr_interval",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Capture Interval",
					Value: fmt.Sprintf("%.0f", clampFloatDefault(s.Opts.FrameIntervalSec, 2)),
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "Every 1 second", Value: "1"},
						{Label: "Every 2 seconds", Value: "2"},
						{Label: "Every 5 seconds", Value: "5"},
						{Label: "Every 10 seconds", Value: "10"},
					},
				}),
			},
			pluginapi.UINode{
				ID:   "fr_format",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Image Format",
					Value: nonEmptyStr(s.Opts.FrameFormat, "png"),
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "PNG (Lossless)", Value: "png"},
						{Label: "JPG (Compact)", Value: "jpg"},
					},
				}),
			},
		)
	case "contact_sheet":
		nodes = append(nodes, pluginapi.UINode{
			ID:   "fr_sheet_grid",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Grid Size",
				Value: fmt.Sprintf("%dx%d", clampIntDefault(s.Opts.SheetCols, 4), clampIntDefault(s.Opts.SheetRows, 4)),
				Style: "dropdown",
				Options: []pluginapi.SurfaceOption{
					{Label: "3 × 3 (9 frames)", Value: "3x3"},
					{Label: "4 × 4 (16 frames)", Value: "4x4"},
					{Label: "5 × 4 (20 frames)", Value: "5x4"},
					{Label: "6 × 6 (36 frames)", Value: "6x6"},
				},
			}),
		})
	default:
		nodes = append(nodes,
			pluginapi.UINode{
				ID:   "fr_gif_fps",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Frame Rate (FPS)",
					Value: strconv.Itoa(clampIntDefault(s.Opts.GIFFPS, 15)),
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "10 fps (Smallest)", Value: "10"},
						{Label: "15 fps (Balanced)", Value: "15"},
						{Label: "24 fps (Smooth)", Value: "24"},
					},
				}),
			},
			pluginapi.UINode{
				ID:   "fr_gif_width",
				Kind: pluginapi.UINodeSelect,
				Props: mustProps(pluginapi.UISelectProps{
					Label: "Width",
					Value: strconv.Itoa(clampIntDefault(s.Opts.GIFWidth, 480)),
					Style: "dropdown",
					Options: []pluginapi.SurfaceOption{
						{Label: "320 px", Value: "320"},
						{Label: "480 px (Standard)", Value: "480"},
						{Label: "640 px (HD)", Value: "640"},
						{Label: "720 px", Value: "720"},
					},
				}),
			},
		)
	}
	return append(nodes, renderOutputSection(s, ms)...)
}

func renderQueuePanel(s State) pluginapi.UINode {
	hasRetryable := false
	hasClearable := false
	for _, it := range s.QueueItems {
		switch it.Status {
		case queue.StatusFailed:
			hasRetryable = true
		case queue.StatusCanceled:
			hasRetryable = true
			hasClearable = true
		case queue.StatusDone:
			hasClearable = true
		}
	}
	controls := pluginapi.UINode{
		ID:   "q_controls",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Wrap: true,
			Gap:  6,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "btn_start_queue",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Start",
					Variant:  "primary",
					Disabled: s.QueueRunning || len(s.QueueItems) == 0,
				}),
			},
			{
				ID:   "btn_cancel_queue",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Cancel",
					Variant:  "danger",
					Disabled: !s.QueueRunning,
				}),
			},
			{
				ID:   "btn_retry_failed",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Retry Failed",
					Variant:  "secondary",
					Disabled: !hasRetryable,
				}),
			},
			{
				ID:   "btn_clear_done",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Clear Done",
					Variant:  "ghost",
					Disabled: !hasClearable,
				}),
			},
		},
	}

	if len(s.QueueItems) == 0 {
		return pluginapi.UINode{
			ID:   "queue_panel",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Gap: 10,
			}),
			Children: []pluginapi.UINode{
				controls,
				{
					ID:   "queue_empty",
					Kind: pluginapi.UINodeEmpty,
					Props: mustProps(pluginapi.UIEmptyProps{
						Title:    "Queue is empty",
						Subtitle: "Click + Queue or Export to process files.",
					}),
				},
			},
		}
	}

	rows := make([]pluginapi.UINode, 0, len(s.QueueItems))
	for _, it := range s.QueueItems {
		rows = append(rows, renderQueueItem(it))
	}

	return pluginapi.UINode{
		ID:       "queue_panel",
		Kind:     pluginapi.UINodeColumn,
		Props:    mustProps(pluginapi.UIContainerProps{Gap: 10}),
		Children: append([]pluginapi.UINode{controls}, rows...),
	}
}

func renderQueueItem(it queue.Item) pluginapi.UINode {
	topRow := pluginapi.UINode{
		ID:   "qi_top_" + it.ID,
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Align:   "center",
			Justify: "between",
			Gap:     6,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "qi_title_" + it.ID,
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:       it.Title,
					Variant:    "body",
					SingleLine: true,
					Grow:       true,
				}),
			},
			{
				ID:   "qi_status_" + it.ID,
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    strings.ToUpper(string(it.Status)),
					Variant: statusVariant(it.Status),
				}),
			},
		},
	}

	kids := []pluginapi.UINode{topRow}
	if it.Label != "" {
		kids = append(kids, pluginapi.UINode{
			ID:   "qi_lbl_" + it.ID,
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:       it.Label,
				Variant:    "muted",
				SingleLine: true,
			}),
		})
	}
	if it.Status == queue.StatusRunning || it.Progress > 0 {
		kids = append(kids, pluginapi.UINode{
			ID:   "qi_prog_" + it.ID,
			Kind: pluginapi.UINodeProgress,
			Props: mustProps(pluginapi.UIProgressProps{
				Done:  it.Progress,
				Total: 100,
				Label: it.Message,
			}),
		})
	}
	if it.Error != "" {
		kids = append(kids, pluginapi.UINode{
			ID:   "qi_err_" + it.ID,
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:    it.Error,
				Variant: "danger",
			}),
		})
	}

	var actBtns []pluginapi.UINode
	if len(it.Outputs) > 0 && it.Status == queue.StatusDone {
		actBtns = append(actBtns, pluginapi.UINode{
			ID:   "q_reveal_" + it.ID,
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:       "Reveal",
				Variant:     "secondary",
				ShellAction: "reveal",
				ShellPath:   it.Outputs[0],
			}),
		})
	}
	if it.Status != queue.StatusRunning {
		actBtns = append(actBtns, pluginapi.UINode{
			ID:   "q_remove_" + it.ID,
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Remove",
				Variant: "ghost",
			}),
		})
	}
	if len(actBtns) > 0 {
		kids = append(kids, pluginapi.UINode{
			ID:       "qi_acts_" + it.ID,
			Kind:     pluginapi.UINodeRow,
			Props:    mustProps(pluginapi.UIContainerProps{Gap: 6, Wrap: true}),
			Children: actBtns,
		})
	}

	return pluginapi.UINode{
		ID:   "qi_" + it.ID,
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface: "ground",
			Border:  true,
			Padding: 8,
			Gap:     4,
		}),
		Children: kids,
	}
}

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
		clipDur := maxFloat(0, ms.EndSec-ms.StartSec)
		clipBadgeText := "CLIP " + FormatTimestamp(clipDur)
		if ms.Probe != nil {
			estBytes, _, ok := engine.EstimateOutputBytes(ms.Probe, s.Mode, s.Opts, clipDur)
			if ok && estBytes > 0 {
				clipBadgeText = fmt.Sprintf("CLIP %s · Est. %s", FormatTimestamp(clipDur), formatBytesHuman(estBytes))
			}
		}
		kids = append(kids, pluginapi.UINode{
			ID:   "tl_clip_badge",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:        clipBadgeText,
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
				Variant:  "secondary",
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
					Variant:  "secondary",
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
					Label:    "HD",
					Icon:     "camera",
					Variant:  "secondary",
					Height:   28,
					PaddingX: 8,
					PaddingY: 3,
					Disabled: !s.HasFFmpeg || disabled,
					Tooltip:  "Save HD PNG snapshot at playhead (S)",
				}),
			},
			pluginapi.UINode{
				ID:   "btn_fullscreen",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Icon:     "maximize",
					IconOnly: true,
					Variant:  "secondary",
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
				Icon:     "chevron-down",
				IconOnly: true,
				Variant:  "secondary",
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
					Variant:  "secondary",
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
							Label: "-5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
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
							Label: "+5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: disabled,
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
						ID:   "btn_jump_in",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Icon: "skip-back", IconOnly: true, Variant: "secondary", Width: 28, Height: 28, Disabled: transportDisabled,
							Tooltip: "Jump to IN (Home)",
						}),
					},
					{
						ID:   "btn_skip_back",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "-5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: transportDisabled,
							Tooltip: "Back 5 seconds (J)",
						}),
					},
					{
						ID:   "btn_step_back",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Icon: "step-back", IconOnly: true, Variant: "secondary", Width: 28, Height: 28, Disabled: transportDisabled,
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
							Icon: "step-forward", IconOnly: true, Variant: "secondary", Width: 28, Height: 28, Disabled: transportDisabled,
							Tooltip: "Next Frame (.)",
						}),
					},
					{
						ID:   "btn_skip_fwd",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "+5s", Variant: "secondary", Height: 28, PaddingX: 7, PaddingY: 3, Disabled: transportDisabled,
							Tooltip: "Forward 5 seconds (L)",
						}),
					},
					{
						ID:   "btn_jump_out",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Icon: "skip-forward", IconOnly: true, Variant: "secondary", Width: 28, Height: 28, Disabled: transportDisabled,
							Tooltip: "Jump to OUT (End)",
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
				Height:   26,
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
					Variant:  "secondary",
					Height:   26,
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
			Height:   26,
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
						ID:    "tl_in_lbl",
						Kind:  pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{Text: "IN", Variant: "muted", FontWeight: 700}),
					},
					{
						ID:   "btn_mark_in",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "[ IN", Variant: "secondary", Height: 26, PaddingX: 7, PaddingY: 3, Disabled: disabled,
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
					{
						ID:   "btn_start_minus",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "-1s", Variant: "ghost", Height: 26, PaddingX: 6, PaddingY: 3, Disabled: disabled,
						}),
					},
					{
						ID:   "btn_start_plus",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "+1s", Variant: "ghost", Height: 26, PaddingX: 6, PaddingY: 3, Disabled: disabled,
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
						ID:   "btn_end_minus",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "-1s", Variant: "ghost", Height: 26, PaddingX: 6, PaddingY: 3, Disabled: disabled,
						}),
					},
					{
						ID:   "btn_end_plus",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label: "+1s", Variant: "ghost", Height: 26, PaddingX: 6, PaddingY: 3, Disabled: disabled,
						}),
					},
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
							Label: "OUT ]", Variant: "secondary", Height: 26, PaddingX: 7, PaddingY: 3, Disabled: disabled,
							Tooltip: "Set OUT point at playhead (O)",
						}),
					},
					{
						ID:    "tl_out_lbl",
						Kind:  pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{Text: "OUT", Variant: "muted", FontWeight: 700}),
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
						Variant: "secondary",
					}),
				},
				pluginapi.UINode{
					ID:   "clip_remove_" + cl.ID,
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:   "×",
						Variant: "ghost",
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

func crfQualityHint(crf int) string {
	switch {
	case crf <= 18:
		return "Visually lossless — largest output file"
	case crf <= 23:
		return "Balanced quality — recommended for most videos"
	case crf <= 28:
		return "Compact file size — good for web sharing"
	default:
		return "Aggressive compression — smallest file size"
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
