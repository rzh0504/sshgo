package main

import (
	"time"

	"github.com/egoist/mygo/ui"

	"sshgo/internal/agent"
	"sshgo/internal/store"
	"sshgo/locales"
)

func validApprovalMode(mode string) bool {
	switch mode {
	case store.ApprovalAsk, store.ApprovalAuto, store.ApprovalBypass:
		return true
	}
	return false
}

func normalizeApprovalMode(mode string) string {
	if validApprovalMode(mode) {
		return mode
	}
	return store.ApprovalAsk
}

// approvalMode is the current conversation's approval mode.
func (a *App) approvalMode() string {
	if validApprovalMode(a.agent.approvalMode) {
		return a.agent.approvalMode
	}
	return normalizeApprovalMode(a.state.AgentApprovalMode)
}

// syncAgentApproval loads a conversation's approval mode; an old
// conversation without one starts from the default for new conversations.
func (a *App) syncAgentApproval(chat *agent.Chat) {
	mode := normalizeApprovalMode(a.state.AgentApprovalMode)
	if chat != nil && validApprovalMode(chat.ApprovalMode) {
		mode = chat.ApprovalMode
	}
	a.agent.approvalMode = mode
}

func approvalName(mode string) string {
	switch mode {
	case store.ApprovalAuto:
		return locales.AgentApprovalAuto()
	case store.ApprovalBypass:
		return locales.AgentApprovalBypass()
	}
	return locales.AgentApprovalAsk()
}

func approvalShortName(mode string) string {
	switch mode {
	case store.ApprovalAuto:
		return locales.AgentApprovalAutoShort()
	case store.ApprovalBypass:
		return locales.AgentApprovalBypassShort()
	}
	return locales.AgentApprovalAskShort()
}

func approvalDetail(mode string) string {
	switch mode {
	case store.ApprovalAuto:
		return locales.AgentApprovalAutoDetail()
	case store.ApprovalBypass:
		return locales.AgentApprovalBypassDetail()
	}
	return locales.AgentApprovalAskDetail()
}

func approvalIcon(mode string) *ui.SVG {
	switch mode {
	case store.ApprovalAuto:
		return playCircleIcon
	case store.ApprovalBypass:
		return warningIcon
	}
	return shieldIcon
}

func approvalColor(pal *palette, mode string) ui.Color {
	if mode == store.ApprovalBypass {
		return pal.danger
	}
	return pal.textMuted
}

func (a *App) setAgentApproval(mode string) {
	if !validApprovalMode(mode) || a.agent.busy {
		return
	}
	a.agent.mu.Lock()
	chat := a.agent.chatLocked(a.agent.current)
	if chat != nil {
		chat.ApprovalMode = mode
	}
	a.agent.mu.Unlock()
	a.agent.approvalMode = mode
	if chat != nil {
		a.saveAgentChat(chat.ID)
	}
	a.repaint()
}

// agentApprovalPicker chooses how tool calls are approved, beside the
// composer's attachment button.
func (a *App) agentApprovalPicker(c *ui.Context, pal *palette, snap agentSnap) {
	mode := a.approvalMode()
	fg := approvalColor(pal, mode)
	tip := approvalDetail(mode)
	if a.state.AgentInteractive {
		tip += "\n" + locales.AgentApprovalInteractiveNote()
	}
	b := ui.ButtonBase(c.Key("agent-approval")).Height(26).Padding(0, 6).Radius(7).Gap(5).
		AlignItems(ui.Center).Label(approvalName(mode)).Tooltip(tip).
		Cursor(ui.CursorPointer).KeepFocus()
	if snap.busy {
		b.Disabled(true)
	}
	bg := ui.Transparent
	if mode == store.ApprovalBypass {
		bg = pal.danger.Alpha(0.08)
	}
	switch {
	case b.Pressed() && !snap.busy:
		bg = pal.rowHover
		if mode == store.ApprovalBypass {
			bg = pal.danger.Alpha(0.14)
		}
	case b.Hovered() && !snap.busy:
		bg = pal.rowHover
		if mode == store.ApprovalBypass {
			bg = pal.danger.Alpha(0.12)
		}
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	b.Children(func() {
		ui.Icon(c, approvalIcon(mode)).Size(13, 13).TextColor(fg).Shrink(0)
		ui.Text(c, approvalShortName(mode)).FontSize(11.5).TextColor(fg).SingleLine()
	})
	if snap.busy {
		a.closeAgentMenus()
		return
	}
	if b.Clicked() {
		open := !a.agent.modeMenuOpen
		a.closeAgentMenus()
		a.agent.modeMenuOpen = open
	}
	ui.PopoverBase(c, b, &a.agent.modeMenuOpen, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0)
		a.agentApprovalMenu(c, pal, panel)
	})
}

// agentBypassConfirmView asks before full access turns every tool's
// approval off.
func (a *App) agentBypassConfirmView(c *ui.Context, pal *palette) {
	if !a.agent.bypassConfirm {
		return
	}
	confirmed := false
	ui.DialogBase(c.Key("agent-bypass-confirm"), &a.agent.bypassConfirm, func(backdrop, panel ui.Element) {
		backdrop.Background(pal.overlay)
		floating(panel.Width(420).Padding(22).Gap(14).Radius(14).Background(pal.popover), pal).
			Label(locales.AgentApprovalBypassConfirmTitle())
		dialogHead(c, pal, locales.AgentApprovalBypassConfirmTitle(), locales.AgentApprovalBypassConfirmDetail())
		if a.state.AgentInteractive {
			ui.Text(c, locales.AgentApprovalInteractiveNote()).FontSize(12).TextColor(pal.textFaint).LineHeight(1.35)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if button(c, "agent-bypass-cancel", locales.ActionCancel(), "esc", false, pal) ||
				c.Shortcut(0, ui.KeyEscape) {
				a.agent.bypassConfirm = false
			}
			if dangerButton(c, "agent-bypass-enable", locales.AgentApprovalBypassConfirmAction(), pal) {
				confirmed = true
				a.agent.bypassConfirm = false
			}
		})
	})
	if !a.agent.bypassConfirm && confirmed {
		a.setAgentApproval(store.ApprovalBypass)
	}
}

func (a *App) agentApprovalMenu(c *ui.Context, pal *palette, panel ui.Element) {
	width := min(float32(300), max(a.agentPanelWidth()-48, 240))
	floating(panel.Width(width).Padding(4).Radius(10).Background(pal.popover).Clip(), pal)
	panel.Children(func() {
		ui.Column(c).Padding(4, 0).FillWidth().Children(func() {
			for _, mode := range []string{store.ApprovalAsk, store.ApprovalAuto, store.ApprovalBypass} {
				selected := mode == a.approvalMode()
				fg, detailFg := pal.text, pal.textMuted
				if mode == store.ApprovalBypass {
					fg, detailFg = pal.danger, pal.danger.Alpha(0.85)
				}
				row := ui.Row(c.Key("agent-approval-"+mode)).FillWidth().Padding(8, 10).Gap(9).
					Radius(7).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				switch {
				case selected && mode == store.ApprovalBypass:
					row.Background(pal.danger.Alpha(0.10))
				case selected:
					row.Background(pal.rowSelected)
				case row.Hovered():
					row.Background(pal.rowHover)
				}
				row.Children(func() {
					ui.Icon(c, approvalIcon(mode)).Size(15, 15).TextColor(approvalColor(pal, mode)).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, approvalName(mode)).FontSize(12.5).FontWeight(600).TextColor(fg).SingleLine()
						ui.Text(c, approvalDetail(mode)).FontSize(11.5).TextColor(detailFg).
							LineHeight(1.35).Wrap()
					})
					if selected {
						checkColor := pal.accent
						if mode == store.ApprovalBypass {
							checkColor = pal.danger
						}
						ui.Icon(c, checkIcon).Size(11, 11).TextColor(checkColor).Shrink(0)
					} else {
						ui.Box(c).Size(11, 11).Shrink(0)
					}
				})
				if row.Clicked() {
					a.agent.modeMenuOpen = false
					if mode == store.ApprovalBypass && a.approvalMode() != store.ApprovalBypass {
						a.agent.bypassConfirm = true
						a.repaint()
						return
					}
					a.setAgentApproval(mode)
				}
			}
			if a.state.AgentInteractive {
				ui.Text(c, locales.AgentApprovalInteractiveNote()).FontSize(11).TextColor(pal.textFaint).
					LineHeight(1.3).Wrap().Padding(4, 10, 6, 10)
			}
		})
	})
}
