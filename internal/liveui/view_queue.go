package liveui

import (
	"strings"

	"github.com/seiortech/mtools-plugin-ffmpeg/internal/queue"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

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
