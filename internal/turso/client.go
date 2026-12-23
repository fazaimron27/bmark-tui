package turso

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultTimeout matches Elixir's Req receive_timeout: 30_000 ms.
	DefaultTimeout = 30 * time.Second
	// MaxResponseBody caps remote response bodies to avoid unbounded memory use.
	MaxResponseBody = 16 << 20 // 16 MiB
)

// RemoteLink is a string-keyed link row exchanged with the remote, mirroring
// Elixir's map shape. Keys: short_alias, original_url, tags, visit_count,
// inserted_at, updated_at, deleted_at. Missing keys and nil values are kept as
// distinct states for compatibility with the Elixir plan/crypto helpers.
type RemoteLink map[string]any

// FetchMeta records which remote rows had non-empty cleartext sensitive fields
// when a key was configured. Sync uses CleartextAliases to force a re-encrypting
// push for legacy/unencrypted rows.
type FetchMeta struct {
	CleartextFields  map[string][]string
	CleartextAliases []string
}

// Client is the remote contract sync and purge depend on. HTTPClient is the
// production implementation; tests inject in-memory fakes.
type Client interface {
	EnsureSchema(ctx context.Context, cfg Config) error
	SchemaExists(ctx context.Context, cfg Config) (bool, error)
	InspectSchema(ctx context.Context, cfg Config) (columns map[string]bool, exists bool, err error)
	FetchLinks(ctx context.Context, cfg Config) ([]RemoteLink, FetchMeta, error)
	UpsertLinks(ctx context.Context, cfg Config, links []RemoteLink) (int, error)
	PurgeTombstones(ctx context.Context, cfg Config) (int64, error)
}

type remoteColumn struct {
	Name string
	Type string
}

// Remote columns match Bmark.Link.columns/0 exactly. There is no id column and
// short_alias is the primary key.
var remoteColumns = []remoteColumn{
	{Name: "short_alias", Type: "TEXT PRIMARY KEY"},
	{Name: "original_url", Type: "TEXT NOT NULL"},
	{Name: "tags", Type: "TEXT NOT NULL DEFAULT ''"},
	{Name: "visit_count", Type: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "inserted_at", Type: "TEXT NOT NULL"},
	{Name: "updated_at", Type: "TEXT NOT NULL"},
	{Name: "deleted_at", Type: "TEXT"},
}

var (
	createTableSQL      = buildCreateTableSQL()
	selectLinksSQL      = "SELECT " + strings.Join(columnNames(), ", ") + " FROM links"
	upsertLinksSQL      = buildUpsertSQL()
	deleteTombstonesSQL = "DELETE FROM links WHERE deleted_at IS NOT NULL"
)

func columnNames() []string {
	names := make([]string, 0, len(remoteColumns))
	for _, col := range remoteColumns {
		names = append(names, col.Name)
	}
	return names
}

func buildCreateTableSQL() string {
	parts := make([]string, 0, len(remoteColumns))
	for _, col := range remoteColumns {
		parts = append(parts, col.Name+" "+col.Type)
	}
	return "CREATE TABLE IF NOT EXISTS links (" + strings.Join(parts, ", ") + ")"
}

func buildUpsertSQL() string {
	names := columnNames()
	placeholders := make([]string, len(names))
	for i := range names {
		placeholders[i] = "?"
	}
	updates := make([]string, 0, len(names)-1)
	for _, col := range names[1:] {
		updates = append(updates, col+" = excluded."+col)
	}
	return "INSERT INTO links (" + strings.Join(names, ", ") + ") VALUES (" +
		strings.Join(placeholders, ", ") + ") ON CONFLICT(" + names[0] +
		") DO UPDATE SET " + strings.Join(updates, ", ")
}

// HTTPClient is the only type that performs HTTP. Its zero value uses a shared
// client with DefaultTimeout; inject HTTP to customize transport/tests.
type HTTPClient struct {
	HTTP *http.Client
}

var sharedHTTPClient = &HTTPClient{HTTP: &http.Client{Timeout: DefaultTimeout}}

// NewHTTPClient returns a production client with a 30-second timeout.
func NewHTTPClient() *HTTPClient {
	return &HTTPClient{HTTP: &http.Client{Timeout: DefaultTimeout}}
}

func (c *HTTPClient) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return sharedHTTPClient.HTTP
}

// Execute is the package-level convenience using the default HTTP client.
func Execute(ctx context.Context, cfg Config, statements []Statement) ([]Result, error) {
	return sharedHTTPClient.Execute(ctx, cfg, statements)
}

// Execute sends statements as one Hrana pipeline request and decodes the
// response. There are no retries in v1, matching Elixir; transient failures
// surface to the user and can be retried manually.
func (c *HTTPClient) Execute(ctx context.Context, cfg Config, statements []Statement) ([]Result, error) {
	body, err := BuildRequests(statements)
	if err != nil {
		return nil, err
	}
	encoded, err := EncodeRequestBody(body)
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(cfg.URL, "/") + "/v2/pipeline"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, &TransportError{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
			err = fmt.Errorf("%w: %v", ctxErr, err)
		}
		return nil, &TransportError{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := readCapped(resp.Body, MaxResponseBody)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
			err = fmt.Errorf("%w: %v", ctxErr, err)
		}
		return nil, &TransportError{Err: err}
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{Status: resp.StatusCode, Body: respBody}
	}

	results, err := DecodeResults(respBody)
	if err != nil {
		return nil, err
	}
	if len(results) != len(statements) {
		return nil, &RemoteError{Message: "malformed pipeline response: unexpected result count"}
	}
	return results, nil
}

func readCapped(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &RemoteError{Message: "response body too large"}
	}
	return data, nil
}

// EnsureSchema creates the remote links table if needed and backfills missing
// columns using PRAGMA table_info. Per-column ALTER failures are ignored like
// Elixir; CREATE and PRAGMA failures are returned.
func (c *HTTPClient) EnsureSchema(ctx context.Context, cfg Config) error {
	if _, err := c.Execute(ctx, cfg, []Statement{{SQL: createTableSQL}}); err != nil {
		return err
	}
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA table_info(links)"}})
	if err != nil {
		return err
	}
	existing := existingColumnSet(results[0])
	for _, col := range remoteColumns {
		if existing[col.Name] {
			continue
		}
		bareType := strings.TrimSpace(strings.ReplaceAll(col.Type, "PRIMARY KEY", ""))
		_, _ = c.Execute(ctx, cfg, []Statement{{
			SQL: "ALTER TABLE links ADD COLUMN " + col.Name + " " + bareType,
		}})
	}
	return nil
}

func existingColumnSet(result Result) map[string]bool {
	existing := make(map[string]bool, len(result.Rows))
	nameIdx := -1
	for i, col := range result.Cols {
		if col == "name" {
			nameIdx = i
			break
		}
	}
	if nameIdx < 0 {
		return existing
	}
	for _, row := range result.Rows {
		if nameIdx >= len(row) {
			continue
		}
		if name, ok := row[nameIdx].(string); ok {
			existing[name] = true
		}
	}
	return existing
}

// InspectSchema runs only the read-only PRAGMA table_info(links) query. It
// returns the column set and whether the links table exists; it never creates
// or alters anything.
func (c *HTTPClient) InspectSchema(ctx context.Context, cfg Config) (map[string]bool, bool, error) {
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA table_info(links)"}})
	if err != nil {
		return nil, false, err
	}
	columns := existingColumnSet(results[0])
	exists := len(results[0].Rows) > 0
	return columns, exists, nil
}

// SchemaExists is the read-only existence check used by dry-run sync/purge.
func (c *HTTPClient) SchemaExists(ctx context.Context, cfg Config) (bool, error) {
	_, exists, err := c.InspectSchema(ctx, cfg)
	return exists, err
}

// FetchLinks selects every remote link, decrypts sensitive fields, and returns
// rows in remote order. Any decryption failure aborts the entire fetch before
// local data is touched. Cleartext metadata is only populated when a key is
// configured.
func (c *HTTPClient) FetchLinks(ctx context.Context, cfg Config) ([]RemoteLink, FetchMeta, error) {
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: selectLinksSQL}})
	if err != nil {
		return nil, FetchMeta{}, err
	}
	rows := RowsToMaps(results[0])

	meta := FetchMeta{CleartextFields: make(map[string][]string)}
	links := make([]RemoteLink, 0, len(rows))
	for _, row := range rows {
		alias, _ := row["short_alias"].(string)
		if cfg.EncryptionKey != nil {
			for _, field := range encryptedFields {
				value, ok := row[field]
				if !ok {
					continue
				}
				text, ok := value.(string)
				if ok && text != "" && !IsEncrypted(text) {
					meta.CleartextFields[alias] = append(meta.CleartextFields[alias], field)
				}
			}
		}

		decrypted, err := DecryptLink(row, cfg.EncryptionKey)
		if err != nil {
			return nil, FetchMeta{}, err
		}
		links = append(links, RemoteLink(decrypted))
	}

	if len(meta.CleartextFields) > 0 {
		aliases := make([]string, 0, len(meta.CleartextFields))
		for alias := range meta.CleartextFields {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)
		meta.CleartextAliases = aliases
	}
	return links, meta, nil
}

// UpsertLinks encrypts and upserts links in one pipeline. An empty list is a
// no-op that sends no request.
func (c *HTTPClient) UpsertLinks(ctx context.Context, cfg Config, links []RemoteLink) (int, error) {
	if len(links) == 0 {
		return 0, nil
	}

	statements := make([]Statement, 0, len(links))
	for _, link := range links {
		encrypted, err := EncryptLink(map[string]any(link), cfg.EncryptionKey)
		if err != nil {
			return 0, err
		}
		args := make([]any, 0, len(remoteColumns))
		for _, col := range remoteColumns {
			args = append(args, encrypted[col.Name])
		}
		statements = append(statements, Statement{SQL: upsertLinksSQL, Args: args})
	}

	if _, err := c.Execute(ctx, cfg, statements); err != nil {
		return 0, err
	}
	return len(links), nil
}

// PurgeTombstones deletes every remote tombstone and returns the affected row
// count.
func (c *HTTPClient) PurgeTombstones(ctx context.Context, cfg Config) (int64, error) {
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: deleteTombstonesSQL}})
	if err != nil {
		return 0, err
	}
	if len(results) != 1 {
		return 0, &RemoteError{Message: "malformed pipeline response: unexpected result count"}
	}
	return results[0].Affected, nil
}

// Ensure compile-time interface satisfaction.
var _ Client = (*HTTPClient)(nil)

// Ensure encoding/json remains linked for callers relying on RequestBody
// marshaling through standard json.Marshal.
var _ json.Marshaler = TypedValue{}
