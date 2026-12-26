package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

// ImportOptions configures ImportFromFile. Mode defaults to "skip"; valid
// values are "skip" and "upsert".
type ImportOptions struct {
	Mode   string
	DryRun bool
}

// PreviewRow describes the intended or failed action for one import entry.
type PreviewRow struct {
	Action      string `json:"action"`
	ShortAlias  string `json:"short_alias"`
	OriginalURL string `json:"original_url"`
	Tags        string `json:"tags"`
	VisitCount  int    `json:"visit_count"`
}

// ImportResult reports import counts and optional dry-run preview rows.
type ImportResult struct {
	Created int
	Updated int
	Skipped int
	Failed  int
	Preview []PreviewRow
}

type normalizedEntry struct {
	ShortAlias  string
	OriginalURL string
	Tags        string
	VisitCount  int
}

// MaxImportSize caps the size of an import file so a malformed or hostile
// input cannot exhaust memory. Exports are small JSON documents; 64 MiB leaves
// ample headroom while remaining bounded.
const MaxImportSize = 64 << 20 // 64 MiB

// ImportFromFile reads a JSON export (array or {"links": [...]}) and imports
// its entries. Real imports run in a single transaction; dry runs write nothing
// and include preview rows.
func ImportFromFile(ctx context.Context, st *store.Store, path string, opts ImportOptions) (ImportResult, error) {
	mode := opts.Mode
	if mode == "" {
		mode = "skip"
	}
	if mode != "skip" && mode != "upsert" {
		return ImportResult{}, fmt.Errorf("%w: invalid import mode %q", errs.ErrInvalidInput, mode)
	}
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}

	entries, err := readEntries(ctx, path)
	if err != nil {
		return ImportResult{}, err
	}

	if opts.DryRun {
		return runImport(ctx, st, entries, mode, true)
	}

	var result ImportResult
	err = st.WithTx(ctx, func(tx *store.Store) error {
		imported, runErr := runImport(ctx, tx, entries, mode, false)
		if runErr != nil {
			return runErr
		}
		result = imported
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

func readEntries(ctx context.Context, path string) ([]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.ErrFileNotFound
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, errs.ErrInvalidFile
	}
	if info.Size() > MaxImportSize {
		return nil, fmt.Errorf("import file exceeds %d MiB limit", MaxImportSize>>20)
	}

	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.ErrFileNotFound
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	content, err := io.ReadAll(io.LimitReader(f, MaxImportSize+1))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.ErrFileNotFound
		}
		return nil, err
	}
	if len(content) > MaxImportSize {
		return nil, fmt.Errorf("import file exceeds %d MiB limit", MaxImportSize>>20)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return decodeEntries(content)
}

func decodeEntries(content []byte) ([]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber()

	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, errs.ErrInvalidJSON
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errs.ErrInvalidJSON
	}

	switch value := decoded.(type) {
	case []any:
		return value, nil
	case map[string]any:
		if rawVersion, exists := value["format_version"]; exists {
			versionNumber, ok := rawVersion.(json.Number)
			if !ok {
				return nil, errs.ErrInvalidFormat
			}
			version, err := strconv.ParseInt(versionNumber.String(), 10, 64)
			if err != nil || version != formatVersion {
				return nil, errs.ErrInvalidFormat
			}
		}
		links, ok := value["links"]
		if !ok {
			return nil, errs.ErrInvalidFormat
		}
		entries, ok := links.([]any)
		if !ok {
			return nil, errs.ErrInvalidFormat
		}
		return entries, nil
	default:
		return nil, errs.ErrInvalidFormat
	}
}

func runImport(ctx context.Context, st *store.Store, entries []any, mode string, dryRun bool) (ImportResult, error) {
	result := ImportResult{Preview: make([]PreviewRow, 0)}
	seen := make(map[string]bool)

	for _, raw := range entries {
		if err := ctx.Err(); err != nil {
			return ImportResult{}, err
		}
		entry, ok := raw.(map[string]any)
		if !ok {
			result.Failed++
			result.Preview = append(result.Preview, previewFromRaw("failed", raw))
			continue
		}

		attrs, ok := normalizeEntry(entry)
		if !ok {
			result.Failed++
			result.Preview = append(result.Preview, previewFromRaw("failed", entry))
			continue
		}
		// Validate up front so dry-run previews and real imports classify
		// invalid entries identically (failed, never create/update/skip).
		if err := model.ValidateLink(attrs.ShortAlias, attrs.OriginalURL, attrs.Tags); err != nil {
			result.Failed++
			if dryRun {
				result.Preview = append(result.Preview, previewRow("failed", attrs))
			}
			continue
		}

		alreadySeen := seen[attrs.ShortAlias]
		live, err := st.GetLiveByAlias(ctx, attrs.ShortAlias)
		if err != nil && !errors.Is(err, errs.ErrNotFound) {
			return ImportResult{}, err
		}
		exists := live != nil || alreadySeen

		switch {
		case !exists:
			if dryRun {
				result.Created++
				seen[attrs.ShortAlias] = true
				result.Preview = append(result.Preview, previewRow("create", attrs))
				continue
			}
			_, createErr := st.CreateLink(ctx, store.CreateParams{
				ShortAlias:  attrs.ShortAlias,
				OriginalURL: attrs.OriginalURL,
				Tags:        attrs.Tags,
				VisitCount:  attrs.VisitCount,
			})
			if createErr != nil {
				if isValidationError(createErr) {
					result.Failed++
					continue
				}
				return ImportResult{}, createErr
			}
			result.Created++

		case mode == "skip":
			result.Skipped++
			if dryRun {
				result.Preview = append(result.Preview, previewRow("skip", attrs))
			}

		default: // upsert
			if dryRun {
				result.Updated++
				result.Preview = append(result.Preview, previewRow("update", attrs))
				continue
			}
			originalURL := attrs.OriginalURL
			tags := attrs.Tags
			visitCount := attrs.VisitCount
			_, updateErr := st.UpdateLiveByAlias(ctx, attrs.ShortAlias, store.UpdateParams{
				URL:        &originalURL,
				Tags:       &tags,
				VisitCount: &visitCount,
			})
			if updateErr != nil {
				if isValidationError(updateErr) {
					result.Failed++
					continue
				}
				return ImportResult{}, updateErr
			}
			result.Updated++
		}
	}

	return result, nil
}

func isValidationError(err error) bool {
	var validationErr *model.ValidationError
	return errors.As(err, &validationErr)
}

func normalizeEntry(entry map[string]any) (normalizedEntry, bool) {
	shortAlias, ok := normalizeString(entry["short_alias"])
	if !ok {
		return normalizedEntry{}, false
	}
	originalURL, ok := normalizeString(entry["original_url"])
	if !ok {
		return normalizedEntry{}, false
	}

	tags := ""
	if raw, exists := entry["tags"]; exists {
		if value, isString := raw.(string); isString {
			tags = strings.TrimSpace(value)
		}
	}

	return normalizedEntry{
		ShortAlias:  shortAlias,
		OriginalURL: originalURL,
		Tags:        model.Normalize(tags),
		VisitCount:  normalizeVisitCount(entry["visit_count"]),
	}, true
}

func normalizeString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	return text, true
}

func normalizeVisitCount(value any) int {
	number, ok := value.(json.Number)
	if !ok {
		return 0
	}
	parsed, err := strconv.Atoi(number.String())
	if err != nil || parsed < 0 {
		return 0
	}
	return parsed
}

func previewRow(action string, attrs normalizedEntry) PreviewRow {
	return PreviewRow{
		Action:      action,
		ShortAlias:  attrs.ShortAlias,
		OriginalURL: attrs.OriginalURL,
		Tags:        attrs.Tags,
		VisitCount:  attrs.VisitCount,
	}
}

func previewFromRaw(action string, raw any) PreviewRow {
	row := PreviewRow{Action: action, ShortAlias: "unknown"}
	entry, ok := raw.(map[string]any)
	if !ok {
		return row
	}
	row.ShortAlias = previewString(entry, "short_alias", "unknown")
	row.OriginalURL = previewString(entry, "original_url", "")
	row.Tags = previewString(entry, "tags", "")
	row.VisitCount = normalizeVisitCount(entry["visit_count"])
	return row
}

func previewString(entry map[string]any, key, fallback string) string {
	value, ok := entry[key]
	if !ok || value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		if typed {
			return "true"
		}
		return fallback
	default:
		return fallback
	}
}
