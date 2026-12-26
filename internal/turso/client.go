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
	base := sharedHTTPClient.HTTP
	if c != nil && c.HTTP != nil {
		base = c.HTTP
	}
	// Never follow redirects for the Hrana pipeline. This prevents the
	// Authorization bearer token from being forwarded to a redirected host or
	// across an HTTPS-to-HTTP downgrade; 3xx responses surface as HTTPError.
	return &http.Client{
		Transport: base.Transport,
		Jar:       base.Jar,
		Timeout:   base.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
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
	respBody, err := c.postPipeline(ctx, cfg, body)
	if err != nil {
		return nil, err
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

func (c *HTTPClient) postPipeline(ctx context.Context, cfg Config, body RequestBody) ([]byte, error) {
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
		var remoteErr *RemoteError
		if errors.As(err, &remoteErr) {
			return nil, err
		}
		if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
			err = fmt.Errorf("%w: %v", ctxErr, err)
		}
		return nil, &TransportError{Err: err}
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{Status: resp.StatusCode, Body: respBody}
	}
	return respBody, nil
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

// EnsureSchema creates the remote links table if needed, backfills missing
// columns using PRAGMA table_info, and verifies the connector supports
// ON CONFLICT(short_alias). CREATE, PRAGMA, and non-idempotent ALTER failures
// are returned. A concurrent "duplicate column name" ALTER is tolerated
// because the copy already exists; a final schema inspection proves every
// column is present and short_alias is unique.
func (c *HTTPClient) EnsureSchema(ctx context.Context, cfg Config) error {
	if _, err := c.Execute(ctx, cfg, []Statement{{SQL: createTableSQL}}); err != nil {
		return err
	}
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA table_info(links)"}})
	if err != nil {
		return err
	}
	columns, primary, err := parseTableInfo(results[0])
	if err != nil {
		return err
	}
	altered := false
	for _, col := range remoteColumns {
		if columns[col.Name] {
			continue
		}
		bareType := strings.TrimSpace(strings.ReplaceAll(col.Type, "PRIMARY KEY", ""))
		_, alterErr := c.Execute(ctx, cfg, []Statement{{
			SQL: "ALTER TABLE links ADD COLUMN " + col.Name + " " + bareType,
		}})
		if alterErr != nil && !isDuplicateColumnError(alterErr) {
			return fmt.Errorf("add remote column %s: %w", col.Name, alterErr)
		}
		altered = true
	}

	if altered {
		verified, verifyErr := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA table_info(links)"}})
		if verifyErr != nil {
			return verifyErr
		}
		columns, primary, err = parseTableInfo(verified[0])
		if err != nil {
			return err
		}
	}
	for _, col := range remoteColumns {
		if !columns[col.Name] {
			return &RemoteError{Message: "remote schema links is missing column " + col.Name}
		}
	}
	if primary["short_alias"] {
		return nil
	}

	unique, err := c.hasUniqueAliasIndex(ctx, cfg)
	if err != nil {
		return err
	}
	if !unique {
		// A pre-existing table may have short_alias without a PRIMARY KEY or
		// UNIQUE constraint. Add a unique index so ON CONFLICT(short_alias)
		// works; fail clearly when duplicate aliases block index creation.
		if _, err := c.Execute(ctx, cfg, []Statement{{
			SQL: "CREATE UNIQUE INDEX IF NOT EXISTS bmark_tui_links_short_alias_unique ON links (short_alias)",
		}}); err != nil {
			return fmt.Errorf("ensure remote short_alias uniqueness: %w", err)
		}
		unique, err = c.hasUniqueAliasIndex(ctx, cfg)
		if err != nil {
			return err
		}
		if !unique {
			return &RemoteError{Message: "remote schema links could not enforce unique short_alias"}
		}
	}
	return nil
}

func isDuplicateColumnError(err error) bool {
	var remoteErr *RemoteError
	if !errors.As(err, &remoteErr) {
		return false
	}
	return strings.Contains(strings.ToLower(remoteErr.Message), "duplicate column name")
}

func parseTableInfo(result Result) (map[string]bool, map[string]bool, error) {
	present := make(map[string]bool, len(result.Rows))
	primary := make(map[string]bool, len(result.Rows))
	nameIdx := -1
	pkIdx := -1
	for i, col := range result.Cols {
		switch col {
		case "name":
			nameIdx = i
		case "pk":
			pkIdx = i
		}
	}
	if nameIdx < 0 {
		return nil, nil, &RemoteError{Message: "malformed schema response: missing name column"}
	}
	for _, row := range result.Rows {
		if nameIdx >= len(row) {
			return nil, nil, &RemoteError{Message: "malformed schema response: short row"}
		}
		name, ok := row[nameIdx].(string)
		if !ok || name == "" {
			return nil, nil, &RemoteError{Message: "malformed schema response: invalid column name"}
		}
		present[name] = true
		if pkIdx >= 0 {
			if pkIdx >= len(row) {
				return nil, nil, &RemoteError{Message: "malformed schema response: short row"}
			}
			if isPositiveInteger(row[pkIdx]) {
				primary[name] = true
			}
		}
	}
	return present, primary, nil
}

func isPositiveInteger(value any) bool {
	switch v := value.(type) {
	case int:
		return v > 0
	case int64:
		return v > 0
	case float64:
		return v > 0
	default:
		return false
	}
}

func (c *HTTPClient) hasUniqueAliasIndex(ctx context.Context, cfg Config) (bool, error) {
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA index_list(links)"}})
	if err != nil {
		return false, err
	}
	indexList := results[0]
	nameIdx, uniqueIdx, partialIdx := -1, -1, -1
	for i, col := range indexList.Cols {
		switch col {
		case "name":
			nameIdx = i
		case "unique":
			uniqueIdx = i
		case "partial":
			partialIdx = i
		}
	}
	if nameIdx < 0 || uniqueIdx < 0 {
		return false, &RemoteError{Message: "malformed schema response: missing index metadata"}
	}
	for _, row := range indexList.Rows {
		if nameIdx >= len(row) || uniqueIdx >= len(row) {
			return false, &RemoteError{Message: "malformed schema response: short index row"}
		}
		indexName, ok := row[nameIdx].(string)
		if !ok || indexName == "" {
			return false, &RemoteError{Message: "malformed schema response: invalid index name"}
		}
		if !isPositiveInteger(row[uniqueIdx]) {
			continue
		}
		if partialIdx >= 0 {
			if partialIdx >= len(row) {
				return false, &RemoteError{Message: "malformed schema response: short index row"}
			}
			if isPositiveInteger(row[partialIdx]) {
				continue
			}
		}
		quoted := strings.ReplaceAll(indexName, "'", "''")
		indexInfo, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA index_info('" + quoted + "')"}})
		if err != nil {
			return false, err
		}
		info := indexInfo[0]
		infoNameIdx := -1
		for i, col := range info.Cols {
			if col == "name" {
				infoNameIdx = i
				break
			}
		}
		if infoNameIdx < 0 {
			return false, &RemoteError{Message: "malformed schema response: missing index column name"}
		}
		if len(info.Rows) != 1 {
			continue
		}
		cols := info.Rows[0]
		if infoNameIdx >= len(cols) {
			return false, &RemoteError{Message: "malformed schema response: short index column row"}
		}
		colName, ok := cols[infoNameIdx].(string)
		if !ok {
			if cols[infoNameIdx] == nil {
				// Expression index entry; cannot satisfy a column conflict target.
				continue
			}
			return false, &RemoteError{Message: "malformed schema response: invalid index column name"}
		}
		if colName == "short_alias" {
			return true, nil
		}
	}
	return false, nil
}

// InspectSchema runs only the read-only PRAGMA table_info(links) query. It
// returns the column set and whether the links table exists; it never creates
// or alters anything.
func (c *HTTPClient) InspectSchema(ctx context.Context, cfg Config) (map[string]bool, bool, error) {
	results, err := c.Execute(ctx, cfg, []Statement{{SQL: "PRAGMA table_info(links)"}})
	if err != nil {
		return nil, false, err
	}
	columns, _, err := parseTableInfo(results[0])
	if err != nil {
		return nil, false, err
	}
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

// UpsertLinks encrypts and upserts links in one Hrana batch wrapped in an
// explicit transaction (BEGIN/COMMIT with conditional steps and a conditional
// ROLLBACK), so a mid-batch failure rolls back every step instead of leaving a
// partial push. An empty list is a no-op that sends no request.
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

	body, err := BuildBatchRequests(statements)
	if err != nil {
		return 0, err
	}
	respBody, err := c.postPipeline(ctx, cfg, body)
	if err != nil {
		return 0, err
	}
	if err := DecodeBatchResult(respBody, BatchTransactionSteps(len(statements))); err != nil {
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
