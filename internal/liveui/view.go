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

	if s.RailCollapsed {
		if s.ErrorMsg != "" {
			rootChildren = append(rootChildren, statusBox("err_banner", "danger", formatErrorBannerMsg(s.ErrorMsg)))
		} else if ms.ProbeError != "" {
			rootChildren = append(rootChildren, statusBox("probe_err_banner", "danger", formatErrorBannerMsg(ms.ProbeError)))
		} else if s.StatusMsg != "" {
			rootChildren = append(rootChildren, statusBox("status_banner", "accent", s.StatusMsg))
		}
	}

	splitW := s.RailWidth
	if splitW <= 0 {
		splitW = 320
	}
	if s.RailCollapsed {
		splitW = 48
	} else if s.ViewportW >= 680 {
		maxAllowed := float32(s.ViewportW) * 0.40
		if maxAllowed >= 260 && splitW > maxAllowed {
			splitW = maxAllowed
		}
	}

	rootChildren = append(rootChildren, pluginapi.UINode{
		ID:   "main_split",
		Kind: pluginapi.UINodeSplit,
		Props: mustProps(pluginapi.UISplitProps{
			Axis:               "h",
			Size:               splitW,
			Min:                260,
			Max:                420,
			DefaultSize:        320,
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
	} else if s.DetectModalOpen && len(s.DetectCandidates) > 1 {
		rootChildren = append(rootChildren, renderDetectBinaryDialog(s))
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
				FileDrop: &pluginapi.UIFileDropProps{
					Extensions: mediaExtensions,
					Multiple:   true,
					Hint:       "Drop video or audio files to load",
				},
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
			Gap:   10,
			Align: "center",
			Grow:  true,
		}),
		Children: []pluginapi.UINode{modeTabs},
	}

	var centerKids []pluginapi.UINode
	if len(ms.InputFiles) > 1 {
		centerKids = append(centerKids, pluginapi.UINode{
			ID:   "topbar_stepper",
			Kind: pluginapi.UINodeRow,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:     "ground",
				BorderSize:  1,
				BorderToken: "quiet",
				PaddingH:    4,
				PaddingV:    2,
				Gap:         4,
				Align:       "center",
				NoFillWidth: true,
			}),
			Children: []pluginapi.UINode{
				{
					ID:   "btn_prev_media",
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:    "Previous media",
						Icon:     "chevron-left",
						IconOnly: true,
						Variant:  "ghost",
						Width:    28,
						Height:   28,
						Disabled: ms.ActiveFileIdx <= 0,
						Tooltip:  "Previous file",
					}),
				},
				{
					ID:   "lbl_media_pos",
					Kind: pluginapi.UINodeText,
					Props: mustProps(pluginapi.UITextProps{
						Text:        fmt.Sprintf("%d / %d", ms.ActiveFileIdx+1, len(ms.InputFiles)),
						FontSize:    12,
						FontWeight:  600,
						SingleLine:  true,
						TabularNums: true,
						PaddingH:    4,
					}),
				},
				{
					ID:   "btn_next_media",
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:    "Next media",
						Icon:     "chevron-right",
						IconOnly: true,
						Variant:  "ghost",
						Width:    28,
						Height:   28,
						Disabled: ms.ActiveFileIdx >= len(ms.InputFiles)-1,
						Tooltip:  "Next file",
					}),
				},
			},
		})
	}
	if ms.Probe != nil {
		metaLine := formatProbeMetaLine(ms.Probe)
		centerKids = append(centerKids, pluginapi.UINode{
			ID:   "summary_title",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:       filepath.Base(ms.Probe.Path),
				FontSize:   13,
				FontWeight: 600,
				SingleLine: true,
				Tooltip:    ms.Probe.Path + " · " + metaLine,
			}),
		})
	}
	centerGroup := pluginapi.UINode{
		ID:   "topbar_center",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         8,
			Align:       "center",
			NoFillWidth: true,
		}),
		Children: centerKids,
	}

	canExport := s.HasFFmpeg && ms.Probe != nil && (s.Mode != engine.ModeFrames || ms.Probe.HasVideo())
	toggleIcon := "collapse-right"
	toggleTip := "Collapse Inspector"
	if s.RailCollapsed {
		toggleIcon = "collapse-left"
		toggleTip = "Expand Inspector"
	}

	rightKids := []pluginapi.UINode{
		{
			ID:   "btn_pick_media",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Add Media",
				Icon:    "plus",
				Variant: "secondary",
				Height:  32,
				PickFile: &pluginapi.UIFilePickerProps{
					Label:      "Select Media Files",
					Mode:       "open",
					Multiple:   true,
					Extensions: mediaExtensions,
				},
			}),
		},
	}
	if s.RailCollapsed {
		if s.QueueRunning {
			rightKids = append(rightKids, pluginapi.UINode{
				ID:   "btn_cancel_queue",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:   "Cancel",
					Variant: "danger",
					Icon:    "close",
					Height:  32,
				}),
			})
		} else {
			rightKids = append(rightKids, pluginapi.UINode{
				ID:   "btn_export",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    "Export",
					Variant:  "primary",
					Height:   32,
					Disabled: !canExport,
				}),
			})
		}
	}
	rightKids = append(rightKids, pluginapi.UINode{
		ID:   "btn_rail_toggle",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:    toggleTip,
			Icon:     toggleIcon,
			IconOnly: true,
			Variant:  "secondary",
			Width:    32,
			Height:   32,
			Tooltip:  toggleTip,
		}),
	})

	rightControls := pluginapi.UINode{
		ID:   "topbar_right",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:         8,
			Align:       "center",
			NoFillWidth: true,
			Wrap:        true,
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
			PaddingH:    14,
			PaddingV:    8,
			Gap:         8,
			Align:       "center",
			Justify:     "between",
			Wrap:        true,
		}),
		Children: []pluginapi.UINode{leftGroup, centerGroup, rightControls},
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
		detectLabel := trLang(s.Lang, "Auto-Detect", "Deteksi Otomatis")
		if s.DetectingFFmpeg {
			detectLabel = trLang(s.Lang, "Detecting…", "Mendeteksi…")
		}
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
				ID:   id + "_acts",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         8,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "btn_detect_ffmpeg",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label:    detectLabel,
							Variant:  "secondary",
							Disabled: s.DetectingFFmpeg,
						}),
					},
					{
						ID:   id + "_btn",
						Kind: pluginapi.UINodeButton,
						Props: mustProps(pluginapi.UIButtonProps{
							Label:    btnLabel,
							Variant:  "primary",
							Disabled: s.DetectingFFmpeg,
						}),
					},
				},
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

func formatErrorBannerMsg(msg string) string {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(msg)), "error") {
		return "Error: " + msg
	}
	return msg
}

func statusBox(id, tone, msg string) pluginapi.UINode {
	return pluginapi.UINode{
		ID:   id,
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "paper",
			Padding:     10,
			BorderSides: [4]int{0, 0, 2, 4},
			BorderToken: tone,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   id + "_txt",
				Kind: pluginapi.UINodeText,
				Props: mustProps(pluginapi.UITextProps{
					Text:    msg,
					Variant: "body",
				}),
			},
		},
	}
}

func dividerNode(id string) pluginapi.UINode {
	return pluginapi.UINode{
		ID:   id,
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Height:  2,
			Surface: "ground",
		}),
	}
}

func modeEmptyCopy(mode string) (string, string) {
	switch normalizeMode(mode) {
	case engine.ModeTrim:
		return "Trim & Merge", "Drop or choose media to trim on the filmstrip or merge clips."
	case engine.ModeStreams:
		return "Audio & Subs", "Drop or choose media to swap audio, subtitles, or metadata."
	case engine.ModeFrames:
		return "GIF & Frames", "Drop or choose a video to create GIFs, WebP, or frame sheets."
	default:
		return "Convert & Compress", "Drop or choose a video or audio file to convert."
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
	if activeTab != "queue" && activeTab != "history" {
		activeTab = "inspector"
	}

	tabsNode := pluginapi.UINode{
		ID:   "main_tabs",
		Kind: pluginapi.UINodeTabs,
		Props: mustProps(pluginapi.UITabsProps{
			Active:  activeTab,
			Compact: true,
			Tabs: []pluginapi.SurfaceOption{
				{Label: "Settings", Value: "inspector"},
				{Label: fmt.Sprintf("Queue (%d)", len(s.QueueItems)), Value: "queue"},
				{Label: fmt.Sprintf("%s (%d)", trLang(s.Lang, "History", "Riwayat"), len(s.History)), Value: "history"},
			},
		}),
	}

	var scrollChildren []pluginapi.UINode
	if s.ErrorMsg != "" {
		scrollChildren = append(scrollChildren, statusBox("err_banner", "danger", formatErrorBannerMsg(s.ErrorMsg)))
	} else if ms.ProbeError != "" {
		scrollChildren = append(scrollChildren, statusBox("probe_err_banner", "danger", formatErrorBannerMsg(ms.ProbeError)))
	} else if s.StatusMsg != "" {
		scrollChildren = append(scrollChildren, statusBox("status_banner", "accent", s.StatusMsg))
	}

	switch activeTab {
	case "queue":
		scrollChildren = append(scrollChildren, renderQueuePanel(s))
	case "history":
		scrollChildren = append(scrollChildren, renderHistoryPanel(s))
	default:
		scrollChildren = append(scrollChildren, renderFilesDrawer(ms, s.FilesExpanded))
		scrollChildren = append(scrollChildren, dividerNode("div_files"))
		scrollChildren = append(scrollChildren, renderInspectorPanel(s, ms))
		scrollChildren = append(scrollChildren, dividerNode("div_engine"))
		scrollChildren = append(scrollChildren, renderEngineBar(s))
	}

	stacked := s.ViewportW > 0 && s.ViewportW < 680
	scrollKind := pluginapi.UINodeScroll
	borderSides := [4]int{0, 0, 0, 2}
	if stacked {
		scrollKind = pluginapi.UINodeColumn
		borderSides = [4]int{2, 0, 0, 0}
	}

	return pluginapi.UINode{
		ID:   "rail_container",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			FillHeight:  !stacked,
			Gap:         0,
			Surface:     "paper",
			BorderSides: borderSides,
			BorderToken: "ink",
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "rail_tabs_hdr",
				Kind: pluginapi.UINodeRow,
				Props: mustProps(pluginapi.UIContainerProps{
					PaddingH:    10,
					PaddingV:    8,
					Surface:     "paper",
					BorderSides: [4]int{0, 0, 1, 0},
					BorderToken: "quiet",
				}),
				Children: []pluginapi.UINode{tabsNode},
			},
			{
				ID:   "rail_scroll",
				Kind: scrollKind,
				Props: mustProps(pluginapi.UIContainerProps{
					Surface: "paper",
					Padding: 14,
					Gap:     10,
					Grow:    !stacked,
				}),
				Children: scrollChildren,
			},
			renderSidebarFooter(s, ms),
		},
	}
}

func renderFilesDrawer(ms ModeSession, expanded bool) pluginapi.UINode {
	toggleIcon := "chevron-down"
	if expanded {
		toggleIcon = "chevron-up"
	}
	summaryLabel := "No files loaded"
	if len(ms.InputFiles) == 1 {
		summaryLabel = fmt.Sprintf("Files (1) · %s", filepath.Base(ms.InputFiles[0]))
	} else if len(ms.InputFiles) > 1 {
		summaryLabel = fmt.Sprintf("Files (%d)", len(ms.InputFiles))
	}

	hdrChildren := []pluginapi.UINode{
		{
			ID:   "btn_files_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    summaryLabel,
				Icon:     toggleIcon,
				Variant:  "ghost",
				Grow:     true,
				Selected: expanded,
			}),
		},
	}
	if expanded && len(ms.InputFiles) > 0 {
		hdrChildren = append(hdrChildren, pluginapi.UINode{
			ID:   "btn_clear_files",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Clear",
				Variant: "ghost",
				Height:  28,
			}),
		})
	}

	wrapFilesDrawer := func(children []pluginapi.UINode) pluginapi.UINode {
		return pluginapi.UINode{
			ID:   "files_drawer",
			Kind: pluginapi.UINodeColumn,
			Props: mustProps(pluginapi.UIContainerProps{
				Gap: 8,
				FileDrop: &pluginapi.UIFileDropProps{
					Extensions: mediaExtensions,
					Multiple:   true,
					Hint:       "Drop media files to add to list",
				},
			}),
			Children: children,
		}
	}

	nodes := []pluginapi.UINode{
		{
			ID:   "files_hdr_row",
			Kind: pluginapi.UINodeRow,
			Props: mustProps(pluginapi.UIContainerProps{
				Justify: "between",
				Align:   "center",
				Gap:     6,
			}),
			Children: hdrChildren,
		},
	}
	if !expanded {
		return wrapFilesDrawer(nodes)
	}

	nodes = append(nodes, pluginapi.UINode{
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
	})

	if len(ms.InputFiles) == 0 {
		nodes = append(nodes, pluginapi.UINode{
			ID:   "files_empty",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:     "Add one or more media files for this mode.",
				Variant:  "muted",
				FontSize: 12,
			}),
		})
		return wrapFilesDrawer(nodes)
	}

	for i, path := range ms.InputFiles {
		selected := i == ms.ActiveFileIdx
		rowSurface := "paper"
		borderTok := "quiet"
		borderSides := [4]int{0, 0, 1, 0}
		if selected {
			rowSurface = "field_support"
			borderTok = "accent"
			borderSides = [4]int{0, 0, 1, 4}
		}
		nodes = append(nodes, pluginapi.UINode{
			ID:   fmt.Sprintf("file_row_%d", i),
			Kind: pluginapi.UINodeRow,
			Props: mustProps(pluginapi.UIContainerProps{
				Surface:     rowSurface,
				BorderSides: borderSides,
				BorderToken: borderTok,
				PaddingV:    4,
				PaddingH:    6,
				Gap:         6,
				Align:       "center",
			}),
			Children: []pluginapi.UINode{
				{
					ID:   fmt.Sprintf("file_select_%d", i),
					Kind: pluginapi.UINodeButton,
					Props: mustProps(pluginapi.UIButtonProps{
						Label:    filepath.Base(path),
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
						Label:    "Remove",
						Icon:     "close",
						IconOnly: true,
						Variant:  "ghost",
						Width:    28,
						Height:   28,
						Tooltip:  "Remove file",
					}),
				},
			},
		})
	}
	return wrapFilesDrawer(nodes)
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
	presetBtns := make([]pluginapi.UINode, 0, len(ConvertPresets))
	for _, p := range ConvertPresets {
		presetBtns = append(presetBtns, pluginapi.UINode{
			ID:   "preset_" + p.ID,
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    p.Label,
				Variant:  "ghost",
				Height:   28,
				Selected: s.ActivePreset == p.ID,
				Tooltip:  p.Tag + " — " + p.Description,
			}),
		})
	}

	mediaKind := nonEmptyStr(s.ConvertMediaKind, "video")
	if engine.IsAudioOnlyContainer(s.Opts.Container) {
		mediaKind = "audio"
	}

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

	nodes := []pluginapi.UINode{
		{
			ID:       "conv_presets",
			Kind:     pluginapi.UINodeRow,
			Props:    mustProps(pluginapi.UIContainerProps{Gap: 4, Wrap: true}),
			Children: presetBtns,
		},
		{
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
		},
		{
			ID:   "conv_container",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label:   "Format",
				Value:   s.Opts.Container,
				Style:   "dropdown",
				Options: containerOpts,
			}),
		},
	}

	isCopyAll := mediaKind == "video" && s.Opts.VideoCodec == "copy"
	if mediaKind == "video" && !isCopyAll {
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
			nodes = append(nodes, pluginapi.UINode{
				ID:   "conv_crf",
				Kind: pluginapi.UINodeSlider,
				Props: mustProps(pluginapi.UISliderProps{
					Label:       fmt.Sprintf("Quality · %s", crfShortTier(int(crf))),
					Min:         14,
					Max:         36,
					Step:        1,
					Value:       crf,
					ValueSuffix: " CRF",
				}),
			})
		}
		nodes = append(nodes, pluginapi.UINode{
			ID:   "conv_scale",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Resolution",
				Value: strconv.Itoa(s.Opts.ScaleHeight),
				Style: "dropdown",
				Options: []pluginapi.SurfaceOption{
					{Label: "Original", Value: "0"},
					{Label: "4K (2160p)", Value: "2160"},
					{Label: "1080p (Full HD)", Value: "1080"},
					{Label: "720p (HD)", Value: "720"},
					{Label: "480p (SD)", Value: "480"},
				},
			}),
		})
	}

	if mediaKind == "video" {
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
	}

	advIcon := "chevron-down"
	advLabel := "Advanced"
	if s.ConvertShowAdvanced {
		advIcon = "chevron-up"
		advLabel = "Hide Advanced"
	}
	nodes = append(nodes, pluginapi.UINode{
		ID:   "btn_conv_adv_toggle",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:    advLabel,
			Icon:     advIcon,
			Variant:  "ghost",
			Selected: s.ConvertShowAdvanced,
		}),
	})

	if s.ConvertShowAdvanced {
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
			if !isCopyAll {
				nodes = append(nodes,
					pluginapi.UINode{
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
		nodes = append(nodes, renderCmdDisclosure(s, ms)...)
	}

	return nodes
}

func renderCmdDisclosure(s State, ms ModeSession) []pluginapi.UINode {
	cmdIcon := "chevron-down"
	cmdLabel := "FFmpeg Command"
	if s.ShowCmdPreview {
		cmdIcon = "chevron-up"
		cmdLabel = "Hide FFmpeg Command"
	}
	nodes := []pluginapi.UINode{
		{
			ID:   "btn_toggle_cmd",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    cmdLabel,
				Icon:     cmdIcon,
				Variant:  "ghost",
				Selected: s.ShowCmdPreview,
			}),
		},
	}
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
					Surface:     "ground",
					BorderSize:  1,
					BorderToken: "quiet",
					Padding:     8,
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

func renderSidebarFooter(s State, ms ModeSession) pluginapi.UINode {
	canExport := s.HasFFmpeg && ms.Probe != nil && (s.Mode != engine.ModeFrames || ms.Probe.HasVideo())
	kids := make([]pluginapi.UINode, 0, 3)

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
		estVariant := "muted"
		if !compatOK {
			estVariant = "danger"
		}
		kids = append(kids, pluginapi.UINode{
			ID:   "output_est_val",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:        estLine,
				Variant:     estVariant,
				FontSize:    11,
				TabularNums: true,
				SingleLine:  true,
			}),
		})
	}

	kids = append(kids, pluginapi.UINode{
		ID:   "output_dir_picker",
		Kind: pluginapi.UINodeDirPicker,
		Props: mustProps(pluginapi.UIDirPickerProps{
			Label: "Output Folder",
			Value: s.OutputDir,
		}),
	})

	var actionBtns []pluginapi.UINode
	if s.QueueRunning {
		actionBtns = append(actionBtns, pluginapi.UINode{
			ID:   "btn_cancel_queue",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Cancel",
				Variant: "danger",
				Icon:    "close",
				Grow:    true,
			}),
		})
	} else {
		actionBtns = append(actionBtns, pluginapi.UINode{
			ID:   "btn_export",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    "Export",
				Variant:  "primary",
				Grow:     true,
				Disabled: !canExport,
			}),
		})
	}
	actionBtns = append(actionBtns, pluginapi.UINode{
		ID:   "btn_add_queue",
		Kind: pluginapi.UINodeButton,
		Props: mustProps(pluginapi.UIButtonProps{
			Label:    "+ Queue",
			Variant:  "secondary",
			Disabled: !canExport,
		}),
	})
	if safeOut, ok := pluginapi.SafeShellPath(lastCompletedOutput(s.QueueItems)); ok {
		actionBtns = append(actionBtns, pluginapi.UINode{
			ID:   "btn_reveal_last",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:       "Reveal",
				Variant:     "secondary",
				ShellAction: pluginapi.ShellActionReveal,
				ShellPath:   safeOut,
			}),
		})
	}

	kids = append(kids, pluginapi.UINode{
		ID:   "rail_footer_actions",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Gap:   8,
			Align: "center",
			Wrap:  true,
		}),
		Children: actionBtns,
	})

	return pluginapi.UINode{
		ID:   "rail_footer",
		Kind: pluginapi.UINodeColumn,
		Props: mustProps(pluginapi.UIContainerProps{
			Surface:     "ground",
			Padding:     12,
			Gap:         8,
			BorderSides: [4]int{2, 0, 0, 0},
			BorderToken: "ink",
		}),
		Children: kids,
	}
}

func lastCompletedOutput(items []queue.Item) string {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Status == queue.StatusDone && len(items[i].Outputs) > 0 {
			return items[i].Outputs[0]
		}
	}
	return ""
}

func renderTrimInspector(s State, ms ModeSession) []pluginapi.UINode {
	nodes := []pluginapi.UINode{
		{
			ID:   "trim_lossless",
			Kind: pluginapi.UINodeToggle,
			Props: mustProps(pluginapi.UIToggleProps{
				Label:   "Lossless Keyframe Cut (-c copy)",
				Checked: s.Opts.LosslessCut,
			}),
		},
	}
	if len(ms.InputFiles) >= 2 {
		nodes = append(nodes, pluginapi.UINode{
			ID:   "trim_concat_mode",
			Kind: pluginapi.UINodeSelect,
			Props: mustProps(pluginapi.UISelectProps{
				Label: "Export Mode",
				Value: nonEmptyStr(s.Opts.ConcatMode, "single"),
				Style: "dropdown",
				Options: []pluginapi.SurfaceOption{
					{Label: "Single Clip / Cut List", Value: "single"},
					{Label: fmt.Sprintf("Merge %d Queued Files", len(ms.InputFiles)), Value: "concat_files"},
				},
			}),
		})
	}
	return append(nodes, renderCmdDisclosure(s, ms)...)
}

func renderStreamsInspector(s State, ms ModeSession) []pluginapi.UINode {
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

	nodes := []pluginapi.UINode{
		{
			ID:   "st_mute_audio",
			Kind: pluginapi.UINodeToggle,
			Props: mustProps(pluginapi.UIToggleProps{
				Label:   "Mute / Remove Audio (-an)",
				Checked: s.Opts.MuteAudio,
			}),
		},
	}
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

	nodes = append(nodes,
		dividerNode("div_st_sub"),
		pluginapi.UINode{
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
		},
	)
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

	metaIcon := "chevron-down"
	metaLabel := "Metadata"
	if s.StreamsShowMetadata {
		metaIcon = "chevron-up"
		metaLabel = "Hide Metadata"
	}
	nodes = append(nodes,
		dividerNode("div_st_meta"),
		pluginapi.UINode{
			ID:   "btn_meta_toggle",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:    metaLabel,
				Icon:     metaIcon,
				Variant:  "ghost",
				Selected: s.StreamsShowMetadata,
			}),
		},
	)
	if s.StreamsShowMetadata {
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

	return append(nodes, renderCmdDisclosure(s, ms)...)
}

func renderFramesInspector(s State, ms ModeSession) []pluginapi.UINode {
	op := nonEmptyStr(s.Opts.FramesOp, "gif")
	nodes := []pluginapi.UINode{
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
	return append(nodes, renderCmdDisclosure(s, ms)...)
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

	var ctrlBtns []pluginapi.UINode
	if s.QueueRunning {
		ctrlBtns = append(ctrlBtns, pluginapi.UINode{
			ID:   "btn_cancel_queue",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Cancel",
				Variant: "danger",
			}),
		})
	} else if len(s.QueueItems) > 0 {
		ctrlBtns = append(ctrlBtns, pluginapi.UINode{
			ID:   "btn_start_queue",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Start",
				Variant: "primary",
			}),
		})
	}
	if hasRetryable {
		ctrlBtns = append(ctrlBtns, pluginapi.UINode{
			ID:   "btn_retry_failed",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Retry Failed",
				Variant: "secondary",
			}),
		})
	}
	if hasClearable {
		ctrlBtns = append(ctrlBtns, pluginapi.UINode{
			ID:   "btn_clear_done",
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Clear Done",
				Variant: "ghost",
			}),
		})
	}

	var panelChildren []pluginapi.UINode
	if len(ctrlBtns) > 0 {
		panelChildren = append(panelChildren, pluginapi.UINode{
			ID:       "q_controls",
			Kind:     pluginapi.UINodeRow,
			Props:    mustProps(pluginapi.UIContainerProps{Wrap: true, Gap: 6}),
			Children: ctrlBtns,
		})
	}

	if len(s.QueueItems) == 0 {
		panelChildren = append(panelChildren, pluginapi.UINode{
			ID:   "queue_empty",
			Kind: pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{
				Text:     "No jobs queued. Click Export or + Queue below.",
				Variant:  "muted",
				FontSize: 12,
			}),
		})
		return pluginapi.UINode{
			ID:       "queue_panel",
			Kind:     pluginapi.UINodeColumn,
			Props:    mustProps(pluginapi.UIContainerProps{Gap: 10}),
			Children: panelChildren,
		}
	}

	for _, it := range s.QueueItems {
		panelChildren = append(panelChildren, renderQueueItem(it))
	}

	return pluginapi.UINode{
		ID:       "queue_panel",
		Kind:     pluginapi.UINodeColumn,
		Props:    mustProps(pluginapi.UIContainerProps{Gap: 6}),
		Children: panelChildren,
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
				FontSize:   12,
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
		if safeOut, ok := pluginapi.SafeShellPath(it.Outputs[0]); ok {
			actBtns = append(actBtns, pluginapi.UINode{
				ID:   "q_reveal_" + it.ID,
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:       "Reveal",
					Variant:     "secondary",
					Height:      28,
					ShellAction: pluginapi.ShellActionReveal,
					ShellPath:   safeOut,
				}),
			})
		}
	}
	if it.Status != queue.StatusRunning {
		actBtns = append(actBtns, pluginapi.UINode{
			ID:   "q_remove_" + it.ID,
			Kind: pluginapi.UINodeButton,
			Props: mustProps(pluginapi.UIButtonProps{
				Label:   "Remove",
				Variant: "ghost",
				Height:  28,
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
			Surface:     "paper",
			BorderSides: [4]int{0, 0, 1, 0},
			BorderToken: "quiet",
			PaddingV:    8,
			PaddingH:    4,
			Gap:         4,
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

func renderEngineBar(s State) pluginapi.UINode {
	engineTitle := trLang(s.Lang, "FFmpeg Engine", "Mesin FFmpeg")
	statusText := trLang(s.Lang, "Not found", "Tidak ditemukan")
	statusVariant := "danger"
	tooltip := ""
	if s.HasFFmpeg {
		statusVariant = "muted"
		if ver := strings.TrimSpace(s.FFmpegVersion); ver != "" {
			statusText = "FFmpeg " + ver
		} else if base := filepath.Base(strings.TrimSpace(s.FFmpegPath)); base != "" && base != "." {
			statusText = "FFmpeg (" + base + ")"
		} else {
			statusText = "FFmpeg ready"
		}
		tooltip = truncateTooltip(s.FFmpegPath, 256)
	}
	detectLabel := trLang(s.Lang, "Auto-Detect", "Deteksi Otomatis")
	if s.DetectingFFmpeg {
		detectLabel = trLang(s.Lang, "Detecting…", "Mendeteksi…")
	}

	return pluginapi.UINode{
		ID:   "engine_bar",
		Kind: pluginapi.UINodeRow,
		Props: mustProps(pluginapi.UIContainerProps{
			Justify: "between",
			Align:   "center",
			Gap:     8,
		}),
		Children: []pluginapi.UINode{
			{
				ID:   "engine_bar_info",
				Kind: pluginapi.UINodeColumn,
				Props: mustProps(pluginapi.UIContainerProps{
					Gap:         2,
					Grow:        true,
					NoFillWidth: true,
				}),
				Children: []pluginapi.UINode{
					{
						ID:   "engine_bar_title",
						Kind: pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{
							Text:       engineTitle,
							Variant:    "muted",
							FontSize:   12,
							FontWeight: 600,
						}),
					},
					{
						ID:   "engine_bar_status",
						Kind: pluginapi.UINodeText,
						Props: mustProps(pluginapi.UITextProps{
							Text:       statusText,
							Variant:    statusVariant,
							FontSize:   12,
							SingleLine: true,
							Tooltip:    tooltip,
						}),
					},
				},
			},
			{
				ID:   "btn_detect_ffmpeg_settings",
				Kind: pluginapi.UINodeButton,
				Props: mustProps(pluginapi.UIButtonProps{
					Label:    detectLabel,
					Variant:  "secondary",
					Height:   28,
					PaddingX: 10,
					PaddingY: 4,
					Disabled: s.DetectingFFmpeg || s.FFmpegDownloading,
				}),
			},
		},
	}
}

func renderDetectBinaryDialog(s State) pluginapi.UINode {
	opts := make([]pluginapi.BinaryPickerOption, 0, len(s.DetectCandidates))
	for _, c := range s.DetectCandidates {
		srcLabel := c.Source.Label()
		lbl := "FFmpeg — " + srcLabel
		if ver := strings.TrimSpace(c.Version); ver != "" {
			lbl = fmt.Sprintf("FFmpeg %s — %s", ver, srcLabel)
		}
		detail := trLang(
			s.Lang,
			"Companion ffprobe: Not found alongside ffmpeg (falls back to ffmpeg -i)",
			"ffprobe pendamping: Tidak ditemukan di folder yang sama (otomatis memakai ffmpeg -i)",
		)
		if fp := engine.FindCompanionFFprobe(c.Path); fp != "" {
			detail = trLang(
				s.Lang,
				"Companion ffprobe: Found alongside ffmpeg",
				"ffprobe pendamping: Ditemukan di folder yang sama",
			)
		}
		opts = append(opts, pluginapi.BinaryPickerOption{
			Label:   lbl,
			Path:    c.Path,
			Source:  srcLabel,
			Version: c.Version,
			Detail:  detail,
		})
	}
	return pluginapi.BuildBinaryPickerDialog(pluginapi.BinaryPickerDialogProps{
		DialogID:    "detect_binary_dialog",
		SelectID:    "detect_binary_select",
		CancelID:    "btn_detect_cancel",
		ApplyID:     "btn_detect_apply",
		Title:       trLang(s.Lang, "Select FFmpeg Binary", "Pilih Biner FFmpeg"),
		Subtitle:    trLang(s.Lang, "Found multiple FFmpeg installations. Choose which binary FFmpeg Studio should use.", "Ditemukan beberapa instalasi FFmpeg. Pilih biner yang akan digunakan Studio FFmpeg."),
		SelectLabel: trLang(s.Lang, "Detected Installations", "Instalasi Terdeteksi"),
		PathLabel:   trLang(s.Lang, "Executable Path", "Lokasi Executable"),
		CancelLabel: trLang(s.Lang, "Cancel", "Batal"),
		ApplyLabel:  trLang(s.Lang, "Use Selected", "Gunakan Pilihan"),
		Open:        s.DetectModalOpen,
		SelectedIdx: s.DetectSelectedIdx,
		Options:     opts,
	})
}

func truncateTooltip(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if s == "" || maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		cut := 0
		for i := range s {
			if i > maxBytes {
				break
			}
			cut = i
		}
		return s[:cut]
	}
	limit := maxBytes - 3
	cut := 0
	for i := range s {
		if i > limit {
			break
		}
		cut = i
	}
	return s[:cut] + "..."
}

func renderHistoryPanel(s State) pluginapi.UINode {
	items := make([]pluginapi.UIHistoryItem, 0, len(s.History))
	for _, e := range s.History {
		revealPath := strings.TrimSpace(e.OutputFile)
		if revealPath == "" && len(e.Outputs) > 0 {
			revealPath = strings.TrimSpace(e.Outputs[0])
		}
		if revealPath == "" {
			revealPath = strings.TrimSpace(e.OutputDir)
		}
		title := strings.TrimSpace(e.Title)
		if title == "" && revealPath != "" {
			title = filepath.Base(revealPath)
		}
		if title == "" {
			title = strings.TrimSpace(e.Summary)
		}
		if title == "" {
			title = strings.TrimSpace(e.Operation)
		}
		subtitle := strings.TrimSpace(e.Summary)
		if subtitle == title {
			subtitle = strings.TrimSpace(e.Operation)
		}
		ts := ""
		if !e.CompletedAt.IsZero() {
			ts = e.CompletedAt.Local().Format("2006-01-02 15:04")
		}
		items = append(items, pluginapi.UIHistoryItem{
			ID:         e.ID,
			Title:      title,
			Subtitle:   subtitle,
			Timestamp:  ts,
			RevealPath: revealPath,
			CanDelete:  true,
		})
	}
	return pluginapi.BuildHistorySection(pluginapi.UIHistorySectionProps{
		IDPrefix:    "hist",
		Title:       trLang(s.Lang, "Export History", "Riwayat Ekspor"),
		EmptyTitle:  trLang(s.Lang, "No exports yet", "Belum ada ekspor"),
		EmptyBody:   trLang(s.Lang, "Completed media exports and HD snapshots will appear here.", "Ekspor media dan cuplikan HD yang selesai akan tampil di sini."),
		ShowLabel:   trLang(s.Lang, "Show", "Tampilkan"),
		ClearLabel:  trLang(s.Lang, "Clear All", "Hapus Semua"),
		DeleteLabel: "×",
		Items:       items,
	})
}
