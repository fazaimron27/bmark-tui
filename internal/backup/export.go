package backup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/store"
)

const formatVersion = 1

type exportLink struct {
	ShortAlias  string `json:"short_alias"`
	OriginalURL string `json:"original_url"`
	VisitCount  int    `json:"visit_count"`
	Tags        string `json:"tags"`
}

type exportPayload struct {
	FormatVersion int          `json:"format_version"`
	ExportedAt    string       `json:"exported_at"`
	Links         []exportLink `json:"links"`
}

// ExportToFile writes all live links to path as pretty-printed JSON, creating
// parent directories as needed, and returns the number of exported links.
//
// The file is written atomically through a temporary file in the destination
// directory and renamed into place with 0600 permissions so partial exports
// are never left behind and bookmark data is not world-readable.
func ExportToFile(ctx context.Context, st *store.Store, path string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	links, err := st.ListLinks(ctx, store.Filter{})
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	exported := make([]exportLink, 0, len(links))
	for _, link := range links {
		exported = append(exported, exportLink{
			ShortAlias:  link.ShortAlias,
			OriginalURL: link.OriginalURL,
			VisitCount:  link.VisitCount,
			Tags:        link.Tags,
		})
	}

	payload := exportPayload{
		FormatVersion: formatVersion,
		ExportedAt:    st.Now().UTC().Format(time.RFC3339),
		Links:         exported,
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return 0, err
		}
	}
	if dir == "" {
		dir = "."
	}

	tmp, err := os.CreateTemp(dir, ".bmark-tui-export-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	encoder := json.NewEncoder(tmp)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		return 0, err
	}
	if err := tmp.Sync(); err != nil {
		return 0, err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return 0, err
	}
	cleanup = false
	return len(links), nil
}
