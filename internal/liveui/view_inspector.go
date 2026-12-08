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
