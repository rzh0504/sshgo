package main

import (
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"sshgo/internal/store"
	"sshgo/locales"
)

const (
	// barMid is the line the title bar's contents center on.
	barMid  = 30
	topBar  = 2 * barMid
	headerH = 2 * (barMid - cardGap)
	cardGap = 8
	rowH2   = 48
	// rowInset is where a sidebar row's text starts.
	rowInset = 12
)

// chrome is where the sidebar's animation puts things, in whole pixels.
type chrome struct {
	shown     float32
	sideW     float32
	mainPad   float32
	headerPad float32
}

// buttonsLeft places the sidebar's buttons that the header holds while
// the sidebar hides, in the header's coordinates.
func (ch chrome) buttonsLeft(bar ui.TitleBar) float32 {
	return lead(bar) - (ch.sideW + ch.mainPad)
}

// lead is where the sidebar's buttons start in the window.
func lead(bar ui.TitleBar) float32 {
	if ownControls {
		return bar.Left + 2*cardGap
	}
	return bar.Left + cardGap
}

var sidebarMotion = ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}

// tabMotion slides the sidebar's tab thumb and brings its list in.
var tabMotion = ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}

func chromeFor(progress, width float32, bar ui.TitleBar) chrome {
	round := func(v float32) float32 { return float32(math.Round(float64(v))) }
	w := round(width * min(max(progress, 0), 1))
	s := w / width
	pad := round(cardGap * (1 - s))
	// Hidden, the header leaves room for the sidebar's show button (28)
	// and the gap before what it heads.
	hidden, shown := lead(bar)+38, width+16
	x := round(hidden + (shown-hidden)*s)
	return chrome{shown: s, sideW: w, mainPad: pad, headerPad: x - w - pad}
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *App) view(c *ui.Context) {
	pal := paletteFor(c)
	c.SetTheme(borderless(c, pal))
	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}
	a.shortcuts(c)

	bar := c.TitleBar()
	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	backdrop(c, row)
	progress := row.AnimateTo("sidebar", b2f(!a.state.SidebarHidden), sidebarMotion)
	a.chrome = chromeFor(progress, a.sidebarWidth(), bar)
	shown := a.chrome.shown
	row.Children(func() {
		w := a.chrome.sideW
		side := ui.Row(c).Width(w).Shrink(0).AlignItems(ui.Stretch).ClipX()
		side.Children(func() {
			ui.Column(c).Width(a.sidebarWidth()).Shrink(0).Margin(0, 0, 0, w-a.sidebarWidth()).
				Opacity(0.4 + 0.6*shown).Children(func() { a.sidebar(c, pal, bar) })
		})
		main := ui.Column(c).Grow(1).MinWidth(0).Padding(cardGap, cardGap, cardGap, a.chrome.mainPad).DragWindow()
		main.Children(func() {
			split := ui.Row(c.Key("main-split")).Fill().MinHeight(0).AlignItems(ui.Stretch)
			split.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					a.card(c, pal, bar, shown)
				})
				if a.agentOpen() {
					a.agentResize(c, pal)
					a.agentPanel(c, pal)
				}
			})
			a.agentRowWidth = split.Bounds().W
		})
		if shown > 0.01 {
			a.resizeHandle(c, pal, w)
		}
	})
	a.dialogs(c, pal)
}

// resizeHandle is the sidebar's edge, which a drag moves. It sits above
// the window's content, beside the sidebar, so that a drag of it is never
// a drag of the window.
func (a *App) resizeHandle(c *ui.Context, pal *palette, at float32) {
	h := ui.Box(c.Key("resize")).Absolute().Left(at - 4).Top(0).Bottom(0).Width(9).Cursor(ui.CursorResizeColumn).KeepFocus()
	if dx, _, ok := h.Dragged(); ok {
		if a.sidebarDrag == 0 {
			a.sidebarDrag = a.sidebarWidth()
		}
		a.sidebarDrag += dx
		a.state.SidebarWidth = float32(math.Round(float64(min(max(a.sidebarDrag, minSidebar), maxSidebar))))
	} else if a.sidebarDrag != 0 && !h.Pressed() {
		a.sidebarDrag = 0
		a.saveState()
	}
	if h.DoubleClicked() {
		a.state.SidebarWidth = defaultSidebar
		a.saveState()
	}
}

func (a *App) sidebar(c *ui.Context, pal *palette, bar ui.TitleBar) {
	ui.Row(c).Height(topBar).Shrink(0).AlignItems(ui.Center).Padding(0, 12, 0, lead(bar)).Gap(2).DragWindow().Children(func() {
		plainIconButton(c, "hide-sidebar", sidebarIcon, locales.ToggleHideSidebar(), pal, a.toggleSidebar)
	})
	a.sidebarTabs(c)
	pane := ui.Column(c).Grow(1).MinHeight(0)
	if a.tabEnter {
		pane.Jump("tab-enter", 1)
		a.tabEnter = false
	}
	if v := pane.AnimateTo("tab-enter", 0, tabMotion); v > 0.001 {
		pane.Translate(a.tabDir*v*8, 0).Opacity(1 - v)
	}
	pane.Children(func() {
		if a.sidebarTab() == "agent" {
			a.agentSidebar(c, pal)
		} else {
			a.hostSidebar(c, pal)
		}
	})
	a.sidebarFooter(c, pal)
}

// sidebarTab is the sidebar's current column: hosts unless the Agent is
// enabled and chosen, so a stored state shows the hosts without it.
func (a *App) sidebarTab() string {
	if a.state.AgentEnabled && a.state.SidebarTab == "agent" {
		return "agent"
	}
	return "hosts"
}

// sidebarTabs is the Hosts/Agent switch above the list: the compact
// segmented look, at the list's left margin.
func (a *App) sidebarTabs(c *ui.Context) {
	if !a.state.AgentEnabled {
		return
	}
	i := 0
	if a.sidebarTab() == "agent" {
		i = 1
	}
	labels := []string{locales.DashboardTitle(), locales.AgentTitle()}
	pal := paletteFor(c)
	track, thumb := pal.text.Alpha(0.06), ui.Hex("#ffffff")
	if pal.dark {
		track, thumb = ui.RGBA(255, 255, 255, 0.07), ui.RGBA(255, 255, 255, 0.2)
	}
	widths := make([]float32, len(labels))
	total := float32(4)
	for n, label := range labels {
		w, _ := c.MeasureText(0, ui.Span{Text: label, Size: 12, Weight: 500})
		widths[n] = w + 20
		total += widths[n]
	}
	var seg ui.SegmentedParts
	ui.Row(c).Shrink(0).Padding(2, 12, 8, 12).Children(func() {
		seg = ui.SegmentedBase(c.Key("sidebar-tabs"), &i, len(labels))
		seg.Track.Width(total).Height(24).Padding(2).Radius(7).Background(track).Shrink(0).Children(func() {
			// The thumb slides under the labels, which paint above it.
			x := float32(0)
			for n := 0; n < i; n++ {
				x += widths[n]
			}
			pill := ui.Box(c).Absolute().Top(2).Height(20).Radius(5).Background(thumb)
			pill.Left(pill.AnimateTo("x", 2+x, tabMotion))
			pill.Width(pill.AnimateTo("w", widths[i], tabMotion))
			if pal.dark {
				pill.Shadow(0, 1, 1, 0, ui.RGBA(0, 0, 0, 0.25))
			} else {
				pill.Shadow(0, 0.5, 1.5, 0, ui.RGBA(0, 0, 0, 0.16)).
					Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.04))
			}
			layer := ui.Row(c).Absolute().Left(2).Top(2).Width(total - 4).Height(20)
			layer.Children(func() {
				for n, label := range labels {
					part := seg.Segment(n).Width(widths[n]).FillHeight().Radius(5).Center().Cursor(ui.CursorPointer)
					part.Children(func() {
						ui.Text(c, label).FontSize(12).SingleLine().TextColor(pal.text)
					})
				}
			})
		})
		ui.Spacer(c)
	})
	seg.Track.OnChange(func() {
		next := "hosts"
		if i == 1 {
			next = "agent"
		}
		if a.state.SidebarTab != next {
			a.state.SidebarTab = next
			a.tabDir = -1
			if next == "agent" {
				a.tabDir = 1
			}
			a.tabEnter = true
			a.saveState()
			a.repaint()
		}
	})
}

func (a *App) hostSidebar(c *ui.Context, pal *palette) {
	ui.Row(c).Height(32).Shrink(0).Padding(4, 12).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Text(c, locales.SidebarGroups()).FontSize(12).FontWeight(600).TextColor(pal.textMuted)
		ui.Spacer(c)
		addButton(c, "sidebar-new-group", locales.ActionNewGroup(), pal, func() { a.openGroupEditor("") })
	})
	ui.Row(c).Height(30).Shrink(0).Padding(0, 10).Children(func() {
		in := ui.TextInputBase(c.Key("host-search"), &a.hostSearch).Grow(1).Height(28).Padding(0, 9).
			Radius(7).FontSize(12.5).TextColor(pal.text).Placeholder(locales.PlaceholderSearchHosts()).Label(locales.SearchHosts())
		fieldFace(in, pal)
		if a.searchFocus {
			in.Focus()
			a.searchFocus = false
		}
	})
	ui.Scroll(c.Key("hosts")).Grow(1).Padding(0, 10, 16, 10).DragWindow().Children(func() {
		if len(a.state.Hosts) == 0 && len(a.state.Groups) == 0 {
			ui.Column(c).Padding(8, 10).Children(func() {
				ui.Text(c, locales.SidebarNoHosts()).FontSize(12.5).TextColor(pal.textFaint)
			})
			return
		}
		if len(a.state.Groups) == 0 {
			for _, h := range a.state.Hosts {
				if a.hostMatches(h, a.hostSearch) {
					a.hostRow(c, pal, h, 0)
				}
			}
			return
		}
		if ungrouped := a.filteredHostsIn("", a.hostSearch); len(ungrouped) > 0 {
			a.sidebarGroup(c, pal, store.Group{}, locales.GroupUngrouped(), ungrouped)
		}
		for _, g := range a.state.Groups {
			if hosts := a.filteredHostsIn(g.ID, a.hostSearch); len(hosts) > 0 {
				a.sidebarGroup(c, pal, g, g.Name, hosts)
			}
		}
	})
}

func (a *App) hostMatches(h store.Host, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return query == "" || strings.Contains(strings.ToLower(h.Name), query) || strings.Contains(strings.ToLower(h.Address()), query)
}

func (a *App) filteredHostsIn(group, query string) []store.Host {
	var out []store.Host
	for _, h := range a.hostsIn(group) {
		if a.hostMatches(h, query) {
			out = append(out, h)
		}
	}
	return out
}

func (a *App) agentSidebar(c *ui.Context, pal *palette) {
	snap := a.agentChatsSnapshot()
	ui.Row(c).Height(32).Shrink(0).Padding(4, 12).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Text(c, locales.AgentChats()).FontSize(12).FontWeight(600).TextColor(pal.textMuted)
		ui.Spacer(c)
		addButton(c, "sidebar-agent-new", locales.AgentNewChat(), pal, a.newAgentChat)
	})
	ui.Row(c).Height(30).Shrink(0).Padding(0, 10).Children(func() {
		in := ui.TextInputBase(c.Key("agent-search"), &a.agentSearch).Grow(1).Height(28).Padding(0, 9).
			Radius(7).FontSize(12.5).TextColor(pal.text).Placeholder(locales.PlaceholderSearchChats()).Label(locales.SearchChats())
		fieldFace(in, pal)
		if a.searchFocus {
			in.Focus()
			a.searchFocus = false
		}
	})
	ui.Scroll(c.Key("agent-chats")).Grow(1).Padding(0, 10, 16, 10).DragWindow().Children(func() {
		if len(snap.folders) == 0 {
			ui.Column(c).Padding(8, 10).Children(func() {
				ui.Text(c, locales.AgentNoChats()).FontSize(12.5).TextColor(pal.textFaint)
			})
			return
		}
		query := strings.ToLower(strings.TrimSpace(a.agentSearch))
		for _, f := range snap.folders {
			folder := strings.ToLower(f.name)
			filtered := f
			filtered.chats = nil
			for _, chat := range f.chats {
				title := strings.ToLower(chat.Title)
				if query == "" || strings.Contains(title, query) || strings.Contains(folder, query) {
					filtered.chats = append(filtered.chats, chat)
				}
			}
			if len(filtered.chats) > 0 {
				a.agentHostFolder(c, pal, filtered, snap)
			}
		}
	})
}

var ipv4Pattern = regexp.MustCompile(`\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b`)

// textPart is a run of a host's text: plain, or the middle two octets of
// an IPv4 address, which privacy mode blurs.
type textPart struct {
	text   string
	hidden bool
}

// ipv4Parts splits s around the middle two octets of every IPv4 address
// in it.
func ipv4Parts(s string) []textPart {
	var parts []textPart
	pos := 0
	for _, m := range ipv4Pattern.FindAllStringSubmatchIndex(s, -1) {
		parts = append(parts, textPart{text: s[pos:m[4]]})
		parts = append(parts, textPart{text: s[m[4]:m[7]], hidden: true})
		pos = m[7]
	}
	if pos < len(s) {
		parts = append(parts, textPart{text: s[pos:]})
	}
	return parts
}

// textParts is s in runs, with the middle two octets of every IPv4
// address split out while privacy mode is on.
func (a *App) textParts(s string) []textPart {
	if !a.state.Privacy {
		return []textPart{{text: s}}
	}
	return ipv4Parts(s)
}

// addressBlur blurs what lies under it, as privacy mode shows an
// address's hidden octets as a soft smudge.
var addressBlur = shader.MustCompile(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	return backdropSample(pos)
}
`)

// maskedText shows s, blurring the middle two octets of every IPv4
// address in it in privacy mode.
func (a *App) maskedText(c *ui.Context, s string, size float32, weight int, color ui.Color) ui.Element {
	parts := a.textParts(s)
	if len(parts) == 1 && !parts[0].hidden {
		return ui.Text(c, s).FontSize(size).FontWeight(weight).TextColor(color)
	}
	spans := make([]ui.Span, 0, len(parts))
	hidden := map[int][]ui.Glyph{}
	at := 0
	for _, p := range parts {
		style := ui.Span{Text: p.text, Size: size, Weight: weight}
		if p.hidden {
			w, _ := c.MeasureText(0, style)
			hidden[at] = ui.Shape(p.text, ui.Font{Family: uiFontFamily(), Size: size, Weight: weight})
			style.Text = "\uFFFC"
			style.ObjectWidth, style.ObjectHeight, style.ObjectDescent = w, size*0.8, size*0.1
		}
		spans = append(spans, style)
		at += utf8.RuneCountInString(style.Text)
	}
	return ui.RichText(c, spans...).FontSize(size).TextColor(color).DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
		glyphs, ok := hidden[at]
		if !ok {
			return
		}
		p.Glyphs(glyphs, r.X, r.Y+size*0.8, color)
		addressBlur.Draw(p, r, shader.Options{BackdropBlur: size * 0.18})
	})
}

func (a *App) hostRow(c *ui.Context, pal *palette, h store.Host, indent float32) {
	selected := h.ID == a.selected
	rt := a.runtimes[h.ID]
	row := ui.Row(c.Key(h.ID)).Height(rowH2).Padding(0, 10, 0, rowInset+indent).Gap(10).AlignItems(ui.Center).Radius(8).
		Margin(0, 0, 1, 0).Cursor(ui.CursorPointer)
	hovered := row.Hovered()
	if pal.dark {
		row.Border(1, ui.Transparent)
	}
	bg := ui.Transparent
	switch {
	case selected:
		bg = pal.rowSelected
		chosen(row, pal)
	case hovered:
		bg = pal.rowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	if row.Clicked() && !selected {
		a.selectHost(h.ID)
	}
	if row.DoubleClicked() {
		a.connect(h.ID)
	}
	row.ContextMenu(func(m *ui.Menu) { a.hostMenu(m, h) })
	row.Children(func() {
		a.hostGlyph(c, pal, h, 16)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.maskedText(c, h.Name, 13.5, 400, pal.text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				ui.Spacer(c)
				a.hostState(c, pal, rt)
			})
			detail := h.Address()
			fg := pal.textFaint
			if rt != nil && rt.state == connFailed {
				detail = rt.err
				fg = pal.danger
			}
			a.maskedText(c, detail, 12, 400, fg).SingleLine().Ellipsis("…").MinWidth(0)
		})
	})
}

// hostState says how a host stands, at the end of its row.
func (a *App) hostState(c *ui.Context, pal *palette, rt *hostRuntime) {
	if rt == nil {
		return
	}
	switch rt.state {
	case connConnecting:
		ui.Spinner(c).Size(12, 12)
	case connConnected:
		ui.Box(c).Size(7, 7).Radius(3.5).Background(okColor(pal)).Shrink(0).Label(locales.StatusConnected())
	case connEnded:
		ui.Box(c).Size(7, 7).Radius(3.5).Background(pal.attention).Shrink(0).Label(locales.StatusEnded())
	case connFailed:
		ui.Box(c).Size(7, 7).Radius(3.5).Background(pal.danger).Shrink(0).Label(locales.StatusDisconnected())
	}
}

func (a *App) sidebarFooter(c *ui.Context, pal *palette) {
	ui.Row(c).Height(36).Shrink(0).Padding(0, 12, 4, 12).Gap(2).AlignItems(ui.Center).DragWindow().Children(func() {
		icon, label, target := moonIcon, locales.ActionSwitchDark(), "dark"
		if c.Theme().Dark {
			icon, label, target = sunIcon, locales.ActionSwitchLight(), "light"
		}
		plainIconButton(c, "appearance-mode", icon, label, pal, func() {
			a.state.Appearance = target
			a.applySettings()
		})
		plainIconButton(c, "settings", gearIcon, locales.ActionSettings(), pal, a.openSettings)
		ui.Spacer(c)
		n := a.connectedCount()
		dot := pal.textFaint
		if n > 0 {
			dot = okColor(pal)
		}
		ui.Row(c).Gap(7).Padding(0, 6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(dot)
			ui.Text(c, locales.SidebarConnectedCount(n)).FontSize(12).TextColor(pal.textFaint).SingleLine()
		})
	})
}

// agentResize is the line between the terminal and the Agent's card,
// which a drag moves. A double click puts it back where it started.
func (a *App) agentResize(c *ui.Context, pal *palette) {
	h := ui.Row(c.Key("agent-resize")).Width(9).Shrink(0).AlignItems(ui.Stretch).
		Cursor(ui.CursorResizeColumn).KeepFocus()
	if h.Hovered() || h.Pressed() {
		h.Background(pal.rowHover)
	}
	if dx, _, ok := h.Dragged(); ok {
		if a.agentDrag == 0 {
			a.agentDrag = a.agentPanelWidth()
		}
		a.agentDrag -= dx
		a.state.AgentPanelWidth = a.clampAgentPanel(a.agentDrag)
	} else if a.agentDrag != 0 && !h.Pressed() {
		a.agentDrag = 0
		a.saveState()
	}
	if h.DoubleClicked() {
		a.state.AgentPanelWidth = a.clampAgentPanel(defaultAgentPanel)
		a.saveState()
	}
	h.Children(func() {
		ui.Box(c).Width(1).FillHeight().Background(pal.divider)
	})
}

// agentPanel is the Agent's own card, beside the terminal.
func (a *App) agentPanel(c *ui.Context, pal *palette) {
	card := paned(ui.Column(c).Width(a.agentPanelWidth()).Shrink(0).MinWidth(0).MinHeight(0).
		Radius(14).Background(pal.card), pal).Clip()
	card.Children(func() {
		ui.Row(c).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10).DragWindow().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				title := a.agentCurrentTitle()
				if title == "" {
					title = locales.AgentTitle()
				}
				ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(pal.text).
					SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				if host := a.agentHostName(a.agent.target); host != "" {
					ui.Text(c, host).FontSize(11.5).TextColor(pal.textMuted).
						SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				}
			})
			iconButton(c, "agent-panel-close", closeIcon, locales.ActionClose(), pal, a.closeAgent)
		})
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			a.agentConversation(c, pal, a.agentSnapshot())
		})
	})
}

func (a *App) card(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	h, hasHost := a.selectedHost()
	dashboard := a.showsDashboard()
	card := paned(ui.Column(c).Grow(1).MinHeight(0).Radius(14).Background(pal.card), pal).Clip()
	card.Children(func() {
		ui.Row(c).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, a.chrome.headerPad).DragWindow().Children(func() {
			if shown < 0.5 {
				ui.Row(c).Absolute().Left(a.chrome.buttonsLeft(bar)).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2).Opacity(1 - 2*shown).Children(func() {
					plainIconButton(c, "show-sidebar", sidebarIcon, locales.ToggleShowSidebar(), pal, a.toggleSidebar)
				})
			}
			if dashboard {
				ui.Text(c, locales.DashboardTitle()).FontSize(14).FontWeight(600).TextColor(pal.text).
					SingleLine().Ellipsis("…").Margin(0, 0, 0, 8)
			} else if hasHost {
				rt := a.runtimes[h.ID]
				title := h.Name
				if rt != nil && rt.title != "" {
					title = rt.title
				}
				ui.Column(c).MaxWidth(320).Shrink(1).MinWidth(0).Gap(1).Margin(0, 0, 0, 8).Children(func() {
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(pal.text).
						SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					if title != h.Name {
						ui.Text(c, h.Name).FontSize(11).TextColor(pal.textMuted).
							SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					}
				})
			}
			ui.Spacer(c)
			if hasHost && !dashboard {
				if rt := a.runtimes[h.ID]; rt != nil && rt.agentRunning {
					label, fg := locales.AgentTerminalBusy(), pal.textMuted
					if rt.agentUnknown {
						label, fg = locales.AgentTerminalStale(), pal.attention
					}
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
						ui.Spinner(c).Size(11, 11)
						ui.Text(c, label).FontSize(11.5).TextColor(fg).
							SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).Tooltip(locales.AgentTerminalStop())
						iconButton(c, "agent-stop", stopIcon, locales.ActionStop(), pal, func() {
							if rt := a.runtimes[h.ID]; rt != nil && rt.term != nil {
								rt.term.Send([]byte{3})
								stopAgentCommand(rt)
								rt.agentRunning = false
								rt.agentUnknown = false
								a.repaint()
							}
						})
					})
				}
			}
			if a.state.AgentEnabled && hasHost && !dashboard {
				if rt := a.runtimes[h.ID]; rt != nil && rt.state == connConnected {
					iconButton(c, "agent-toggle", agentIcon, locales.AgentTogglePanel(), pal, a.toggleAgent)
				}
			}
			if hasHost && !dashboard {
				if rt := a.runtimes[h.ID]; rt != nil && (rt.state == connFailed || rt.state == connEnded) {
					iconButton(c, "reconnect", retryIcon, locales.ActionReconnect(), pal, func() { a.connect(h.ID) })
				}
				if rt := a.runtimes[h.ID]; rt != nil && (rt.state == connConnected || rt.state == connConnecting) {
					iconButton(c, "disconnect", closeIcon, locales.ActionDisconnect(), pal, func() { a.disconnect(h.ID) })
				}
			}
			windowControls(c, pal, a.win)
		})
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { a.cardBody(c, pal) })
	})
}

func (a *App) cardBody(c *ui.Context, pal *palette) {
	if a.showsDashboard() {
		a.dashboard(c, pal)
		return
	}
	h, _ := a.selectedHost()
	rt := a.runtimes[h.ID]
	if rt.term != nil {
		handle := a.handleFor(h.ID)
		terminal.View(c.Key("term-"+h.ID), rt.term).Fill().Bind(handle)
		if rt.agentRunning {
			lock := ui.Box(c.Key("term-lock-" + h.ID)).Absolute().Left(0).Top(0).Right(0).Bottom(0).
				Focusable().FocusRing(false).Bind(&a.termLock)

			lock.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyC && ev.Mods == ui.Ctrl {
					if rt.term != nil {
						rt.term.Send([]byte{3})
					}
					stopAgentCommand(rt)
					rt.agentRunning = false
					rt.agentUnknown = false
					a.repaint()
					return true
				}
				// Let scrolling and application shortcuts reach the focused
				// terminal/window while ordinary typing remains locked.
				if ev.Kind == ui.InputScroll || ev.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) != 0 {
					return false
				}
				return ev.Kind == ui.InputKeyDown
			})
			if a.agentLock != h.ID {
				a.agentLock = h.ID
				lock.Focus()
			}
		} else if a.agentLock == h.ID {
			locked := a.termLock.Focused(c)
			a.agentLock = ""
			if locked {
				handle.Focus()
			}
		}
		if a.focusWanted == h.ID && !a.anyDialogOpen() {

			a.focusWanted = ""
			handle.Focus()
		}
		return
	}
	if rt.state == connConnecting {
		ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
			ui.Spinner(c).Size(18, 18)
			ui.Text(c, locales.ConnectingTitle(h.Name)).FontSize(17).FontWeight(600).TextColor(pal.text)
			ui.Box(c).Height(4)
			if button(c, "cancel-connect", locales.ActionCancel(), "", false, pal) {
				a.disconnect(h.ID)
			}
		})
		return
	}
	a.message(c, pal, locales.FailedTitle(), rt.err, func() {
		if button(c, "retry", locales.ActionRetry(), "", true, pal) {
			a.connect(h.ID)
		}
		if button(c, "edit-failed", locales.ActionEditHost(), "", false, pal) {
			a.openEditor(h.ID)
		}
	})
}

func (a *App) message(c *ui.Context, pal *palette, title, detail string, actions func()) {
	ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
		ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(pal.text)
		if detail != "" {
			ui.Text(c, detail).FontSize(13).TextColor(pal.textMuted).MaxWidth(460).TextAlign(ui.Center).LineHeight(1.4).Selectable()
		}
		if actions != nil {
			ui.Row(c).Gap(10).Margin(10, 0, 0, 0).Children(actions)
		}
	})
}

func (a *App) shortcuts(c *ui.Context) {
	if a.anyDialogOpen() {
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		a.toggleSidebar()
	}
	if a.state.AgentEnabled && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyA) {
		a.toggleAgent()
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		if a.state.SidebarHidden {
			a.toggleSidebar()
		}
		a.searchFocus = true
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyD) {
		if h, ok := a.selectedHost(); ok {
			a.disconnect(h.ID)
		}
	}
	for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		if c.Shortcut(ui.Cmd, key) && i < len(a.state.Hosts) {
			a.selectHost(a.state.Hosts[i].ID)
			return
		}
	}
}
