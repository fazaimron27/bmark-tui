package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

func (m *Model) loadLinksCmd(preferAlias string, fallbackIndex int) tea.Cmd {
	m.loadingList = true
	reqID := m.nextReqID()
	m.linksReqID = reqID
	m.pendingSelectAlias = preferAlias
	m.pendingSelectIndex = fallbackIndex

	ctx := m.ctx
	st := m.deps.Store
	filter := m.filter
	return func() tea.Msg {
		links, err := st.ListLinks(ctx, filter)
		return linksLoadedMsg{reqID: reqID, links: links, err: err}
	}
}

func (m *Model) loadTagsCmd() tea.Cmd {
	m.loadingTags = true
	reqID := m.nextReqID()
	m.tagsReqID = reqID

	ctx := m.ctx
	st := m.deps.Store
	return func() tea.Msg {
		tags, err := st.ListTags(ctx)
		if err != nil {
			return tagsLoadedMsg{reqID: reqID, err: err}
		}
		counts, err := st.CountViews(ctx)
		return tagsLoadedMsg{reqID: reqID, tags: tags, counts: counts, err: err}
	}
}

func (m *Model) refreshAllCmd(preferAlias string, fallbackIndex int) tea.Cmd {
	return tea.Batch(
		m.loadLinksCmd(preferAlias, fallbackIndex),
		m.loadTagsCmd(),
		m.spinner.Tick,
	)
}

func (m *Model) refreshPreservingSelectionCmd() tea.Cmd {
	alias := ""
	if link := m.currentLink(); link != nil {
		alias = link.ShortAlias
	}
	return m.refreshAllCmd(alias, m.selected)
}

type saveParams struct {
	shortAlias  string
	originalURL string
	tags        string
}

func (m *Model) saveLinkCmd(reqID uint64, kind formKind, oldAlias string, params saveParams) tea.Cmd {
	ctx := m.ctx
	st := m.deps.Store
	return func() tea.Msg {
		var (
			link model.Link
			err  error
		)
		if kind == formAdd {
			link, err = st.CreateLink(ctx, store.CreateParams{
				ShortAlias:  params.shortAlias,
				OriginalURL: params.originalURL,
				Tags:        params.tags,
				VisitCount:  0,
			})
		} else {
			url := params.originalURL
			tags := params.tags
			update := store.UpdateParams{URL: &url, Tags: &tags}
			if params.shortAlias != oldAlias {
				rename := params.shortAlias
				update.Rename = &rename
			}
			link, err = st.UpdateLiveByAlias(ctx, oldAlias, update)
		}
		return saveResultMsg{reqID: reqID, oldAlias: oldAlias, link: link, err: err}
	}
}

func deleteLinkCmd(ctx context.Context, st LinkStore, reqID uint64, alias string, force bool) tea.Cmd {
	return func() tea.Msg {
		var (
			link *model.Link
			err  error
		)
		if force {
			link, err = st.HardDeleteByAlias(ctx, alias)
		} else {
			link, err = st.DeleteSoftByAlias(ctx, alias)
		}
		return deleteResultMsg{reqID: reqID, link: link, force: force, alias: alias, err: err}
	}
}

func openLinkCmd(ctx context.Context, deps Deps, reqID uint64, link model.Link, incognito bool) tea.Cmd {
	return func() tea.Msg {
		msg := openFinishedMsg{reqID: reqID, link: link, incognito: incognito}
		if err := deps.Opener.Open(ctx, link.OriginalURL, incognito); err != nil {
			msg.err = err
			return msg
		}
		updated, err := deps.Store.IncrementVisitCount(ctx, link.ID)
		if err != nil {
			msg.incrementErr = err
			return msg
		}
		msg.incremented = true
		msg.updated = updated
		return msg
	}
}

func copyLinkCmd(ctx context.Context, clipboard platform.Clipboard, reqID uint64, url string) tea.Cmd {
	return func() tea.Msg {
		return copyFinishedMsg{reqID: reqID, err: clipboard.Copy(ctx, url)}
	}
}

func resolveTursoCmd(resolve func() (turso.Config, error), reqID uint64) tea.Cmd {
	return func() tea.Msg {
		cfg, err := resolve()
		return configResolvedMsg{reqID: reqID, cfg: cfg, err: err}
	}
}

func loadTombstonesCmd(ctx context.Context, st LinkStore, reqID uint64) tea.Cmd {
	return func() tea.Msg {
		count, err := st.CountTombstones(ctx)
		return tombstonesLoadedMsg{reqID: reqID, count: count, err: err}
	}
}

func exportFileCmd(ctx context.Context, svc BackupService, reqID uint64, kind exportKind, path string) tea.Cmd {
	return func() tea.Msg {
		count, err := svc.ExportToFile(ctx, path)
		return exportDoneMsg{reqID: reqID, count: count, path: path, kind: kind, err: err}
	}
}

func createBackupCmd(ctx context.Context, svc BackupService, reqID uint64, dir string, now time.Time) tea.Cmd {
	return func() tea.Msg {
		count, path, err := svc.CreateBackup(ctx, dir, now)
		return exportDoneMsg{reqID: reqID, count: count, path: path, kind: exportBackup, err: err}
	}
}

func importPreviewCmd(ctx context.Context, svc BackupService, reqID uint64, path, mode string) tea.Cmd {
	return func() tea.Msg {
		result, err := svc.ImportFromFile(ctx, path, backup.ImportOptions{Mode: mode, DryRun: true})
		return importPreviewMsg{reqID: reqID, result: result, err: err}
	}
}

func importRealCmd(ctx context.Context, svc BackupService, reqID uint64, path, mode string) tea.Cmd {
	return func() tea.Msg {
		result, err := svc.ImportFromFile(ctx, path, backup.ImportOptions{Mode: mode, DryRun: false})
		return importDoneMsg{reqID: reqID, result: result, err: err}
	}
}

func waitSyncMsg(ctx context.Context, runID uint64, progressCh <-chan string, doneCh <-chan syncDoneMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case line := <-progressCh:
			return syncProgressMsg{runID: runID, line: line}
		case done := <-doneCh:
			return done
		case <-ctx.Done():
			return syncDoneMsg{runID: runID, err: ctx.Err()}
		}
	}
}

func startSyncRunCmd(runCtx context.Context, deps Deps, runID uint64, dryRun bool, progressCh chan string, doneCh chan syncDoneMsg) tea.Cmd {
	return func() tea.Msg {
		go func() {
			result, err := deps.RunSync(runCtx, sync.Options{
				DryRun: dryRun,
				OnProgress: func(line string) {
					select {
					case progressCh <- line:
					case <-runCtx.Done():
					}
				},
			})
			doneCh <- syncDoneMsg{runID: runID, result: result, err: err}
		}()
		return waitSyncMsg(runCtx, runID, progressCh, doneCh)()
	}
}

func waitPurgeMsg(ctx context.Context, runID uint64, progressCh <-chan string, doneCh <-chan purgeDoneMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case line := <-progressCh:
			return purgeProgressMsg{runID: runID, line: line}
		case done := <-doneCh:
			return done
		case <-ctx.Done():
			return purgeDoneMsg{runID: runID, err: ctx.Err()}
		}
	}
}

func startPurgeRunCmd(runCtx context.Context, deps Deps, runID uint64, dryRun bool, progressCh chan string, doneCh chan purgeDoneMsg) tea.Cmd {
	return func() tea.Msg {
		go func() {
			result, err := deps.RunPurge(runCtx, purge.Options{
				DryRun: dryRun,
				OnProgress: func(line string) {
					select {
					case progressCh <- line:
					case <-runCtx.Done():
					}
				},
			})
			doneCh <- purgeDoneMsg{runID: runID, result: result, err: err}
		}()
		return waitPurgeMsg(runCtx, runID, progressCh, doneCh)()
	}
}

func checkUpdateCmd(ctx context.Context, svc update.Service, currentVersion string, reqID uint64) tea.Cmd {
	return func() tea.Msg {
		result, err := svc.Check(ctx, currentVersion)
		return upgradeCheckedMsg{reqID: reqID, result: result, err: err}
	}
}

func waitUpgradeMsg(ctx context.Context, runID uint64, progressCh <-chan string, doneCh <-chan upgradeDoneMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case line := <-progressCh:
			return upgradeProgressMsg{runID: runID, line: line}
		case done := <-doneCh:
			return done
		case <-ctx.Done():
			return upgradeDoneMsg{runID: runID, err: ctx.Err()}
		}
	}
}

func startUpgradeRunCmd(runCtx context.Context, svc update.Service, currentVersion string, runID uint64, progressCh chan string, doneCh chan upgradeDoneMsg) tea.Cmd {
	return func() tea.Msg {
		go func() {
			result, err := svc.Upgrade(runCtx, currentVersion, func(line string) {
				select {
				case progressCh <- line:
				case <-runCtx.Done():
				}
			})
			doneCh <- upgradeDoneMsg{runID: runID, result: result, err: err}
		}()
		return waitUpgradeMsg(runCtx, runID, progressCh, doneCh)()
	}
}

func toastExpireCmd(reqID uint64) tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return toastExpiredMsg{reqID: reqID}
	})
}

func debounceCmd(reqID uint64) tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg {
		return searchDebounceMsg{reqID: reqID}
	})
}
