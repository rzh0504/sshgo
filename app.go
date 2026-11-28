package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	kh "sshgo/internal/knownhosts"
	"sshgo/internal/sshagent"
	"sshgo/internal/sshkey"
	"sshgo/internal/sshx"
	"sshgo/internal/store"
	"sshgo/internal/termctl"
	"sshgo/locales"
)

type connState int

const (
	connIdle connState = iota
	connConnecting
	connConnected
	connFailed
	connEnded
)

const (
	defaultSidebar = 268
	minSidebar     = 200
	maxSidebar     = 440

	defaultAgentPanel = 380
	minAgentPanel     = 300
	// maxAgentPanel is the cap until the split's width is known.
	maxAgentPanel      = 560
	maxAgentPanelShare = 0.5
)

// connectAttempt tells whether the app still wants a connection, which a
// user may have cancelled.
type connectAttempt struct {
	cancelled atomic.Bool
}

// hostRuntime is what the app holds of a host while it connects or is
// connected: its terminal, its SSH session, and where it stands.
type hostRuntime struct {
	state      connState
	err        string
	term       *terminal.Terminal
	tap        *sshx.Tap
	ssh        *sshx.Session
	password   string
	passphrase string
	gen        int
	title      string
	attempt    *connectAttempt
	// agentRunning is set while the Agent is typing in the terminal.
	agentRunning bool
	// agentUnknown says a command outlived its wait and may still run.
	agentUnknown bool
	// agentStop ends the wait for a command the user interrupts.
	agentStop chan struct{}
	// integration is set when the shell emits OSC 133 prompt marks.
	integration       bool
	integrationCancel context.CancelFunc
}

// connectAuth is how a connection signs in: with a password, a private
// key or the user's SSH agent.
type connectAuth struct {
	password string
	signer   ssh.Signer
	agent    *sshagent.Agent
}

// App is the app's state. It lives on the main thread; goroutines change
// it through update.
type App struct {
	win         *mygo.Window
	state       store.State
	keys        kh.Store
	runtimes    map[string]*hostRuntime
	handles     map[string]*ui.Handle
	selected    string
	hostSearch  string
	agentSearch string
	searchFocus bool

	editor    *editorState
	groupEdit *groupEditState
	password  *passwordState
	keyPass   *keyPassState
	hostKey   *hostKeyState
	confirm   *confirmState

	chrome        chrome
	sidebarDrag   float32
	agentDrag     float32
	agentRowWidth float32
	agentLock     string
	termLock      ui.Handle
	toast         string
	menuBar       *mygo.Menu
	focusWanted   string
	collapsed     map[string]bool
	dashScroll    ui.ScrollState
	// dashCollapsed is the dashboard's groups, apart from the sidebar's.
	dashCollapsed map[string]bool
	// tabEnter slides the sidebar's list in after its tab changed, toward
	// tabDir: 1 for the Agent, -1 for the hosts.
	tabEnter bool
	tabDir   float32

	tray          *mygo.Tray // the icon in the notification area, while it shows
	quitting      bool       // a quit is on its way: let the windows close
	quitConfirmed bool       // the user answered the quit's question

	setWin  *mygo.Window
	ss      settingsState
	applied settingsValues
	// fontPick is the font the settings show: the system font's label, or
	// the family's name.
	fontPick    string
	openAtLogin bool // the login item, as last read from the system
	updates     updatePrefs

	askMu sync.Mutex // one host key question at a time

	agent        *agentState
	agentDelete  *agentDeleteState
	agentConnect *agentConnectState
	agentAsk     *agentAskState
	providerEdit *providerEditState
}

func newApp() *App {
	a := &App{
		runtimes: map[string]*hostRuntime{},
		handles:  map[string]*ui.Handle{},
		agent:    &agentState{},
	}
	a.agent.list.FollowEnd = true
	a.agent.followEnd = true
	a.agent.md.WrapCode = true
	return a
}

func (a *App) load() {
	s, err := store.Load()
	if err != nil {
		a.toast = err.Error()
	}
	if s.SidebarWidth == 0 {
		s.SidebarWidth = defaultSidebar
	}
	s.SidebarWidth = min(max(s.SidebarWidth, minSidebar), maxSidebar)
	if s.AgentPanelWidth == 0 {
		s.AgentPanelWidth = defaultAgentPanel
	}
	s.AgentPanelWidth = max(s.AgentPanelWidth, minAgentPanel)
	if _, ok := s.Host(s.Selected); !ok {
		s.Selected = ""
		if len(s.Hosts) > 0 {
			s.Selected = s.Hosts[0].ID
		}
	}
	a.state = s
	a.selected = s.Selected
	a.state.Theme = knownTheme(a.state.Theme)
	setLooks(a.state.Theme)
	a.applied = valuesOf(a.state)
	a.loadAgent()
	a.loadAgentProviders()
	if dir, err := store.Dir(); err == nil {
		a.keys = kh.Store{Path: filepath.Join(dir, "known_hosts")}
	}
}

func (a *App) update(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
	}
}

func (a *App) saveState() {
	a.state.Selected = a.selected
	if err := a.state.Save(); err != nil {
		a.toast = err.Error()
	}
}

// recordRecent remembers a host as connected just now.
func (a *App) recordRecent(id string) {
	a.state.RecordRecent(id)
	a.saveState()
}

func (a *App) runtime(id string) *hostRuntime {
	rt := a.runtimes[id]
	if rt == nil {
		rt = &hostRuntime{}
		a.runtimes[id] = rt
	}
	return rt
}

func (a *App) selectedHost() (store.Host, bool) {
	if a.selected == "" {
		return store.Host{}, false
	}
	return a.state.Host(a.selected)
}

func (a *App) selectHost(id string) {
	if a.selected == id {
		a.focusTerminal(id)
		return
	}
	a.selected = id
	a.focusWanted = id
	a.saveState()
	a.updateTitle()
	a.focusTerminal(id)
}

func (a *App) focusTerminal(id string) {
	if h := a.handles[id]; h != nil {
		h.Focus()
	}
}

func (a *App) handleFor(id string) *ui.Handle {
	h := a.handles[id]
	if h == nil {
		h = &ui.Handle{}
		a.handles[id] = h
	}
	return h
}

func (a *App) sidebarWidth() float32 {
	return float32(math.Round(float64(min(max(a.state.SidebarWidth, minSidebar), maxSidebar))))
}

func (a *App) agentPanelWidth() float32 {
	return a.clampAgentPanel(a.state.AgentPanelWidth)
}

// agentPanelMaxWidth is half of the space beside the sidebar, where the
// split's width is known.
func (a *App) agentPanelMaxWidth() float32 {
	if a.agentRowWidth <= 0 {
		return maxAgentPanel
	}
	return max(minAgentPanel, a.agentRowWidth*maxAgentPanelShare)
}

func (a *App) clampAgentPanel(width float32) float32 {
	return float32(math.Round(float64(min(max(width, minAgentPanel), a.agentPanelMaxWidth()))))
}

func (a *App) toggleSidebar() {
	a.state.SidebarHidden = !a.state.SidebarHidden
	a.saveState()
	a.updateSidebarMenu()
	if !a.state.SidebarHidden {
		a.focusWanted = a.selected
		a.focusTerminal(a.selected)
	}
}

func (a *App) updateSidebarMenu() {
	if a.menuBar == nil {
		return
	}
	if item := a.menuBar.ItemByID("sidebar"); item != nil {
		item.SetLabel(a.sidebarMenuLabel())
	}
}

func (a *App) sidebarMenuLabel() string {
	if a.state.SidebarHidden {
		return locales.ToggleShowSidebar()
	}
	return locales.ToggleHideSidebar()
}

func (a *App) updateTitle() {
	if a.win == nil {
		return
	}
	if a.showsDashboard() {
		a.win.SetTitle("sshgo")
		return
	}
	title := "sshgo"
	if h, ok := a.selectedHost(); ok {
		title = h.Name + " — sshgo"
		if rt := a.runtimes[h.ID]; rt != nil && rt.state == connConnected && rt.title != "" {
			title = rt.title + " — " + h.Name
		}
	}
	a.win.SetTitle(title)
}

// showsDashboard reports whether the card holds the dashboard: no shell,
// no connection on its way, and no failure to report.
func (a *App) showsDashboard() bool {
	h, ok := a.selectedHost()
	if !ok {
		return true
	}
	rt := a.runtimes[h.ID]
	if rt == nil {
		return true
	}
	switch rt.state {
	case connConnecting, connFailed:
		return false
	}
	return rt.term == nil || (rt.state != connConnected && rt.state != connEnded)
}

func (a *App) connectedCount() int {
	n := 0
	for _, rt := range a.runtimes {
		if rt.state == connConnected {
			n++
		}
	}
	return n
}

func (a *App) anyDialogOpen() bool {
	return (a.editor != nil && a.editor.open) || (a.groupEdit != nil && a.groupEdit.open) ||
		(a.password != nil && a.password.open) || (a.keyPass != nil && a.keyPass.open) ||
		(a.hostKey != nil && a.hostKey.open) || (a.confirm != nil && a.confirm.open) ||
		(a.agentDelete != nil && a.agentDelete.open) || (a.agentConnect != nil && a.agentConnect.open) ||
		a.agent.bypassConfirm
}

func (a *App) connect(id string) {
	h, ok := a.state.Host(id)
	if !ok {
		return
	}
	rt := a.runtime(id)
	switch rt.state {
	case connConnecting, connConnected:
		a.selectHost(id)
		return
	}
	switch {
	case h.UsesAgent():
		a.connectAgent(h)
	case h.UsesKey():
		a.connectKey(h, rt)
	default:
		a.connectPassword(h, rt)
	}
}

// stopAgentCommand ends a command the Agent typed into a terminal, if one
// is running there.
func stopAgentCommand(rt *hostRuntime) {
	if rt != nil && rt.agentStop != nil {
		close(rt.agentStop)
		rt.agentStop = nil
	}
}

func (a *App) connectAgent(h store.Host) {
	ag, err := sshagent.Dial()
	if err != nil {
		if errors.Is(err, sshagent.ErrUnavailable) {
			a.failConnect(h, locales.ErrorAgentUnavailable())
		} else {
			a.failConnect(h, locales.ErrorAgent(err.Error()))
		}
		return
	}
	signers, err := ag.Signers()
	if err != nil {
		ag.Close()
		a.failConnect(h, locales.ErrorAgent(err.Error()))
		return
	}
	if len(signers) == 0 {
		ag.Close()
		a.failConnect(h, locales.ErrorAgentNoKeys())
		return
	}
	a.beginConnect(h, connectAuth{agent: ag})
}

func (a *App) connectPassword(h store.Host, rt *hostRuntime) {
	pw := rt.password
	if pw == "" && h.SavePassword {
		pw = a.savedSecret(passwordKey(h))
	}
	if pw == "" {
		a.openPassword(h)
		return
	}
	a.beginConnect(h, connectAuth{password: pw})
}

func (a *App) connectKey(h store.Host, rt *hostRuntime) {
	if strings.TrimSpace(h.KeyPath) == "" {
		a.failConnect(h, locales.ErrorKeyRequired())
		return
	}
	passphrase := rt.passphrase
	if passphrase == "" && h.SavePassphrase {
		passphrase = a.savedSecret(passphraseKey(h))
	}
	signer, err := sshkey.Load(h.KeyPath, passphrase)
	if err != nil {
		var pathErr *fs.PathError
		needsPassphrase := errors.Is(err, sshkey.ErrPassphrase) ||
			(passphrase != "" && !errors.As(err, &pathErr))
		if needsPassphrase {
			if passphrase != "" {
				// What was saved no longer opens the key; ask for it again.
				rt.passphrase = ""
				a.forgetSavedPassphrase(h)
			}
			a.openKeyPassphrase(h)
			return
		}
		a.failConnect(h, locales.ErrorKeyLoad(err.Error()))
		return
	}
	rt.passphrase = passphrase
	a.beginConnect(h, connectAuth{signer: signer})
}

// failConnect shows a connection that could not start, with its reason.
func (a *App) failConnect(h store.Host, detail string) {
	a.resetRuntime(h.ID)
	rt := a.runtime(h.ID)
	rt.state = connFailed
	rt.err = detail
	a.selected = h.ID
	a.saveState()
	a.updateTitle()
	a.agentQueuedFailed(h.ID, detail)
}

func (a *App) beginConnect(h store.Host, auth connectAuth) {
	rt := a.runtime(h.ID)
	a.resetRuntime(h.ID)
	rt.gen++
	gen := rt.gen
	attempt := &connectAttempt{}
	rt.attempt = attempt
	rt.state = connConnecting
	rt.err = ""
	rt.password = auth.password
	a.selected = h.ID
	a.focusWanted = h.ID
	a.saveState()
	a.updateTitle()
	go func() {
		cfg := sshx.Config{
			Address:         h.Endpoint(),
			User:            h.User,
			Password:        auth.password,
			Signer:          auth.signer,
			HostKeyCallback: a.hostKeyCallback(h, attempt),
		}
		if auth.agent != nil {
			cfg.Agent = auth.agent
		}
		sess, err := sshx.Connect(context.Background(), cfg)
		if auth.agent != nil {
			auth.agent.Close()
		}
		if err != nil {
			a.update(func() {
				if rt.gen != gen {
					return
				}
				rt.state = connFailed
				rt.err = a.connectError(h, err)
				if errors.Is(err, sshx.ErrAuth) && !h.UsesKey() {
					rt.password = ""
					a.forgetSavedPassword(h)
				}
				a.agentQueuedFailed(h.ID, rt.err)
			})
			return
		}
		var term *terminal.Terminal
		tap := sshx.NewTap(sess, 1<<20)
		light, dark := termThemes()
		term, err = terminal.New(terminal.Options{
			Conn:         tap,
			Font:         a.termFont(),
			Scrollback:   a.state.Scrollback,
			CopyOnSelect: a.termCopyOnSelect(),
			Theme:        light,
			DarkTheme:    dark,
			Cursor:       a.termCursor(),
			NoBlink:      a.state.NoBlink,
			Transparent:  true,
			Padding:      terminal.Padding{X: 16, Y: 6},
			PaddingColor: terminal.PaddingExtend,
			OnTitle: func(title string) {
				a.update(func() {
					if term == nil || rt.term != term {
						return
					}
					rt.title = title
					a.updateTitle()
				})
			},
			OnExit: func(code int) {
				a.update(func() {
					if term == nil || rt.term != term || rt.state == connFailed {
						return
					}
					rt.state = connEnded
					rt.err = locales.ErrorSessionEnded(strconv.Itoa(code))
					rt.ssh = nil
					rt.tap = nil
					rt.agentRunning = false
					rt.agentUnknown = false
					rt.agentStop = nil
					if rt.integrationCancel != nil {
						rt.integrationCancel()
						rt.integrationCancel = nil
					}
					rt.integration = false
				})
			},
		})
		if err != nil {
			sess.Close()
			a.update(func() {
				if rt.gen != gen {
					return
				}
				rt.state = connFailed
				rt.err = locales.ErrorTerminal(err.Error())
				a.agentQueuedFailed(h.ID, rt.err)
			})
			return
		}
		a.update(func() {
			if rt.gen != gen {
				term.Close()
				sess.Close()
				return
			}
			rt.term = term
			rt.tap = tap
			rt.ssh = sess
			rt.err = ""
			go a.watchDisconnect(h, sess, gen)
			select {
			case <-term.Done():
				// The shell ended before its terminal reached the view.
				rt.state = connEnded
				rt.err = locales.ErrorSessionEnded(strconv.Itoa(term.ExitCode()))
				rt.ssh = nil
			default:
				rt.state = connConnected
			}
			if rt.state == connConnected && a.agent.target == "" {
				a.agent.target = h.ID
			}
			if rt.state == connConnected {
				if rt.integrationCancel != nil {
					rt.integrationCancel()
				}
				watchCtx, cancel := context.WithCancel(context.Background())
				rt.integrationCancel = cancel
				rt.integration = false
				go a.watchShellIntegration(h.ID, tap, watchCtx)
			}
			a.recordRecent(h.ID)
			a.updateTitle()
			if !a.agentOpen() {
				a.focusTerminal(h.ID)
			}
			if rt.state == connConnected {
				a.agentQueuedReady(h.ID)
			} else {
				a.agentQueuedFailed(h.ID, rt.err)
			}
		})
	}()
}

// watchDisconnect turns a keepalive failure into visible connection state.
func (a *App) watchDisconnect(h store.Host, sess *sshx.Session, gen int) {
	err, ok := <-sess.Disconnects()
	if !ok || err == nil {
		return
	}
	a.update(func() {
		rt := a.runtimes[h.ID]
		if rt == nil || rt.gen != gen || rt.ssh != sess || rt.state != connConnected {
			return
		}
		rt.state = connFailed
		rt.err = a.connectError(h, err)
		sess.Close()
		a.updateTitle()
	})
}

// watchShellIntegration looks for the first OSC 133 prompt mark the shell
// emits, scanning only each new piece of output so it can wait for the
// whole session without rescanning the scrollback.
func (a *App) watchShellIntegration(hostID string, tap *sshx.Tap, ctx context.Context) {
	var from int64
	pending := ""
	for {
		data, _, end, err := tap.WaitForData(ctx, from)
		if len(data) > 0 {
			text := pending + string(data)
			if termctl.ContainsShellIntegrationMark(text) {
				a.update(func() {
					if rt := a.runtimes[hostID]; rt != nil && rt.tap == tap {
						rt.integration = true
					}
				})
				return
			}
			if len(text) >= termctl.ShellIntegrationCarry {
				pending = text[len(text)-termctl.ShellIntegrationCarry:]
			} else {
				pending = text
			}
			from = end
		}
		if err != nil {
			return
		}
	}
}

// resetRuntime lets go of a host's terminal and session, if it has them,
// and makes any connection still on its way stale.
func (a *App) resetRuntime(id string) {
	rt := a.runtimes[id]
	if rt == nil {
		return
	}
	rt.gen++
	attempt := rt.attempt
	if attempt != nil {
		attempt.cancelled.Store(true)
	}
	term, sess := rt.term, rt.ssh
	rt.term, rt.ssh, rt.tap = nil, nil, nil
	rt.agentRunning = false
	rt.agentUnknown = false
	rt.agentStop = nil
	if rt.integrationCancel != nil {
		rt.integrationCancel()
		rt.integrationCancel = nil
	}
	rt.integration = false
	rt.state = connIdle
	rt.err = ""
	rt.title = ""
	if hk := a.hostKey; hk != nil && hk.attempt == attempt {
		a.answerHostKey(false)
	}
	if term != nil {
		term.Close()
	}
	if sess != nil {
		sess.Close()
	}
}

func (a *App) disconnect(id string) {
	a.resetRuntime(id)
	a.agentQueuedFailed(id, locales.AgentConnectCancelled())
	a.updateTitle()
}

func (a *App) closeAll() {
	a.stopAgent()
	for id := range a.runtimes {
		a.resetRuntime(id)
	}
}

// quitNeedsConfirm reports whether a quit should ask first: the settings
// say so, sessions are open, and this is not the quit the user answered.
func (a *App) quitNeedsConfirm() bool {
	if !a.state.ConfirmQuit || a.quitConfirmed || a.connectedCount() == 0 {
		return false
	}
	return a.win != nil && !a.win.IsDestroyed()
}

// askQuit shows the window and asks before the quit disconnects the
// sessions that are open.
func (a *App) askQuit() {
	a.showWindow()
	a.confirm = &confirmState{open: true, quit: true}
	if a.win != nil {
		a.win.Invalidate()
	}
}

// quitNow quits as the user confirmed, without asking again.
func (a *App) quitNow() {
	a.quitConfirmed = true
	mygo.App.Quit()
}

// connectLast connects the host selected last when sshgo starts, as the
// settings say.
func (a *App) connectLast() {
	if h, ok := a.selectedHost(); ok {
		a.connect(h.ID)
	}
}

func (a *App) connectError(h store.Host, err error) string {
	switch {
	case errors.Is(err, sshx.ErrAuth):
		switch {
		case h.UsesAgent():
			return locales.ErrorAuthAgent()
		case h.UsesKey():
			return locales.ErrorAuthKey()
		}
		return locales.ErrorAuth()
	case errors.Is(err, sshx.ErrHostKeyRejected), errors.Is(err, kh.ErrUnknown), errors.Is(err, kh.ErrChanged):
		return locales.ErrorHostKey()
	default:
		return locales.ErrorNetwork(h.Address(), err.Error())
	}
}

// hostKeyCallback checks the host's key against the keys trusted before,
// and asks the user about one it does not know or that changed.
func (a *App) hostKeyCallback(h store.Host, attempt *connectAttempt) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if attempt.cancelled.Load() {
			return sshx.ErrHostKeyRejected
		}
		if a.keys.Path == "" {
			return fmt.Errorf("sshgo: no known_hosts file")
		}
		err := a.keys.Verify(hostname, key)
		if err == nil {
			return nil
		}
		if !errors.Is(err, kh.ErrUnknown) && !errors.Is(err, kh.ErrChanged) {
			return err
		}
		var known []ssh.PublicKey
		var changed *kh.ChangedError
		if errors.As(err, &changed) {
			known = changed.Known
		}
		if !a.askHostKey(h, hostname, key, known, attempt) {
			return sshx.ErrHostKeyRejected
		}
		if attempt.cancelled.Load() {
			return sshx.ErrHostKeyRejected
		}
		return a.keys.Trust(hostname, key, errors.Is(err, kh.ErrChanged))
	}
}

func (a *App) askHostKey(h store.Host, addr string, key ssh.PublicKey, known []ssh.PublicKey, attempt *connectAttempt) bool {
	a.askMu.Lock()
	defer a.askMu.Unlock()
	answer := make(chan bool, 1)
	a.update(func() {
		a.showWindow()
		a.hostKey = &hostKeyState{open: true, host: h, addr: addr, key: key, known: known, attempt: attempt, answer: answer}
	})
	return <-answer
}

func (a *App) answerHostKey(trust bool) {
	hk := a.hostKey
	if hk == nil {
		return
	}
	a.hostKey = nil
	select {
	case hk.answer <- trust:
	default:
	}
}

func passwordKey(h store.Host) string { return "host-" + h.ID }

func passphraseKey(h store.Host) string { return "key-" + h.ID }

// savedSecret reads a secret the app keeps in the system's credential
// store, "" when there is none.
func (a *App) savedSecret(key string) string {
	b, err := mygo.Secrets.Get(key)
	switch {
	case err == nil:
		return string(b)
	case errors.Is(err, mygo.ErrSecretNotFound), errors.Is(err, errors.ErrUnsupported):
	default:
		a.toast = err.Error()
	}
	return ""
}

// termFont is the terminal's text, as the settings choose it.
func (a *App) termFont() terminal.Font {
	return terminal.Font{Family: a.state.FontFamily, Size: float32(a.state.FontSize), LineHeight: float32(a.state.LineHeight)}
}

func (a *App) termCopyOnSelect() terminal.CopyOnSelect {
	if a.state.CopyOnSelect {
		return terminal.CopyOnSelectClipboard
	}
	return terminal.CopyOnSelectNone
}

// termCursor is the cursor shape the settings choose.
func (a *App) termCursor() terminal.CursorStyle {
	switch a.state.Cursor {
	case "bar":
		return terminal.CursorBar
	case "underline":
		return terminal.CursorUnderline
	}
	return terminal.CursorBlock
}

func (a *App) forgetSavedPassword(h store.Host) {
	_ = mygo.Secrets.Delete(passwordKey(h))
	if idx := a.state.Index(h.ID); idx >= 0 && a.state.Hosts[idx].SavePassword {
		a.state.Hosts[idx].SavePassword = false
		a.saveState()
	}
}

func (a *App) savePassword(h store.Host, password string) bool {
	if err := mygo.Secrets.Set(passwordKey(h), []byte(password)); err != nil {
		a.toast = locales.PasswordSaveFailed(err.Error())
		return false
	}
	return true
}

func (a *App) forgetSavedPassphrase(h store.Host) {
	_ = mygo.Secrets.Delete(passphraseKey(h))
	if idx := a.state.Index(h.ID); idx >= 0 && a.state.Hosts[idx].SavePassphrase {
		a.state.Hosts[idx].SavePassphrase = false
		a.saveState()
	}
}

func (a *App) savePassphrase(h store.Host, passphrase string) bool {
	if err := mygo.Secrets.Set(passphraseKey(h), []byte(passphrase)); err != nil {
		a.toast = locales.PassphraseSaveFailed(err.Error())
		return false
	}
	return true
}
