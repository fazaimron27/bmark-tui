package tui

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

var updateGolden = flag.Bool("update", false, "update golden view snapshots")

func TestViewGoldens(t *testing.T) {
	cases := []struct {
		name   string
		width  int
		height int
		setup  func(t *testing.T, m *Model)
	}{
		{
			name: "list_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				m.selected = 1
			},
		},
		{
			name: "list_120x40", width: 120, height: 40,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
			},
		},
		{
			name: "views_untagged_120x40", width: 120, height: 40,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "f")
				cmd := press(m, "j")
				pressMsg(m, runFirst(t, cmd))
			},
		},
		{
			name: "list_50x10", width: 50, height: 10,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				m.selected = 2
			},
		},
		{
			name: "too_small_40x10", width: 40, height: 10,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
			},
		},
		{
			name: "loading_80x24", width: 80, height: 24,
			setup: func(_ *testing.T, m *Model) {
				_ = m.Init()
			},
		},
		{
			name: "refresh_loading_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				_ = press(m, "r")
			},
		},
		{
			name: "filtered_list_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				m.filter.Search = "dev"
				msg := runFirst(t, m.loadLinksCmd("", 0))
				pressMsg(m, msg)
			},
		},
		{
			name: "empty_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, nil, nil)
			},
		},
		{
			name: "empty_filter_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, nil, nil)
				m.filter.Search = "missing"
			},
		},
		{
			name: "error_banner_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				m.setErrorBanner("list", "Failed to list links: db locked")
			},
		},
		{
			name: "detail_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "enter")
			},
		},
		{
			name: "detail_50x10", width: 50, height: 10,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "enter")
			},
		},
		{
			name: "add_form_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "a")
			},
		},
		{
			name: "form_validation_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "a")
				m.form.inputs[0].SetValue("bad alias")
				m.form.inputs[1].SetValue("ftp://example.com")
				m.form.inputs[2].SetValue("bad tag!")
				cmd := press(m, "enter")
				msg := batchCommands(t, cmd)[0]()
				pressMsg(m, msg)
			},
		},
		{
			name: "confirm_delete_soft_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "d")
			},
		},
		{
			name: "confirm_delete_force_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "d")
				press(m, "f")
			},
		},
		{
			name: "tag_picker_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "f")
			},
		},
		{
			name: "search_input_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "/")
				press(m, "a")
				press(m, "l")
			},
		},
		{
			name: "help_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "?")
			},
		},
		{
			name: "sync_not_configured_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				cmd := press(m, "S")
				pressMsg(m, runFirst(t, cmd))
			},
		},
		{
			name: "sync_configured_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				m.deps.ResolveTurso = configuredTurso
				loadModel(t, m, sampleLinks(), sampleTags())
				openConfiguredSync(t, m)
				press(m, "d")
			},
		},
		{
			name: "purge_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				st := m.deps.Store.(*fakeStore)
				st.tombstones = 3
				loadModel(t, m, sampleLinks(), sampleTags())
				openPurgeAndResolve(t, m)
			},
		},
		{
			name: "backup_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "b")
			},
		},
		{
			name: "export_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "x")
				press(m, "enter") // empty path validation error
			},
		},
		{
			name: "import_preview_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				svc := m.deps.Backup.(*fakeBackup)
				svc.importResult = backup.ImportResult{
					Created: 1, Updated: 1, Skipped: 1,
					Preview: []backup.PreviewRow{
						{Action: "create", ShortAlias: "import-one", OriginalURL: "https://example.com/one", Tags: "imported", VisitCount: 0},
						{Action: "update", ShortAlias: "import-two", OriginalURL: "https://example.com/two", Tags: "imported,work", VisitCount: 5},
						{Action: "skip", ShortAlias: "import-three", OriginalURL: "https://example.com/three", Tags: "", VisitCount: 2},
					},
				}
				press(m, "i")
				m.importModal.input.SetValue("/tmp/opencode/import.json")
				cmd := press(m, "enter")
				msg := batchCommands(t, cmd)[0]()
				pressMsg(m, msg)
			},
		},
		{
			name: "import_result_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				svc := m.deps.Backup.(*fakeBackup)
				svc.importResult = backup.ImportResult{
					Created: 1, Updated: 1, Skipped: 1,
					Preview: []backup.PreviewRow{
						{Action: "create", ShortAlias: "import-one", OriginalURL: "https://example.com/one", Tags: "imported"},
						{Action: "update", ShortAlias: "import-two", OriginalURL: "https://example.com/two", Tags: "imported,work", VisitCount: 5},
						{Action: "skip", ShortAlias: "import-three", OriginalURL: "https://example.com/three", VisitCount: 2},
					},
				}
				press(m, "i")
				m.importModal.input.SetValue("/tmp/opencode/import.json")
				cmd := press(m, "enter")
				pressMsg(m, batchCommands(t, cmd)[0]().(importPreviewMsg))
				svc.importResult = backup.ImportResult{Created: 1, Updated: 1, Skipped: 1}
				cmd = press(m, "enter")
				pressMsg(m, batchCommands(t, cmd)[0]().(importDoneMsg))
			},
		},
		{
			name: "upgrade_available_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				m.deps.Updater = &fakeUpdateService{checkResult: update.CheckResult{
					Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true,
					ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
				}}
				loadModel(t, m, sampleLinks(), sampleTags())
				cmd := press(m, "u")
				pressMsg(m, runFirst(t, cmd))
			},
		},
		{
			name: "upgrade_available_50x10", width: 50, height: 10,
			setup: func(t *testing.T, m *Model) {
				m.deps.Updater = &fakeUpdateService{checkResult: update.CheckResult{
					Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true,
					ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
				}}
				loadModel(t, m, sampleLinks(), sampleTags())
				cmd := press(m, "u")
				pressMsg(m, runFirst(t, cmd))
			},
		},
		{
			name: "toast_restore_80x24", width: 80, height: 24,
			setup: func(t *testing.T, m *Model) {
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "d")
				cmd := press(m, "enter")
				msg := batchCommands(t, cmd)[0]()
				refresh := pressMsg(m, msg)
				if refresh == nil {
					t.Fatal("expected delete refresh command")
				}
				batch := batchCommands(t, refresh)
				refreshBatch := batch[1]().(tea.BatchMsg)
				pressMsg(m, refreshBatch[0]().(linksLoadedMsg))
				pressMsg(m, refreshBatch[1]().(tagsLoadedMsg))
			},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(t, Deps{InitialWidth: tc.width, InitialHeight: tc.height})
			if tc.setup != nil {
				tc.setup(t, m)
			}
			view := m.View()
			if !view.AltScreen {
				t.Fatal("View().AltScreen = false")
			}
			if view.WindowTitle != "bmark-tui" {
				t.Fatalf("View().WindowTitle = %q, want bmark-tui", view.WindowTitle)
			}
			got := view.Content
			if strings.Contains(got, "\x1b") {
				t.Fatalf("no-color view contains ANSI escape: %q", got)
			}
			lines := strings.Split(got, "\n")
			if len(lines) != tc.height {
				t.Fatalf("view lines = %d, want %d", len(lines), tc.height)
			}
			for i, line := range lines {
				if w := displayWidth(line); w != tc.width {
					t.Fatalf("line %d width = %d, want %d: %q", i, w, tc.width, line)
				}
			}
			path := filepath.Join("testdata", "golden", tc.name+".txt")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with -update to create): %v", err)
			}
			want := strings.TrimSuffix(string(data), "\n")
			if got != want {
				t.Fatalf("golden mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", tc.name, got, want)
			}
		})
	}
}
