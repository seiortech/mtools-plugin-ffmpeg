package liveui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/engine"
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
	availW := max(260, s.ViewportW-344)
	if stacked {
		availW = max(240, s.ViewportW-44)
	}
	return min(460, availW)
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
