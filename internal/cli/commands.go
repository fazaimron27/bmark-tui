package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/version"
)

type app struct {
	deps   Deps
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func (a *app) goos() string {
	if a.deps.GOOS != "" {
		return a.deps.GOOS
	}
	return runtime.GOOS
}

func (a *app) openStore() (*store.Store, error) {
	st, err := store.Open(a.deps.Config.DBPath, store.WithNow(a.deps.Config.Now))
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.DatabaseOpenError(err))
		return nil, err
	}
	return st, nil
}

func (a *app) add(ctx context.Context, opts addOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	link, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  opts.shortAlias,
		OriginalURL: opts.originalURL,
		Tags:        model.Normalize(opts.tags),
		VisitCount:  0,
	})
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.SaveError(err))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.SaveSuccess(link.ShortAlias, link.OriginalURL))
	return nil
}

func (a *app) edit(ctx context.Context, opts editOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	params := store.UpdateParams{
		URL:    opts.url,
		Tags:   model.NormalizePtr(opts.tags),
		Rename: opts.rename,
	}

	link, err := st.UpdateLiveByAlias(ctx, opts.shortAlias, params)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			_, _ = fmt.Fprintln(a.stdout, errtext.NotFound(opts.shortAlias))
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, errtext.UpdateError(err))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.UpdateSuccess(opts.shortAlias, link.ShortAlias, link.OriginalURL))
	return nil
}

func (a *app) get(ctx context.Context, opts getOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	link, err := st.GetLiveByAlias(ctx, opts.shortAlias)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			_, _ = fmt.Fprintln(a.stdout, errtext.NotFound(opts.shortAlias))
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Failed to get link: %s\n", sanitize.Line(err.Error()))
		return err
	}

	if opts.json {
		if err := renderLinkJSON(a.stdout, *link); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render link: %s\n", sanitize.Line(err.Error()))
			return err
		}
	} else {
		_, _ = fmt.Fprintln(a.stdout, sanitize.Line(link.OriginalURL))
	}

	if opts.copy {
		copyOut := a.stdout
		if opts.json {
			// Keep stdout pure JSON when --json and --copy are combined.
			copyOut = a.stderr
		}
		if copyErr := a.deps.Clipboard.Copy(ctx, link.OriginalURL); copyErr != nil {
			_, _ = fmt.Fprintln(copyOut, errtext.CopyError(copyErr))
			return errs.ErrCopyFailed
		}
		_, _ = fmt.Fprintln(copyOut, errtext.CopySuccess)
	}

	return nil
}

func (a *app) open(ctx context.Context, opts openOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	var link *model.Link

	if opts.hasSearch {
		links, err := st.FindRankedLinks(ctx, opts.searchText)
		if err != nil {
			_, _ = fmt.Fprintln(a.stdout, errtext.OpenError(err))
			return err
		}
		switch len(links) {
		case 0:
			_, _ = fmt.Fprintf(a.stdout, "No link found for alias or search: %s\n", sanitize.Line(opts.searchText))
			return errs.ErrNotFound
		case 1:
			selected := links[0]
			link = &selected
		default:
			selected, err := a.chooseLink(opts.searchText, links)
			if err != nil {
				return err
			}
			link = selected
		}
	} else {
		found, err := st.GetLiveByAlias(ctx, opts.alias)
		if err != nil {
			if errors.Is(err, errs.ErrNotFound) {
				_, _ = fmt.Fprintf(a.stdout, "No link found for alias or search: %s\n", sanitize.Line(opts.alias))
				return err
			}
			_, _ = fmt.Fprintln(a.stdout, errtext.OpenError(err))
			return err
		}
		link = found
	}

	if err := a.deps.Opener.Open(ctx, link.OriginalURL, opts.incognito); err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.OpenError(err))
		return err
	}

	if _, err := st.IncrementVisitCount(ctx, link.ID); err != nil {
		_, _ = fmt.Fprintf(a.stdout, "Failed to update visit count: %s\n", sanitize.Line(err.Error()))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.OpenSuccess(link.ShortAlias, link.OriginalURL))
	return nil
}

func (a *app) chooseLink(searchText string, links []model.Link) (*model.Link, error) {
	_, _ = fmt.Fprintf(a.stdout, "Multiple matches found for '%s':\n", sanitize.Line(searchText))
	for i, link := range links {
		_, _ = fmt.Fprintf(a.stdout, "  %d) %s -> %s\n", i+1, sanitize.Line(link.ShortAlias), sanitize.Line(link.OriginalURL))
	}
	_, _ = fmt.Fprintf(a.stdout, "Select a number (1-%d) or 'q' to cancel: ", len(links))

	line, readErr := readLine(a.stdin)
	normalized := strings.ToLower(strings.TrimSpace(line))
	if readErr != nil && strings.TrimSpace(line) == "" {
		normalized = "q"
	}

	if normalized == "q" {
		_, _ = fmt.Fprintln(a.stdout, "Selection cancelled")
		return nil, errInvalidCommand
	}

	index, err := strconv.Atoi(normalized)
	if err != nil || index < 1 || index > len(links) {
		_, _ = fmt.Fprintln(a.stdout, "Invalid selection")
		return nil, errInvalidCommand
	}

	selected := links[index-1]
	return &selected, nil
}

func readLine(r io.Reader) (string, error) {
	reader := bufio.NewReader(r)
	line, err := reader.ReadString('\n')
	return line, err
}

func (a *app) rm(ctx context.Context, opts rmOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	existing, getErr := st.GetLiveByAlias(ctx, opts.shortAlias)
	if getErr != nil && !errors.Is(getErr, errs.ErrNotFound) {
		_, _ = fmt.Fprintln(a.stdout, errtext.RemoveError(getErr))
		return getErr
	}

	if opts.force {
		_, err = st.HardDeleteByAlias(ctx, opts.shortAlias)
	} else {
		_, err = st.DeleteSoftByAlias(ctx, opts.shortAlias)
	}
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			_, _ = fmt.Fprintln(a.stdout, errtext.NotFound(opts.shortAlias))
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, errtext.RemoveError(err))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.RemoveSuccess(opts.shortAlias, opts.force))
	if opts.force {
		_, _ = fmt.Fprintln(a.stdout, errtext.ForceDeleteWarning)
	}
	_, _ = fmt.Fprintln(a.stdout, errtext.RestoreHint(existing, a.goos()))
	return nil
}

func (a *app) upgrade(ctx context.Context, opts upgradeOptions) error {
	current := version.String()
	if opts.check {
		result, err := a.deps.Updater.Check(ctx, current)
		if err != nil {
			_, _ = fmt.Fprintln(a.stdout, errtext.UpgradeCheckError(err))
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, errtext.UpgradeCheckSummary(result))
		return nil
	}

	result, err := a.deps.Updater.Upgrade(ctx, current, func(line string) {
		if strings.TrimSpace(line) != "" {
			_, _ = fmt.Fprintln(a.stdout, sanitize.Line(line))
		}
	})
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.UpgradeError(err))
		return err
	}
	_, _ = fmt.Fprintln(a.stdout, errtext.UpgradeResultSummary(result))
	if result.Updated && result.RestartRequired {
		_, _ = fmt.Fprintln(a.stdout, errtext.UpgradeRestartHint)
	}
	return nil
}

func (a *app) list(ctx context.Context, opts listOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	links, err := st.ListLinks(ctx, store.Filter{
		Prefix: opts.prefix,
		Tag:    opts.tag,
		Search: opts.search,
		Top:    opts.top,
		Sort:   opts.sort,
	})
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.ListError(err))
		return err
	}

	if opts.json {
		if err := renderLinksJSON(a.stdout, links); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render links: %s\n", sanitize.Line(err.Error()))
			return err
		}
		return nil
	}
	renderLinks(a.stdout, links)
	return nil
}

func (a *app) tags(ctx context.Context, opts tagsOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	tagCounts, err := st.ListTags(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.TagsError(err))
		return err
	}

	if opts.json {
		if err := renderTagsJSON(a.stdout, tagCounts); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render tags: %s\n", sanitize.Line(err.Error()))
			return err
		}
		return nil
	}
	renderTags(a.stdout, tagCounts)
	return nil
}

func (a *app) export(ctx context.Context, filePath string) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	count, err := backup.ExportToFile(ctx, st, filePath)
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.ExportError(err))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.ExportSuccess(count, filePath))
	return nil
}

func (a *app) importFile(ctx context.Context, opts importOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	result, err := backup.ImportFromFile(ctx, st, opts.filePath, backup.ImportOptions{
		Mode:   opts.mode,
		DryRun: opts.dryRun,
	})
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.ImportError(err))
		return err
	}

	if opts.dryRun {
		_, _ = fmt.Fprintln(a.stdout, "Preview:")
		preview := make([]model.Link, 0, len(result.Preview))
		for _, row := range result.Preview {
			preview = append(preview, model.Link{
				ShortAlias:  row.ShortAlias,
				OriginalURL: row.OriginalURL,
				Tags:        row.Tags,
				VisitCount:  row.VisitCount,
			})
		}
		renderLinks(a.stdout, preview)
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.ImportSummary(opts.dryRun, result))
	return nil
}

func (a *app) backup(ctx context.Context, opts backupOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	dir := backup.DefaultBackupDir
	if opts.hasDir {
		dir = opts.dir
	} else if configured := strings.TrimSpace(a.deps.Config.BackupDir); configured != "" {
		dir = a.deps.Config.BackupDir
	}
	count, path, err := backup.CreateBackup(ctx, st, dir, a.deps.Config.NowTime())
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, errtext.BackupError(err))
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, errtext.BackupSuccess(count, path))
	return nil
}

func (a *app) sync(ctx context.Context, opts dryRunOptions) error {
	runner := a.deps.SyncRunner
	if runner == nil {
		runner = sync.DefaultRunner{}
	}

	var openFailed atomic.Bool
	openStore := func() (*store.Store, error) {
		st, openErr := a.openStore()
		if openErr != nil {
			openFailed.Store(true)
		}
		return st, openErr
	}
	result, err := runner.Run(ctx, sync.Options{
		DryRun:     opts.dryRun,
		OnProgress: func(line string) { _, _ = fmt.Fprintln(a.stdout, sanitize.Line(line)) },
		OpenStore:  openStore,
		Config:     a.deps.Config,
	})
	if err != nil {
		// openStore already printed the database-open error; avoid printing a
		// second "Failed to sync" line for the same failure.
		if !openFailed.Load() {
			a.renderOperationError("sync", err)
		}
		return err
	}

	renderSyncResult(a.stdout, result)
	return nil
}

func (a *app) purge(ctx context.Context, opts dryRunOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	runner := a.deps.PurgeRunner
	if runner == nil {
		runner = purge.DefaultRunner{}
	}

	result, err := runner.Run(ctx, purge.Options{
		DryRun:     opts.dryRun,
		OnProgress: func(line string) { _, _ = fmt.Fprintln(a.stdout, sanitize.Line(line)) },
		Store:      st,
		Config:     a.deps.Config,
	})
	if err != nil {
		a.renderOperationError("purge", err)
		return err
	}

	renderPurgeResult(a.stdout, result)
	return nil
}

func (a *app) renderOperationError(operation string, err error) {
	_, _ = fmt.Fprintln(a.stdout, errtext.OperationError(operation, err))
}
