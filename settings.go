package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"sshgo/internal/store"
	"sshgo/locales"
)

type settingsPage struct {
	id    string
	title func() string
	icon  *ui.SVG
}

var settingsPages = []settingsPage{
	{id: "general", title: locales.PageGeneral, icon: gearIcon},
	{id: "appearance", title: locales.PageAppearance, icon: paintbrushIcon},
	{id: "terminal", title: locales.PageTerminal, icon: terminalIcon},
	{id: "agent", title: locales.PageAgent, icon: agentIcon},
	{id: "about", title: locales.PageAbout, icon: infoIcon},
}

// settingsState is the settings window's: the page it shows, and where
// each page scrolled to.
type settingsState struct {
	page           string
	titleModelOpen bool // the title model's menu
	scroll         map[string]*ui.ScrollState
	groupRows      int
}

func (s *settingsState) scrollOf(id string) *ui.ScrollState {
	if s.scroll == nil {
		s.scroll = map[string]*ui.ScrollState{}
	}
	sc := s.scroll[id]
	if sc == nil {
		sc = &ui.ScrollState{}
		s.scroll[id] = sc
	}
	return sc
}

// settingsValues are the settings a change applies, comparable as a set.
type settingsValues struct {
	appearance, theme  string
	fontFamily         string
	fontSize           float64
	lineHeight         float64
	scrollback         int
	copyOnSelect       bool
	cursor             string
	noBlink            bool
	language           string
	privacy            bool
	noVibrancy         bool
	closeBehavior      string
	hideAtLogin        bool
	confirmQuit        bool
	autoConnect        bool
	agentBaseURL       string
	agentModel         string
	agentNoStream      bool
	agentNoTools       bool
	agentDisabledTools string
	agentEnabled       bool
	agentTitle         string
}

func valuesOf(s store.State) settingsValues {
	return settingsValues{
		appearance: s.Appearance, theme: s.Theme, fontFamily: s.FontFamily,
		fontSize: s.FontSize, lineHeight: s.LineHeight, scrollback: s.Scrollback,
		copyOnSelect: s.CopyOnSelect, cursor: s.Cursor, noBlink: s.NoBlink, language: s.Language,
		privacy: s.Privacy, noVibrancy: s.NoVibrancy, closeBehavior: s.CloseBehavior,
		hideAtLogin: s.HideAtLogin, confirmQuit: s.ConfirmQuit, autoConnect: s.AutoConnect,
		agentBaseURL: s.AgentBaseURL, agentModel: s.AgentModel,
		agentNoStream: s.AgentNoStream, agentNoTools: s.AgentNoTools,
		agentDisabledTools: strings.Join(sortedNames(s.AgentDisabledTools), "\x00"),
		agentEnabled:       s.AgentEnabled,
		agentTitle:         s.AgentTitleProvider + "\x00" + s.AgentTitleModel,
	}
}

func sortedNames(names []string) []string {
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}

func localeTag(language string) string {
	if language == "system" {
		return ""
	}
	return language
}

func (a *App) openSettings() {
	if a.setWin != nil {
		a.setWin.Focus()
		return
	}
	a.openAtLogin = mygo.App.OpenAtLogin()
	a.refreshUpdates()
	offUpdates := updater.OnChange(func() {
		a.refreshUpdates()
		if a.setWin != nil {
			a.setWin.Invalidate()
		}
	})
	a.fontPick = fontLabel(a.state.FontFamily)
	a.setWin = mygo.NewWindow(framed(mygo.WindowOptions{
		Title:     locales.SettingsTitle(),
		Width:     900,
		Height:    660,
		MinWidth:  760,
		MinHeight: 540,
		StateKey:  "settings",
		Content:   ui.View(a.settingsView),
	}))
	a.setWin.SetVibrancy(a.vibrancy())
	a.setWin.OnClosed(func() {
		a.providerEdit = nil
		offUpdates()
		a.setWin = nil
	})
}

func (a *App) settingsView(c *ui.Context) {
	pal := paletteFor(c)
	c.SetTheme(borderless(c, pal))
	if c.Shortcut(0, ui.KeyEscape) {
		a.setWin.Close()
		return
	}
	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	backdrop(c, row)
	row.Children(func() {
		top := float32(18)
		if !ownControls {
			top = topBar
		}
		ui.Column(c).Width(212).Shrink(0).Padding(top, 10, 12, 10).Gap(2).DragWindow().Children(func() {
			ui.Text(c, locales.SettingsTitle()).FontSize(15).FontWeight(650).TextColor(pal.text).Padding(0, 10, 10, 10)
			for _, p := range settingsPages {
				a.settingsNav(c, pal, p)
			}
			ui.Spacer(c)
		})
		ui.Column(c).Grow(1).MinWidth(0).Padding(cardGap, cardGap, cardGap, 0).Children(func() {
			card := paned(ui.Column(c).Grow(1).MinHeight(0).Radius(14).Background(pal.card), pal).Clip()
			card.Children(func() {
				page := a.currentSettingsPage()
				ui.Row(c).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, 24).DragWindow().Children(func() {
					ui.Text(c, page.title()).FontSize(15).FontWeight(650).TextColor(pal.text)
					ui.Spacer(c)
					windowControls(c, pal, a.setWin)
				})
				ui.Scroll(c.Key("page-"+page.id)).Grow(1).MinHeight(0).Padding(16, 24, 28, 24).
					TrackScroll(a.ss.scrollOf(page.id)).Children(func() {
					ui.Column(c).Gap(22).MaxWidth(620).Children(func() {
						switch page.id {
						case "general":
							a.generalPage(c, pal)
						case "appearance":
							a.appearancePage(c, pal)
						case "terminal":
							a.terminalPage(c, pal)
						case "agent":
							a.agentPage(c, pal)
						case "about":
							a.aboutPage(c, pal)
						}
					})
				})
			})
		})
	})
	a.agentProviderView(c, pal)
	a.applySettings()
}

func (a *App) currentSettingsPage() settingsPage {
	for _, p := range settingsPages {
		if p.id == a.ss.page {
			return p
		}
	}
	return settingsPages[0]
}

func (a *App) settingsNav(c *ui.Context, pal *palette, p settingsPage) {
	sel := a.currentSettingsPage().id == p.id
	item := ui.Row(c.Key("nav-"+p.id)).Height(32).Padding(0, 10).Gap(10).AlignItems(ui.Center).Radius(8).
		Cursor(ui.CursorPointer)
	if pal.dark {
		item.Border(1, ui.Transparent)
	}
	bg := ui.Transparent
	switch {
	case sel:
		bg = pal.rowSelected
		chosen(item, pal)
	case item.Hovered():
		bg = pal.rowHover
	}
	item.Background(item.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	if (item.Pressed() || item.Clicked()) && !sel {
		a.ss.page = p.id
	}
	item.Children(func() {
		ic := ui.Icon(c, p.icon).Size(15, 15).TextColor(pal.textMuted)
		if sel {
			ic.TextColor(pal.accent)
		}
		ui.Text(c, p.title()).FontSize(13.5).TextColor(pal.text).SingleLine()
	})
}

func groupTitle(c *ui.Context, pal *palette, title string) {
	ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(pal.textMuted).Padding(0, 4)
}

func (a *App) settingsGroup(c *ui.Context, pal *palette, title, note string, fn func()) {
	ui.Column(c).Gap(8).Children(func() {
		if title != "" {
			groupTitle(c, pal, title)
		}
		if fn != nil {
			a.ss.groupRows = 0
			ui.Column(c).Radius(12).Background(pal.chip).Padding(4, 16).Children(func() {
				fn()
			})
		}
		if note != "" {
			ui.Text(c, note).FontSize(12).TextColor(pal.textFaint).LineHeight(1.4).Padding(0, 4)
		}
	})
}

func (a *App) settingRow(c *ui.Context, pal *palette, label, detail string, control func()) {
	if a.ss.groupRows++; a.ss.groupRows > 1 {
		ui.Box(c).Height(1).Shrink(0).Background(pal.text.Alpha(0.07))
	}
	row := ui.Row(c.Key("row-"+label)).Padding(11, 0).Gap(16).AlignItems(ui.Center)
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, label).FontSize(13.5).TextColor(pal.text)
			if detail != "" {
				ui.Text(c, detail).FontSize(12).TextColor(pal.textMuted).LineHeight(1.35)
			}
		})
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(control)
	})
}

// segmented chooses one of ids into value: a soft track, the choice a
// lighter fill raised a hair.
func segmented(c *ui.Context, key string, value *string, ids, labels []string) {
	pal := paletteFor(c)
	i := max(slices.Index(ids, *value), 0)
	track, thumb := ui.RGBA(0, 0, 0, 0.06), ui.Hex("#ffffff")
	if pal.dark {
		track, thumb = ui.RGBA(255, 255, 255, 0.07), ui.RGBA(255, 255, 255, 0.2)
	}
	seg := ui.SegmentedBase(c.Key(key), &i, len(labels))
	seg.Track.Height(24).Padding(2).Radius(7).Background(track).AlignItems(ui.Center).Children(func() {
		for n, label := range labels {
			if n > 0 {
				sep := ui.Box(c).Width(1).Height(12).Shrink(0)
				if n != i && n-1 != i {
					sep.Background(pal.text.Alpha(0.14))
				}
			}
			s := seg.Segment(n).FillHeight().Padding(0, 12).Radius(5).Center().Cursor(ui.CursorPointer)
			if n == i {
				s.Background(thumb)
				if pal.dark {
					s.Shadow(0, 1, 1, 0, ui.RGBA(0, 0, 0, 0.25))
				} else {
					s.Shadow(0, 0.5, 1.5, 0, ui.RGBA(0, 0, 0, 0.16)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.04))
				}
			}
			s.Children(func() {
				ui.Text(c, label).FontSize(12.5).SingleLine().TextColor(pal.text)
			})
		}
	})
	// The choice lands after this runs: take it then.
	seg.Track.OnChange(func() { *value = ids[i] })
}

// --- General ---

func (a *App) generalPage(c *ui.Context, pal *palette) {
	a.settingsGroup(c, pal, locales.GroupStartup(), "", func() {
		a.settingRow(c, pal, locales.SetOpenAtLogin(), locales.SetOpenAtLoginDetail(), func() {
			on := a.openAtLogin
			if toggle(c.Key("open-at-login"), &on, pal).Changed() {
				if err := mygo.App.SetOpenAtLogin(on); err != nil {
					a.toast = err.Error()
				} else {
					a.openAtLogin = on
				}
			}
		})
		if a.openAtLogin && a.closeToTray() {
			a.settingRow(c, pal, locales.SetHideAtLogin(), locales.SetHideAtLoginDetail(), func() {
				toggle(c.Key("hide-at-login"), &a.state.HideAtLogin, pal)
			})
		}
	})
	a.settingsGroup(c, pal, locales.GroupWindow(), "", func() {
		a.settingRow(c, pal, locales.SetCloseBehavior(), locales.SetCloseBehaviorDetail(), func() {
			segmented(c, "close-behavior", &a.state.CloseBehavior,
				[]string{"quit", "tray"},
				[]string{locales.CloseQuit(), locales.CloseTray()})
		})
	})
	a.settingsGroup(c, pal, locales.GroupSessions(), "", func() {
		a.settingRow(c, pal, locales.SetConfirmQuit(), locales.SetConfirmQuitDetail(), func() {
			toggle(c.Key("confirm-quit"), &a.state.ConfirmQuit, pal)
		})
		a.settingRow(c, pal, locales.SetAutoConnect(), locales.SetAutoConnectDetail(), func() {
			toggle(c.Key("auto-connect"), &a.state.AutoConnect, pal)
		})
	})
	if dir, err := store.Dir(); err == nil {
		a.settingsGroup(c, pal, locales.GroupStorage(), "", func() {
			a.settingRow(c, pal, locales.SetSettingsFolder(), "", func() {
				if button(c, "open-settings-dir", locales.ActionOpen(), "", false, pal) {
					mygo.Shell.OpenPath(dir)
				}
			})
		})
	}
}

// --- Appearance ---

func (a *App) appearancePage(c *ui.Context, pal *palette) {
	a.settingsGroup(c, pal, "", "", func() {
		a.settingRow(c, pal, locales.SetAppearance(), "", func() {
			segmented(c, "appearance", &a.state.Appearance,
				[]string{"system", "light", "dark"},
				[]string{locales.SetThemeSystem(), locales.SetThemeLight(), locales.SetThemeDark()})
		})
		a.settingRow(c, pal, locales.SetLanguage(), "", func() {
			segmented(c, "language", &a.state.Language,
				[]string{"system", "en", "zh-Hans"},
				[]string{locales.LanguageSystem(), "English", "简体中文"})
		})
		a.settingRow(c, pal, locales.SetPrivacyMode(), locales.SetPrivacyModeDetail(), func() {
			toggle(c.Key("privacy"), &a.state.Privacy, pal)
		})
		a.settingRow(c, pal, locales.SetVibrancy(), "", func() {
			on := !a.state.NoVibrancy
			if toggle(c.Key("vibrancy"), &on, pal).Changed() {
				a.state.NoVibrancy = !on
			}
		})
	})
	ui.Column(c).Gap(8).Children(func() {
		groupTitle(c, pal, locales.SetTheme())
		ui.Row(c).Gap(12).Wrap().Children(func() {
			for _, id := range themeIDs {
				a.themeTile(c, pal, id)
			}
		})
	})
}

func themeName(id string) string {
	switch id {
	case "rex":
		return locales.ThemePetal()
	case "mist":
		return locales.ThemeMist()
	case "meadow":
		return locales.ThemeMeadow()
	case "dusk":
		return locales.ThemeDusk()
	case "tide":
		return locales.ThemeTide()
	case "apricot":
		return locales.ThemeApricot()
	case "aurora":
		return locales.ThemeAurora()
	case "dune":
		return locales.ThemeDune()
	}
	return id
}

// themeTile previews a theme as the window's appearance shows it, choosing
// it for both light and dark windows on a click.
func (a *App) themeTile(c *ui.Context, pal *palette, id string) {
	dark := c.Theme().Dark
	sel := a.state.Theme == id
	name := themeName(id)
	tile := ui.ButtonBase(c.Key("theme-" + id)).Column().Width(124).Gap(8).AlignItems(ui.Stretch).
		Label(name).Cursor(ui.CursorPointer)
	if tile.Clicked() {
		a.state.Theme = id
	}
	tile.Children(func() {
		l := themeLook(id, dark)
		th := l.term
		ui.Box(c).Children(func() {
			sw := raised(ui.Box(c).Size(124, 80).Radius(12), pal).Clip()
			sw.LinearGradient(l.base)
			sw.Children(func() {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).LinearGradient(l.glow)
				ui.Column(c).Absolute().Top(8).Left(8).Right(8).Bottom(8).Radius(8).Background(th.Background).
					Padding(8, 9).Justify(ui.SpaceBetween).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
						ui.Text(c, "Aa").FontSize(17).TextColor(th.Foreground).Grow(1)
						ui.Box(c).Radius(4).Padding(1, 4).Background(th.Selection).Children(func() {
							ui.Text(c, "~").Font("monospace").FontSize(10).TextColor(th.Foreground)
						})
						ui.Box(c).Size(6, 13).Radius(1.5).Background(th.Cursor)
					})
					ui.Row(c).Gap(3).Children(func() {
						for i := range 8 {
							ui.Box(c).Size(8, 8).Radius(4).Background(th.Palette[i])
						}
					})
				})
			})
			if sel {
				ui.Box(c).Absolute().Top(-5).Left(-5).Right(-5).Bottom(-5).Radius(17).Border(2, l.pal.accent)
			}
		})
		lbl := ui.Text(c, name).FontSize(12.5).TextColor(pal.textMuted).TextAlign(ui.Center)
		if sel {
			lbl.TextColor(pal.text).FontWeight(600)
		}
	})
}

func fontLabel(family string) string {
	if family == "" {
		return locales.FontSystem()
	}
	return family
}

// terminalPreview shows text as the terminals would draw it: the chosen
// font and size, in the colors of the window's appearance.
func (a *App) terminalPreview(c *ui.Context, pal *palette) {
	light, dark := termThemes()
	th := light
	if pal.dark {
		th = dark
	}
	font := a.state.FontFamily
	if font == "" {
		font = "monospace"
	}
	line := func(spans ...ui.Span) {
		for i := range spans {
			spans[i].Font, spans[i].Size, spans[i].Weight = font, float32(a.state.FontSize), 400
		}
		ui.RichText(c, spans...).LineHeight(float32(a.state.LineHeight)).SingleLine()
	}
	box := raised(ui.Column(c).Radius(12).Padding(16, 18).Gap(0).Background(th.Background), pal)
	box.Children(func() {
		// Nerd Fonts' folder and branch icons: fonts without them show
		// boxes, which is worth knowing before picking one.
		line(ui.Span{Text: "\uf07b ~/dev/sshgo ", Color: th.Palette[4]},
			ui.Span{Text: "\ue0a0 main ", Color: th.Palette[5]},
			ui.Span{Text: "❯ ", Color: th.Palette[2]},
			ui.Span{Text: "git status", Color: th.Foreground})
		line(ui.Span{Text: "modified:   ", Color: th.Foreground},
			ui.Span{Text: "settings.go", Color: th.Palette[1]})
		line(ui.Span{Text: "func ", Color: th.Palette[5]},
			ui.Span{Text: "main", Color: th.Palette[4]},
			ui.Span{Text: "() { x := a != b && c >= d => ok }", Color: th.Foreground})
		ui.Row(c).Gap(4).Margin(10, 0, 0, 0).Children(func() {
			for i := range 16 {
				ui.Box(c).Size(16, 10).Radius(3).Background(th.Palette[i])
			}
		})
	})
}

// monoFamilies are the monospaced families the system has, asked once.
var monoFamilies = sync.OnceValue(func() []string {
	var out []string
	for _, f := range ui.FontFamilies() {
		if f.Monospaced && f.Name != "" {
			out = append(out, f.Name)
		}
	}
	return out
})

// fontOptions are the fonts the settings offer: the system's monospaced
// font first, then every monospaced family the system has, and the chosen
// one too when it is gone from the system.
func (a *App) fontOptions() []string {
	out := append([]string{locales.FontSystem()}, monoFamilies()...)
	if f := a.state.FontFamily; f != "" && !slices.Contains(out, f) {
		out = append(out, f)
	}
	return out
}

// --- Terminal ---

func (a *App) terminalPage(c *ui.Context, pal *palette) {
	a.terminalPreview(c, pal)
	a.settingsGroup(c, pal, "", "", func() {
		a.settingRow(c, pal, locales.SetFontFamily(), "", func() {
			cb := ui.Combobox(c.Key("font-"+a.state.Language), &a.fontPick, a.fontOptions()).
				Width(220).Label(locales.SetFontFamily())
			if cb.Changed() {
				a.state.FontFamily = ""
				if a.fontPick != locales.FontSystem() {
					a.state.FontFamily = a.fontPick
				}
			}
		})
		a.settingRow(c, pal, locales.SetFontSize(), "", func() {
			ui.Text(c, strconv.Itoa(int(a.state.FontSize))).FontSize(13).FontFeatures("tnum").TextColor(pal.text)
			ui.Stepper(c, &a.state.FontSize, 8, 36, 1).Label(locales.SetFontSize())
		})
		a.settingRow(c, pal, locales.SetLineHeight(), "", func() {
			ui.Text(c, strconv.FormatFloat(a.state.LineHeight, '0', 2, 64)).FontSize(13).TextColor(pal.text)
			ui.Stepper(c, &a.state.LineHeight, 1, 2, 0.05).Label(locales.SetLineHeight())
		})
		a.settingRow(c, pal, locales.SetScrollback(), locales.SetScrollbackDetail(), func() {
			mb := float64(a.state.Scrollback) / (1 << 20)
			ui.Text(c, strconv.Itoa(int(mb))+" MB").FontSize(13).TextColor(pal.text)
			ui.Stepper(c, &mb, 1, 100, 1).Label(locales.SetScrollback())
			a.state.Scrollback = int(mb) << 20
		})
		a.settingRow(c, pal, locales.SetCopyOnSelect(), locales.SetCopyOnSelectDetail(), func() {
			toggle(c.Key("copy-on-select"), &a.state.CopyOnSelect, pal)
		})
		a.settingRow(c, pal, locales.SetCursor(), "", func() {
			segmented(c, "cursor", &a.state.Cursor,
				[]string{"block", "bar", "underline"},
				[]string{locales.CursorBlock(), locales.CursorBar(), locales.CursorUnderline()})
		})
		a.settingRow(c, pal, locales.SetCursorBlink(), "", func() {
			on := !a.state.NoBlink
			if toggle(c.Key("blink"), &on, pal).Changed() {
				a.state.NoBlink = !on
			}
		})
	})
}

// --- Agent ---

// setAgentEnabled shows or hides the Agent: off closes its views and takes
// its sidebar tab away, while its conversations and settings stay saved.
func (a *App) setAgentEnabled(on bool) {
	a.state.AgentEnabled = on
	if !on {
		if a.agent.busy {
			a.stopAgent()
		}
		a.agent.open = false
		a.closeAgentMenus()
		a.agent.bypassConfirm = false
		a.agentConnect = nil
		a.agentDelete = nil
		a.providerEdit = nil
	}
	a.saveState()
	mygo.App.SetMenu(a.buildMenu())
	a.updateTitle()
	a.repaint()
	if a.setWin != nil {
		a.setWin.Invalidate()
	}
}

func (a *App) agentPage(c *ui.Context, pal *palette) {
	a.settingsGroup(c, pal, "", "", func() {
		a.settingRow(c, pal, locales.SetAgentEnabled(), locales.SetAgentEnabledDetail(), func() {
			on := a.state.AgentEnabled
			if toggle(c.Key("agent-enabled"), &on, pal).Changed() {
				a.setAgentEnabled(on)
			}
		})
	})
	if !a.state.AgentEnabled {
		return
	}
	a.agentProviderSettings(c, pal)
	a.settingsGroup(c, pal, locales.AgentTitleGroup(), "", func() {
		a.agentTitleModelRow(c, pal)
	})
	a.settingsGroup(c, pal, locales.AgentToolsGroup(), locales.AgentToolsNote(), func() {
		a.settingRow(c, pal, locales.SetAgentTools(), locales.SetAgentToolsDetail(), func() {
			on := !a.state.AgentNoTools
			if toggle(c.Key("agent-tools"), &on, pal).Changed() {
				a.state.AgentNoTools = !on
			}
		})
	})
	a.agentToolSettings(c, pal)
	a.settingsGroup(c, pal, locales.AgentBehaviorGroup(), locales.AgentBehaviorNote(), func() {
		a.settingRow(c, pal, locales.SetAgentStream(), locales.SetAgentStreamDetail(), func() {
			stream := !a.state.AgentNoStream
			if toggle(c.Key("agent-stream"), &stream, pal).Changed() {
				a.state.AgentNoStream = !stream
			}
		})
	})
}

type agentToolSetting struct {
	name   string
	label  func() string
	detail func() string
}

var builtinAgentTools = []agentToolSetting{
	{"run_shell_command", locales.SetAgentToolShell, locales.SetAgentToolShellDetail},
	{"read_file", locales.SetAgentToolReadFile, locales.SetAgentToolReadFileDetail},
	{"write_file", locales.SetAgentToolWriteFile, locales.SetAgentToolWriteFileDetail},
	{"list_dir", locales.SetAgentToolListDir, locales.SetAgentToolListDirDetail},
	{"terminal_screen", locales.SetAgentToolTerminal, locales.SetAgentToolTerminalDetail},
	{"memory", locales.SetAgentToolMemory, locales.SetAgentToolMemoryDetail},
	{"web_fetch", locales.SetAgentToolWeb, locales.SetAgentToolWebDetail},
	{"ask_user", locales.SetAgentToolAsk, locales.SetAgentToolAskDetail},
}

// agentToolSettings lists the built-in tools, each with its own switch.
func (a *App) agentToolSettings(c *ui.Context, pal *palette) {
	note := ""
	switch {
	case a.state.AgentNoTools:
		note = locales.AgentToolsOff()
	default:
		enabled := false
		for _, tool := range builtinAgentTools {
			if !slices.Contains(a.state.AgentDisabledTools, tool.name) {
				enabled = true
				break
			}
		}
		if !enabled {
			note = locales.AgentToolsNone()
		}
	}
	a.settingsGroup(c, pal, locales.AgentBuiltinGroup(), note, func() {
		for _, tool := range builtinAgentTools {
			a.agentToolRow(c, pal, tool)
		}
	})
}

func (a *App) agentToolRow(c *ui.Context, pal *palette, tool agentToolSetting) {
	a.settingRow(c, pal, tool.label(), tool.detail(), func() {
		on := !slices.Contains(a.state.AgentDisabledTools, tool.name)
		sw := toggle(c.Key("agent-tool-"+tool.name), &on, pal)
		if a.state.AgentNoTools {
			sw.Disabled(true)
		}
		if sw.Changed() {
			a.setAgentToolEnabled(tool.name, on)
		}
	})
}

// --- Language ---

// --- About ---

// repoURL is sshgo's source repository.
const repoURL = "https://github.com/rzh0504/sshgo"

func (a *App) aboutPage(c *ui.Context, pal *palette) {
	ui.Column(c).Gap(10).AlignItems(ui.Center).Padding(24, 0).Children(func() {
		ui.Image(c, appIconImage()).Size(64, 64).Label("sshgo")
		ui.Text(c, "sshgo").FontSize(19).FontWeight(650).TextColor(pal.text)
	})
	a.updatesGroup(c, pal)
	a.settingsGroup(c, pal, locales.AboutSource(), "", func() {
		a.settingRow(c, pal, locales.AboutRepository(), "", func() {
			ui.Link(c, "github.com/rzh0504/sshgo", repoURL).FontSize(12.5)
		})
		a.settingRow(c, pal, locales.AboutLicense(), "", func() {
			ui.Link(c, "MIT", repoURL+"/blob/main/LICENSE").FontSize(12.5)
		})
	})
	a.settingsGroup(c, pal, locales.AboutCredits(), "", func() {
		a.creditRow(c, pal, "kero", locales.AboutCreditKero(), "github.com/egoist/kero")
		a.creditRow(c, pal, "MyGo", locales.AboutCreditMygo(), "github.com/egoist/mygo")
		a.creditRow(c, pal, "Ghostty", locales.AboutCreditGhostty(), "github.com/ghostty-org/ghostty")
		a.creditRow(c, pal, "Dashboard Icons", locales.AboutCreditIcons(), "github.com/homarr-labs/dashboard-icons")
	})
}

// creditRow is a project in the About page's credits: its license, and
// where its source is.
func (a *App) creditRow(c *ui.Context, pal *palette, name, license, repo string) {
	a.settingRow(c, pal, name, license, func() {
		ui.Link(c, repo, "https://"+repo).FontSize(12.5)
	})
}

// --- Applying ---

// applySettings makes what the settings window changed the app's: the
// appearance, the themes, the terminal's text and cursor, and the
// language, each applied where it reaches.
func (a *App) applySettings() {
	now := valuesOf(a.state)
	old := a.applied
	if now == old {
		return
	}
	a.applied = now
	a.saveState()

	if old.theme != now.theme {
		setLooks(now.theme)
		light, dark := termThemes()
		for _, rt := range a.runtimes {
			if rt.term != nil {
				rt.term.SetTheme(light, dark)
			}
		}
	}
	if old.fontFamily != now.fontFamily || old.fontSize != now.fontSize || old.lineHeight != now.lineHeight {
		font := a.termFont()
		for _, rt := range a.runtimes {
			if rt.term != nil {
				rt.term.SetFont(font)
			}
		}
	}
	if old.cursor != now.cursor || old.noBlink != now.noBlink {
		seq := []byte(cursorSequence(now.cursor, now.noBlink))
		for _, rt := range a.runtimes {
			if rt.term != nil {
				rt.term.Feed(seq)
			}
		}
	}
	if old.copyOnSelect != now.copyOnSelect {
		for _, rt := range a.runtimes {
			if rt.term != nil {
				rt.term.SetCopyOnSelect(a.termCopyOnSelect())
			}
		}
	}
	if old.appearance != now.appearance {
		mygo.Theme.SetSource(mygo.ThemeSource(now.appearance))
	}
	if old.noVibrancy != now.noVibrancy {
		a.applyVibrancy()
	}
	if old.language != now.language {
		mygo.App.SetLocale(localeTag(now.language))
	}
	if old.closeBehavior != now.closeBehavior {
		a.applyCloseBehavior()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.setWin != nil {
		a.setWin.Invalidate()
	}
}

func cursorSequence(style string, noBlink bool) string {
	n := 1 // a blinking block
	switch style {
	case "bar":
		n = 5
	case "underline":
		n = 3
	}
	if noBlink {
		n++
	}
	return "\x1b[" + strconv.Itoa(n) + " q"
}
