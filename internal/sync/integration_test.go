package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

var hranaColumnNames = []string{
	"short_alias", "original_url", "tags", "visit_count",
	"inserted_at", "updated_at", "deleted_at",
}

type hranaTestDB struct {
	mu              sync.Mutex
	tableExists     bool
	rows            map[string]map[string]any
	writes          []string
	upserts         []map[string]any
	selects         int
	failInsertAlias string
}

func newHranaTestDB(tableExists bool) *hranaTestDB {
	return &hranaTestDB{
		tableExists: tableExists,
		rows:        make(map[string]map[string]any),
	}
}

func (db *hranaTestDB) seed(alias, url, tags string, visits int64, inserted, updated string, deleted any) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.tableExists = true
	db.rows[alias] = map[string]any{
		"short_alias":  alias,
		"original_url": url,
		"tags":         tags,
		"visit_count":  visits,
		"inserted_at":  inserted,
		"updated_at":   updated,
		"deleted_at":   deleted,
	}
}

func (db *hranaTestDB) row(alias string) map[string]any {
	db.mu.Lock()
	defer db.mu.Unlock()
	source := db.rows[alias]
	out := make(map[string]any, len(source))
	for k, v := range source {
		out[k] = v
	}
	return out
}

func (db *hranaTestDB) writeStatements() []string {
	db.mu.Lock()
	defer db.mu.Unlock()
	return append([]string(nil), db.writes...)
}

func (db *hranaTestDB) countWrites(prefix string) int {
	db.mu.Lock()
	defer db.mu.Unlock()
	count := 0
	for _, sql := range db.writes {
		if strings.HasPrefix(sql, prefix) {
			count++
		}
	}
	return count
}

func (db *hranaTestDB) upsertedRows() []map[string]any {
	db.mu.Lock()
	defer db.mu.Unlock()
	out := make([]map[string]any, 0, len(db.upserts))
	for _, row := range db.upserts {
		copied := make(map[string]any, len(row))
		for k, v := range row {
			copied[k] = v
		}
		out = append(out, copied)
	}
	return out
}

func (db *hranaTestDB) selectCount() int {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.selects
}

func newHranaTestServer(t *testing.T, db *hranaTestDB) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/pipeline" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		response := db.handlePipeline(t, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	}))
	t.Cleanup(server.Close)
	return server
}

type hranaRawStmt struct {
	SQL  string            `json:"sql"`
	Args []json.RawMessage `json:"args"`
}

type hranaRawCondition struct {
	Type  string              `json:"type"`
	Step  *int                `json:"step"`
	Cond  *hranaRawCondition  `json:"cond"`
	Conds []hranaRawCondition `json:"conds"`
}

type hranaRawStep struct {
	Stmt      *hranaRawStmt      `json:"stmt"`
	Condition *hranaRawCondition `json:"condition"`
}

func (db *hranaTestDB) handlePipeline(t *testing.T, body []byte) []byte {
	t.Helper()
	var request struct {
		Requests []struct {
			Type  string        `json:"type"`
			Stmt  *hranaRawStmt `json:"stmt"`
			Batch *struct {
				Steps []hranaRawStep `json:"steps"`
			} `json:"batch"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatalf("decode pipeline request %s: %v", body, err)
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	results := make([]map[string]any, 0, len(request.Requests))
	for _, req := range request.Requests {
		if req.Type == "close" {
			results = append(results, map[string]any{
				"type":     "ok",
				"response": map[string]any{"type": "close"},
			})
			continue
		}
		if req.Type == "batch" && req.Batch != nil {
			results = append(results, db.handleBatchLocked(t, req.Batch.Steps))
			continue
		}
		if req.Type != "execute" || req.Stmt == nil {
			t.Fatalf("unexpected request op: %#v", req)
		}
		results = append(results, db.handleStatementLocked(t, req.Stmt.SQL, req.Stmt.Args))
	}
	encoded, err := json.Marshal(map[string]any{"results": results})
	if err != nil {
		t.Fatalf("marshal pipeline response: %v", err)
	}
	return encoded
}

func (db *hranaTestDB) handleBatchLocked(t *testing.T, steps []hranaRawStep) map[string]any {
	t.Helper()
	snapshot := cloneRows(db.rows)
	stepResults := make([]any, 0, len(steps))
	stepErrors := make([]any, 0, len(steps))
	inTx := false
	var txSnapshot map[string]map[string]any
	committed := false
	for _, step := range steps {
		if step.Stmt == nil {
			t.Fatalf("batch step missing stmt")
		}
		if step.Condition != nil && !evalHranaCondition(*step.Condition, stepResults, stepErrors) {
			stepResults = append(stepResults, nil)
			stepErrors = append(stepErrors, nil)
			continue
		}
		res := db.handleStatementLocked(t, step.Stmt.SQL, step.Stmt.Args)
		if res["type"] == "error" {
			stepResults = append(stepResults, nil)
			stepErrors = append(stepErrors, res["error"])
			continue
		}
		response, _ := res["response"].(map[string]any)
		stepResults = append(stepResults, response["result"])
		stepErrors = append(stepErrors, nil)
		switch strings.TrimSpace(strings.ToUpper(step.Stmt.SQL)) {
		case "BEGIN":
			inTx = true
			txSnapshot = snapshot
		case "COMMIT":
			if inTx {
				committed = true
				inTx = false
			}
		case "ROLLBACK":
			if inTx {
				db.rows = txSnapshot
				inTx = false
			}
		}
	}
	if inTx && !committed {
		// Closing the stream without COMMIT rolls an open transaction back.
		db.rows = txSnapshot
	}
	return map[string]any{
		"type": "ok",
		"response": map[string]any{
			"type": "batch",
			"result": map[string]any{
				"step_results": stepResults,
				"step_errors":  stepErrors,
			},
		},
	}
}

func cloneRows(source map[string]map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(source))
	for alias, row := range source {
		copied := make(map[string]any, len(row))
		for k, v := range row {
			copied[k] = v
		}
		out[alias] = copied
	}
	return out
}

func evalHranaCondition(cond hranaRawCondition, results, errors []any) bool {
	stepValue := func(step *int, values []any) (any, bool) {
		if step == nil || *step < 0 || *step >= len(values) {
			return nil, false
		}
		return values[*step], true
	}
	switch cond.Type {
	case "ok":
		value, ok := stepValue(cond.Step, results)
		if !ok {
			return false
		}
		_, err := stepValue(cond.Step, errors)
		return value != nil && err
	case "error":
		value, ok := stepValue(cond.Step, errors)
		return ok && value != nil && cond.Step != nil && *cond.Step < len(results) && results[*cond.Step] == nil
	case "not":
		return cond.Cond != nil && !evalHranaCondition(*cond.Cond, results, errors)
	case "and":
		for _, child := range cond.Conds {
			if !evalHranaCondition(child, results, errors) {
				return false
			}
		}
		return true
	case "or":
		for _, child := range cond.Conds {
			if evalHranaCondition(child, results, errors) {
				return true
			}
		}
		return false
	case "is_autocommit":
		return true
	default:
		return false
	}
}

func (db *hranaTestDB) handleStatementLocked(t *testing.T, sql string, rawArgs []json.RawMessage) map[string]any {
	t.Helper()
	args := make([]any, 0, len(rawArgs))
	for _, raw := range rawArgs {
		args = append(args, decodeTypedCell(t, raw))
	}

	switch {
	case strings.HasPrefix(sql, "CREATE TABLE"):
		db.writes = append(db.writes, sql)
		db.tableExists = true
		return hranaOKResult(nil, nil, nil)

	case sql == "BEGIN" || sql == "COMMIT" || sql == "ROLLBACK":
		return hranaOKResult(nil, nil, nil)

	case sql == "PRAGMA table_info(links)":
		if !db.tableExists {
			return hranaOKResult([]string{"cid", "name", "type", "notnull", "pk"}, [][]any{}, nil)
		}
		rows := make([][]any, 0, len(hranaColumnNames))
		for i, name := range hranaColumnNames {
			pk := int64(0)
			if name == "short_alias" {
				pk = 1
			}
			rows = append(rows, []any{int64(i), name, "TEXT", int64(0), pk})
		}
		return hranaOKResult([]string{"cid", "name", "type", "notnull", "pk"}, rows, nil)

	case strings.HasPrefix(sql, "ALTER TABLE"):
		db.writes = append(db.writes, sql)
		return hranaOKResult(nil, nil, nil)

	case strings.HasPrefix(sql, "SELECT ") && strings.Contains(sql, " FROM links"):
		db.selects++
		if !db.tableExists {
			return hranaErrorResult("no such table: links")
		}
		aliases := make([]string, 0, len(db.rows))
		for alias := range db.rows {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)
		rows := make([][]any, 0, len(aliases))
		for _, alias := range aliases {
			row := db.rows[alias]
			cells := make([]any, 0, len(hranaColumnNames))
			for _, col := range hranaColumnNames {
				cells = append(cells, row[col])
			}
			rows = append(rows, cells)
		}
		return hranaOKResult(hranaColumnNames, rows, nil)

	case strings.HasPrefix(sql, "INSERT INTO links"):
		db.writes = append(db.writes, sql)
		if len(args) != len(hranaColumnNames) {
			t.Fatalf("upsert args = %d, want %d", len(args), len(hranaColumnNames))
		}
		row := make(map[string]any, len(hranaColumnNames))
		for i, col := range hranaColumnNames {
			row[col] = args[i]
		}
		alias, _ := row["short_alias"].(string)
		if db.failInsertAlias != "" && alias == db.failInsertAlias {
			return hranaErrorResult("constraint failed")
		}
		db.rows[alias] = row
		db.upserts = append(db.upserts, row)
		return hranaOKResult(nil, nil, affectedCount(1))

	case strings.HasPrefix(sql, "DELETE FROM links"):
		db.writes = append(db.writes, sql)
		var removed int64
		for alias, row := range db.rows {
			if deleted, ok := row["deleted_at"]; ok && deleted != nil && deleted != "" {
				delete(db.rows, alias)
				removed++
			}
		}
		return hranaOKResult(nil, nil, affectedCount(removed))

	default:
		return hranaErrorResult("unexpected SQL: " + sql)
	}
}

func affectedCount(n int64) *int64 { return &n }

func hranaOKResult(cols []string, rows [][]any, affected *int64) map[string]any {
	result := map[string]any{}
	if cols != nil {
		encodedCols := make([]map[string]any, 0, len(cols))
		for _, name := range cols {
			encodedCols = append(encodedCols, map[string]any{"name": name})
		}
		result["cols"] = encodedCols
	}
	if rows != nil {
		encodedRows := make([][]any, 0, len(rows))
		for _, row := range rows {
			cells := make([]any, 0, len(row))
			for _, cell := range row {
				cells = append(cells, encodeTypedCell(cell))
			}
			encodedRows = append(encodedRows, cells)
		}
		result["rows"] = encodedRows
	}
	if affected != nil {
		result["affected_row_count"] = *affected
	}
	return map[string]any{
		"type": "ok",
		"response": map[string]any{
			"type":   "execute",
			"result": result,
		},
	}
}

func hranaErrorResult(message string) map[string]any {
	return map[string]any{
		"type":  "error",
		"error": map[string]any{"message": message},
	}
}

func encodeTypedCell(value any) map[string]any {
	switch v := value.(type) {
	case nil:
		return map[string]any{"type": "null"}
	case string:
		return map[string]any{"type": "text", "value": v}
	case int64:
		return map[string]any{"type": "integer", "value": fmt.Sprintf("%d", v)}
	case int:
		return map[string]any{"type": "integer", "value": fmt.Sprintf("%d", v)}
	case float64:
		return map[string]any{"type": "float", "value": v}
	default:
		panic(fmt.Sprintf("unsupported test cell type %T", value))
	}
}

func decodeTypedCell(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	var cell struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &cell); err != nil {
		t.Fatalf("decode typed cell %s: %v", raw, err)
	}
	switch cell.Type {
	case "null":
		return nil
	case "text":
		var value string
		if err := json.Unmarshal(cell.Value, &value); err != nil {
			t.Fatalf("decode text value: %v", err)
		}
		return value
	case "integer":
		var text string
		if err := json.Unmarshal(cell.Value, &text); err != nil {
			t.Fatalf("decode integer value: %v", err)
		}
		var value int64
		if _, err := fmt.Sscan(text, &value); err != nil {
			t.Fatalf("parse integer %q: %v", text, err)
		}
		return value
	case "float":
		var value float64
		if err := json.Unmarshal(cell.Value, &value); err != nil {
			t.Fatalf("decode float value: %v", err)
		}
		return value
	default:
		return nil
	}
}

func integrationConfig(serverURL, passphrase string) runtimeconfig.Config {
	return runtimeconfig.Config{
		TursoURL:       serverURL,
		TursoAuthToken: "integration-token",
		SyncPassphrase: passphrase,
	}
}

func TestSyncIntegrationFullPushPullEncrypted(t *testing.T) {
	const passphrase = "integration passphrase"
	key := turso.DeriveKey(passphrase)

	db := newHranaTestDB(true)
	encURL, err := turso.EncryptField("https://hex.pm", key, turso.LinkAAD("hex", "original_url"))
	if err != nil {
		t.Fatalf("EncryptField(url): %v", err)
	}
	encTags, err := turso.EncryptField("elixir,package", key, turso.LinkAAD("hex", "tags"))
	if err != nil {
		t.Fatalf("EncryptField(tags): %v", err)
	}
	db.seed("hex", encURL, encTags, 4, "2026-02-01T03:04:05", "2026-02-01T03:04:05", nil)
	server := newHranaTestServer(t, db)

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "gh", "https://github.com/a?b=1&c=2", "2026-01-01T00:00:00", withSeedTags("dev,go"), withSeedVisits(3))

	onProgress, progress := collector()
	result, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     integrationConfig(server.URL, passphrase),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result != (Result{Pulled: 1, Pushed: 1, Unchanged: 0}) {
		t.Fatalf("result = %#v", result)
	}
	wantProgress := []string{
		"Connecting to remote...",
		"Fetching remote links...",
		"Merging 2 links...",
		"Pushing 1 links to remote...",
		"Pulling 1 links from remote...",
	}
	if !reflect.DeepEqual(*progress, wantProgress) {
		t.Fatalf("progress = %#v", *progress)
	}

	local := localByAlias(t, st)
	if len(local) != 2 {
		t.Fatalf("local rows = %d, want 2", len(local))
	}
	if local["hex"].OriginalURL != "https://hex.pm" || local["hex"].Tags != "elixir,package" || local["hex"].VisitCount != 4 {
		t.Fatalf("pulled hex = %#v", local["hex"])
	}
	if local["gh"].OriginalURL != "https://github.com/a?b=1&c=2" || local["gh"].Tags != "dev,go" {
		t.Fatalf("local gh = %#v", local["gh"])
	}

	remoteGH := db.row("gh")
	if !strings.HasPrefix(remoteGH["original_url"].(string), "bm1:") || !strings.HasPrefix(remoteGH["tags"].(string), "bm1:") {
		t.Fatalf("remote gh not encrypted: %#v", remoteGH)
	}
	plainURL, err := turso.DecryptField(remoteGH["original_url"].(string), key, turso.LinkAAD("gh", "original_url"))
	if err != nil || plainURL != "https://github.com/a?b=1&c=2" {
		t.Fatalf("decrypt remote gh url = (%q, %v)", plainURL, err)
	}
	plainTags, err := turso.DecryptField(remoteGH["tags"].(string), key, turso.LinkAAD("gh", "tags"))
	if err != nil || plainTags != "dev,go" {
		t.Fatalf("decrypt remote gh tags = (%q, %v)", plainTags, err)
	}
	if got := len(db.upsertedRows()); got != 1 {
		t.Fatalf("upserted rows = %d, want 1", got)
	}

	// Second run must be a no-op: no pushes, no pulls, no double encryption.
	upsertsBefore := len(db.upsertedRows())
	insertsBefore := db.countWrites("INSERT")
	onProgress, progress = collector()
	second, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     integrationConfig(server.URL, passphrase),
	})
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if second != (Result{Unchanged: 2}) {
		t.Fatalf("second result = %#v", second)
	}
	wantProgress = []string{
		"Connecting to remote...",
		"Fetching remote links...",
		"Merging 2 links...",
	}
	if !reflect.DeepEqual(*progress, wantProgress) {
		t.Fatalf("second progress = %#v", *progress)
	}
	if len(db.upsertedRows()) != upsertsBefore || db.countWrites("INSERT") != insertsBefore {
		t.Fatalf("second run wrote rows: upserts=%d inserts=%d", len(db.upsertedRows()), db.countWrites("INSERT"))
	}
}

func TestSyncIntegrationPushFailureRollsBackBatch(t *testing.T) {
	db := newHranaTestDB(true)
	db.failInsertAlias = "zeta"
	server := newHranaTestServer(t, db)

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "alpha", "https://alpha.example", "2026-01-01T00:00:00")
	seedLocal(t, st, "zeta", "https://zeta.example", "2026-01-01T00:00:00")

	_, err := Run(context.Background(), Options{
		OnProgress: func(string) {},
		OpenStore:  openStore,
		Config:     integrationConfig(server.URL, ""),
	})
	var remoteErr *turso.RemoteError
	if !errors.As(err, &remoteErr) || remoteErr.Message != "constraint failed" {
		t.Fatalf("Run() error = %v, want constraint failed RemoteError", err)
	}
	if len(db.rows) != 0 {
		t.Fatalf("remote rows after failed batch = %#v, want none (transaction rolled back)", db.rows)
	}
	local := localByAlias(t, st)
	if len(local) != 2 {
		t.Fatalf("local rows = %d, want 2", len(local))
	}
}

func TestSyncIntegrationLegacyCleartextReencrypt(t *testing.T) {
	const passphrase = "legacy passphrase"
	key := turso.DeriveKey(passphrase)

	db := newHranaTestDB(true)
	db.seed("legacy", "https://legacy.example", "old,tag", 2, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	mixedURL, err := turso.EncryptField("https://mixed.example", key, turso.LinkAAD("mixed", "original_url"))
	if err != nil {
		t.Fatalf("EncryptField: %v", err)
	}
	db.seed("mixed", mixedURL, "cleartext-tag", 1, "2026-01-02T00:00:00", "2026-01-02T00:00:00", nil)
	server := newHranaTestServer(t, db)

	_, openStore := newSyncStore(t)
	result, err := Run(context.Background(), Options{
		OnProgress: func(string) {},
		OpenStore:  openStore,
		Config:     integrationConfig(server.URL, passphrase),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result != (Result{Pulled: 2, Pushed: 2, Unchanged: 0}) {
		t.Fatalf("result = %#v", result)
	}

	for _, alias := range []string{"legacy", "mixed"} {
		row := db.row(alias)
		for _, field := range []string{"original_url", "tags"} {
			value, ok := row[field].(string)
			if !ok || !strings.HasPrefix(value, "bm1:") {
				t.Fatalf("%s.%s not encrypted: %#v", alias, field, row[field])
			}
			if strings.HasPrefix(strings.TrimPrefix(value, "bm1:"), "bm1:") {
				t.Fatalf("%s.%s double prefix: %q", alias, field, value)
			}
			decoded, err := turso.DecryptField(value, key, turso.LinkAAD(alias, field))
			if err != nil {
				t.Fatalf("decrypt %s.%s: %v", alias, field, err)
			}
			if decoded == "" || strings.HasPrefix(decoded, "bm1:") {
				t.Fatalf("%s.%s decrypted to %q", alias, field, decoded)
			}
		}
	}
	if got := db.row("legacy")["original_url"]; func() bool {
		plain, err := turso.DecryptField(got.(string), key, turso.LinkAAD("legacy", "original_url"))
		return err != nil || plain != "https://legacy.example"
	}() {
		t.Fatalf("legacy url did not decrypt to plaintext: %v", got)
	}
	if got := db.row("mixed")["tags"]; func() bool {
		plain, err := turso.DecryptField(got.(string), key, turso.LinkAAD("mixed", "tags"))
		return err != nil || plain != "cleartext-tag"
	}() {
		t.Fatalf("mixed tags did not decrypt to plaintext: %v", got)
	}

	// After re-encryption the remote is fully encrypted and the next sync is a
	// no-op.
	upsertsBefore := len(db.upsertedRows())
	second, err := Run(context.Background(), Options{
		OnProgress: func(string) {},
		OpenStore:  openStore,
		Config:     integrationConfig(server.URL, passphrase),
	})
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if second != (Result{Unchanged: 2}) {
		t.Fatalf("second result = %#v", second)
	}
	if len(db.upsertedRows()) != upsertsBefore {
		t.Fatalf("second run pushed rows: %d -> %d", upsertsBefore, len(db.upsertedRows()))
	}
}

func TestSyncIntegrationDryRunNoWrites(t *testing.T) {
	t.Run("existing table", func(t *testing.T) {
		db := newHranaTestDB(true)
		db.seed("hex", "https://hex.pm", "elixir", 4, "2026-02-01T00:00:00", "2026-02-01T00:00:00", nil)
		server := newHranaTestServer(t, db)

		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		before := localByAlias(t, st)

		onProgress, progress := collector()
		result, err := Run(context.Background(), Options{
			DryRun:     true,
			OnProgress: onProgress,
			OpenStore:  openStore,
			Config:     integrationConfig(server.URL, ""),
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		if result != (Result{Pulled: 1, Pushed: 1, Unchanged: 0, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Fetching remote links...",
			"Merging 2 links...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v", *progress)
		}
		if writes := db.writeStatements(); len(writes) != 0 {
			t.Fatalf("dry-run issued write SQL: %#v", writes)
		}
		if db.selectCount() != 1 {
			t.Fatalf("select count = %d, want 1", db.selectCount())
		}
		if after := localByAlias(t, st); !reflect.DeepEqual(before, after) {
			t.Fatalf("dry-run changed local store: %#v", after)
		}
	})

	t.Run("absent table", func(t *testing.T) {
		db := newHranaTestDB(false)
		server := newHranaTestServer(t, db)

		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		before := localByAlias(t, st)

		result, err := Run(context.Background(), Options{
			DryRun:     true,
			OnProgress: func(string) {},
			OpenStore:  openStore,
			Config:     integrationConfig(server.URL, ""),
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		if result != (Result{Pulled: 0, Pushed: 1, Unchanged: 0, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		if writes := db.writeStatements(); len(writes) != 0 {
			t.Fatalf("dry-run issued write SQL: %#v", writes)
		}
		if db.selectCount() != 0 {
			t.Fatalf("select count = %d, want 0", db.selectCount())
		}
		if after := localByAlias(t, st); !reflect.DeepEqual(before, after) {
			t.Fatalf("dry-run changed local store: %#v", after)
		}
	})
}

// Ensure the test server decoder rejects unexpected request bodies cleanly.
func TestHranaTestServerDecodesRequestBody(t *testing.T) {
	t.Parallel()
	db := newHranaTestDB(true)
	body, err := json.Marshal(map[string]any{
		"requests": []any{
			map[string]any{
				"type": "execute",
				"stmt": map[string]any{
					"sql": "SELECT 1",
					"args": []any{
						map[string]any{"type": "text", "value": "x"},
						map[string]any{"type": "null"},
					},
				},
			},
			map[string]any{"type": "close"},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	response := db.handlePipeline(t, body)
	if !bytes.Contains(response, []byte("unexpected SQL")) {
		t.Fatalf("response = %s", response)
	}
}
