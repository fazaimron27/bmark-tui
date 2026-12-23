package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func goldenPath(name string) string {
	return filepath.Join("..", "..", "testdata", "golden", name)
}

func assertGolden(t *testing.T, name, actual string) {
	t.Helper()

	path := goldenPath(name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(actual), 0o644); err != nil {
			t.Fatalf("update golden %s: %v", name, err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run UPDATE_GOLDEN=1 go test ./internal/cli to generate)", name, err)
	}
	if actual != string(want) {
		t.Fatalf("golden %s mismatch:\n--- want ---\n%s\n--- got ---\n%s", name, want, actual)
	}
}

func seedGoldenData(h *cliHarness) {
	h.createLink("gh", "https://example.com/search?a=1&b=2", "dev,code", 3)
	h.advance(time.Minute)
	h.createLink("hn", "https://news.ycombinator.com", "news", 0)
	h.advance(time.Minute)
	h.createLink("elx", "https://elixir-lang.org", "dev", 1)
}

func TestGoldenHelp(t *testing.T) {
	assertGolden(t, "help.golden", HelpText())
}

func TestGoldenCompletionFish(t *testing.T) {
	assertGolden(t, "completion_fish.golden", FishScript())
}

func TestGoldenJSONOutputs(t *testing.T) {
	t.Run("get --json", func(t *testing.T) {
		h := newCLIHarness(t)
		seedGoldenData(h)
		result := h.run("get", "gh", "--json")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("run = %#v", result)
		}
		assertGolden(t, "link.json.golden", result.Stdout)
	})

	t.Run("list --json", func(t *testing.T) {
		h := newCLIHarness(t)
		seedGoldenData(h)
		result := h.run("list", "--json")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("run = %#v", result)
		}
		assertGolden(t, "links.json.golden", result.Stdout)
	})

	t.Run("tags --json", func(t *testing.T) {
		h := newCLIHarness(t)
		seedGoldenData(h)
		result := h.run("tags", "--json")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("run = %#v", result)
		}
		assertGolden(t, "tags.json.golden", result.Stdout)
	})
}

func TestGoldenTableOutputs(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		h := newCLIHarness(t)
		seedGoldenData(h)
		result := h.run("list")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("run = %#v", result)
		}
		assertGolden(t, "list_table.golden", result.Stdout)
	})

	t.Run("tags", func(t *testing.T) {
		h := newCLIHarness(t)
		seedGoldenData(h)
		result := h.run("tags")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("run = %#v", result)
		}
		assertGolden(t, "tags_table.golden", result.Stdout)
	})
}
