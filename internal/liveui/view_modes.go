package liveui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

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
