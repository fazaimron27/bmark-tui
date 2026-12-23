package backup

import (
	"bytes"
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
func ExportToFile(ctx context.Context, st *store.Store, path string) (int, error) {
	links, err := st.ListLinks(ctx, store.Filter{})
	if err != nil {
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

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		return 0, err
	}
	data := buffer.Bytes()

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return 0, err
	}
	return len(links), nil
}
