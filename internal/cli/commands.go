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

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to open database: %v\n", err)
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to save link: %v\n", err)
		return err
	}

	_, _ = fmt.Fprintf(a.stdout, "Saved %s -> %s\n", link.ShortAlias, link.OriginalURL)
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
			_, _ = fmt.Fprintf(a.stdout, "No link found for alias: %s\n", opts.shortAlias)
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Failed to update link: %v\n", err)
		return err
	}

	_, _ = fmt.Fprintf(a.stdout, "Updated %s -> %s (%s)\n", opts.shortAlias, link.ShortAlias, link.OriginalURL)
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
			_, _ = fmt.Fprintf(a.stdout, "No link found for alias: %s\n", opts.shortAlias)
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Failed to get link: %v\n", err)
		return err
	}

	if opts.json {
		if err := renderLinkJSON(a.stdout, *link); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render link: %v\n", err)
			return err
		}
	} else {
		_, _ = fmt.Fprintln(a.stdout, link.OriginalURL)
	}

	if opts.copy {
		copyOut := a.stdout
		if opts.json {
			// Keep stdout pure JSON when --json and --copy are combined.
			copyOut = a.stderr
		}
		if copyErr := a.deps.Clipboard.Copy(ctx, link.OriginalURL); copyErr != nil {
			_, _ = fmt.Fprintf(copyOut, "Failed to copy to clipboard: %v\n", copyErr)
			return errs.ErrCopyFailed
		}
		_, _ = fmt.Fprintln(copyOut, "Copied to clipboard")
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
			_, _ = fmt.Fprintf(a.stdout, "Failed to open link: %v\n", err)
			return err
		}
		switch len(links) {
		case 0:
			_, _ = fmt.Fprintf(a.stdout, "No link found for alias or search: %s\n", opts.searchText)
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
				_, _ = fmt.Fprintf(a.stdout, "No link found for alias or search: %s\n", opts.alias)
				return err
			}
			_, _ = fmt.Fprintf(a.stdout, "Failed to open link: %v\n", err)
			return err
		}
		link = found
	}

	if err := a.deps.Opener.Open(ctx, link.OriginalURL, opts.incognito); err != nil {
		_, _ = fmt.Fprintf(a.stdout, "Failed to open link: %v\n", err)
		return err
	}

	if _, err := st.IncrementVisitCount(ctx, link.ID); err != nil {
		_, _ = fmt.Fprintf(a.stdout, "Failed to update visit count: %v\n", err)
		return err
	}

	_, _ = fmt.Fprintf(a.stdout, "Opened %s -> %s\n", link.ShortAlias, link.OriginalURL)
	return nil
}

func (a *app) chooseLink(searchText string, links []model.Link) (*model.Link, error) {
	_, _ = fmt.Fprintf(a.stdout, "Multiple matches found for '%s':\n", searchText)
	for i, link := range links {
		_, _ = fmt.Fprintf(a.stdout, "  %d) %s -> %s\n", i+1, link.ShortAlias, link.OriginalURL)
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to remove link: %v\n", getErr)
		return getErr
	}

	if opts.force {
		_, err = st.HardDeleteByAlias(ctx, opts.shortAlias)
	} else {
		_, err = st.DeleteSoftByAlias(ctx, opts.shortAlias)
	}
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			_, _ = fmt.Fprintf(a.stdout, "No link found for alias: %s\n", opts.shortAlias)
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Failed to remove link: %v\n", err)
		return err
	}

	if opts.force {
		_, _ = fmt.Fprintf(a.stdout, "Force-removed alias: %s\n", opts.shortAlias)
	} else {
		_, _ = fmt.Fprintf(a.stdout, "Removed alias: %s\n", opts.shortAlias)
	}

	_, _ = fmt.Fprintln(a.stdout, restoreHint(existing, a.goos()))
	return nil
}

func restoreHint(link *model.Link, goos string) string {
	if link == nil {
		return "Restore with: bmark add <short_alias> <original_url>"
	}

	hint := "Restore with: bmark add " +
		platform.QuoteArg(link.ShortAlias, goos) + " " +
		platform.QuoteArg(link.OriginalURL, goos)
	if tags := strings.TrimSpace(link.Tags); tags != "" {
		hint += " --tags " + platform.QuoteArg(tags, goos)
	}
	return hint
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to list links: %v\n", err)
		return err
	}

	if opts.json {
		if err := renderLinksJSON(a.stdout, links); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render links: %v\n", err)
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to list tags: %v\n", err)
		return err
	}

	if opts.json {
		if err := renderTagsJSON(a.stdout, tagCounts); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to render tags: %v\n", err)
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
		_, _ = fmt.Fprintf(a.stdout, "Failed to export links: %v\n", err)
		return err
	}

	_, _ = fmt.Fprintf(a.stdout, "Exported %d links to %s\n", count, filePath)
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
		switch {
		case errors.Is(err, errs.ErrFileNotFound):
			_, _ = fmt.Fprintln(a.stdout, "Import file not found")
		case errors.Is(err, errs.ErrInvalidJSON):
			_, _ = fmt.Fprintln(a.stdout, "Import file is not valid JSON")
		case errors.Is(err, errs.ErrInvalidFormat):
			_, _ = fmt.Fprintln(a.stdout, "Import JSON must be an array of links or an object with a 'links' array")
		default:
			_, _ = fmt.Fprintf(a.stdout, "Failed to import links: %v\n", err)
		}
		return err
	}

	prefix := "Import completed"
	if opts.dryRun {
		prefix = "Dry run import completed"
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

	_, _ = fmt.Fprintf(a.stdout,
		"%s: created=%d, updated=%d, skipped=%d, failed=%d\n",
		prefix, result.Created, result.Updated, result.Skipped, result.Failed,
	)
	return nil
}

func (a *app) backup(ctx context.Context, opts backupOptions) error {
	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	path := backup.BuildBackupFilePath(opts.dir, a.deps.Config.NowTime())
	count, err := backup.ExportToFile(ctx, st, path)
	if err != nil {
		_, _ = fmt.Fprintf(a.stdout, "Failed to create backup: %v\n", err)
		return err
	}

	_, _ = fmt.Fprintf(a.stdout, "Backup saved (%d links): %s\n", count, path)
	return nil
}

func (a *app) sync(ctx context.Context, opts dryRunOptions) error {
	runner := a.deps.SyncRunner
	if runner == nil {
		runner = sync.DefaultRunner{}
	}

	result, err := runner.Run(ctx, sync.Options{
		DryRun:     opts.dryRun,
		OnProgress: func(line string) { _, _ = fmt.Fprintln(a.stdout, line) },
		OpenStore:  a.openStore,
		Config:     a.deps.Config,
	})
	if err != nil {
		a.renderOperationError("sync", err)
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
		OnProgress: func(line string) { _, _ = fmt.Fprintln(a.stdout, line) },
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
	switch {
	case errors.Is(err, errs.ErrNotConfigured):
		_, _ = fmt.Fprintln(a.stdout, turso.SetupMessage())
	case errors.Is(err, errs.ErrRemoteEncrypted):
		_, _ = fmt.Fprintln(a.stdout, "The remote database is encrypted. Set BMARK_SYNC_KEY to your passphrase.")
	case errors.Is(err, errs.ErrDecryptionFailed):
		_, _ = fmt.Fprintln(a.stdout, "Decryption failed — wrong BMARK_SYNC_KEY for this remote database.")
	default:
		var httpErr *turso.HTTPError
		if errors.As(err, &httpErr) {
			if httpErr.Status == 401 || httpErr.Status == 403 {
				_, _ = fmt.Fprintln(a.stdout, turso.AuthErrorMessage())
				return
			}
			_, _ = fmt.Fprintf(a.stdout, "Failed to %s: remote returned HTTP %d. %s\n",
				operation, httpErr.Status, turso.HTTPErrorDetail(httpErr.Body))
			return
		}

		var transportErr *turso.TransportError
		if errors.As(err, &transportErr) {
			_, _ = fmt.Fprintf(a.stdout,
				"Failed to %s: could not reach the remote. Check TURSO_DATABASE_URL and your connection.\n",
				operation,
			)
			return
		}

		_, _ = fmt.Fprintf(a.stdout, "Failed to %s: %v\n", operation, err)
	}
}
