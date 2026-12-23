package sync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func row(alias, url, updated string, opts ...func(Link)) Link {
	link := Link{
		"short_alias":  alias,
		"original_url": url,
		"tags":         "",
		"visit_count":  int64(0),
		"inserted_at":  updated,
		"updated_at":   updated,
		"deleted_at":   nil,
	}
	for _, opt := range opts {
		opt(link)
	}
	return link
}

func withVisits(n int64) func(Link) {
	return func(link Link) { link["visit_count"] = n }
}

func withTags(tags string) func(Link) {
	return func(link Link) { link["tags"] = tags }
}

func withDeletedAt(deleted any) func(Link) {
	return func(link Link) { link["deleted_at"] = deleted }
}

func withInsertedAt(inserted any) func(Link) {
	return func(link Link) { link["inserted_at"] = inserted }
}

func TestPlanTruthTable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		local, remote []Link
		wantPull      []Link
		wantPush      []Link
		wantUnchanged int
	}{
		{
			name:     "local only",
			local:    []Link{row("gh", "https://github.com", "2026-01-01T00:00:00")},
			wantPush: []Link{row("gh", "https://github.com", "2026-01-01T00:00:00")},
		},
		{
			name:     "remote only",
			remote:   []Link{row("hex", "https://hex.pm", "2026-02-01T00:00:00", withVisits(4))},
			wantPull: []Link{row("hex", "https://hex.pm", "2026-02-01T00:00:00", withVisits(4))},
		},
		{
			name:          "identical",
			local:         []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withVisits(3))},
			remote:        []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withVisits(3))},
			wantUnchanged: 1,
		},
		{
			name:     "local newer pushes only",
			local:    []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(5))},
			remote:   []Link{row("gh", "https://old.example", "2026-01-01T00:00:00", withVisits(2))},
			wantPush: []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(5))},
		},
		{
			name:     "remote newer pulls only",
			local:    []Link{row("gh", "https://old.example", "2026-01-01T00:00:00", withVisits(2))},
			remote:   []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(5))},
			wantPull: []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(5), withInsertedAt("2026-01-01T00:00:00"))},
		},
		{
			name:     "ties keep local",
			local:    []Link{row("gh", "https://local.example", "2026-01-01T00:00:00", withTags("local"))},
			remote:   []Link{row("gh", "https://remote.example", "2026-01-01T00:00:00", withTags("remote"))},
			wantPush: []Link{row("gh", "https://local.example", "2026-01-01T00:00:00", withTags("local"))},
		},
		{
			name:     "max visits both sides differ",
			local:    []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(2))},
			remote:   []Link{row("gh", "https://old.example", "2026-01-01T00:00:00", withVisits(9))},
			wantPull: []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(9))},
			wantPush: []Link{row("gh", "https://new.example", "2026-06-01T00:00:00", withVisits(9))},
		},
		{
			name:          "inserted_at anchored local and excluded from diff",
			local:         []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withInsertedAt("2025-01-01T00:00:00"))},
			remote:        []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withInsertedAt("2024-01-01T00:00:00"))},
			wantUnchanged: 1,
		},
		{
			name:     "newer tombstone wins",
			local:    []Link{row("gh", "https://github.com", "2026-01-01T00:00:00")},
			remote:   []Link{row("gh", "https://github.com", "2026-06-01T00:00:00", withDeletedAt("2026-06-01T00:00:00"))},
			wantPull: []Link{row("gh", "https://github.com", "2026-06-01T00:00:00", withDeletedAt("2026-06-01T00:00:00"), withInsertedAt("2026-01-01T00:00:00"))},
		},
		{
			name:     "live newer resurrects",
			local:    []Link{row("gh", "https://new.example", "2026-06-01T00:00:00")},
			remote:   []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withDeletedAt("2026-01-01T00:00:00"))},
			wantPush: []Link{row("gh", "https://new.example", "2026-06-01T00:00:00")},
		},
		{
			name:          "blank deleted_at equivalence",
			local:         []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withDeletedAt(""))},
			remote:        []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withDeletedAt(nil))},
			wantUnchanged: 1,
		},
		{
			name:          "nil tags normalized to empty",
			local:         []Link{row("gh", "https://github.com", "2026-01-01T00:00:00", withTags(""))},
			remote:        []Link{row("gh", "https://github.com", "2026-01-01T00:00:00")},
			wantUnchanged: 1,
		},
		{
			name:     "duplicate alias last wins",
			local:    []Link{row("gh", "https://first.example", "2026-01-01T00:00:00"), row("gh", "https://second.example", "2026-02-01T00:00:00")},
			remote:   []Link{row("gh", "https://second.example", "2026-02-01T00:00:00")},
			wantPush: []Link{row("gh", "https://second.example", "2026-02-01T00:00:00")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Plan(tt.local, tt.remote, PlanOptions{})
			if err != nil {
				t.Fatalf("Plan() error = %v", err)
			}
			if tt.wantPull == nil {
				tt.wantPull = []Link{}
			}
			if tt.wantPush == nil {
				tt.wantPush = []Link{}
			}
			// Duplicate-alias local input keeps the second row as remote-equal,
			// so this case is actually unchanged; fix expectation here.
			if tt.name == "duplicate alias last wins" {
				tt.wantPush = []Link{}
				tt.wantUnchanged = 1
			}
			if !reflect.DeepEqual(got.Pull, tt.wantPull) {
				t.Errorf("Pull = %#v, want %#v", got.Pull, tt.wantPull)
			}
			if !reflect.DeepEqual(got.Push, tt.wantPush) {
				t.Errorf("Push = %#v, want %#v", got.Push, tt.wantPush)
			}
			if got.Unchanged != tt.wantUnchanged {
				t.Errorf("Unchanged = %d, want %d", got.Unchanged, tt.wantUnchanged)
			}
		})
	}
}

func TestPlanNilAndMissingFields(t *testing.T) {
	t.Parallel()

	t.Run("nil tags in merge become empty and differ appropriately", func(t *testing.T) {
		local := Link{
			"short_alias": "gh", "original_url": "https://github.com", "tags": nil,
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00", "updated_at": "2026-01-01T00:00:00",
		}
		remote := Link{
			"short_alias": "gh", "original_url": "https://github.com", "tags": "",
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00", "updated_at": "2026-01-01T00:00:00",
		}
		got, err := Plan([]Link{local}, []Link{remote}, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Pull) != 0 || len(got.Push) != 0 || got.Unchanged != 1 {
			t.Fatalf("plan = %#v, want unchanged", got)
		}
	})

	t.Run("nil timestamps local sorts oldest and pulls remote", func(t *testing.T) {
		local := row("gh", "https://github.com", "ignored")
		local["updated_at"] = nil
		local["inserted_at"] = nil
		remote := row("gh", "https://github.com", "2026-01-01T00:00:00")
		got, err := Plan([]Link{local}, []Link{remote}, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Pull) != 1 || len(got.Push) != 0 || got.Unchanged != 0 {
			t.Fatalf("plan = %#v", got)
		}
		if got.Pull[0]["inserted_at"] != "2026-01-01T00:00:00" || got.Pull[0]["updated_at"] != "2026-01-01T00:00:00" {
			t.Fatalf("merged timestamps = %#v", got.Pull[0])
		}
	})

	t.Run("malformed timestamps unequal fallback is gt", func(t *testing.T) {
		local := row("gh", "https://local.example", "not-a-date")
		remote := row("gh", "https://remote.example", "also-bad")
		got, err := Plan([]Link{local}, []Link{remote}, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		// compare(local, remote) == gt => local winner; remote differs => push.
		if len(got.Push) != 1 || got.Push[0]["original_url"] != "https://local.example" {
			t.Fatalf("plan = %#v", got)
		}
		if len(got.Pull) != 0 {
			t.Fatalf("pull = %#v, want empty", got.Pull)
		}
	})

	t.Run("malformed equal timestamps compare eq", func(t *testing.T) {
		local := row("gh", "https://local.example", "same-bad")
		remote := row("gh", "https://remote.example", "same-bad")
		got, err := Plan([]Link{local}, []Link{remote}, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 1 || len(got.Pull) != 0 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("missing alias uses empty key without panic", func(t *testing.T) {
		local := []Link{{"original_url": "https://a.example", "visit_count": int64(1)}}
		remote := []Link{{"short_alias": "", "original_url": "https://b.example", "visit_count": int64(1), "updated_at": "2026-01-01T00:00:00"}}
		got, err := Plan(local, remote, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Pull)+len(got.Push) == 0 {
			t.Fatalf("expected writes for empty alias, got %#v", got)
		}
	})
}

func TestPlanVisitCountErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		row  Link
	}{
		{name: "string", row: row("gh", "https://x.example", "2026-01-01T00:00:00", func(l Link) { l["visit_count"] = "nope" })},
		{name: "float", row: row("gh", "https://x.example", "2026-01-01T00:00:00", func(l Link) { l["visit_count"] = 1.5 })},
		{name: "bool", row: row("gh", "https://x.example", "2026-01-01T00:00:00", func(l Link) { l["visit_count"] = true })},
		{name: "overflow", row: row("gh", "https://x.example", "2026-01-01T00:00:00", func(l Link) { l["visit_count"] = uint64(1 << 63) })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Plan([]Link{tt.row}, nil, PlanOptions{}); err == nil {
				t.Fatal("Plan() error = nil, want visit_count error")
			}
		})
	}

	t.Run("string integer accepted", func(t *testing.T) {
		local := row("gh", "https://github.com", "2026-01-01T00:00:00", func(l Link) { l["visit_count"] = "7" })
		got, err := Plan([]Link{local}, nil, PlanOptions{})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 1 || got.Push[0]["visit_count"] != "7" {
			t.Fatalf("push = %#v", got.Push)
		}
	})
}

func TestPlanEncryptionForcing(t *testing.T) {
	t.Parallel()

	cleartext := row("gh", "https://github.com/a?b=1", "2026-01-01T00:00:00", withTags("dev,go"))
	remoteSame := row("gh", "https://github.com/a?b=1", "2026-01-01T00:00:00", withTags("dev,go"))

	t.Run("disabled ignores force aliases", func(t *testing.T) {
		got, err := Plan([]Link{cleartext}, []Link{remoteSame}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: false,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 0 || len(got.Pull) != 0 || got.Unchanged != 1 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("enabled forces unchanged cleartext row to push and drops unchanged", func(t *testing.T) {
		got, err := Plan([]Link{cleartext}, []Link{remoteSame}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 1 || len(got.Pull) != 0 || got.Unchanged != 0 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("enabled already encrypted merged row does not force", func(t *testing.T) {
		enc := row("gh", "bm1:abc", "2026-01-01T00:00:00", withTags("bm1:def"))
		got, err := Plan([]Link{enc}, []Link{row("gh", "bm1:abc", "2026-01-01T00:00:00", withTags("bm1:def"))}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 0 || got.Unchanged != 1 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("empty sensitive fields do not force", func(t *testing.T) {
		empty := row("gh", "", "2026-01-01T00:00:00", withTags(""))
		got, err := Plan([]Link{empty}, []Link{row("gh", "", "2026-01-01T00:00:00", withTags(""))}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 0 || got.Unchanged != 1 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("remote-only cleartext row pulls and pushes", func(t *testing.T) {
		remoteOnly := row("hex", "https://hex.pm", "2026-02-01T00:00:00", withVisits(4))
		got, err := Plan(nil, []Link{remoteOnly}, PlanOptions{
			ForcePushAliases:  []string{"hex"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Pull) != 1 || len(got.Push) != 1 || got.Unchanged != 0 {
			t.Fatalf("plan = %#v", got)
		}
	})

	t.Run("mixed cleartext and encrypted fields force from merged plaintext", func(t *testing.T) {
		// Fetch decrypts encrypted fields before Plan; force metadata marks the
		// row because tags was cleartext. The merged row is plaintext and must be
		// pushed as such so Upsert encrypts each field exactly once.
		remote := row("gh", "https://github.com", "2026-01-01T00:00:00", withTags("dev"))
		got, err := Plan([]Link{cleartext}, []Link{remote}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Push) != 1 {
			t.Fatalf("push = %#v", got.Push)
		}
		if got.Push[0]["original_url"] == "bm1:abc" || got.Push[0]["tags"] == "bm1:def" {
			t.Fatalf("push row is not plaintext: %#v", got.Push[0])
		}
	})

	t.Run("pulled and forced push counts both", func(t *testing.T) {
		// Local has older url (remote wins -> pull) while remote row is cleartext
		// and force push applies to merged remote values.
		local := row("gh", "https://old.example", "2026-01-01T00:00:00")
		remote := row("gh", "https://new.example", "2026-06-01T00:00:00")
		got, err := Plan([]Link{local}, []Link{remote}, PlanOptions{
			ForcePushAliases:  []string{"gh"},
			EncryptionEnabled: true,
		})
		if err != nil {
			t.Fatalf("Plan() error = %v", err)
		}
		if len(got.Pull) != 1 || len(got.Push) != 1 || got.Unchanged != 0 {
			t.Fatalf("plan = %#v", got)
		}
	})
}

func TestPlanMatchesElixirVectors(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "compat", "sync_plan_vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var fixture struct {
		Cases []struct {
			Name   string `json:"name"`
			Local  []Link `json:"local"`
			Remote []Link `json:"remote"`
			Want   struct {
				Pull      []Link `json:"pull"`
				Push      []Link `json:"push"`
				Unchanged int    `json:"unchanged"`
			} `json:"expected"`
		} `json:"cases"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			local := normalizeLinks(tc.Local)
			remote := normalizeLinks(tc.Remote)
			got, err := Plan(local, remote, PlanOptions{})
			if err != nil {
				t.Fatalf("Plan() error = %v", err)
			}
			wantPull := normalizeLinks(tc.Want.Pull)
			wantPush := normalizeLinks(tc.Want.Push)
			if !reflect.DeepEqual(got.Pull, wantPull) {
				t.Errorf("Pull mismatch\n got: %#v\nwant: %#v", got.Pull, wantPull)
			}
			if !reflect.DeepEqual(got.Push, wantPush) {
				t.Errorf("Push mismatch\n got: %#v\nwant: %#v", got.Push, wantPush)
			}
			if got.Unchanged != tc.Want.Unchanged {
				t.Errorf("Unchanged = %d, want %d", got.Unchanged, tc.Want.Unchanged)
			}
		})
	}
}

// normalizeLinks converts JSON-decoded json.Number values into int64 visit
// counts and adds/normalizes nothing else, preserving nil vs missing keys.
func normalizeLinks(links []Link) []Link {
	out := make([]Link, 0, len(links))
	for _, link := range links {
		copied := make(Link, len(link))
		for k, v := range link {
			if num, ok := v.(json.Number); ok {
				if i, err := num.Int64(); err == nil {
					v = i
				}
			}
			copied[k] = v
		}
		out = append(out, copied)
	}
	return out
}
