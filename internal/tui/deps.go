package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
	"github.com/fazaimron27/bmark-tui/internal/version"
)

// LinkStore is the consumer-owned subset of the local store used by the TUI.
type LinkStore interface {
	ListLinks(ctx context.Context, f store.Filter) ([]model.Link, error)
	GetLiveByAlias(ctx context.Context, alias string) (*model.Link, error)
	CreateLink(ctx context.Context, p store.CreateParams) (model.Link, error)
	UpdateLiveByAlias(ctx context.Context, alias string, p store.UpdateParams) (model.Link, error)
	DeleteSoftByAlias(ctx context.Context, alias string) (*model.Link, error)
	HardDeleteByAlias(ctx context.Context, alias string) (*model.Link, error)
	IncrementVisitCount(ctx context.Context, id int64) (model.Link, error)
	ListTags(ctx context.Context) ([]store.TagCount, error)
	CountViews(ctx context.Context) (store.ViewCounts, error)
	CountTombstones(ctx context.Context) (int, error)
}

// BackupService is the consumer-owned subset of backup operations used by the
// TUI's backup/export/import modals.
type BackupService interface {
	ExportToFile(ctx context.Context, path string) (int, error)
	CreateBackup(ctx context.Context, dir string, now time.Time) (int, string, error)
	ImportFromFile(ctx context.Context, path string, opts backup.ImportOptions) (backup.ImportResult, error)
	BuildBackupFilePath(dir string, now time.Time) string
}

// Deps holds the TUI's injected dependencies. Tests supply fakes; production
// wiring lives in NewDefaultDeps/RunDefault.
type Deps struct {
	Store            LinkStore
	Backup           BackupService
	Opener           platform.Opener
	Clipboard        platform.Clipboard
	RunSync          func(ctx context.Context, opts sync.Options) (sync.Result, error)
	RunPurge         func(ctx context.Context, opts purge.Options) (purge.Result, error)
	Updater          update.Service
	ResolveTurso     func() (turso.Config, error)
	Now              func() time.Time
	IsTTY            func() bool
	Version          string
	GOOS             string
	DefaultBackupDir string

	// Runtime/testing knobs.
	Input         io.Reader
	Output        io.Writer
	InitialWidth  int
	InitialHeight int
	NoColor       bool
	Close         func() error
}

func (d Deps) withDefaults() Deps {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	if d.Version == "" {
		d.Version = version.String()
	}
	if d.Input == nil {
		d.Input = os.Stdin
	}
	if d.Output == nil {
		d.Output = os.Stdout
	}
	if d.ResolveTurso == nil {
		d.ResolveTurso = func() (turso.Config, error) { return turso.Config{}, errs.ErrNotConfigured }
	}
	if d.RunSync == nil {
		d.RunSync = func(context.Context, sync.Options) (sync.Result, error) {
			return sync.Result{}, errors.New("sync runner is not configured")
		}
	}
	if d.RunPurge == nil {
		d.RunPurge = func(context.Context, purge.Options) (purge.Result, error) {
			return purge.Result{}, errors.New("purge runner is not configured")
		}
	}
	if d.Updater == nil {
		d.Updater = update.NewClient()
	}
	if d.Opener == nil {
		d.Opener = platform.DefaultOpener{}
	}
	if d.Clipboard == nil {
		d.Clipboard = platform.DefaultClipboard{}
	}
	if d.DefaultBackupDir == "" {
		d.DefaultBackupDir = "backups"
	}
	return d
}

type storeAdapter struct {
	st *store.Store
}

func (a storeAdapter) ListLinks(ctx context.Context, f store.Filter) ([]model.Link, error) {
	return a.st.ListLinks(ctx, f)
}

func (a storeAdapter) GetLiveByAlias(ctx context.Context, alias string) (*model.Link, error) {
	return a.st.GetLiveByAlias(ctx, alias)
}

func (a storeAdapter) CreateLink(ctx context.Context, p store.CreateParams) (model.Link, error) {
	return a.st.CreateLink(ctx, p)
}

func (a storeAdapter) UpdateLiveByAlias(ctx context.Context, alias string, p store.UpdateParams) (model.Link, error) {
	return a.st.UpdateLiveByAlias(ctx, alias, p)
}

func (a storeAdapter) DeleteSoftByAlias(ctx context.Context, alias string) (*model.Link, error) {
	link, err := a.st.DeleteSoftByAlias(ctx, alias)
	if err != nil {
		return nil, err
	}
	return &link, nil
}

func (a storeAdapter) HardDeleteByAlias(ctx context.Context, alias string) (*model.Link, error) {
	link, err := a.st.HardDeleteByAlias(ctx, alias)
	if err != nil {
		return nil, err
	}
	return &link, nil
}

func (a storeAdapter) IncrementVisitCount(ctx context.Context, id int64) (model.Link, error) {
	return a.st.IncrementVisitCount(ctx, id)
}

func (a storeAdapter) ListTags(ctx context.Context) ([]store.TagCount, error) {
	return a.st.ListTags(ctx)
}

func (a storeAdapter) CountViews(ctx context.Context) (store.ViewCounts, error) {
	return a.st.CountViews(ctx)
}

func (a storeAdapter) CountTombstones(ctx context.Context) (int, error) {
	return a.st.CountTombstones(ctx)
}

type backupAdapter struct {
	st *store.Store
}

func (a backupAdapter) ExportToFile(ctx context.Context, path string) (int, error) {
	return backup.ExportToFile(ctx, a.st, path)
}

func (a backupAdapter) CreateBackup(ctx context.Context, dir string, now time.Time) (int, string, error) {
	return backup.CreateBackup(ctx, a.st, dir, now)
}

func (a backupAdapter) ImportFromFile(ctx context.Context, path string, opts backup.ImportOptions) (backup.ImportResult, error) {
	return backup.ImportFromFile(ctx, a.st, path, opts)
}

func (a backupAdapter) BuildBackupFilePath(dir string, now time.Time) string {
	return backup.BuildBackupFilePath(dir, now)
}

// NewDefaultDeps opens the local store and wires the production adapters. The
// returned Deps owns the store; Run closes it via Deps.Close.
func NewDefaultDeps(cfg config.Config, opener platform.Opener, clipboard platform.Clipboard) (Deps, error) {
	st, err := store.Open(cfg.DBPath, store.WithNow(cfg.Now))
	if err != nil {
		return Deps{}, err
	}

	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	deps := Deps{
		Store:            storeAdapter{st: st},
		Backup:           backupAdapter{st: st},
		Opener:           opener,
		Clipboard:        clipboard,
		Now:              now,
		IsTTY:            platform.IsTTY,
		Version:          version.String(),
		GOOS:             runtime.GOOS,
		DefaultBackupDir: cfg.BackupDir,
		Input:            os.Stdin,
		Output:           os.Stdout,
		NoColor:          noColorFromEnv(),
		Close:            st.Close,
		ResolveTurso: func() (turso.Config, error) {
			return turso.Resolve(cfg)
		},
		Updater: update.NewClient(),
		RunSync: func(ctx context.Context, opts sync.Options) (sync.Result, error) {
			// sync.Run closes the store it opens, so it gets a dedicated
			// connection rather than the TUI's long-lived store.
			return sync.Run(ctx, sync.Options{
				DryRun:     opts.DryRun,
				OnProgress: opts.OnProgress,
				Config:     cfg,
				OpenStore: func() (*store.Store, error) {
					return store.Open(cfg.DBPath, store.WithNow(cfg.Now))
				},
			})
		},
		RunPurge: func(ctx context.Context, opts purge.Options) (purge.Result, error) {
			return purge.Run(ctx, purge.Options{
				DryRun:     opts.DryRun,
				OnProgress: opts.OnProgress,
				Store:      st,
				Config:     cfg,
			})
		},
	}
	return deps, nil
}

func noColorFromEnv() bool {
	return noColorValue(os.Getenv("NO_COLOR"))
}

func noColorValue(value string) bool {
	return strings.TrimSpace(value) != ""
}

// RunDefault is the production entry point used by the CLI. It builds the
// default dependencies, runs the TUI, and closes the store on return.
func RunDefault(ctx context.Context, cfg config.Config, opener platform.Opener, clipboard platform.Clipboard) error {
	if !platform.IsTTY() {
		return errors.New("bmark-tui tui requires an interactive terminal")
	}
	deps, err := NewDefaultDeps(cfg, opener, clipboard)
	if err != nil {
		return err
	}
	return Run(ctx, deps)
}
