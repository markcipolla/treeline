package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/markcipolla/treeline/internal/branch"
	"github.com/markcipolla/treeline/internal/config"
	"github.com/markcipolla/treeline/internal/github"
	"github.com/markcipolla/treeline/internal/gitx"
	"github.com/markcipolla/treeline/internal/ide"
	"github.com/markcipolla/treeline/internal/linear"
	"github.com/markcipolla/treeline/internal/tmux"
)

type screen int

const (
	scrMain screen = iota
	scrDetail
	scrManual
	scrTypePick
	scrEditBranch
	scrCreating
	scrDeleteConfirm
	scrAuth
	scrAuthWait
	scrGitHub
	scrSearch
	scrRepoPick
	scrSettings
	scrRepoEdit
)

// repoEntry is a repository treeline operates on.
type repoEntry struct {
	name      string
	path      string
	base      string // ref new branches start from
	setup     string // sh -c hook after worktree creation
	cleanup   string // sh -c hook before worktree removal
	setupPane bool   // run setup in a tab of the shell pane, not headless
}

type Model struct {
	cfg  *config.Config
	root string
	base string // primary repo's base ref

	repos    []repoEntry // primary first, then registered repos
	pendRepo repoEntry   // repo the create flow targets
	repoIdx  int         // cursor in the repo picker

	setupBusy bool // a setup script is running for the new worktree

	// settings: repo registry editor
	settingsIdx int
	setName     string             // entry being edited; "" = adding
	setInputs   [4]textinput.Model // name, path, setup, cleanup
	setPaneOn   bool               // "show setup in a pane" checkbox
	setFocus    int
	agentInput  textinput.Model // the agent command field
	agentEdit   bool            // that field has the keyboard

	zones *zone.Manager

	screen screen
	width  int
	height int

	// the one table: issues grouped by status, worktrees inline
	table table.Model
	refs  []rowRef
	// gridBody is how many rows the grid has room to show. The window over
	// them is gridTop's: the widget scrolls with an offset it never exposes,
	// which left the mouse unable to name the row under the pointer.
	gridBody int

	wts    []gitx.Worktree
	issues []linear.Issue

	// CI status per branch name
	ci      map[string]github.Status
	prs     map[string]github.PR // open pull requests by head branch
	ghToken string
	ghOwner string
	ghRepo  string
	ghOK    bool // origin is a GitHub repo

	filterInput textinput.Model
	filtering   bool // filter input is focused

	viewport    viewport.Model
	detailIssue *linear.Issue

	help    help.Model
	spinner spinner.Model

	loadingWT     bool
	loadingIssues bool
	loadingCI     bool
	authed        bool
	viewer        linear.Viewer
	linearBusy    bool           // a card fetch is in flight (incl. background ticks)
	linearFail    bool           // the most recent fetch failed
	extraIssues   []linear.Issue // cards referenced by worktrees but not assigned
	extraFetching bool

	// create flow
	pendKey     string // issue key like LMAP-142; "" for free-form branches
	pendTitle   string
	typeIdx     int
	branchInput textinput.Model

	// manual entry
	manualInput   textinput.Model
	fetchingIssue bool
	fetchingPR    bool              // a pull request lookup is in flight
	pendPR        *github.PR        // PR the worktree being created is a review of
	agentPrompt   map[string]string // first prompt the agent pane gets, by worktree

	// workspace-wide issue search (live, debounced)
	searchInput   textinput.Model
	searchResults []linear.Issue
	searchSel     int
	searching     bool
	searchSeq     int    // bumped per keystroke; stale ticks/results are dropped
	searchedFor   string // query the current results answer; "" = none yet

	// panel main screen (wide terminals): 0 issues, 1 claude, 2 ide, 3 git,
	// 4 shell
	pane int
	// dragged pane seams: per layout mode, per boundary, cells moved right
	// (bandCols applies them); dragSeam is the boundary a press is holding
	seamDrag  map[int][]int
	dragSeam  int
	hidden    [paneCount]bool // ide, git and shell can be hidden
	dragLastX int
	terms     map[string]*claudeSession // interactive claude per directory
	// the shell pane is tabbed: the shell itself, the repo's setup script
	// when it runs there, and any extra shells opened with ctrl+t
	termTabs    map[string][]*termTab // tabs per directory
	termSel     map[string]int        // active tab per directory
	termScanned map[string]bool       // dirs checked for persisted extra tabs

	// the ide pane: file explorer + editor tabs for the selected worktree
	// (internal/ide, shared with cmd/tide; idepane.go is treeline's seam)
	ide ide.Pane

	diffVP      viewport.Model
	diffRaw     string
	diffFor     string // worktree path the branch diff shows
	loadingDiff bool

	// git pane: file picker, hunk staging, commit log
	gitFor      string    // directory the pane operates on
	gitFreshAt  time.Time // last auto-refresh; throttles claude-driven reloads
	copiedUntil time.Time // "copied" flash after a drag selection
	copiedFrom  int       // and the pane it came from
	// the last left press, to spot the second click of a double click, and
	// whether the press being handled right now is one
	lastPress   time.Time
	lastPressX  int
	lastPressY  int
	dblClick    bool
	gitMode     int
	gitUnstaged []gitx.FileStatus
	gitStaged   []gitx.FileStatus
	gitCol      int // active column: 0 unstaged, 1 staged
	gitSelU     int // per-column selections
	gitSelS     int
	gitScroll   [2]int // per-column view offsets, scrolled by the wheel
	gitDiff     string // colored preview for the selected file
	// gitDiffScroll scrolls that preview on its own, so the wheel over the
	// diff doesn't drag the file lists around with it
	gitDiffScroll int
	gitSel        textSel // mouse text selection over the pane's rendered text
	hunkPath      string
	hunkStaged    bool
	hunkHeader    string
	hunks         []string
	hunkSel       int
	commits       []gitx.Commit
	logRows       []gitx.LogRow // graph display rows; commits plus rails and the divider
	logBaseRef    string        // ref the branch-start divider marks
	commitSel     int
	commitScroll  int    // log list view offset in display rows, scrolled by the wheel
	commitDiff    string // colored patch of the selected commit
	// commitDiffFor is the revision commitDiff was loaded for: while it
	// lags the selection the pane shows a spinner instead of a stale patch
	commitDiffFor    string
	commitDiffScroll int

	// commit form
	commitSubject textinput.Model
	commitBody    textarea.Model
	commitFocus   int // 0 subject, 1 body
	generating    bool

	// delete confirm
	delTarget *gitx.Worktree
	delFocus  int // focused button: 0 remove, 1 remove+branch, 2 cancel
	// delForce is set once git has refused because the worktree is locked:
	// the same modal then asks again, and the buttons break the lock.
	delForce bool
	delErr   error // why the last attempt failed, shown in the modal
	removing bool

	// linear auth
	authInputs [2]textinput.Model
	authFocus  int
	authCancel context.CancelFunc

	// github device flow
	deviceCode *github.DeviceCode
	ghCancel   context.CancelFunc

	createdBranch string
	jumpPath      string
	// pendJump is a worktree to cd into once its setup script finishes:
	// jumping out ends the process, which would kill the script mid-run.
	pendJump string
	// pendSelect is a worktree we want selected but which the worktree list
	// hasn't caught up with yet (a just-created one); worktreesMsg retries it.
	pendSelect string
	// the previous run's place, being restored: restore waits for the first
	// worktree list, restoreIDE for the pane sync that follows the selection.
	restore    *uiState
	restoreIDE *ide.State
	err        error
}

func New(cfg *config.Config, root string) Model {
	styles := tableStyles(false)

	t := table.New(
		table.WithColumns([]table.Column{
			{Title: "KEY", Width: 10},
			{Title: "TITLE", Width: 40},
			{Title: "PRIORITY", Width: 8},
			{Title: "ASSIGNEE", Width: 14},
			{Title: "WORKTREE", Width: 24},
			{Title: "GIT", Width: 10},
			{Title: "CI", Width: 3},
		}),
		table.WithFocused(true),
	)
	t.SetStyles(styles)

	newInput := func(placeholder string) textinput.Model {
		ti := textinput.New()
		ti.CharLimit = 200
		ti.Prompt = "❯ "
		ti.PromptStyle = cursorStyle
		ti.Placeholder = placeholder
		return ti
	}

	filterInput := newInput("type to filter…")
	filterInput.Prompt = "/ "

	searchInput := newInput("text, state:review, @name…")
	// ghost-text completion à la the bubbletea autocomplete example:
	// tab accepts, fed from live results as they arrive
	searchInput.ShowSuggestions = true

	authInputs := [2]textinput.Model{
		newInput("OAuth client ID"),
		newInput("OAuth client secret (optional)"),
	}
	authInputs[1].EchoMode = textinput.EchoPassword

	setInputs := [4]textinput.Model{
		newInput("repo name, e.g. monorepo"),
		newInput("/path/to/primary/checkout"),
		newInput("optional setup script"),
		newInput("optional cleanup script"),
	}

	agentInput := newInput(config.DefaultAgent)

	commitSubject := newInput("summary of the change…")
	commitBody := textarea.New()
	commitBody.Placeholder = "longer description (optional)…"
	commitBody.ShowLineNumbers = false
	commitBody.CharLimit = 0

	ghOwner, ghRepo, ghOK := github.RepoFromRemote(root)

	repos := buildRepos(cfg, root)

	// the ide pane marks its clickable rows through the app's zone manager,
	// so the two share one
	zones := zone.New()

	return Model{
		restore:       loadUIState(root),
		cfg:           cfg,
		root:          root,
		base:          repos[0].base,
		repos:         repos,
		pendRepo:      repos[0],
		zones:         zones,
		table:         t,
		ci:            map[string]github.Status{},
		prs:           map[string]github.PR{},
		ghToken:       github.Token(cfg.GitHub.Token),
		ghOwner:       ghOwner,
		ghRepo:        ghRepo,
		ghOK:          ghOK,
		filterInput:   filterInput,
		searchInput:   searchInput,
		setInputs:     setInputs,
		agentInput:    agentInput,
		commitSubject: commitSubject,
		commitBody:    commitBody,
		ide:           ide.New(zones, cfg.Icons()),
		seamDrag:      map[int][]int{},
		dragSeam:      -1,
		hidden:        hiddenPanes(cfg),
		terms:         map[string]*claudeSession{},
		agentPrompt:   map[string]string{},
		termTabs:      map[string][]*termTab{},
		termSel:       map[string]int{},
		termScanned:   map[string]bool{},
		diffVP:        viewport.New(0, 0),
		viewport:      viewport.New(0, 0),
		help:          help.New(),
		spinner:       spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(okStyle)),
		branchInput:   newInput(""),
		manualInput:   newInput("LMAP-142, a/full/branch-name or #123"),
		authInputs:    authInputs,
		loadingWT:     true,
		loadingIssues: cfg.Linear.Token().Usable(),
		linearBusy:    cfg.Linear.Token().Usable(),
		authed:        cfg.Linear.Token().Usable(),
	}
}

// buildRepos resolves the operating set: the repo treeline was launched in
// first, then every other registered repo that still exists.
func buildRepos(cfg *config.Config, root string) []repoEntry {
	repos := []repoEntry{{name: filepath.Base(root), path: root, base: gitx.DefaultBase(root)}}
	names := make([]string, 0, len(cfg.Repos))
	for n := range cfg.Repos {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		rc := cfg.Repos[n]
		if rc.Path == root {
			repos[0].name, repos[0].setup, repos[0].cleanup = n, rc.Setup, rc.Cleanup
			repos[0].setupPane = rc.SetupPane
			continue
		}
		if _, err := gitx.RepoRoot(rc.Path); err != nil {
			continue
		}
		repos = append(repos, repoEntry{
			name: n, path: rc.Path, base: gitx.DefaultBase(rc.Path),
			setup: rc.Setup, cleanup: rc.Cleanup, setupPane: rc.SetupPane,
		})
	}
	return repos
}

// multiRepo reports whether treeline is operating on more than one repo. The
// table carries a REPO column only then — with a single repo every row would
// say the same thing.
func (m Model) multiRepo() bool { return len(m.repos) > 1 }

// repoFor finds the entry owning a primary checkout path.
func (m Model) repoFor(root string) repoEntry {
	for _, r := range m.repos {
		if r.path == root {
			return r
		}
	}
	return repoEntry{name: filepath.Base(root), path: root, base: "HEAD"}
}

// syncExtras fetches cards referenced by worktree branches that aren't in
// the assigned list. all=true also refreshes ones already fetched.
func (m *Model) syncExtras(all bool) tea.Cmd {
	if !m.authed || m.extraFetching {
		return nil
	}
	known := map[string]bool{}
	for _, is := range m.issues {
		known[is.Identifier] = true
	}
	if !all {
		for _, is := range m.extraIssues {
			known[is.Identifier] = true
		}
	}
	var keys []string
	seen := map[string]bool{}
	for _, wt := range m.wts {
		if k := m.wtKey(wt); k != "" && !known[k] && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	m.extraFetching = true
	return fetchExtraIssuesCmd(m.cfg, keys)
}

// loadWorktrees lists worktrees across every operating repo.
func (m Model) loadWorktrees() tea.Cmd {
	paths := make([]string, len(m.repos))
	for i, r := range m.repos {
		paths[i] = r.path
	}
	return loadWorktreesCmd(paths)
}

// JumpPath is the worktree path the user chose to jump into, if any.
func (m Model) JumpPath() string { return m.jumpPath }

// Close shuts down any embedded sessions the panes started.
// Close shuts the embedded panes down on the way out. Persisted (tmux-backed)
// sessions are only detached, so the claude running in them keeps its context
// and the next launch attaches straight back to it. The user's place is
// written out too, for the next launch to restore.
func (m Model) Close() {
	m.saveUIState()
	for _, s := range m.terms {
		s.close()
	}
	for _, tabs := range m.termTabs {
		for _, t := range tabs {
			if t.sess != nil {
				t.sess.close()
			}
		}
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick, m.loadWorktrees(), issuesTickCmd()}
	if m.cfg.Linear.Token().Usable() {
		cmds = append(cmds, loadIssuesCmd(m.cfg))
	}
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, m.syncPanes()

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case worktreesMsg:
		m.loadingWT = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.wts = msg.wts
		m.refreshRows()
		var focus tea.Cmd
		if pend := m.pendSelect; pend != "" {
			m.pendSelect = ""
			if m.selectWorktree(pend) {
				var mm tea.Model
				mm, focus = m.focusPane(paneClaude)
				m = mm.(Model)
			}
		}
		// the first list is the moment the previous run's place can come
		// back: the row it was on, the pane it was in — the ide follows once
		// syncPanes points it at the selection. An explicit pendSelect wins.
		if r := m.restore; r != nil {
			m.restore = nil
			if focus == nil && r.Selected != "" && m.selectWorktree(r.Selected) {
				m.restoreIDE = &r.IDE
				if m.paneEnabled(r.Pane) {
					var mm tea.Model
					mm, focus = m.focusPane(r.Pane)
					m = mm.(Model)
				}
			}
		}
		if !m.paneEnabled(m.pane) {
			mm, _ := m.focusPane(paneIssues)
			m = mm.(Model)
		}
		return m, tea.Batch(m.maybeLoadCI(), m.syncPanes(), m.syncExtras(false), focus)

	case issuesTickMsg:
		// silent background refresh of the cards, re-armed every 30s
		cmds := []tea.Cmd{issuesTickCmd()}
		if m.authed {
			m.linearBusy = true
			cmds = append(cmds, loadIssuesCmd(m.cfg))
		}
		return m, tea.Batch(cmds...)

	case issuesMsg:
		m.linearBusy = false
		m.linearFail = msg.err != nil
		if msg.err != nil {
			// only surface failures the user asked for; background
			// refreshes retry in 30s anyway
			if m.loadingIssues {
				m.err = msg.err
			}
			m.loadingIssues = false
			return m, nil
		}
		m.loadingIssues = false
		m.viewer = msg.viewer
		m.issues = msg.issues
		m.refreshRows()
		// the rows just moved under the cursor; the panes follow the selection
		return m, tea.Batch(m.syncExtras(true), m.syncPanes())

	case ciMsg:
		m.loadingCI = false
		for b, s := range msg.statuses {
			m.ci[b] = s
		}
		for b, pr := range msg.prs {
			m.prs[b] = pr
		}
		m.refreshRows()
		// PR titles can name cards the branches don't
		return m, tea.Batch(m.syncPanes(), m.syncExtras(false))

	case searchDebounceMsg:
		if msg.seq != m.searchSeq || m.screen != scrSearch {
			return m, nil // superseded by a newer keystroke
		}
		q := strings.TrimSpace(m.searchInput.Value())
		if len(q) < 2 {
			m.searchResults = nil
			m.searchedFor = ""
			return m, nil
		}
		m.searching = true
		m.searchedFor = q
		return m, searchIssuesCmd(m.cfg, q, msg.seq)

	case searchMsg:
		if msg.seq != m.searchSeq {
			return m, nil // answer to an outdated query
		}
		m.searching = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.searchResults = msg.issues
		if m.searchSel >= len(m.searchResults) {
			m.searchSel = 0
		}
		sugs := make([]string, 0, len(msg.issues)*2)
		for _, is := range msg.issues {
			sugs = append(sugs, is.Title, is.Identifier)
		}
		m.searchInput.SetSuggestions(sugs)
		return m, nil

	case ide.GrepMsg:
		m.ide.ApplyGrep(msg)
		return m, nil
	case ide.GutterMsg:
		m.ide.ApplyGutter(msg)
		return m, nil
	case ide.ChangedMsg:
		// the pane changed the worktree (a save, a new file, …): the git
		// pane exists to show exactly that kind of edit
		return m, m.reloadGit()

	case gitStatusMsg:
		if msg.dir != m.gitFor {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.gitUnstaged, m.gitStaged = splitStatus(msg.files)
		m.clampGitSel()
		return m, m.loadSelectedFileDiff()

	case gitLogMsg:
		if msg.dir != m.gitFor {
			return m, nil
		}
		if msg.err == nil {
			m.commits = msg.commits
			m.logRows = msg.rows
			m.logBaseRef = msg.baseRef
			if m.commitSel >= len(m.commits) {
				m.commitSel = 0
			}
			m.revealCommitSel()
			return m, m.loadSelectedCommitDiff()
		}
		return m, nil

	case gitFileDiffMsg:
		fs, staged, ok := m.selectedGitFile()
		if msg.dir != m.gitFor || !ok || fs.Path != msg.path || staged != msg.staged {
			return m, nil // selection moved on
		}
		diff := msg.diff
		if msg.err != nil {
			diff = errStyle.Render("✗ " + msg.err.Error())
		}
		if diff != m.gitDiff {
			m.gitDiff, m.gitDiffScroll = diff, 0
		}
		return m, nil

	case gitCommitDiffMsg:
		if msg.dir != m.gitFor || m.selectedCommit() != msg.rev {
			return m, nil // selection moved on
		}
		diff := msg.diff
		if msg.err != nil {
			diff = errStyle.Render("✗ " + msg.err.Error())
		}
		m.commitDiff, m.commitDiffFor, m.commitDiffScroll = diff, msg.rev, 0
		return m, nil

	case gitCommitMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.commitSubject.SetValue("")
		m.commitBody.SetValue("")
		m.closeCommitForm()
		return m, tea.Batch(m.reloadGit(), m.loadWorktrees())

	case genCommitMsg:
		m.generating = false
		if msg.dir != m.gitFor || m.gitMode != gitModeCommit {
			return m, nil // form was closed meanwhile
		}
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.commitSubject.SetValue(msg.subject)
		m.commitBody.SetValue(msg.body)
		return m, nil

	case diffMsg:
		m.loadingDiff = false
		if msg.path != m.diffFor {
			return m, nil // selection moved on; stale diff
		}
		if msg.err != nil {
			m.diffRaw = errStyle.Render("✗ " + msg.err.Error())
		} else {
			m.diffRaw = msg.diff
		}
		m.setDiffContent()
		return m, nil

	case tabsFoundMsg:
		tabs := m.termTabs[msg.dir]
		if len(tabs) == 0 {
			return m, nil // the pane moved on before the scan came back
		}
		for _, k := range msg.kinds {
			if findTab(tabs, k) == nil {
				tabs = addShellTab(tabs, &termTab{kind: k})
			}
		}
		m.termTabs[msg.dir] = tabs
		return m, nil

	case claudeTermMsg:
		s := msg.s
		if m.terms[s.dir] != s && !m.ownsTermTab(s) {
			return m, nil // session was replaced or closed
		}
		cmds := []tea.Cmd{waitClaudeTerm(s)} // re-arm; the view reads the vt directly
		// claude and shell commands edit files; keep the git pane current.
		// Throttled, not debounced — claude's UI animates continuously.
		if s.dir == m.gitFor && time.Since(m.gitFreshAt) > 3*time.Second {
			m.gitFreshAt = time.Now()
			cmds = append(cmds, m.reloadGit(), m.loadSelectedFileDiff(), m.loadWorktrees())
			if s.dir == m.ide.Dir() {
				// the ide pane follows the same edits: the tree re-reads,
				// clean buffers reload, dirty ones are marked stale
				cmds = append(cmds, m.ide.RefreshDisk()...)
			}
		}
		return m, tea.Batch(cmds...)

	case extraIssuesMsg:
		m.extraFetching = false
		byID := map[string]linear.Issue{}
		for _, is := range m.extraIssues {
			byID[is.Identifier] = is
		}
		for _, is := range msg.issues {
			byID[is.Identifier] = is
		}
		// keep only cards a worktree still references
		m.extraIssues = m.extraIssues[:0]
		seen := map[string]bool{}
		for _, wt := range m.wts {
			k := m.wtKey(wt)
			if is, ok := byID[k]; ok && !seen[k] {
				seen[k] = true
				m.extraIssues = append(m.extraIssues, is)
			}
		}
		m.refreshRows()
		return m, m.syncPanes()

	case issueFetchedMsg:
		m.fetchingIssue = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.startCreateFlow(*msg.issue)
		return m, nil

	case createdMsg:
		if msg.err != nil {
			m.err = msg.err
			if m.pendPR != nil {
				m.pendPR = nil
				m.screen = scrManual
			} else {
				m.screen = scrEditBranch
			}
			return m, nil
		}
		m.createdBranch = msg.branchName
		m.loadingWT = true
		cmds := []tea.Cmd{m.loadWorktrees()}
		if repo := m.repoFor(msg.root); repo.setup != "" {
			if repo.setupPane {
				// the tab comes to the front with its banner up: the script
				// runs where it can be watched, once it is asked for
				m.showSetupTab(msg.path)
			} else {
				m.setupBusy = true
				cmds = append(cmds, runSetupCmd(repo.setup, msg.path,
					scriptEnv(repo.name, msg.path, msg.branchName, m.pendKey)))
			}
		}
		if pr := m.pendPR; pr != nil {
			m.pendPR = nil
			m.agentPrompt[msg.path] = reviewPrompt(*pr)
		}
		// straight in: the worktree itself is the confirmation. A headless
		// setup script is the exception in the table layout, where going in
		// means exiting the app — that waits for scriptDoneMsg.
		if m.setupBusy && !m.threePane() {
			m.pendJump = msg.path
			m.screen = scrCreating
			return m, tea.Batch(cmds...)
		}
		mm, cmd := m.openWorktree(msg.path)
		m = mm.(Model)
		return m, tea.Batch(append(cmds, cmd)...)

	case prFoundMsg:
		m.fetchingPR = false
		if msg.err != nil {
			m.err = msg.err
			m.screen = scrManual
			return m, nil
		}
		m.pendKey, m.pendTitle = "", ""
		// known now, so the row shows its PR and card before CI next polls
		m.prs[msg.pr.HeadRefName] = *msg.pr
		if wt := m.worktreeForBranch(msg.pr.HeadRefName); wt != nil {
			// already checked out: open it and ask for the review there
			m.agentPrompt[wt.Path] = reviewPrompt(*msg.pr)
			wt.Review = true
			root, b := m.repoRoot(wt), wt.Branch
			m.refreshRows()
			mm, cmd := m.openWorktree(wt.Path)
			return mm, tea.Batch(cmd, func() tea.Msg { _ = gitx.MarkReview(root, b); return nil })
		}
		m.pendPR = msg.pr
		m.screen = scrCreating
		return m, reviewWorktreeCmd(m.pendRepo.path, *msg.pr)

	case scriptDoneMsg:
		m.setupBusy = false
		if msg.err != nil {
			m.err = fmt.Errorf("setup script: %v — %s", msg.err, lastLine(msg.out))
			// the error is worth seeing before leaving for the shell
			m.pendJump, m.screen = "", scrMain
			return m, nil
		}
		if p := m.pendJump; p != "" {
			m.pendJump = ""
			return m.jumpTo(p)
		}
		return m, nil

	case removedMsg:
		m.removing = false
		if msg.err != nil {
			m.delErr = msg.err
			// A failed removal is the one time the modal comes up: it explains
			// what went wrong and offers the attempt again. A lock escalates —
			// forcing breaks it, and that deserves its own warning.
			if errors.Is(msg.err, gitx.ErrLocked) && !m.delForce && m.delTarget != nil {
				m.delForce, m.delFocus = true, 2 // default to cancel
			} else {
				m.err = msg.err
				m.delFocus = 2
			}
			if m.delTarget != nil {
				m.screen = scrDeleteConfirm
			}
			return m, nil
		}
		if msg.warn != "" {
			m.err = errors.New(msg.warn)
		}
		m.delTarget, m.delForce, m.delErr = nil, false, nil
		m.screen = scrMain
		m.loadingWT = true
		return m, m.loadWorktrees()

	case authDoneMsg:
		m.authCancel = nil
		if m.screen != scrAuthWait {
			return m, nil // user backed out; ignore the late result
		}
		if msg.err != nil {
			m.err = msg.err
			m.screen = scrMain
			return m, nil
		}
		m.cfg.Linear.SetToken(msg.token)
		if err := m.cfg.Save(); err != nil {
			m.err = err
		}
		m.authed = true
		m.loadingIssues = true
		m.linearBusy = true
		m.screen = scrMain
		return m, loadIssuesCmd(m.cfg)

	case deviceCodeMsg:
		if m.screen != scrGitHub {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err
			m.screen = scrMain
			return m, nil
		}
		m.deviceCode = msg.dc
		_ = openBrowser(msg.dc.VerificationURI)
		return m, pollDeviceTokenCmd(m.ghCtx(), m.ghClientID(), msg.dc)

	case ghTokenMsg:
		m.ghCancel = nil
		if m.screen != scrGitHub {
			return m, nil
		}
		m.deviceCode = nil
		if msg.err != nil {
			m.err = msg.err
			m.screen = scrMain
			return m, nil
		}
		m.cfg.GitHub.Token = msg.token
		if err := m.cfg.Save(); err != nil {
			m.err = err
		}
		m.ghToken = msg.token
		m.screen = scrMain
		return m, m.maybeLoadCI()

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

// ghCtx returns a fresh cancellable context for the device flow, replacing
// any previous one.
func (m *Model) ghCtx() context.Context {
	if m.ghCancel != nil {
		m.ghCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.ghCancel = cancel
	return ctx
}

func (m Model) ghClientID() string {
	if m.cfg.GitHub.ClientID != "" {
		return m.cfg.GitHub.ClientID
	}
	return github.DefaultClientID
}

func (m Model) maybeLoadCI() tea.Cmd {
	if !m.ghOK || m.ghToken == "" || len(m.wts) == 0 {
		return nil
	}
	branches := make([]string, 0, len(m.wts))
	for _, wt := range m.wts {
		// the detected GitHub remote belongs to the primary repo only
		if wt.Branch != "" && wt.Root == m.root {
			branches = append(branches, wt.Branch)
		}
	}
	return loadCICmd(m.ghToken, m.ghOwner, m.ghRepo, branches)
}

func (m *Model) resize() {
	w := m.width - docStyle.GetHorizontalFrameSize()
	h := m.height - docStyle.GetVerticalFrameSize() - 4 // header, filter, help
	if h < 3 {
		h = 3
	}
	if w < 40 {
		w = 40
	}

	// the grid's chrome follows focus, and focus changes come through here
	m.table.SetStyles(tableStyles(m.gridFocused()))

	l := m.layout()
	if m.threePane() {
		// the grid is the pane: only the top border, the title and the
		// title rule sit above it
		m.setTableLayout(l.issues.w, l.issues.h-2)
		// each pane's inner grid: borders + pane title + title rule
		for _, t := range m.terms {
			t.resize(l.claude.w-3, l.claude.h-4)
		}
		for _, tabs := range m.termTabs {
			for _, t := range tabs {
				if t.sess != nil {
					// the tab row — and the setup tab's banner — sit above
					// the terminal grid
					rows := l.term.h - 4 - tabBarH
					if t.kind == "setup" {
						rows -= setupBannerH
					}
					t.sess.resize(l.term.w-3, rows)
				}
			}
		}
		m.diffVP.Width = l.git.w - 2
		m.diffVP.Height = l.git.h - 4 - tabBarH
		// the ide editor is drawn by the pane itself and never resizes; the
		// pane's content box and its ask-line follow the pane's width
		m.ide.SetSize(l.ide.w-4, l.ide.h-4)
		m.ide.SetInputWidth(l.ide.w - 8)
		m.commitSubject.Width = l.git.w - 10
		m.commitBody.SetWidth(l.git.w - 6)
		bh := l.git.h - 13 - tabBarH
		if bh < 3 {
			bh = 3
		}
		m.commitBody.SetHeight(bh)
		m.setDiffContent()
	} else {
		m.setTableLayout(l.issues.w, l.issues.h)
	}

	m.viewport.Width = w
	m.viewport.Height = h + 2
	if m.detailIssue != nil {
		m.viewport.SetContent(renderIssueDetail(*m.detailIssue, w))
	}

	m.help.Width = w
	inputW := w - 4
	if inputW > 80 {
		inputW = 80
	}
	m.filterInput.Width = inputW
	m.searchInput.Width = inputW
	for i := range m.setInputs {
		m.setInputs[i].Width = inputW
	}
	m.agentInput.Width = inputW
	m.branchInput.Width = inputW
	m.manualInput.Width = inputW
	for i := range m.authInputs {
		m.authInputs[i].Width = inputW
	}
}

// tableStyles is the issue grid's styling. Its chrome — the header labels and
// the rule under them — takes the accent with the pane border when the list
// has focus, so the whole grid reads as the focused panel rather than a grey
// table inside a green box.
func tableStyles(focused bool) table.Styles {
	chrome := subtle
	if focused {
		chrome = accent
	}
	s := table.DefaultStyles()
	s.Header = s.Header.Bold(true).Foreground(chrome).
		BorderStyle(headerDivider).BorderForeground(chrome).
		BorderLeft(true).BorderBottom(true)
	// No BorderForeground on the cells: a colored divider embeds an ANSI reset
	// that would cut the Selected row's band off at the first "│". Dividers on
	// unselected rows are tinted in tableGrid instead.
	s.Cell = s.Cell.BorderStyle(cellDivider).BorderLeft(true)
	s.Selected = s.Selected.Foreground(accent).Bold(true).Background(selBg)
	return s
}

// gridFocused reports whether the issues grid should wear the accent. On a
// narrow terminal the table is the whole screen and there is no other pane to
// hold focus, so it stays subtle there.
func (m Model) gridFocused() bool { return m.threePane() && m.pane == paneIssues }

// gridChrome styles the grid's own lines: the cell dividers, the group
// dividers and the filler below the rows.
func (m Model) gridChrome() lipgloss.Style {
	if m.gridFocused() {
		return okStyle
	}
	return metaStyle
}

// setTableLayout sizes the issue table's columns for the given width. Columns
// are shed as the space shrinks, least useful first: PR, ASSIGNEE, then REPO
// (whose worktree path names the repo anyway), then WORKTREE (the pane titles
// name the directory), then PRIORITY, and CI last. KEY, TITLE and GIT stay
// whatever happens — they are what makes a row worth reading. A zero width
// hides a column outright, which the table widget and the frame drawing in
// renderTable both honour.
// repoColWidth is REPO's width: only as wide as the names it holds, since
// repo names are short and the space is better spent on TITLE. Zero with a
// single repo, when the column is out of the set entirely.
func (m Model) repoColWidth() int {
	if !m.multiRepo() {
		return 0
	}
	w := lipgloss.Width("REPO")
	for _, r := range m.repos {
		if n := lipgloss.Width(r.name); n > w {
			w = n
		}
	}
	if w > repoMax {
		w = repoMax
	}
	return w
}

// gridFullWidth is the width at which the grid sheds nothing: every column
// present, TITLE and WORKTREE at their targets rather than their floors. The
// issues column grows to this when it takes focus in a column layout.
func (m Model) gridFullWidth() int {
	total := colKeyW + colGitW + titleWant + 3*gridPad
	for _, x := range []int{colAsgW, m.repoColWidth(), colPriW, wtWant, colPrW, colCiW} {
		if x > 0 {
			total += x + gridPad
		}
	}
	return total + 1 // the right edge setTableLayout budgets for
}

func (m *Model) setTableLayout(w, h int) {
	pad := gridPad
	w-- // renderTable appends a right edge to every row
	keyW, priW, gitW, ciW, prW := colKeyW, colPriW, colGitW, colCiW, colPrW
	repoW := m.repoColWidth()
	asgW, wtW := colAsgW, wtMin

	// used is the whole grid's width with TITLE at t: the columns that are
	// always there, plus each optional one and its divider and padding
	used := func(t int) int {
		total := keyW + gitW + t + 3*pad
		for _, x := range []int{asgW, repoW, priW, wtW, prW, ciW} {
			if x > 0 {
				total += x + pad
			}
		}
		return total
	}
	// shed columns until the row fits with TITLE at its floor
	for _, drop := range []*int{&prW, &asgW, &repoW, &wtW, &priW, &ciW} {
		if used(titleMin) <= w {
			break
		}
		*drop = 0
	}
	if wtW > 0 {
		if want := w * 22 / 100; want > wtW {
			wtW = want // as wide as the paths it holds, given the room
		}
	}
	// a narrow grid keeps shedding: a title truncated to a dozen columns
	// tells you nothing, while the worktree path is in the pane titles and
	// the priority is already in the row order
	if w < narrowGrid {
		for _, drop := range []*int{&wtW, &priW} {
			if used(titleWant) <= w {
				break
			}
			*drop = 0
		}
	}

	titleW := w - used(0) // TITLE takes whatever is left over
	if titleW < titleMin {
		// give TITLE its floor back out of WORKTREE so the frame still fits
		if wtW > 0 {
			wtW -= titleMin - titleW
			if wtW < wtMin {
				wtW = wtMin
			}
		}
		titleW = titleMin
	}
	// hiding REPO hands the repo name back to the worktree cell, so rows built
	// under the old column set have to be rebuilt
	hadRepo := m.repoColumnVisible()

	columns := []table.Column{
		{Title: "KEY", Width: keyW},
	}
	if m.multiRepo() {
		columns = append(columns, table.Column{Title: "REPO", Width: repoW})
	}
	columns = append(columns,
		table.Column{Title: "TITLE", Width: titleW},
		table.Column{Title: "PRIORITY", Width: priW},
		table.Column{Title: "ASSIGNEE", Width: asgW},
		table.Column{Title: "WORKTREE", Width: wtW},
		table.Column{Title: "GIT", Width: gitW},
		table.Column{Title: "PR", Width: prW},
		table.Column{Title: "CI", Width: ciW},
	)
	m.table.SetColumns(columns)
	if m.repoColumnVisible() != hadRepo && len(m.refs) > 0 {
		m.refreshRows()
	}
	m.table.SetWidth(w)
	// the frame around the grid and the header with its rule inside it
	m.gridBody = h - 4
	if m.gridBody < 1 {
		m.gridBody = 1 // a strip this short is collapsed to a single line anyway
	}
	m.fitTableHeight()
}

// fitTableHeight keeps the widget tall enough to render every row at once.
// Left to scroll on its own, the table clips to a viewport offset it never
// exposes — the mouse couldn't tell which row a click landed on, and a cursor
// moved by SetCursor could slip below the fold. Instead the widget renders
// everything and tableGrid shows the gridTop window.
func (m *Model) fitTableHeight() {
	n := len(m.table.Rows())
	if n < 1 {
		n = 1
	}
	// SetHeight measures the header and its rule out of what it is given
	m.table.SetHeight(n + 2)
}

// gridTop is the first row of the window the grid shows: the cursor row sits
// mid-window, pinned at the list's ends. A pure function of the cursor, so
// the mouse handlers recompute exactly what the last render showed.
func (m Model) gridTop() int {
	n, h := len(m.refs), m.gridBody
	if h <= 0 || n <= h {
		return 0
	}
	top := m.table.Cursor() - h/2
	if lim := n - h; top > lim {
		top = lim
	}
	if top < 0 {
		top = 0
	}
	return top
}

// refreshRows rebuilds the table: issues grouped by status (active work
// first), each with its worktree when one exists, then remaining worktrees.
// showIssue decides whether a card belongs in the issues column. Someone
// else's card earns its place only while a worktree holds it — a review or a
// hand-off you are actually working on — and loses it when that worktree
// goes. Unassigned cards are nobody else's, so they stay.
//
// The check is on wt rather than on the raw worktree list: wt is the one the
// column would draw, so a primary or prunable checkout does not count as
// still working on it.
func showIssue(is linear.Issue, wt *gitx.Worktree) bool {
	return wt != nil || is.Assignee == "" || is.AssigneeIsMe
}

func (m *Model) refreshRows() {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))

	// assigned cards plus ones worktrees reference (e.g. PR reviews)
	all := make([]linear.Issue, 0, len(m.issues)+len(m.extraIssues))
	all = append(all, m.issues...)
	assigned := make(map[string]bool, len(m.issues))
	for _, is := range m.issues {
		assigned[is.Identifier] = true
	}
	for _, is := range m.extraIssues {
		if !assigned[is.Identifier] {
			all = append(all, is)
		}
	}

	// link worktrees to issues via the issue key in the branch name
	issueKeys := make(map[string]bool, len(all))
	for _, is := range all {
		issueKeys[is.Identifier] = true
	}
	linked := map[string]*gitx.Worktree{}
	var spare []*gitx.Worktree
	for i := range m.wts {
		wt := &m.wts[i]
		k := m.wtKey(*wt)
		if !wt.IsPrimary && !wt.Prunable && k != "" && issueKeys[k] && linked[k] == nil {
			linked[k] = wt
		} else {
			spare = append(spare, wt)
		}
	}

	// group issues by state name, ordered by state type
	type group struct {
		name   string
		rank   int
		issues []*linear.Issue
	}
	var groups []*group
	byName := map[string]*group{}
	var reviewing []*linear.Issue // cards whose worktree reviews someone's PR
	for i := range all {
		is := &all[i]
		wt := linked[is.Identifier]
		if !showIssue(*is, wt) {
			continue
		}
		if q != "" && !strings.Contains(issueHaystack(*is, wt, m.root), q) {
			continue
		}
		if wt != nil && wt.Review {
			reviewing = append(reviewing, is)
			continue
		}
		g := byName[is.State]
		if g == nil {
			g = &group{name: is.State, rank: stateRank(is.StateType)}
			byName[is.State] = g
			groups = append(groups, g)
		}
		g.issues = append(g.issues, is)
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].rank < groups[b].rank })
	// within a group: urgent → low, unprioritized last, updatedAt preserved
	prio := func(p int) int {
		if p == 0 {
			return 5
		}
		return p
	}
	for _, g := range groups {
		is := g.issues
		sort.SliceStable(is, func(a, b int) bool { return prio(is[a].Priority) < prio(is[b].Priority) })
	}

	var rows []table.Row
	var refs []rowRef
	// row assembles cells in column order, dropping REPO when the column is
	// not in the set — renderRow indexes the columns per cell
	row := func(key, title, pri, asg, repo, wt, git, pr, ci string) table.Row {
		r := table.Row{key}
		if m.multiRepo() {
			r = append(r, repo)
		}
		return append(r, title, pri, asg, wt, git, pr, ci)
	}
	header := func(title string) {
		// plain text: styled cells break the table's width-based truncation
		rows = append(rows, row("", "▸ "+title, "", "", "", "", "", "", ""))
		refs = append(refs, rowRef{kind: rowHeader})
	}

	issueRow := func(is *linear.Issue) (table.Row, rowRef) {
		wt := linked[is.Identifier]
		wtCell, gitCell, prCell, ciCell := "", "", "", ""
		if wt != nil {
			wtCell = m.wtLabel(wt)
			gitCell = wtStatus(*wt)
			prCell = m.prCell(wt)
			ciCell = ciSymbol(m.ci[wt.Branch])
		}
		return row(is.Identifier, is.Title, linear.PriorityName(is.Priority), is.Assignee, m.wtRepoName(wt), wtCell, gitCell, prCell, ciCell),
			rowRef{kind: rowIssue, issue: is, wt: wt}
	}
	for _, g := range groups {
		header(strings.ToUpper(g.name))
		for _, is := range g.issues {
			r, ref := issueRow(is)
			rows = append(rows, r)
			refs = append(refs, ref)
		}
	}

	// reviews close the list: card-linked ones first, then bare branches
	var wtRows, revRows []table.Row
	var wtRefs, revRefs []rowRef
	for _, is := range reviewing {
		r, ref := issueRow(is)
		revRows = append(revRows, r)
		revRefs = append(revRefs, ref)
	}
	for _, wt := range spare {
		if q != "" && !strings.Contains(wtHaystack(*wt, m.root), q) {
			continue
		}
		name := wt.Branch
		if name == "" {
			name = "(detached HEAD)"
		}
		if wt.IsPrimary {
			name += " ●"
		}
		r := row("", name, "", "", m.wtRepoName(wt), m.wtLabel(wt), wtStatus(*wt), m.prCell(wt), ciSymbol(m.ci[wt.Branch]))
		if !wt.IsPrimary && wt.Review {
			revRows = append(revRows, r)
			revRefs = append(revRefs, rowRef{kind: rowWorktree, wt: wt})
			continue
		}
		wtRows = append(wtRows, r)
		wtRefs = append(wtRefs, rowRef{kind: rowWorktree, wt: wt})
	}
	if len(wtRows) > 0 {
		header("WORKTREES")
		rows = append(rows, wtRows...)
		refs = append(refs, wtRefs...)
	}
	if len(revRows) > 0 {
		header("REVIEWING")
		rows = append(rows, revRows...)
		refs = append(refs, revRefs...)
	}

	cur := m.table.Cursor()
	want := m.selectedRef().keys()
	m.refs = refs
	m.table.SetRows(rows)
	m.fitTableHeight()
	if len(want) > 0 {
		// the rows moved (cards loaded, a filter changed): follow the
		// selection rather than letting the index point at a new row
		for i, ref := range refs {
			if sameRow(ref.keys(), want) {
				cur = i
				break
			}
		}
	}
	if cur >= len(rows) {
		cur = len(rows) - 1
	}
	if cur < 0 {
		cur = 0
	}
	m.table.SetCursor(cur)
	m.settleCursor(false)
}

// moveCards moves the cursor by n selectable rows, counting cards and
// worktrees only. Moving by raw table rows instead would count the group
// headers, so a single wheel notch in a list of short sections skipped past
// whole groups rather than stepping card to card.
func (m *Model) moveCards(n int) {
	if len(m.refs) == 0 {
		return
	}
	step := 1
	if n < 0 {
		step, n = -1, -n
	}
	cur := m.table.Cursor()
	if cur < 0 || cur >= len(m.refs) {
		cur = 0
	}
	for ; n > 0; n-- {
		next := -1
		for i := cur + step; i >= 0 && i < len(m.refs); i += step {
			if m.refs[i].kind != rowHeader {
				next = i
				break
			}
		}
		if next < 0 {
			break // already on the first or last card
		}
		cur = next
	}
	m.table.SetCursor(cur)
}

// settleCursor moves the cursor off group-header rows, preferring the given
// direction and falling back to the other.
func (m *Model) settleCursor(preferUp bool) {
	n := len(m.refs)
	if n == 0 {
		return
	}
	cur := m.table.Cursor()
	if cur < 0 || cur >= n {
		cur = 0
		m.table.SetCursor(0)
	}
	if m.refs[cur].kind != rowHeader {
		return
	}
	dirs := []int{1, -1}
	if preferUp {
		dirs = []int{-1, 1}
	}
	for _, d := range dirs {
		for i := cur + d; i >= 0 && i < n; i += d {
			if m.refs[i].kind != rowHeader {
				m.table.SetCursor(i)
				return
			}
		}
	}
}

// selectWorktree moves the table cursor to the row showing this worktree,
// reporting whether a row for it exists yet.
func (m *Model) selectWorktree(path string) bool {
	for i, ref := range m.refs {
		if ref.wt != nil && ref.wt.Path == path {
			m.table.SetCursor(i)
			return true
		}
	}
	return false
}

func (m Model) selectedRef() rowRef {
	i := m.table.Cursor()
	if i < 0 || i >= len(m.refs) {
		return rowRef{}
	}
	return m.refs[i]
}

func (m *Model) clearFilter() {
	m.filterInput.SetValue("")
	m.filterInput.Blur()
	m.filtering = false
	m.refreshRows()
}

// ---- shared actions (reused by keyboard and mouse) ----

// openIssue opens a card: jump into its worktree when one exists; check out
// an existing branch tagged with the card's key (local or remote) into a new
// worktree; otherwise start the create-branch flow.
func (m Model) openIssue(is linear.Issue) (tea.Model, tea.Cmd) {
	if wt := m.worktreeForKey(is.Identifier); wt != nil {
		return m.openWorktree(wt.Path)
	}
	if root, local, remote := m.branchForKey(is.Identifier); local != "" {
		m.screen = scrCreating
		return m, createWorktreeCmd(root, local, "")
	} else if remote != "" {
		// strip the remote name; -b <name> from origin/<name> sets up tracking
		name := remote
		if i := strings.Index(remote, "/"); i > 0 {
			name = remote[i+1:]
		}
		m.screen = scrCreating
		return m, createWorktreeCmd(root, name, remote)
	}
	m.startCreateFlow(is)
	return m, nil
}

func (m *Model) startCreateFlow(is linear.Issue) {
	m.pendKey = is.Identifier
	m.pendTitle = is.Title
	m.typeIdx = m.guessTypeIdx(is.Labels)
	m.screen = scrTypePick
}

func (m Model) confirmType() (tea.Model, tea.Cmd) {
	m.branchInput.SetValue(m.branchPreview(m.cfg.BranchTypes[m.typeIdx]))
	return m.pickRepoThenEdit()
}

// pickRepoThenEdit inserts the repo picker when several repos are
// registered, otherwise goes straight to the branch editor.
func (m Model) pickRepoThenEdit() (tea.Model, tea.Cmd) {
	m.pendRepo = m.repos[0]
	if len(m.repos) > 1 {
		m.repoIdx = 0
		m.screen = scrRepoPick
		return m, nil
	}
	return m.toEditBranch()
}

func (m Model) toEditBranch() (tea.Model, tea.Cmd) {
	m.branchInput.CursorEnd()
	m.branchInput.Focus()
	m.screen = scrEditBranch
	return m, textinput.Blink
}

func (m Model) keyRepoPick(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.screen = scrMain
		return m, nil
	case "up", "k":
		if m.repoIdx > 0 {
			m.repoIdx--
		}
	case "down", "j":
		if m.repoIdx < len(m.repos)-1 {
			m.repoIdx++
		}
	case "enter":
		m.pendRepo = m.repos[m.repoIdx]
		return m.toEditBranch()
	}
	return m, nil
}

func (m Model) submitEdit() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.branchInput.Value())
	if err := branch.ValidateRef(name); err != nil {
		m.err = err
		return m, nil
	}
	m.screen = scrCreating
	return m, createWorktreeCmd(m.pendRepo.path, name, m.pendRepo.base)
}

func (m Model) backFromEdit() (tea.Model, tea.Cmd) {
	if m.pendKey != "" {
		m.screen = scrTypePick
	} else {
		m.screen = scrMain
	}
	return m, nil
}

func (m Model) submitManual() (tea.Model, tea.Cmd) {
	if m.fetchingIssue || m.fetchingPR {
		return m, nil
	}
	v := strings.TrimSpace(m.manualInput.Value())
	if v == "" {
		return m, nil
	}
	if key := branch.ParseIssueKey(v); key != "" {
		m.pendKey = key
		if m.authed {
			m.fetchingIssue = true
			return m, fetchIssueCmd(m.cfg, key)
		}
		m.pendTitle = ""
		m.typeIdx = 0
		m.screen = scrTypePick
		return m, nil
	}
	// free-form branch name: skip the type picker
	m.pendKey = ""
	m.pendTitle = ""
	m.branchInput.SetValue(v)
	return m.pickRepoThenEdit()
}

// submitReview takes what was typed as a pull request to review: treeline
// finds it, checks its branch out in a worktree, and hands the agent the
// review as its opening prompt.
func (m Model) submitReview() (tea.Model, tea.Cmd) {
	if m.fetchingPR || m.fetchingIssue {
		return m, nil
	}
	if strings.TrimSpace(m.manualInput.Value()) == "" {
		return m, nil
	}
	// ponytail: the primary repo answers the lookup — with several registered
	// there is no telling which one a bare PR number belongs to
	m.pendRepo = m.repos[0]
	m.fetchingPR = true
	return m, findPRCmd(m.pendRepo.path, m.manualInput.Value())
}

// ---- workspace-wide issue search ----

func (m Model) openSearch() (tea.Model, tea.Cmd) {
	if !m.authed {
		return m.startAuth()
	}
	m.searchInput.Focus()
	m.screen = scrSearch
	return m, textinput.Blink
}

func (m Model) closeSearch() (tea.Model, tea.Cmd) {
	m.searchInput.Blur()
	m.screen = scrMain
	return m, nil
}

func (m Model) keySearch(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		return m.closeSearch()
	case "up":
		if m.searchSel > 0 {
			m.searchSel--
		}
		return m, nil
	case "down":
		if m.searchSel < len(m.searchResults)-1 {
			m.searchSel++
		}
		return m, nil
	case "enter":
		return m.openSearchResult()
	}
	before := m.searchInput.Value()
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(k)
	if m.searchInput.Value() == before {
		return m, cmd
	}
	m.searchSeq++
	return m, tea.Batch(cmd, searchDebounceCmd(m.searchSeq))
}

// openSearchResult jumps into the selected issue's existing worktree, or
// starts the create-worktree flow for it.
func (m Model) openSearchResult() (tea.Model, tea.Cmd) {
	if m.searchSel < 0 || m.searchSel >= len(m.searchResults) {
		return m, nil
	}
	is := m.searchResults[m.searchSel]
	m.searchInput.Blur()
	return m.openIssue(is)
}

func (m Model) openManual() (tea.Model, tea.Cmd) {
	m.manualInput.SetValue("")
	m.manualInput.Focus()
	m.screen = scrManual
	return m, textinput.Blink
}

func (m Model) openDetail() (tea.Model, tea.Cmd) {
	ref := m.selectedRef()
	if ref.issue == nil {
		return m, nil
	}
	m.detailIssue = ref.issue
	w := m.viewport.Width
	if w <= 0 {
		w = 80
	}
	m.viewport.SetContent(renderIssueDetail(*ref.issue, w))
	m.viewport.GotoTop()
	m.screen = scrDetail
	return m, nil
}

// openWorktree opens a worktree the way the layout allows: in the panel
// layout it selects the worktree and hands focus to the claude pane so the
// card can be worked in place, otherwise it quits so the shell wrapper cd's
// into the directory. "o" always jumps out to the shell regardless.
func (m Model) openWorktree(path string) (tea.Model, tea.Cmd) {
	if !m.threePane() {
		return m.jumpTo(path)
	}
	m.screen = scrMain
	if !m.selectWorktree(path) {
		// freshly created and loadWorktrees is still in flight, so there is no
		// row to move the cursor to. Park the path: claudeDir and syncPanes
		// defer to it, and worktreesMsg selects it once the list arrives.
		m.pendSelect = path
		return m, nil
	}
	sync := m.syncPanes()
	mm, cmd := m.focusPane(paneClaude)
	return mm, tea.Batch(cmd, sync)
}

func (m Model) jumpTo(path string) (tea.Model, tea.Cmd) {
	m.jumpPath = path
	return m, tea.Quit
}

// doRemove runs the removal confirmed in the modal. The modal closes on the
// confirmation rather than waiting behind a spinner — the removal carries on
// from the main screen, and only a failure brings the modal back.
func (m Model) doRemove(deleteBranch bool) (tea.Model, tea.Cmd) {
	if m.removing || m.delTarget == nil {
		return m, nil
	}
	m.removing = true
	m.screen = scrMain
	m.dropSessions(m.delTarget.Path) // nothing should be left running in a dir about to go
	repo := m.repoFor(m.delTarget.Root)
	return m, removeWorktreeCmd(*m.delTarget, deleteBranch, m.delForce, repo.cleanup, repo.name)
}

// dropSessions ends the claude and shell panes for a directory. Persisted
// sessions are killed rather than detached: a worktree that is going away has
// no work worth keeping alive in it.
func (m Model) dropSessions(dir string) {
	if m.cfg.Persist() {
		// covers sessions this Model never opened — left running by an earlier
		// treeline, and about to be orphaned in a deleted directory
		tmux.KillDir(dir)
	}
	if s := m.terms[dir]; s != nil {
		if s.tmuxName != "" {
			_ = tmux.Kill(s.tmuxName)
		}
		s.close()
		delete(m.terms, dir)
	}
	for _, t := range m.termTabs[dir] {
		if t.sess != nil {
			if t.sess.tmuxName != "" {
				_ = tmux.Kill(t.sess.tmuxName)
			}
			t.sess.close()
		}
	}
	delete(m.termTabs, dir)
	delete(m.termSel, dir)
	delete(m.termScanned, dir)
}

func (m Model) startAuth() (tea.Model, tea.Cmd) {
	if m.cfg.Linear.App().ClientID == "" {
		m.authInputs[0].SetValue(m.cfg.Linear.ClientID)
		m.authInputs[1].SetValue(m.cfg.Linear.ClientSecret)
		m.setAuthFocus(0)
		m.screen = scrAuth
		return m, textinput.Blink
	}
	return m.launchOAuth()
}

func (m *Model) setAuthFocus(i int) {
	m.authFocus = i
	for j := range m.authInputs {
		if j == i {
			m.authInputs[j].Focus()
		} else {
			m.authInputs[j].Blur()
		}
	}
}

func (m Model) launchOAuth() (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m.authCancel = cancel
	m.screen = scrAuthWait
	return m, authCmd(ctx, m.cfg.Linear.App())
}

func (m Model) submitAuth() (tea.Model, tea.Cmd) {
	id := strings.TrimSpace(m.authInputs[0].Value())
	secret := strings.TrimSpace(m.authInputs[1].Value())
	if id == "" {
		m.err = errMissingCreds
		return m, nil
	}
	m.cfg.Linear.ClientID = id
	m.cfg.Linear.ClientSecret = secret
	if err := m.cfg.Save(); err != nil {
		m.err = err
		return m, nil
	}
	return m.launchOAuth()
}

func (m Model) startGitHub() (tea.Model, tea.Cmd) {
	if m.ghToken != "" {
		m.loadingCI = true
		return m, m.maybeLoadCI()
	}
	m.deviceCode = nil
	m.screen = scrGitHub
	return m, requestDeviceCodeCmd(m.ghCtx(), m.ghClientID())
}

func (m Model) startDelete() (tea.Model, tea.Cmd) {
	if ref := m.selectedRef(); ref.wt != nil && !ref.wt.IsPrimary {
		m.delTarget = ref.wt
		m.delFocus = 0
		m.delForce, m.delErr = false, nil
		m.screen = scrDeleteConfirm
	}
	return m, nil
}

func (m Model) branchPreview(typ string) string {
	slug := branch.Slugify(m.pendTitle, m.cfg.SlugMaxLen)
	return branch.Name(typ, m.pendKey, slug)
}

func (m Model) guessTypeIdx(labels []string) int {
	bugIdx := -1
	featureIdx := 0
	for i, t := range m.cfg.BranchTypes {
		if t == "bug" {
			bugIdx = i
		}
		if t == "feature" {
			featureIdx = i
		}
	}
	if bugIdx >= 0 {
		for _, l := range labels {
			if strings.Contains(strings.ToLower(l), "bug") {
				return bugIdx
			}
		}
	}
	return featureIdx
}

// ---- keyboard ----

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		if m.screen == scrMain && m.threePane() && (m.pane == paneClaude || m.pane == paneTerm) {
			if s := m.paneSession(m.pane); s != nil && !s.exited.Load() {
				s.pty.Write([]byte{0x03})
				return m, nil
			}
		}
		if m.authCancel != nil {
			m.authCancel()
		}
		if m.ghCancel != nil {
			m.ghCancel()
		}
		return m, tea.Quit
	}
	m.err = nil

	switch m.screen {
	case scrMain:
		return m.keyMain(k)
	case scrDetail:
		return m.keyDetail(k)
	case scrManual:
		return m.keyManual(k)
	case scrTypePick:
		return m.keyTypePick(k)
	case scrEditBranch:
		return m.keyEditBranch(k)
	case scrDeleteConfirm:
		return m.keyDeleteConfirm(k)
	case scrAuth:
		return m.keyAuth(k)
	case scrSearch:
		return m.keySearch(k)
	case scrRepoPick:
		return m.keyRepoPick(k)
	case scrSettings:
		return m.keySettings(k)
	case scrRepoEdit:
		return m.keyRepoEdit(k)
	case scrAuthWait:
		if k.String() == "esc" {
			if m.authCancel != nil {
				m.authCancel()
				m.authCancel = nil
			}
			m.screen = scrMain
		}
		return m, nil
	case scrGitHub:
		switch k.String() {
		case "esc":
			if m.ghCancel != nil {
				m.ghCancel()
				m.ghCancel = nil
			}
			m.deviceCode = nil
			m.screen = scrMain
		case "o":
			if m.deviceCode != nil {
				_ = openBrowser(m.deviceCode.VerificationURI)
			}
		}
		return m, nil
	case scrCreating:
		return m, nil
	}
	return m, nil
}

func (m Model) keyMain(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.threePane() && !m.filtering {
		// shift+arrows move between the panes from anywhere, even the panes
		// that otherwise swallow every key
		switch k.String() {
		case "shift+right":
			return m.focusPane(m.cyclePane(1))
		case "shift+left":
			return m.focusPane(m.cyclePane(-1))
		}
		if m.pane == paneClaude {
			return m.keyClaude(k) // claude gets everything; ctrl+q leaves
		}
		if m.pane == paneTerm {
			return m.keyShell(k) // the shell gets everything; ctrl+q leaves
		}
		if m.pane == paneDiff && m.gitMode == gitModeCommit && k.String() != "ctrl+q" {
			return m.keyGit(k) // the form owns tab/enter while typing
		}
		if m.pane == paneIDE && (m.ide.Editing() || m.ide.InputActive()) &&
			k.String() != "ctrl+q" {
			return m.keyIDE(k) // the buffer or ask-line owns tab/enter
		}
		switch k.String() {
		case "tab", "ctrl+q":
			return m.focusPane(m.cyclePane(1))
		case "shift+tab":
			return m.focusPane(m.cyclePane(-1))
		}
		if m.pane == paneIDE {
			return m.keyIDE(k)
		}
		if m.pane == paneDiff {
			return m.keyGit(k)
		}
	}
	if m.filtering {
		switch k.String() {
		case "esc":
			m.clearFilter()
			return m, m.syncPanes()
		case "enter":
			m.filterInput.Blur()
			m.filtering = false
			return m, nil
		case "up", "down":
			// let arrow keys move the table while filtering
		default:
			var cmd tea.Cmd
			m.filterInput, cmd = m.filterInput.Update(k)
			m.refreshRows()
			return m, tea.Batch(cmd, m.syncPanes())
		}
	}

	switch k.String() {
	case "q":
		return m, tea.Quit

	case "esc":
		if m.filterInput.Value() != "" {
			m.clearFilter()
			return m, m.syncPanes()
		}
		return m, nil

	case "/":
		m.filtering = true
		m.filterInput.Focus()
		return m, textinput.Blink

	case "r":
		m.loadingWT = true
		cmds := []tea.Cmd{m.loadWorktrees()}
		if m.authed {
			m.loadingIssues = true
			m.linearBusy = true
			cmds = append(cmds, loadIssuesCmd(m.cfg))
		}
		if c := m.reloadGit(); c != nil {
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)

	case "n":
		return m.openManual()

	case "a":
		return m.startAuth()

	case "g":
		return m.startGitHub()

	case "s":
		return m.openSearch()

	case ",":
		return m.openSettings()

	case "I", "G", "S":
		m.togglePane(map[string]int{"I": paneIDE, "G": paneDiff, "S": paneTerm}[k.String()])
		return m, nil

	case "v":
		return m.openDetail()

	case "d":
		return m.startDelete()

	case "enter":
		ref := m.selectedRef()
		switch {
		case ref.wt != nil && ref.wt.Prunable:
			return m.startDelete() // directory is gone; offer cleanup
		case ref.wt != nil && m.threePane():
			// work on the card in place; "o" jumps out to the shell
			return m.focusPane(paneClaude)
		case ref.wt != nil:
			return m.jumpTo(ref.wt.Path)
		case ref.issue != nil:
			return m.openIssue(*ref.issue)
		}
		return m, nil

	case "o":
		if ref := m.selectedRef(); ref.wt != nil && !ref.wt.Prunable {
			return m.jumpTo(ref.wt.Path)
		}
		return m, nil
	}

	// the cursor moves through moveCards, never the widget's own keymap:
	// its paging scrolls the hidden viewport offset fitTableHeight retired
	page := m.gridBody
	if page < 1 {
		page = 1
	}
	switch k.String() {
	case "up", "k":
		m.moveCards(-1)
	case "down", "j":
		m.moveCards(1)
	case "pgup", "b":
		m.moveCards(-page)
	case "pgdown", "f", " ":
		m.moveCards(page)
	case "u", "ctrl+u":
		m.moveCards(-(page + 1) / 2)
	case "ctrl+d":
		m.moveCards((page + 1) / 2)
	case "home":
		m.table.SetCursor(0)
		m.settleCursor(false)
	case "end", "G":
		m.table.SetCursor(len(m.refs) - 1)
		m.settleCursor(true)
	}
	return m, m.syncPanes()
}

// ---- three-panel plumbing ----

const (
	paneIssues = 0
	paneClaude = 1
	paneIDE    = 2
	paneDiff   = 3
	paneTerm   = 4
	paneCount  = 5
)

// paneEnabled reports whether a pane can hold focus: claude, git and the shell
// all need a worktree to work in, so with none checked out the issues list is
// the only pane there is.
func (m Model) paneEnabled(p int) bool {
	return p == paneIssues || (m.claudeDir() != "" && m.paneShown(p))
}

// togglePane shows or hides the ide, git or shell pane for this session. The
// seams dragged so far were measured against the old columns, so they go.
func (m *Model) togglePane(p int) {
	m.hidden[p] = !m.hidden[p]
	m.seamDrag = map[int][]int{}
	if m.hidden[m.pane] {
		m.pane = paneIssues
	}
	m.resize()
}

// cyclePane is the pane delta steps from the current one, skipping any that
// have no worktree behind them.
func (m Model) cyclePane(delta int) int {
	for i := 1; i <= paneCount; i++ {
		p := ((m.pane+i*delta)%paneCount + paneCount) % paneCount
		if m.paneEnabled(p) {
			return p
		}
	}
	return paneIssues
}

func (m Model) focusPane(p int) (tea.Model, tea.Cmd) {
	if !m.paneEnabled(p) {
		p = paneIssues // nothing checked out to focus on
	}
	m.pane = p
	m.resize() // the issues strip grows/shrinks with focus
	if p == paneClaude {
		return m, m.ensureTerm()
	}
	if p == paneTerm {
		cmds := []tea.Cmd{m.ensureTermTab()}
		if dir := m.claudeDir(); dir != "" && m.cfg.Persist() && !m.termScanned[dir] {
			m.termScanned[dir] = true
			cmds = append(cmds, discoverTermTabsCmd(dir))
		}
		return m, tea.Batch(cmds...)
	}
	if p == paneDiff {
		m.gitFreshAt = time.Now()
		return m, tea.Batch(m.reloadGit(), m.loadSelectedFileDiff())
	}
	if p == paneIDE {
		m.ideReady().SetWorktree(m.claudeDir())
		if m.ide.Editing() || m.ide.InputActive() {
			return m, textarea.Blink
		}
	}
	return m, nil
}

// ensureTerm starts (or reattaches) the claude session for the selected
// worktree, sized to the pane.
func (m *Model) ensureTerm() tea.Cmd {
	dir := m.claudeDir()
	if dir == "" || m.terms[dir] != nil {
		return nil
	}
	cols, rows := m.termSize()
	agent := m.cfg.Agent()
	if p := m.agentPrompt[dir]; p != "" {
		// a queued prompt is the agent's first argument, so claude (or
		// whatever is configured) opens with it already asked
		delete(m.agentPrompt, dir)
		agent += " " + shQuote(p)
	}
	s, err := startTerm(dir, cols, rows, m.cfg.Persist(), agent)
	if err != nil {
		m.err = err
		return nil
	}
	m.terms[dir] = s
	return waitClaudeTerm(s)
}

// reviewPrompt is what the agent is asked when a review worktree opens.
func reviewPrompt(pr github.PR) string {
	return fmt.Sprintf("Review pull request #%d — %s (%s). Read the diff with "+
		"`gh pr diff %d`, look for correctness bugs first, then report what you find.",
		pr.Number, pr.Title, pr.URL, pr.Number)
}

// shQuote wraps a string for `sh -c`: single quotes, with any single quote in
// it spliced out and back in.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// termSize is the claude pane's inner grid, a column in from the border.
func (m Model) termSize() (cols, rows int) {
	b := m.layout().claude
	return b.w - 3, b.h - 4
}

// gitPaneSize is the git pane's inner grid. It reads the same layout the
// renderer drew from, so the mouse handler measures the box on screen.
func (m Model) gitPaneSize() (w, h int) {
	b := m.layout().git
	return b.w - 4, b.h - 4
}

// shellSize is the shell pane's inner grid, under its tab row.
func (m Model) shellSize() (cols, rows int) {
	b := m.layout().term
	return b.w - 3, b.h - 4 - tabBarH
}

// setupBannerH is the height of the setup tab's run/teardown banner: the
// button row and the rule under it.
const setupBannerH = 2

// termTabSize is the grid one tab's terminal gets: the setup tab gives up
// its top rows to the banner.
func (m Model) termTabSize(kind string) (cols, rows int) {
	cols, rows = m.shellSize()
	if kind == "setup" {
		rows -= setupBannerH
	}
	return cols, rows
}

// termBannerH is the rows the setup tab's banner takes above the shell
// pane's terminal grid, 0 for every other tab — the mouse measures its
// offsets into the grid through it.
func (m Model) termBannerH() int {
	if t := m.activeTermTab(m.claudeDir()); t != nil && t.kind == "setup" {
		return setupBannerH
	}
	return 0
}

// termTab is one tab of the shell pane: the shell itself, the repo's setup
// script, or an extra shell. kind doubles as the tmux session kind, so every
// tab persists on its own.
type termTab struct {
	kind string // "shell", "setup", "shell2" … "shell9"
	sess *claudeSession
	// teardown marks the setup tab's session as the repo's cleanup script
	// rather than its setup script, so the banner stops offering to kill it.
	teardown bool
}

func findTab(tabs []*termTab, kind string) *termTab {
	for _, t := range tabs {
		if t.kind == kind {
			return t
		}
	}
	return nil
}

// termTabsFor returns dir's tabs, materializing the base set on first use —
// the shell, plus the setup script when the repo shows it here — and keeping
// the setup tab in step with the settings checkbox.
func (m Model) termTabsFor(dir string) []*termTab {
	tabs := m.termTabs[dir]
	if len(tabs) == 0 {
		tabs = []*termTab{{kind: "shell"}}
	}
	_, wantSetup := m.setupRepo()
	if t := findTab(tabs, "setup"); wantSetup && t == nil {
		// setup trails the row, drawn at the far right: shell │ shell │ + … setup
		tabs = append(tabs, &termTab{kind: "setup"})
	} else if !wantSetup && t != nil && t.sess == nil {
		// checkbox turned off and nothing running: the tab goes again
		for i, tab := range tabs {
			if tab == t {
				tabs = append(tabs[:i:i], tabs[i+1:]...)
				break
			}
		}
	}
	m.termTabs[dir] = tabs
	return tabs
}

// activeTermTab is the shell pane's selected tab for dir, nil without one.
func (m Model) activeTermTab(dir string) *termTab {
	if dir == "" {
		return nil
	}
	tabs := m.termTabsFor(dir)
	sel := m.termSel[dir]
	if sel < 0 || sel >= len(tabs) {
		sel = 0
	}
	return tabs[sel]
}

// termSession is the active tab's embedded terminal, nil until started.
func (m Model) termSession(dir string) *claudeSession {
	if t := m.activeTermTab(dir); t != nil {
		return t.sess
	}
	return nil
}

// ownsTermTab reports whether a session is (still) one of the shell pane's
// tabs, so stale output notifications can be dropped.
func (m Model) ownsTermTab(s *claudeSession) bool {
	for _, t := range m.termTabs[s.dir] {
		if t.sess == s {
			return true
		}
	}
	return false
}

// setupRepo is the repo whose setup script would run in the shell pane's
// setup tab for the selected worktree, and whether that tab is wanted.
func (m Model) setupRepo() (repoEntry, bool) {
	dir := m.claudeDir()
	if dir == "" {
		return repoEntry{}, false
	}
	if m.pendSelect == dir {
		r := m.pendRepo
		return r, r.setup != "" && r.setupPane
	}
	if ref := m.selectedRef(); ref.wt != nil && ref.wt.Path == dir {
		r := m.repoFor(ref.wt.Root)
		return r, r.setup != "" && r.setupPane
	}
	return repoEntry{}, false
}

// ensureTermTab starts (or reattaches) the active tab's session for the
// selected worktree: the shell for
// shell tabs. The setup tab is left to its banner. A persisted session that
// is still running is attached, not started over.
func (m *Model) ensureTermTab() tea.Cmd {
	dir := m.claudeDir()
	if dir == "" {
		return nil
	}
	t := m.activeTermTab(dir)
	if t == nil || t.sess != nil {
		return nil
	}
	if t.kind == "setup" {
		return nil // the setup script waits behind the banner's button
	}
	cols, rows := m.termTabSize(t.kind)
	s, err := startShell(dir, cols, rows, m.cfg.Persist(), t.kind)
	if err != nil {
		m.err = err
		return nil
	}
	t.sess = s
	return waitClaudeTerm(s)
}

// showSetupTab gives a just-created worktree its setup tab, last in the row;
// the shell stays in front. The script stays behind the tab's banner: a setup
// hook can run long, or leave a server up, so it waits to be asked for.
func (m *Model) showSetupTab(dir string) {
	tabs := m.termTabs[dir]
	if len(tabs) == 0 {
		tabs = []*termTab{{kind: "shell"}}
	}
	if findTab(tabs, "setup") == nil {
		tabs = append(tabs, &termTab{kind: "setup"})
	}
	m.termTabs[dir] = tabs
}

// addShellTab adds a shell tab ahead of the setup tab, which always stays last.
func addShellTab(tabs []*termTab, t *termTab) []*termTab {
	if n := len(tabs); n > 0 && tabs[n-1].kind == "setup" {
		return append(tabs[:n-1:n-1], t, tabs[n-1])
	}
	return append(tabs, t)
}

// setupTab is the selected worktree's setup tab and the repo whose scripts
// run in it; ok is false when there is no such tab.
func (m Model) setupTab() (dir string, t *termTab, repo repoEntry, ok bool) {
	dir = m.claudeDir()
	if dir == "" {
		return "", nil, repoEntry{}, false
	}
	repo, _ = m.setupRepo()
	t = findTab(m.termTabs[dir], "setup")
	return dir, t, repo, t != nil
}

// toggleSetup is the setup banner's button: it runs the repo's setup script
// in the tab, and while that script is up it kills it and runs the repo's
// cleanup script in its place.
func (m *Model) toggleSetup() tea.Cmd {
	dir, t, repo, ok := m.setupTab()
	if !ok {
		return nil
	}
	script, teardown := repo.setup, false
	if t.sess != nil && !t.sess.exited.Load() {
		if t.teardown {
			return nil // the cleanup script already has the tab
		}
		script, teardown = repo.cleanup, true
	}
	if t.sess != nil {
		// the tmux session goes too: a detached setup script would otherwise
		// outlive the tab that was watching it
		if t.sess.tmuxName != "" {
			_ = tmux.Kill(t.sess.tmuxName)
		}
		t.sess.close()
		t.sess, t.teardown = nil, false
	}
	if script == "" {
		return nil // a kill with no cleanup hook stops at the kill
	}
	branch, issue := m.setupScriptEnv(dir)
	cols, rows := m.termTabSize("setup")
	s, err := startSetup(dir, cols, rows, m.cfg.Persist(), script,
		scriptEnv(repo.name, dir, branch, issue))
	if err != nil {
		m.err = err
		return nil
	}
	t.sess, t.teardown = s, teardown
	return waitClaudeTerm(s)
}

// setupScriptEnv is the branch and issue the setup scripts are told about:
// the selected worktree's, or the one just created.
func (m Model) setupScriptEnv(dir string) (branch, issue string) {
	branch, issue = m.createdBranch, m.pendKey
	if ref := m.selectedRef(); ref.wt != nil && ref.wt.Path == dir {
		branch = ref.wt.Branch
		issue = m.wtKey(*ref.wt)
	}
	return branch, issue
}

// switchTermTab moves the active tab by delta, starting its session if the
// tab has none yet.
func (m *Model) switchTermTab(dir string, delta int) tea.Cmd {
	tabs := m.termTabsFor(dir)
	n := len(tabs)
	if n < 2 {
		return nil
	}
	sel := m.termSel[dir]
	if sel < 0 || sel >= n {
		sel = 0
	}
	m.termSel[dir] = ((sel+delta)%n + n) % n
	return m.ensureTermTab()
}

// addTermTab opens another shell tab, numbered so each one persists as a
// tmux session of its own.
func (m *Model) addTermTab(dir string) tea.Cmd {
	tabs := m.termTabsFor(dir)
	n := 2
	for findTab(tabs, fmt.Sprintf("shell%d", n)) != nil {
		n++
	}
	if n > 9 {
		return nil // enough shells for one worktree
	}
	t := &termTab{kind: fmt.Sprintf("shell%d", n)}
	tabs = addShellTab(tabs, t)
	m.termTabs[dir] = tabs
	for i, tab := range tabs {
		if tab == t {
			m.termSel[dir] = i
		}
	}
	return m.ensureTermTab()
}

// closeTermTab gives an extra shell's tab back once its shell has exited.
func (m *Model) closeTermTab(dir string, t *termTab) {
	tabs := m.termTabs[dir]
	for i, tab := range tabs {
		if tab != t {
			continue
		}
		if tab.sess != nil {
			if tab.sess.tmuxName != "" {
				_ = tmux.Kill(tab.sess.tmuxName)
			}
			tab.sess.close()
		}
		m.termTabs[dir] = append(tabs[:i:i], tabs[i+1:]...)
		if sel := m.termSel[dir]; sel >= i && sel > 0 {
			m.termSel[dir] = sel - 1
		}
		return
	}
}

// tabsFoundMsg reports extra shell sessions a previous run left on the tmux
// server, so their tabs come back.
type tabsFoundMsg struct {
	dir   string
	kinds []string
}

// discoverTermTabsCmd checks the tmux server for this directory's numbered
// shell sessions, once per directory per run.
func discoverTermTabsCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		sessions, err := tmux.List()
		if err != nil || len(sessions) == 0 {
			return tabsFoundMsg{dir: dir}
		}
		names := map[string]bool{}
		for _, s := range sessions {
			names[s.Name] = true
		}
		var kinds []string
		for n := 2; n <= 9; n++ {
			k := fmt.Sprintf("shell%d", n)
			if names[tmux.Name(k, dir)] {
				kinds = append(kinds, k)
			}
		}
		return tabsFoundMsg{dir: dir, kinds: kinds}
	}
}

// paneSession maps an embedded-terminal pane to its session for the
// selected directory.
func (m Model) paneSession(pane int) *claudeSession {
	if pane == paneTerm {
		return m.termSession(m.claudeDir())
	}
	return m.terms[m.claudeDir()]
}

func (m Model) keyShell(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+q" {
		return m.focusPane(m.cyclePane(1))
	}
	dir := m.claudeDir()
	if dir == "" {
		return m.focusPane(paneIssues) // the worktree went away under us
	}
	// tab chords: ctrl+←/→ were dead keys here (encodeKey drops them), and
	// ctrl+t is worth its readline meaning for a browser-familiar new tab
	switch k.String() {
	case "ctrl+right":
		return m, m.switchTermTab(dir, 1)
	case "ctrl+left":
		return m, m.switchTermTab(dir, -1)
	case "ctrl+t":
		return m, m.addTermTab(dir)
	}
	t := m.activeTermTab(dir)
	// the setup tab's banner owns its script: enter runs it, ctrl+k tears it
	// down. Everything else still goes to the script's own terminal.
	if t.kind == "setup" {
		running := t.sess != nil && !t.sess.exited.Load()
		switch {
		case k.String() == "enter" && !running:
			return m, m.toggleSetup()
		case k.String() == "ctrl+k" && running:
			return m, m.toggleSetup()
		}
	}
	if t.sess == nil {
		return m, m.ensureTermTab()
	}
	if t.sess.exited.Load() {
		switch k.String() {
		case "enter": // restart in place; for the setup tab, rerun the script
			t.sess = nil
			return m, m.ensureTermTab()
		case "x": // an extra shell that is done can give its tab back
			if t.kind != "shell" && t.kind != "setup" {
				m.closeTermTab(dir, t)
			}
			return m, nil
		}
		return m, nil
	}
	if b := encodeKey(k); len(b) > 0 {
		t.sess.scrollLive()
		t.sess.clearSel()
		t.sess.pty.Write(b)
	}
	return m, nil
}

// claudeDir is the directory the claude pane talks in: the selected issue's
// worktree, or "" when the selection has no usable worktree. It deliberately
// does not fall back to the repo root — with no worktree checked out the
// claude, git and shell panes have nothing to show and stay empty.
func (m Model) claudeDir() string {
	if m.pendSelect != "" {
		return m.pendSelect
	}
	if ref := m.selectedRef(); ref.wt != nil && !ref.wt.Prunable {
		return ref.wt.Path
	}
	return ""
}

func (m *Model) setDiffContent() {
	trunc := lipgloss.NewStyle().MaxWidth(m.diffVP.Width)
	var b strings.Builder
	for _, ln := range strings.Split(m.diffRaw, "\n") {
		b.WriteString(trunc.Render(ln) + "\n")
	}
	m.diffVP.SetContent(b.String())
	m.diffVP.GotoTop()
}

// syncPanes points the git and chat panes at the selected worktree.
func (m *Model) syncPanes() tea.Cmd {
	if !m.threePane() || m.pendSelect != "" {
		// nothing to point the panes at yet: syncing now would load the diff
		// and git status of whichever row the cursor is parked on
		return nil
	}
	var cmds []tea.Cmd

	var path string
	if ref := m.selectedRef(); ref.wt != nil && !ref.wt.Prunable {
		path = ref.wt.Path
	}
	if path != m.diffFor {
		m.diffFor = path
		m.diffRaw = ""
		m.setDiffContent()
		if path != "" {
			m.loadingDiff = true
			var root string
			if ref := m.selectedRef(); ref.wt != nil {
				root = ref.wt.Root
			}
			cmds = append(cmds, loadDiffCmd(path, m.repoFor(root).base))
		}
	}

	// keeps its place instead when edits are unsaved
	m.ideReady().SetWorktree(m.claudeDir())
	if r := m.restoreIDE; r != nil && m.ide.Dir() != "" {
		m.restoreIDE = nil
		if r.For == m.ide.Dir() {
			cmds = append(cmds, m.ide.ApplyState(*r))
		}
	}

	if dir := m.claudeDir(); dir != m.gitFor {
		m.gitFor = dir
		m.gitMode = gitModeFiles
		m.gitScroll = [2]int{}
		m.gitDiffScroll = 0
		m.gitSel.clear()
		m.gitUnstaged, m.gitStaged, m.gitDiff = nil, nil, ""
		m.gitCol, m.gitSelU, m.gitSelS = 0, 0, 0
		m.hunks, m.commits, m.commitSel = nil, nil, 0
		m.logRows, m.logBaseRef = nil, ""
		m.commitScroll, m.commitDiffScroll = 0, 0
		m.commitDiff, m.commitDiffFor = "", ""
		if dir != "" {
			cmds = append(cmds, loadGitStatusCmd(dir), loadGitLogCmd(dir))
		}
	}
	return tea.Batch(cmds...)
}

func (m Model) keyClaude(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+q" {
		return m.focusPane(m.cyclePane(1))
	}
	dir := m.claudeDir()
	if dir == "" {
		return m.focusPane(paneIssues) // the worktree went away under us
	}
	s := m.terms[dir]
	if s == nil {
		return m, m.ensureTerm()
	}
	if s.exited.Load() {
		if k.String() == "enter" { // restart in place
			delete(m.terms, dir)
			return m, m.ensureTerm()
		}
		return m, nil
	}
	if b := encodeKey(k); len(b) > 0 {
		s.scrollLive() // typing snaps back to the live screen
		s.clearSel()
		s.pty.Write(b)
	}
	return m, nil
}

func (m Model) keyDetail(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "v":
		m.detailIssue = nil
		m.screen = scrMain
		return m, nil
	case "enter":
		if m.detailIssue != nil {
			is := *m.detailIssue
			m.detailIssue = nil
			m.startCreateFlow(is)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(k)
	return m, cmd
}

func (m Model) keyManual(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		if !m.fetchingIssue && !m.fetchingPR {
			m.screen = scrMain
		}
		return m, nil
	case "enter":
		return m.submitManual()
	case "ctrl+r":
		return m.submitReview()
	}
	var cmd tea.Cmd
	m.manualInput, cmd = m.manualInput.Update(k)
	return m, cmd
}

func (m Model) keyTypePick(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.screen = scrMain
		return m, nil
	case "up", "k":
		if m.typeIdx > 0 {
			m.typeIdx--
		}
		return m, nil
	case "down", "j":
		if m.typeIdx < len(m.cfg.BranchTypes)-1 {
			m.typeIdx++
		}
		return m, nil
	case "enter":
		return m.confirmType()
	}
	return m, nil
}

func (m Model) keyEditBranch(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		return m.backFromEdit()
	case "enter":
		return m.submitEdit()
	}
	var cmd tea.Cmd
	m.branchInput, cmd = m.branchInput.Update(k)
	return m, cmd
}

func (m Model) keyDeleteConfirm(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "n":
		m.cancelDelete()
		return m, nil
	case "y":
		return m.doRemove(false)
	case "b":
		return m.doRemove(true)
	case "left", "shift+tab", "h":
		m.delFocus = (m.delFocus + 2) % 3
		return m, nil
	case "right", "tab", "l":
		m.delFocus = (m.delFocus + 1) % 3
		return m, nil
	case "enter":
		switch m.delFocus {
		case 0:
			return m.doRemove(false)
		case 1:
			return m.doRemove(true)
		}
		m.cancelDelete()
		return m, nil
	}
	return m, nil
}

// cancelDelete closes the remove modal, forgetting any force escalation.
func (m *Model) cancelDelete() {
	m.delTarget, m.delForce, m.delErr = nil, false, nil
	m.screen = scrMain
}

func (m Model) keyAuth(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.screen = scrMain
		return m, nil
	case "tab", "shift+tab", "up", "down":
		m.setAuthFocus((m.authFocus + 1) % 2)
		return m, textinput.Blink
	case "enter":
		if m.authFocus == 0 {
			m.setAuthFocus(1)
			return m, textinput.Blink
		}
		return m.submitAuth()
	}
	var cmd tea.Cmd
	m.authInputs[m.authFocus], cmd = m.authInputs[m.authFocus].Update(k)
	return m, cmd
}

// ---- mouse ----

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		up := msg.Button == tea.MouseButtonWheelUp
		switch m.screen {
		case scrMain:
			// the wheel works the pane under the pointer, focused or not —
			// scrolling claude's scrollback should not need a ctrl+q first.
			// Outside the panels it falls back to the focused pane.
			over := m.pane
			if p, ok := m.paneUnder(msg); ok {
				over = p
			}
			if m.threePane() && (over == paneClaude || over == paneTerm) {
				if s := m.paneSession(over); s != nil {
					// a full-screen program does its own scrolling: it leaves
					// nothing in our scrollback, so the wheel belongs to it
					if x, y, ok := m.paneBodyPos(over, msg); ok && s.sendWheel(up, x, y) {
						return m, nil
					}
					if up {
						s.scrollBy(3)
					} else {
						s.scrollBy(-3)
					}
					return m, nil
				}
				// an empty pane has no scrollback: move the cards instead
			}
			if m.threePane() && over == paneIDE {
				m.scrollIDERegion(msg, up)
				return m, nil
			}
			if m.threePane() && over == paneDiff {
				m.gitSel.clear()
				switch m.gitMode {
				case gitModeFiles:
					m.scrollGitRegion(msg, up)
					return m, nil
				case gitModeLog:
					m.scrollGitLogRegion(msg, up)
					return m, nil
				}
				var cmd tea.Cmd
				m.diffVP, cmd = m.diffVP.Update(msg)
				return m, cmd
			}
			if up {
				m.moveCards(-1)
			} else {
				m.moveCards(1)
			}
			return m, m.syncPanes()
		case scrDetail:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
		return m, nil

	case tea.MouseButtonLeft, tea.MouseButtonNone:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			m.dblClick = m.registerPress(msg)
		}
		// a press on the seam between two panes grabs it: dragging trades
		// width between them, per layout, until the button lets go
		if m.screen == scrMain && m.threePane() {
			switch msg.Action {
			case tea.MouseActionPress:
				if msg.Button == tea.MouseButtonLeft {
					if s, ok := m.seamAt(msg); ok {
						m.dragSeam = s
						m.dragLastX = msg.X
						return m, nil
					}
				}
			case tea.MouseActionMotion:
				if m.dragSeam >= 0 {
					m.dragSeamTo(msg.X)
					return m, nil
				}
			case tea.MouseActionRelease:
				if m.dragSeam >= 0 {
					m.dragSeam = -1
					return m, nil
				}
			}
		}
		// drag selection, like a normal terminal: press anchors, drag
		// extends, release copies to the clipboard. The git pane selects over
		// its rendered text; the claude and shell panes over terminal cells.
		if m.screen == scrMain && m.threePane() {
			if done, cmd := m.selectGitText(msg); done {
				return m, cmd
			}
			s, z, top := m.terms[m.claudeDir()], m.zones.Get("pane:claude"), 2
			if sh, zt := m.termSession(m.claudeDir()), m.zones.Get("pane:term"); sh != nil && (sh.selecting() || (zt != nil && !zt.IsZero() && zt.InBounds(msg))) {
				s, z = sh, zt
				// the shell's tab row (and the setup banner) sit above it
				top = 2 + tabBarH + m.termBannerH()
			}
			if s != nil {
				inPane := z != nil && !z.IsZero() && z.InBounds(msg)
				switch msg.Action {
				case tea.MouseActionPress:
					if msg.Button == tea.MouseButtonLeft && inPane {
						x, y := z.Pos(msg)
						// the zone starts inside: body pad, title+rule
						if m.dblClick && s.selPressWord(x-1, y-top) {
							return m, nil
						}
						s.selPress(x-1, y-top)
						return m, nil
					}
					s.clearSel()
				case tea.MouseActionMotion:
					if s.selecting() && z != nil && !z.IsZero() {
						x, y := z.Pos(msg)
						s.selDrag(x-1, y-top)
						return m, nil
					}
				case tea.MouseActionRelease:
					if s.selecting() {
						text, moved := s.selRelease()
						if moved {
							if text != "" {
								if err := copyToClipboard(text); err != nil {
									m.err = err
								} else {
									m.copiedUntil = time.Now().Add(2 * time.Second)
									m.copiedFrom = paneClaude
								}
							}
							return m, nil
						}
						// no movement: fall through and treat as a click
					}
				}
			}
		}
		if msg.Action != tea.MouseActionRelease || msg.Button != tea.MouseButtonLeft {
			return m, nil
		}
		return m.handleClick(msg)
	}
	return m, nil
}

// ---- seam dragging ----

// seamPairs are the current layout's vertical seams as the zones either side
// of each; a seam's index is the boundary it moves in bandCols' columns.
func (m Model) seamPairs() [][2]string {
	// in the stacked layout the issues strip sits above the band, so only
	// the work panes share vertical seams; a stacked column is reached by
	// its top pane
	spec, _ := m.bandSpec()
	var pairs [][2]string
	for i := 1; i < len(spec); i++ {
		pairs = append(pairs, [2]string{paneZoneID(spec[i-1][0]), paneZoneID(spec[i][0])})
	}
	return pairs
}

// seamAt reports which seam the pointer is on: the border columns between
// two neighbouring panes, over the left pane's rows.
func (m Model) seamAt(msg tea.MouseMsg) (int, bool) {
	for i, p := range m.seamPairs() {
		za, zb := m.zones.Get(p[0]), m.zones.Get(p[1])
		if za == nil || zb == nil || za.IsZero() || zb.IsZero() {
			continue
		}
		if msg.X > za.EndX && msg.X < zb.StartX &&
			msg.Y >= za.StartY && msg.Y <= za.EndY {
			return i, true
		}
	}
	return 0, false
}

// dragSeamTo moves the held seam to the pointer's column. The offset is kept
// per layout mode — each arrangement holds its own shape — and clamped to
// what the two columns can trade, so dragging back after hitting the floor
// answers immediately instead of unwinding a phantom debt.
func (m *Model) dragSeamTo(x int) {
	dx := x - m.dragLastX
	if dx == 0 {
		return
	}
	m.dragLastX = x
	mode := m.layoutMode()
	deltas := m.seamDrag[mode]
	for len(deltas) <= m.dragSeam {
		deltas = append(deltas, 0)
	}
	m.seamDrag[mode] = deltas
	want := deltas[m.dragSeam] + dx
	deltas[m.dragSeam] = 0 // measure the columns as the other seams leave them
	cols := m.bandCols(m.bandWidth())
	if m.dragSeam < len(cols)-1 {
		deltas[m.dragSeam] = clampSeam(want, cols[m.dragSeam], cols[m.dragSeam+1])
	}
	m.resize()
}

// overGitPane reports whether a mouse event lands in the git pane. Scrolling
// follows the pointer rather than the focused pane, the way a terminal does.
func (m Model) overGitPane(msg tea.MouseMsg) bool {
	z := m.zones.Get("pane:diff")
	return z != nil && !z.IsZero() && z.InBounds(msg)
}

// paneUnder reports which panel the pointer sits over, so the wheel can work
// it without stealing focus from the pane the keyboard is in.
func (m Model) paneUnder(msg tea.MouseMsg) (int, bool) {
	if !m.threePane() {
		return 0, false
	}
	for _, p := range []struct {
		id   string
		pane int
	}{
		{"pane:claude", paneClaude},
		{"pane:ide", paneIDE},
		{"pane:diff", paneDiff},
		{"pane:term", paneTerm},
		{"pane:issues", paneIssues},
	} {
		if z := m.zones.Get(p.id); z != nil && !z.IsZero() && z.InBounds(msg) {
			return p.pane, true
		}
	}
	return 0, false
}

// paneZoneID is the zone a pane's inside is marked with.
func paneZoneID(pane int) string {
	switch pane {
	case paneClaude:
		return "pane:claude"
	case paneIDE:
		return "pane:ide"
	case paneTerm:
		return "pane:term"
	case paneDiff:
		return "pane:diff"
	}
	return "pane:issues"
}

// paneBodyPos converts a mouse event into a cell of a terminal pane's body:
// the zone covers the pane's inside, so the title and its rule sit above the
// body and a column of padding to its left. The shell's grid sits under its
// tab row as well.
func (m Model) paneBodyPos(pane int, msg tea.MouseMsg) (x, y int, ok bool) {
	z := m.zones.Get(paneZoneID(pane))
	if z == nil || z.IsZero() {
		return 0, 0, false
	}
	cx, cy := z.Pos(msg)
	top := 2
	if pane == paneTerm {
		top += tabBarH + m.termBannerH()
	}
	return cx - 1, cy - top, true
}

// gitBodyPos converts a mouse event into a position in the git pane's body:
// the pane's zone covers its inside, so only the title and rule are above it.
func (m Model) gitBodyPos(msg tea.MouseMsg) (col, line int) {
	z := m.zones.Get("pane:diff")
	if z == nil || z.IsZero() {
		return -1, -1
	}
	x, y := z.Pos(msg)
	return x - 1, y - 2
}

// files-mode regions of the git pane, each scrolling on its own.
const (
	gitRegionUnstaged = iota
	gitRegionStaged
	gitRegionDiff
)

// gitRegionAt tells which region the pointer is over in files mode. The tab
// row sits above the file lists, so the body line is measured under it.
func (m Model) gitRegionAt(msg tea.MouseMsg) int {
	w, h := m.gitContentSize()
	listH, lw := m.gitFilesLayout(w, h)
	col, line := m.gitBodyPos(msg)
	line -= tabBarH
	if line >= listH || line < 0 {
		return gitRegionDiff
	}
	if col <= lw {
		return gitRegionUnstaged
	}
	return gitRegionStaged
}

// scrollGitRegion moves the view under the pointer: one row for the file
// lists, which are short, and three lines for the diff below them.
func (m *Model) scrollGitRegion(msg tea.MouseMsg, up bool) {
	w, h := m.gitContentSize()
	listH, _ := m.gitFilesLayout(w, h)
	switch r := m.gitRegionAt(msg); r {
	case gitRegionUnstaged, gitRegionStaged:
		off := &m.gitScroll[r]
		if up {
			*off--
		} else {
			*off++
		}
		*off = clampScroll(*off, len(m.gitList(r)), listH-1)
	default:
		if up {
			m.scrollGitDiff(-3)
		} else {
			m.scrollGitDiff(3)
		}
	}
}

// scrollGitLogRegion moves the view under the pointer in log mode: the
// commit list a row at a time, the patch below it three lines.
func (m *Model) scrollGitLogRegion(msg tea.MouseMsg, up bool) {
	_, h := m.gitContentSize()
	listH := m.gitLogLayout(h)
	if _, line := m.gitBodyPos(msg); line-tabBarH >= 0 && line-tabBarH < listH {
		delta := 1
		if up {
			delta = -1
		}
		m.commitScroll = clampScroll(m.commitScroll+delta, len(m.logRows), listH)
		return
	}
	if up {
		m.scrollCommitDiff(-3)
	} else {
		m.scrollCommitDiff(3)
	}
}

// selectGitText runs a drag selection over the git pane's rendered text:
// press anchors, motion extends, release copies. It reports whether it
// consumed the event.
func (m *Model) selectGitText(msg tea.MouseMsg) (bool, tea.Cmd) {
	switch msg.Action {
	case tea.MouseActionPress:
		if msg.Button != tea.MouseButtonLeft || !m.overGitPane(msg) {
			m.gitSel.clear()
			return false, nil
		}
		col, line := m.gitBodyPos(msg)
		if m.dblClick {
			// a double click on a file row opens it rather than selecting
			// its name: leave the release to the ordinary click path
			if _, _, ok := m.gitFileRowAt(msg); ok {
				m.gitSel.clear()
				return false, nil
			}
			if m.pressGitWord(col, line) {
				return true, nil
			}
		}
		m.gitSel.press(col, line)
		return true, nil
	case tea.MouseActionMotion:
		if !m.gitSel.on {
			return false, nil
		}
		col, line := m.gitBodyPos(msg)
		m.gitSel.drag(col, line)
		return true, nil
	case tea.MouseActionRelease:
		if !m.gitSel.on {
			return false, nil
		}
		if !m.gitSel.release() {
			return false, nil // a click, not a selection: let it through
		}
		a, b, ok := m.gitSel.bounds()
		if !ok {
			return true, nil
		}
		w, h := m.gitPaneSize()
		_, body := m.gitPaneContent(w, h)
		if text := selectedText(strings.Split(body, "\n"), a, b); text != "" {
			if err := copyToClipboard(text); err != nil {
				m.err = err
			} else {
				m.copiedUntil = time.Now().Add(2 * time.Second)
				m.copiedFrom = paneDiff
			}
		}
		return true, nil
	}
	return false, nil
}

// pressGitWord selects the word under a double click in the git pane. It
// reports false when there is no word there, leaving the press to start an
// ordinary drag instead.
func (m *Model) pressGitWord(col, line int) bool {
	if col < 0 || line < 0 {
		return false
	}
	w, h := m.gitPaneSize()
	_, body := m.gitPaneContent(w, h)
	lines := strings.Split(body, "\n")
	if line >= len(lines) {
		return false
	}
	plain := invisibleRE.ReplaceAllString(lines[line], "")
	from, to, ok := wordAtCol(plain, col)
	if !ok {
		return false
	}
	m.gitSel.pressWord(line, from, to)
	return true
}

// doubleClickWindow is how long after a press a second one on the same cell
// still counts as a double click.
const doubleClickWindow = 400 * time.Millisecond

// registerPress records a left press and reports whether it completes a
// double click: a second press on the same cell, soon enough after the first.
func (m *Model) registerPress(msg tea.MouseMsg) bool {
	now := time.Now()
	dbl := !m.lastPress.IsZero() && now.Sub(m.lastPress) <= doubleClickWindow &&
		msg.X == m.lastPressX && msg.Y == m.lastPressY
	if dbl {
		m.lastPress = time.Time{} // a third click starts a fresh count
	} else {
		m.lastPress, m.lastPressX, m.lastPressY = now, msg.X, msg.Y
	}
	return dbl
}

// clickTermTab handles a click on the shell pane's tab row: it switches to
// the tab under the pointer, opens a new shell on the +, or closes an extra
// shell on its ✕ — running or not, the way a terminal tab closes.
func (m *Model) clickTermTab(msg tea.MouseMsg) (tea.Cmd, bool) {
	dir := m.claudeDir()
	if dir == "" {
		return nil, false
	}
	if m.clicked(msg, "termtab:new") {
		return m.addTermTab(dir), true
	}
	if m.clicked(msg, "termtab:x") {
		if t := m.activeTermTab(dir); t != nil && t.kind != "shell" && t.kind != "setup" {
			m.closeTermTab(dir, t)
			return m.ensureTermTab(), true
		}
	}
	for i := range m.termTabsFor(dir) {
		if m.clicked(msg, termTabZoneID(i)) {
			m.termSel[dir] = i
			return m.ensureTermTab(), true
		}
	}
	return nil, false
}

func (m Model) clicked(msg tea.MouseMsg, id string) bool {
	z := m.zones.Get(id)
	return z != nil && !z.IsZero() && z.InBounds(msg)
}

// rowUnderMouse maps a click in the issues grid to the index of the row under
// the pointer, or -1 for anything that isn't a card: the pane's chrome, a
// group header, the filler below the list.
func (m Model) rowUnderMouse(msg tea.MouseMsg) int {
	z := m.zones.Get("pane:issues")
	if z == nil || z.IsZero() || !z.InBounds(msg) {
		return -1
	}
	if m.threePane() && !m.columnLayout() && m.pane != paneIssues {
		return -1 // the collapsed strip shows no rows to hit
	}
	// above the cards: the pane title and its rule in the panel layout, the
	// frame's top edge in the narrow one, then the header and its rule
	head := 3
	if m.threePane() {
		head = 4
	}
	_, y := z.Pos(msg)
	i := m.gridTop() + y - head
	if y < head || i >= len(m.refs) || m.refs[i].kind == rowHeader {
		return -1
	}
	return i
}

func (m Model) handleClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	m.err = nil
	switch m.screen {
	case scrMain:
		switch {
		case m.clicked(msg, "btn:connect"), m.clicked(msg, "btn:reauth"):
			return m.startAuth()
		case m.clicked(msg, "btn:new"):
			return m.openManual()
		case m.clicked(msg, "btn:search"):
			return m.openSearch()
		case m.clicked(msg, "btn:settings"):
			return m.openSettings()
		case m.clicked(msg, "pane:issues"):
			// a click on a card selects it before the pane takes focus,
			// so the work panes swing to the worktree that was hit
			if i := m.rowUnderMouse(msg); i >= 0 {
				m.table.SetCursor(i)
			}
			sync := m.syncPanes()
			mdl, cmd := m.focusPane(paneIssues)
			return mdl, tea.Batch(sync, cmd)
		}
		if m.threePane() && m.gitMode == gitModeCommit {
			switch {
			case m.clicked(msg, "btn:commit"):
				return m, m.submitCommit()
			case m.clicked(msg, "btn:gen"):
				if !m.generating {
					m.generating = true
					return m, generateCommitMsgCmd(m.gitFor)
				}
				return m, nil
			case m.clicked(msg, "btn:commit-cancel"):
				m.closeCommitForm()
				return m, nil
			}
		}
		if m.threePane() && m.gitMode == gitModeLog {
			for i := range m.commits {
				if m.clicked(msg, gitCommitZoneID(i)) {
					return m.clickGitCommit(i)
				}
			}
		}
		if staged, i, ok := m.gitFileRowAt(msg); ok {
			return m.clickGitFile(staged, i)
		}
		if m.threePane() && m.clicked(msg, "pane:ide") {
			return m.clickIDE(msg)
		}
		if m.threePane() {
			if mm, cmd, ok := m.clickGitTab(msg); ok {
				return mm, cmd
			}
		}
		switch {
		case m.clicked(msg, "pane:claude"):
			// a click on a URL inside the terminal opens it
			if s := m.terms[m.claudeDir()]; s != nil {
				z := m.zones.Get("pane:claude")
				x, y := z.Pos(msg)
				// pane chrome around the body: a pad column, title and rule
				if url := s.urlAt(x-1, y-2); url != "" {
					_ = openBrowser(url)
					return m, nil
				}
			}
			return m.focusPane(paneClaude)
		case m.clicked(msg, "pane:diff"):
			return m.focusPane(paneDiff)
		case m.clicked(msg, "pane:term"):
			if m.clicked(msg, "btn:setup") {
				cmd := m.toggleSetup()
				mm, fcmd := m.focusPane(paneTerm)
				return mm, tea.Batch(cmd, fcmd)
			}
			if cmd, ok := m.clickTermTab(msg); ok {
				mm, fcmd := m.focusPane(paneTerm)
				return mm, tea.Batch(cmd, fcmd)
			}
			if s := m.termSession(m.claudeDir()); s != nil {
				z := m.zones.Get("pane:term")
				x, y := z.Pos(msg)
				if url := s.urlAt(x-1, y-2-tabBarH-m.termBannerH()); url != "" {
					_ = openBrowser(url)
					return m, nil
				}
			}
			return m.focusPane(paneTerm)
		}
		return m, nil

	case scrDetail:
		switch {
		case m.clicked(msg, "btn:create"):
			if m.detailIssue != nil {
				is := *m.detailIssue
				m.detailIssue = nil
				m.startCreateFlow(is)
			}
		case m.clicked(msg, "btn:back"):
			m.detailIssue = nil
			m.screen = scrMain
		}
		return m, nil

	case scrRepoPick:
		for i := range m.repos {
			if m.clicked(msg, repoZoneID(i)) {
				m.repoIdx = i
				m.pendRepo = m.repos[i]
				return m.toEditBranch()
			}
		}
		return m, nil

	case scrSearch:
		for i := range m.searchResults {
			if m.clicked(msg, searchZoneID(i)) {
				m.searchSel = i
				return m.openSearchResult()
			}
		}
		if m.clicked(msg, "btn:back") {
			return m.closeSearch()
		}
		return m, nil

	case scrManual:
		switch {
		case m.clicked(msg, "btn:continue"):
			return m.submitManual()
		case m.clicked(msg, "btn:review"):
			return m.submitReview()
		case m.clicked(msg, "btn:back"):
			if !m.fetchingIssue && !m.fetchingPR {
				m.screen = scrMain
			}
		}
		return m, nil

	case scrTypePick:
		for i := range m.cfg.BranchTypes {
			if m.clicked(msg, typeZoneID(i)) {
				m.typeIdx = i
				return m.confirmType()
			}
		}
		if m.clicked(msg, "btn:back") {
			m.screen = scrMain
		}
		return m, nil

	case scrEditBranch:
		switch {
		case m.clicked(msg, "btn:create"):
			return m.submitEdit()
		case m.clicked(msg, "btn:back"):
			return m.backFromEdit()
		}
		return m, nil

	case scrDeleteConfirm:
		switch {
		case m.clicked(msg, "btn:remove"):
			return m.doRemove(false)
		case m.clicked(msg, "btn:remove-branch"):
			return m.doRemove(true)
		case m.clicked(msg, "btn:cancel"):
			m.cancelDelete()
		}
		return m, nil

	case scrGitHub:
		if m.clicked(msg, "btn:open") && m.deviceCode != nil {
			_ = openBrowser(m.deviceCode.VerificationURI)
		}
		if m.clicked(msg, "btn:cancel") {
			if m.ghCancel != nil {
				m.ghCancel()
				m.ghCancel = nil
			}
			m.deviceCode = nil
			m.screen = scrMain
		}
		return m, nil

	case scrAuth:
		switch {
		case m.clicked(msg, "auth:0"):
			m.setAuthFocus(0)
		case m.clicked(msg, "auth:1"):
			m.setAuthFocus(1)
		case m.clicked(msg, "btn:connect"):
			return m.submitAuth()
		case m.clicked(msg, "btn:cancel"):
			m.screen = scrMain
		}
		return m, textinput.Blink
	}
	return m, nil
}
