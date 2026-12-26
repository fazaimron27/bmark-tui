package tui

import (
	"context"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
	testhelpers "github.com/fazaimron27/bmark-tui/test/helpers"
)

var fixedNow = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

type fakeStore struct {
	mu sync.Mutex

	links      []model.Link
	tags       []store.TagCount
	tagsSet    bool
	tombstones int
	nextID     int64
	now        time.Time

	listErr       error
	tagsErr       error
	createErr     error
	updateErr     error
	deleteErr     error
	hardDeleteErr error
	incrementErr  error
	countErr      error

	lastFilter store.Filter
	listCalls  int

	createCalls int
	created     []store.CreateParams

	updateCalls   int
	updateAliases []string
	updatedParams []store.UpdateParams

	deleteSoftCalls []string
	deleteHardCalls []string
	incrementCalls  int
	incrementIDs    []int64
	countCalls      int
}

func newFakeStore(links ...model.Link) *fakeStore {
	return &fakeStore{links: append([]model.Link(nil), links...), nextID: int64(len(links) + 1), now: fixedNow}
}

func (f *fakeStore) ListLinks(_ context.Context, filter store.Filter) ([]model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	f.lastFilter = filter
	if f.listErr != nil {
		return nil, f.listErr
	}
	result := make([]model.Link, 0, len(f.links))
	for _, link := range f.links {
		if link.DeletedAt != nil {
			continue
		}
		if filter.Prefix != "" && !strings.HasPrefix(strings.ToLower(link.ShortAlias), strings.ToLower(filter.Prefix)) {
			continue
		}
		if filter.Tag != "" {
			found := false
			for _, tag := range model.Split(link.Tags) {
				if strings.EqualFold(tag, filter.Tag) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if filter.Untagged && strings.TrimSpace(link.Tags) != "" {
			continue
		}
		if filter.Search != "" {
			needle := strings.ToLower(filter.Search)
			haystack := strings.ToLower(link.ShortAlias + " " + link.OriginalURL + " " + link.Tags)
			if !strings.Contains(haystack, needle) {
				continue
			}
		}
		result = append(result, link)
	}
	switch filter.Sort {
	case "visits":
		sort.SliceStable(result, func(i, j int) bool {
			if result[i].VisitCount != result[j].VisitCount {
				return result[i].VisitCount > result[j].VisitCount
			}
			return result[i].ShortAlias < result[j].ShortAlias
		})
	case "recent":
		sort.SliceStable(result, func(i, j int) bool {
			if !result[i].UpdatedAt.Equal(result[j].UpdatedAt) {
				return result[i].UpdatedAt.After(result[j].UpdatedAt)
			}
			return result[i].ShortAlias < result[j].ShortAlias
		})
	case "created":
		sort.SliceStable(result, func(i, j int) bool {
			if !result[i].InsertedAt.Equal(result[j].InsertedAt) {
				return result[i].InsertedAt.After(result[j].InsertedAt)
			}
			return result[i].ShortAlias < result[j].ShortAlias
		})
	default:
		sort.SliceStable(result, func(i, j int) bool { return result[i].ShortAlias < result[j].ShortAlias })
	}
	if filter.Top > 0 && len(result) > filter.Top {
		result = result[:filter.Top]
	}
	return result, nil
}

func (f *fakeStore) GetLiveByAlias(_ context.Context, alias string) (*model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.links {
		if f.links[i].ShortAlias == alias && f.links[i].DeletedAt == nil {
			linkCopy := f.links[i]
			return &linkCopy, nil
		}
	}
	return nil, errs.ErrNotFound
}

func (f *fakeStore) CreateLink(_ context.Context, p store.CreateParams) (model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	f.created = append(f.created, p)
	if f.createErr != nil {
		return model.Link{}, f.createErr
	}
	if err := model.ValidateLink(p.ShortAlias, p.OriginalURL, p.Tags); err != nil {
		return model.Link{}, err
	}
	for _, link := range f.links {
		if link.ShortAlias == p.ShortAlias && link.DeletedAt == nil {
			return model.Link{}, model.DuplicateAliasError()
		}
	}
	link := model.Link{
		ID:          f.nextID,
		ShortAlias:  p.ShortAlias,
		OriginalURL: p.OriginalURL,
		Tags:        p.Tags,
		VisitCount:  p.VisitCount,
		InsertedAt:  f.now,
		UpdatedAt:   f.now,
	}
	f.nextID++
	f.links = append(f.links, link)
	return link, nil
}

func (f *fakeStore) UpdateLiveByAlias(_ context.Context, alias string, p store.UpdateParams) (model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateCalls++
	f.updateAliases = append(f.updateAliases, alias)
	f.updatedParams = append(f.updatedParams, p)
	if f.updateErr != nil {
		return model.Link{}, f.updateErr
	}
	for i := range f.links {
		if f.links[i].ShortAlias != alias || f.links[i].DeletedAt != nil {
			continue
		}
		updated := f.links[i]
		if p.URL != nil {
			updated.OriginalURL = *p.URL
		}
		if p.Tags != nil {
			updated.Tags = *p.Tags
		}
		if p.Rename != nil {
			updated.ShortAlias = *p.Rename
		}
		if p.VisitCount != nil {
			updated.VisitCount = *p.VisitCount
		}
		if err := model.ValidateLink(updated.ShortAlias, updated.OriginalURL, updated.Tags); err != nil {
			return model.Link{}, err
		}
		if updated.ShortAlias != alias {
			for _, other := range f.links {
				if other.ID != updated.ID && other.ShortAlias == updated.ShortAlias && other.DeletedAt == nil {
					return model.Link{}, model.DuplicateAliasError()
				}
			}
		}
		updated.UpdatedAt = f.now
		f.links[i] = updated
		return updated, nil
	}
	return model.Link{}, errs.ErrNotFound
}

func (f *fakeStore) DeleteSoftByAlias(_ context.Context, alias string) (*model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteSoftCalls = append(f.deleteSoftCalls, alias)
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	for i := range f.links {
		if f.links[i].ShortAlias == alias && f.links[i].DeletedAt == nil {
			deleted := f.links[i]
			deletedAt := f.now
			deleted.DeletedAt = &deletedAt
			deleted.UpdatedAt = f.now
			f.links = append(f.links[:i], f.links[i+1:]...)
			f.tombstones++
			return &deleted, nil
		}
	}
	return nil, errs.ErrNotFound
}

func (f *fakeStore) HardDeleteByAlias(_ context.Context, alias string) (*model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteHardCalls = append(f.deleteHardCalls, alias)
	if f.hardDeleteErr != nil {
		return nil, f.hardDeleteErr
	}
	for i := range f.links {
		if f.links[i].ShortAlias == alias {
			deleted := f.links[i]
			f.links = append(f.links[:i], f.links[i+1:]...)
			return &deleted, nil
		}
	}
	return nil, errs.ErrNotFound
}

func (f *fakeStore) IncrementVisitCount(_ context.Context, id int64) (model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incrementCalls++
	f.incrementIDs = append(f.incrementIDs, id)
	if f.incrementErr != nil {
		return model.Link{}, f.incrementErr
	}
	for i := range f.links {
		if f.links[i].ID == id {
			f.links[i].VisitCount++
			f.links[i].UpdatedAt = f.now
			return f.links[i], nil
		}
	}
	return model.Link{}, errs.ErrNotFound
}

func (f *fakeStore) ListTags(_ context.Context) ([]store.TagCount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tagsErr != nil {
		return nil, f.tagsErr
	}
	if f.tagsSet {
		return append([]store.TagCount(nil), f.tags...), nil
	}
	counts := make(map[string]int)
	for _, link := range f.links {
		for _, tag := range model.Split(link.Tags) {
			counts[strings.ToLower(tag)]++
		}
	}
	result := make([]store.TagCount, 0, len(counts))
	for tag, count := range counts {
		result = append(result, store.TagCount{Tag: tag, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count != result[j].Count {
			return result[i].Count > result[j].Count
		}
		return result[i].Tag < result[j].Tag
	})
	return result, nil
}

func (f *fakeStore) CountViews(_ context.Context) (store.ViewCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tagsErr != nil {
		return store.ViewCounts{}, f.tagsErr
	}
	return countViewsForLinks(f.links), nil
}

func countViewsForLinks(links []model.Link) store.ViewCounts {
	var counts store.ViewCounts
	for _, link := range links {
		if link.DeletedAt != nil {
			continue
		}
		counts.Total++
		if strings.TrimSpace(link.Tags) == "" {
			counts.Untagged++
		}
	}
	return counts
}

func (f *fakeStore) CountTombstones(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.countCalls++
	if f.countErr != nil {
		return 0, f.countErr
	}
	return f.tombstones, nil
}

func (f *fakeStore) setError(field string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch field {
	case "list":
		f.listErr = err
	case "tags":
		f.tagsErr = err
	case "create":
		f.createErr = err
	case "update":
		f.updateErr = err
	case "delete":
		f.deleteErr = err
	case "hardDelete":
		f.hardDeleteErr = err
	case "increment":
		f.incrementErr = err
	case "count":
		f.countErr = err
	}
}

type fakeUpdateService struct {
	mu sync.Mutex

	checkResult update.CheckResult
	checkErr    error

	upgradeResult update.Result
	upgradeErr    error
	progress      []string
	onUpgrade     func(ctx context.Context, onProgress func(string)) (update.Result, error)

	checkCalls   int
	upgradeCalls int
	lastCurrent  string
	checkCtx     context.Context
	upgradeCtx   context.Context
}

func (f *fakeUpdateService) Check(ctx context.Context, currentVersion string) (update.CheckResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkCalls++
	f.lastCurrent = currentVersion
	f.checkCtx = ctx
	return f.checkResult, f.checkErr
}

func (f *fakeUpdateService) Upgrade(ctx context.Context, currentVersion string, onProgress func(string)) (update.Result, error) {
	f.mu.Lock()
	f.upgradeCalls++
	f.lastCurrent = currentVersion
	f.upgradeCtx = ctx
	onUpgrade := f.onUpgrade
	progress := append([]string(nil), f.progress...)
	result := f.upgradeResult
	err := f.upgradeErr
	f.mu.Unlock()

	if onUpgrade != nil {
		return onUpgrade(ctx, onProgress)
	}
	for _, line := range progress {
		if onProgress != nil {
			onProgress(line)
		}
	}
	return result, err
}

func (f *fakeUpdateService) setUpgradeResult(result update.Result, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upgradeResult = result
	f.upgradeErr = err
}

func (f *fakeUpdateService) setCheckResult(result update.CheckResult, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkResult = result
	f.checkErr = err
}

func (f *fakeUpdateService) lastCurrentVersion() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCurrent
}

func (f *fakeUpdateService) calls() (checkCalls, upgradeCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checkCalls, f.upgradeCalls
}

type backupImportCall struct {
	path string
	opts backup.ImportOptions
}

type backupCreateCall struct {
	dir string
	now time.Time
}

type fakeBackup struct {
	mu sync.Mutex

	exportCalls []string
	exportCount int
	exportErr   error
	onExport    func(ctx context.Context, path string) (int, error)

	createCalls []backupCreateCall
	createCount int
	createPath  string
	createErr   error
	onCreate    func(ctx context.Context, dir string, now time.Time) (int, string, error)

	importCalls  []backupImportCall
	importResult backup.ImportResult
	importErr    error
	onImport     func(path string, opts backup.ImportOptions) (backup.ImportResult, error)
	onImportCtx  func(ctx context.Context, path string, opts backup.ImportOptions) (backup.ImportResult, error)
}

func (f *fakeBackup) ExportToFile(ctx context.Context, path string) (int, error) {
	f.mu.Lock()
	f.exportCalls = append(f.exportCalls, path)
	onExport := f.onExport
	count := f.exportCount
	err := f.exportErr
	f.mu.Unlock()
	if onExport != nil {
		return onExport(ctx, path)
	}
	return count, err
}

func (f *fakeBackup) CreateBackup(ctx context.Context, dir string, now time.Time) (int, string, error) {
	f.mu.Lock()
	f.createCalls = append(f.createCalls, backupCreateCall{dir: dir, now: now})
	onCreate := f.onCreate
	count := f.createCount
	path := f.createPath
	err := f.createErr
	f.mu.Unlock()
	if onCreate != nil {
		return onCreate(ctx, dir, now)
	}
	if path == "" {
		path = backup.BuildBackupFilePath(dir, now)
	}
	return count, path, err
}

func (f *fakeBackup) ImportFromFile(ctx context.Context, path string, opts backup.ImportOptions) (backup.ImportResult, error) {
	f.mu.Lock()
	f.importCalls = append(f.importCalls, backupImportCall{path: path, opts: opts})
	onImport := f.onImport
	onImportCtx := f.onImportCtx
	result := f.importResult
	err := f.importErr
	f.mu.Unlock()
	if onImportCtx != nil {
		return onImportCtx(ctx, path, opts)
	}
	if onImport != nil {
		return onImport(path, opts)
	}
	return result, err
}

func (f *fakeBackup) BuildBackupFilePath(dir string, now time.Time) string {
	return backup.BuildBackupFilePath(dir, now)
}

func newTestModel(t *testing.T, deps Deps) *Model {
	t.Helper()
	if deps.Store == nil {
		deps.Store = newFakeStore()
	}
	if deps.Backup == nil {
		deps.Backup = &fakeBackup{exportCount: 2}
	}
	if deps.Opener == nil {
		deps.Opener = &testhelpers.FakeOpener{}
	}
	if deps.Clipboard == nil {
		deps.Clipboard = &testhelpers.FakeClipboard{}
	}
	if deps.Updater == nil {
		deps.Updater = &fakeUpdateService{checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true}}
	}
	if deps.ResolveTurso == nil {
		deps.ResolveTurso = func() (turso.Config, error) { return turso.Config{}, errs.ErrNotConfigured }
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return fixedNow }
	}
	if deps.Version == "" {
		deps.Version = "dev"
	}
	if deps.GOOS == "" {
		deps.GOOS = "linux"
	}
	if deps.DefaultBackupDir == "" {
		deps.DefaultBackupDir = "backups"
	}
	if deps.InitialWidth == 0 {
		deps.InitialWidth = 80
	}
	if deps.InitialHeight == 0 {
		deps.InitialHeight = 24
	}
	deps.NoColor = true
	return newModel(context.Background(), deps)
}

// loadModel starts Init and feeds deterministic load results.
func loadModel(t *testing.T, m *Model, links []model.Link, tags []store.TagCount) {
	t.Helper()
	st := m.deps.Store.(*fakeStore)
	st.mu.Lock()
	st.links = append([]model.Link(nil), links...)
	st.tags = append([]store.TagCount(nil), tags...)
	st.tagsSet = true
	st.mu.Unlock()

	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned nil command with store configured")
	}
	m.Update(linksLoadedMsg{reqID: m.linksReqID, links: links})
	m.Update(tagsLoadedMsg{reqID: m.tagsReqID, tags: tags, counts: countViewsForLinks(links)})
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	default:
		runes := []rune(k)
		if len(runes) == 1 {
			return tea.KeyPressMsg{Code: runes[0], Text: k}
		}
		panic("unknown key " + k)
	}
}

func press(m *Model, k string) tea.Cmd {
	_, cmd := m.Update(keyMsg(k))
	return cmd
}

func pressMsg(m *Model, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

// runFirst executes cmd and returns the first message in a batch, avoiding
// spinner tick commands that would use real timers.
func runFirst(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		if len(batch) == 0 {
			t.Fatal("empty batch")
		}
		msg = batch[0]()
	}
	return msg
}

func batchCommands(t *testing.T, cmd tea.Cmd) []tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		return []tea.Cmd(batch)
	}
	return []tea.Cmd{func() tea.Msg { return msg }}
}

func makeLink(id int64, alias, url, tags string, visits int) model.Link {
	return model.Link{
		ID:          id,
		ShortAlias:  alias,
		OriginalURL: url,
		Tags:        tags,
		VisitCount:  visits,
		InsertedAt:  fixedNow.Add(-time.Duration(id) * time.Hour),
		UpdatedAt:   fixedNow.Add(-time.Duration(id) * time.Minute),
	}
}

func sampleLinks() []model.Link {
	return []model.Link{
		makeLink(1, "alpha", "https://alpha.example.com/docs", "dev,go", 3),
		makeLink(2, "beta", "https://beta.example.com/very/long/path/that/needs/truncation", "reading", 12),
		makeLink(3, "gamma", "https://gamma.example.com", "", 0),
		makeLink(4, "delta", "https://delta.example.com/日本語/🚀", "dev,日本語", 7),
	}
}

func sampleTags() []store.TagCount {
	return []store.TagCount{
		{Tag: "dev", Count: 2},
		{Tag: "go", Count: 1},
		{Tag: "reading", Count: 1},
		{Tag: "日本語", Count: 1},
	}
}
