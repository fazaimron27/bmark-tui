package turso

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
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedRequest struct {
	Method        string
	Path          string
	Authorization string
	ContentType   string
	Body          []byte
	Statements    []capturedStatement
	BatchSteps    []capturedStatement
	BatchOp       bool
	CloseOp       bool
}

type capturedStatement struct {
	SQL  string
	Args []any
}

func captureRequest(t *testing.T, r *http.Request) capturedRequest {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	type decodedStmt struct {
		SQL  string           `json:"sql"`
		Args []map[string]any `json:"args"`
	}
	var decoded struct {
		Requests []struct {
			Type  string       `json:"type"`
			Stmt  *decodedStmt `json:"stmt"`
			Batch *struct {
				Steps []struct {
					Stmt *decodedStmt `json:"stmt"`
				} `json:"steps"`
			} `json:"batch"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode request body %s: %v", body, err)
	}
	captured := capturedRequest{
		Method:        r.Method,
		Path:          r.URL.Path,
		Authorization: r.Header.Get("Authorization"),
		ContentType:   r.Header.Get("Content-Type"),
		Body:          body,
	}
	for _, req := range decoded.Requests {
		if req.Type == "close" {
			captured.CloseOp = true
			continue
		}
		if req.Type == "batch" {
			captured.BatchOp = true
			if req.Batch == nil {
				t.Fatalf("batch request without batch body: %s", body)
			}
			for _, step := range req.Batch.Steps {
				if step.Stmt == nil {
					t.Fatalf("batch step without stmt: %s", body)
				}
				stmt := capturedStatement{SQL: step.Stmt.SQL}
				for _, arg := range step.Stmt.Args {
					stmt.Args = append(stmt.Args, decodeCapturedArg(t, arg))
				}
				captured.BatchSteps = append(captured.BatchSteps, stmt)
			}
			continue
		}
		if req.Type != "execute" || req.Stmt == nil {
			t.Fatalf("execute request without stmt: %s", body)
		}
		stmt := capturedStatement{SQL: req.Stmt.SQL}
		for _, arg := range req.Stmt.Args {
			stmt.Args = append(stmt.Args, decodeCapturedArg(t, arg))
		}
		captured.Statements = append(captured.Statements, stmt)
	}
	return captured
}

func decodeCapturedArg(t *testing.T, arg map[string]any) any {
	t.Helper()
	valueType, _ := arg["type"].(string)
	value, hasValue := arg["value"]
	if valueType == "null" {
		if hasValue {
			t.Fatalf("null arg includes value: %#v", arg)
		}
		return nil
	}
	if !hasValue {
		t.Fatalf("arg missing value: %#v", arg)
	}
	switch valueType {
	case "text", "integer":
		text, ok := value.(string)
		if !ok {
			t.Fatalf("typed %s value = %#v, want string", valueType, value)
		}
		if valueType == "integer" {
			var parsed int64
			if _, err := fmt.Sscan(text, &parsed); err != nil {
				t.Fatalf("invalid integer %q", text)
			}
			return parsed
		}
		return text
	case "float":
		number, ok := value.(float64)
		if !ok {
			t.Fatalf("float value = %#v", value)
		}
		return number
	default:
		return value
	}
}

type hranaServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []capturedRequest
	handle   func(capturedRequest) (int, []byte)
}

func newHranaServer(t *testing.T, handle func(capturedRequest) (int, []byte)) *hranaServer {
	t.Helper()
	hs := &hranaServer{handle: handle}
	hs.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured := captureRequest(t, r)
		hs.mu.Lock()
		hs.requests = append(hs.requests, captured)
		hs.mu.Unlock()
		status, body := hs.handle(captured)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(hs.server.Close)
	return hs
}

func (hs *hranaServer) config(token string, key []byte) Config {
	return Config{URL: hs.server.URL + "/", AuthToken: token, EncryptionKey: key}
}

func (hs *hranaServer) recorded() []capturedRequest {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	out := make([]capturedRequest, len(hs.requests))
	copy(out, hs.requests)
	return out
}

func encodeCell(value any) map[string]any {
	switch v := value.(type) {
	case nil:
		return map[string]any{"type": "null"}
	case string:
		return map[string]any{"type": "text", "value": v}
	case int:
		return map[string]any{"type": "integer", "value": fmt.Sprintf("%d", v)}
	case int64:
		return map[string]any{"type": "integer", "value": fmt.Sprintf("%d", v)}
	case float64:
		return map[string]any{"type": "float", "value": v}
	default:
		panic(fmt.Sprintf("unsupported test cell type %T", value))
	}
}

type resultSpec struct {
	Cols     []string
	Rows     [][]any
	Affected *int64
	Err      string
}

func okResult(spec resultSpec) map[string]any {
	result := map[string]any{}
	if spec.Cols != nil {
		cols := make([]map[string]any, 0, len(spec.Cols))
		for _, name := range spec.Cols {
			cols = append(cols, map[string]any{"name": name})
		}
		result["cols"] = cols
	}
	if spec.Rows != nil {
		rows := make([][]any, 0, len(spec.Rows))
		for _, row := range spec.Rows {
			cells := make([]any, 0, len(row))
			for _, cell := range row {
				cells = append(cells, encodeCell(cell))
			}
			rows = append(rows, cells)
		}
		result["rows"] = rows
	}
	if spec.Affected != nil {
		result["affected_row_count"] = *spec.Affected
	}
	return map[string]any{
		"type": "ok",
		"response": map[string]any{
			"type":   "execute",
			"result": result,
		},
	}
}

func pipelineBody(t *testing.T, specs ...resultSpec) []byte {
	t.Helper()
	results := make([]any, 0, len(specs)+1)
	for _, spec := range specs {
		if spec.Err != "" {
			results = append(results, map[string]any{
				"type":  "error",
				"error": map[string]any{"message": spec.Err},
			})
			continue
		}
		results = append(results, okResult(spec))
	}
	results = append(results, map[string]any{
		"type":     "ok",
		"response": map[string]any{"type": "close"},
	})
	body, err := json.Marshal(map[string]any{"results": results})
	if err != nil {
		t.Fatalf("marshal pipeline response: %v", err)
	}
	return body
}

func batchPipelineBody(t *testing.T, steps int) []byte {
	t.Helper()
	results := make([]any, steps)
	errors := make([]any, steps)
	for i := 0; i < steps; i++ {
		results[i] = map[string]any{"cols": []any{}, "rows": []any{}}
	}
	body, err := json.Marshal(map[string]any{"results": []any{
		map[string]any{
			"type": "ok",
			"response": map[string]any{
				"type": "batch",
				"result": map[string]any{
					"step_results": results,
					"step_errors":  errors,
				},
			},
		},
		map[string]any{"type": "ok", "response": map[string]any{"type": "close"}},
	}})
	if err != nil {
		t.Fatalf("marshal batch pipeline response: %v", err)
	}
	return body
}

func batchPipelineBodyWithError(t *testing.T, steps, errorStep int, message string) []byte {
	t.Helper()
	results := make([]any, steps)
	errors := make([]any, steps)
	for i := 0; i < steps; i++ {
		if i == errorStep {
			results[i] = nil
			errors[i] = map[string]any{"message": message}
			continue
		}
		results[i] = map[string]any{"cols": []any{}, "rows": []any{}}
	}
	body, err := json.Marshal(map[string]any{"results": []any{
		map[string]any{
			"type": "ok",
			"response": map[string]any{
				"type": "batch",
				"result": map[string]any{
					"step_results": results,
					"step_errors":  errors,
				},
			},
		},
		map[string]any{"type": "ok", "response": map[string]any{"type": "close"}},
	}})
	if err != nil {
		t.Fatalf("marshal batch pipeline response: %v", err)
	}
	return body
}

func affected(n int64) *int64 { return &n }

func TestHTTPClientExecuteRequestAndDecode(t *testing.T) {
	t.Parallel()

	hs := newHranaServer(t, func(_ capturedRequest) (int, []byte) {
		return http.StatusOK, pipelineBody(t,
			resultSpec{
				Cols: []string{"short_alias", "visit_count"},
				Rows: [][]any{{"gh", int64(7)}},
			},
			resultSpec{Affected: affected(3)},
		)
	})
	client := NewHTTPClient()

	results, err := client.Execute(context.Background(), hs.config("secret-token", nil), []Statement{
		{SQL: "SELECT short_alias, visit_count FROM links"},
		{SQL: "UPDATE links SET visit_count = ? WHERE short_alias = ?", Args: []any{7, "gh"}},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if results[0].Cols[0] != "short_alias" || results[0].Rows[0][0] != "gh" || results[0].Rows[0][1] != int64(7) {
		t.Fatalf("first result = %#v", results[0])
	}
	if results[1].Affected != 3 {
		t.Fatalf("second affected = %d, want 3", results[1].Affected)
	}

	recorded := hs.recorded()
	if len(recorded) != 1 {
		t.Fatalf("requests = %d, want 1", len(recorded))
	}
	req := recorded[0]
	if req.Method != http.MethodPost {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.Path != "/v2/pipeline" {
		t.Errorf("path = %q, want /v2/pipeline", req.Path)
	}
	if req.Authorization != "Bearer secret-token" {
		t.Errorf("authorization = %q", req.Authorization)
	}
	if !strings.HasPrefix(req.ContentType, "application/json") {
		t.Errorf("content-type = %q", req.ContentType)
	}
	if !req.CloseOp {
		t.Error("request missing close op")
	}
	if len(req.Statements) != 2 {
		t.Fatalf("statements = %d, want 2", len(req.Statements))
	}
	if req.Statements[0].SQL != "SELECT short_alias, visit_count FROM links" {
		t.Errorf("statement 0 = %#v", req.Statements[0])
	}
	if !reflect.DeepEqual(req.Statements[1].Args, []any{int64(7), "gh"}) {
		t.Errorf("statement 1 args = %#v", req.Statements[1].Args)
	}
}

func TestHTTPClientExecuteErrors(t *testing.T) {
	t.Parallel()

	t.Run("http status errors preserve body", func(t *testing.T) {
		tests := []struct {
			name   string
			status int
			body   string
		}{
			{name: "401 json", status: 401, body: `{"error":"invalid token"}`},
			{name: "403 plain", status: 403, body: `forbidden`},
			{name: "500 json", status: 500, body: `{"error":"boom"}`},
			{name: "503 empty", status: 503, body: ``},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
					return tt.status, []byte(tt.body)
				})
				_, err := NewHTTPClient().Execute(context.Background(), hs.config("tok", nil), []Statement{{SQL: "SELECT 1"}})
				var httpErr *HTTPError
				if !errors.As(err, &httpErr) {
					t.Fatalf("error = %v, want *HTTPError", err)
				}
				if httpErr.Status != tt.status {
					t.Errorf("status = %d, want %d", httpErr.Status, tt.status)
				}
				if string(httpErr.Body) != tt.body {
					t.Errorf("body = %q, want %q", httpErr.Body, tt.body)
				}
			})
		}
	})

	t.Run("statement error", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{Err: "no such table: links"})
		})
		_, err := NewHTTPClient().Execute(context.Background(), hs.config("tok", nil), []Statement{{SQL: "SELECT 1"}})
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "no such table: links" {
			t.Fatalf("error = %v, want RemoteError no such table", err)
		}
	})

	t.Run("malformed response body", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, []byte(`not-json`)
		})
		_, err := NewHTTPClient().Execute(context.Background(), hs.config("tok", nil), []Statement{{SQL: "SELECT 1"}})
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "malformed pipeline response" {
			t.Fatalf("error = %v, want malformed pipeline response", err)
		}
	})

	t.Run("unexpected result count", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{Cols: []string{"x"}})
		})
		_, err := NewHTTPClient().Execute(context.Background(), hs.config("tok", nil), []Statement{
			{SQL: "SELECT 1"}, {SQL: "SELECT 2"},
		})
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || !strings.Contains(remoteErr.Message, "result count") {
			t.Fatalf("error = %v, want result count RemoteError", err)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()

		_, err := NewHTTPClient().Execute(context.Background(), Config{URL: url, AuthToken: "tok"}, []Statement{{SQL: "SELECT 1"}})
		var transportErr *TransportError
		if !errors.As(err, &transportErr) {
			t.Fatalf("error = %v, want *TransportError", err)
		}
	})

	t.Run("context cancellation and timeout", func(t *testing.T) {
		release := make(chan struct{})
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			<-release
			return http.StatusOK, pipelineBody(t)
		})
		t.Cleanup(func() { close(release) })

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := NewHTTPClient().Execute(ctx, hs.config("tok", nil), []Statement{{SQL: "SELECT 1"}})
		var transportErr *TransportError
		if !errors.As(err, &transportErr) {
			t.Fatalf("error = %v, want *TransportError", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded in chain", err)
		}
	})
}

func TestHTTPClientDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	var targetHits int
	var targetAuth string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		targetAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(pipelineBody(t, resultSpec{}))
	}))
	t.Cleanup(target.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v2/pipeline", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)

	client := &HTTPClient{HTTP: &http.Client{Timeout: time.Second}}
	_, err := client.Execute(context.Background(), Config{URL: redirector.URL, AuthToken: "secret-token"}, []Statement{{SQL: "SELECT 1"}})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("Execute() error = %v, want *HTTPError for redirect", err)
	}
	if httpErr.Status != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", httpErr.Status, http.StatusTemporaryRedirect)
	}
	if targetHits != 0 {
		t.Fatalf("redirect target received %d requests (authorization %q), want 0", targetHits, targetAuth)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func TestHTTPClientOversizedResponseIsRemoteError(t *testing.T) {
	t.Parallel()

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(io.LimitReader(zeroReader{}, MaxResponseBody+1)),
			Request:    r,
		}, nil
	})
	client := &HTTPClient{HTTP: &http.Client{Transport: rt}}
	_, err := client.Execute(context.Background(), Config{URL: "https://remote.example", AuthToken: "tok"}, []Statement{{SQL: "SELECT 1"}})
	var remoteErr *RemoteError
	if !errors.As(err, &remoteErr) || remoteErr.Message != "response body too large" {
		t.Fatalf("Execute() error = %v, want RemoteError response body too large", err)
	}
	var transportErr *TransportError
	if errors.As(err, &transportErr) {
		t.Fatalf("Execute() error = %v, must not be classified as TransportError", err)
	}
}

func TestHTTPClientExecuteClosesBody(t *testing.T) {
	t.Parallel()

	closed := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: &trackingBody{
				Reader: bytes.NewReader(pipelineBody(t, resultSpec{})),
				onClose: func() {
					closed = true
				},
			},
			Request: r,
		}, nil
	})
	client := &HTTPClient{HTTP: &http.Client{Transport: rt}}
	if _, err := client.Execute(context.Background(), Config{URL: "https://remote.example", AuthToken: "tok"}, []Statement{{SQL: "SELECT 1"}}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !closed {
		t.Fatal("response body was not closed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type trackingBody struct {
	io.Reader
	onClose func()
}

func (b *trackingBody) Close() error {
	if b.onClose != nil {
		b.onClose()
	}
	return nil
}

func TestReadCapped(t *testing.T) {
	t.Parallel()

	data, err := readCapped(strings.NewReader("hello"), 5)
	if err != nil || string(data) != "hello" {
		t.Fatalf("readCapped(exact) = (%q, %v)", data, err)
	}
	_, err = readCapped(strings.NewReader("hello!"), 5)
	var remoteErr *RemoteError
	if !errors.As(err, &remoteErr) || remoteErr.Message != "response body too large" {
		t.Fatalf("readCapped(over) error = %v, want RemoteError", err)
	}
}

func schemaInfoResult(cols, pk map[string]bool) resultSpec {
	rows := make([][]any, 0, len(cols))
	cid := int64(0)
	for _, col := range remoteColumns {
		if !cols[col.Name] {
			continue
		}
		pkValue := int64(0)
		if pk[col.Name] {
			pkValue = 1
		}
		rows = append(rows, []any{cid, col.Name, "TEXT", int64(0), pkValue})
		cid++
	}
	return resultSpec{
		Cols: []string{"cid", "name", "type", "notnull", "pk"},
		Rows: rows,
	}
}

func alterColumnName(sql string) string {
	const prefix = "ALTER TABLE links ADD COLUMN "
	if !strings.HasPrefix(sql, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(sql, prefix)
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func TestHTTPClientEnsureSchema(t *testing.T) {
	t.Parallel()

	t.Run("creates table and backfills missing columns in order", func(t *testing.T) {
		cols := map[string]bool{"short_alias": true, "original_url": true}
		pk := map[string]bool{"short_alias": true}
		var alters []string
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			if len(req.Statements) != 1 {
				t.Fatalf("statements = %d, want 1", len(req.Statements))
			}
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, pk))
			case strings.HasPrefix(sql, "ALTER TABLE"):
				alters = append(alters, sql)
				name := alterColumnName(sql)
				if name == "tags" {
					// Simulate a concurrent schema update: the column appears
					// even though this ALTER reports a duplicate.
					cols[name] = true
					return http.StatusOK, pipelineBody(t, resultSpec{Err: "duplicate column name: tags"})
				}
				cols[name] = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})

		if err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil)); err != nil {
			t.Fatalf("EnsureSchema() error = %v", err)
		}

		recorded := hs.recorded()
		if len(recorded) != 8 {
			t.Fatalf("requests = %d, want 8", len(recorded))
		}
		wantCreate := "CREATE TABLE IF NOT EXISTS links (" +
			"short_alias TEXT PRIMARY KEY, " +
			"original_url TEXT NOT NULL, " +
			"tags TEXT NOT NULL DEFAULT '', " +
			"visit_count INTEGER NOT NULL DEFAULT 0, " +
			"inserted_at TEXT NOT NULL, " +
			"updated_at TEXT NOT NULL, " +
			"deleted_at TEXT)"
		if recorded[0].Statements[0].SQL != wantCreate {
			t.Errorf("create SQL =\n%s\nwant:\n%s", recorded[0].Statements[0].SQL, wantCreate)
		}
		wantAlters := []string{
			"ALTER TABLE links ADD COLUMN tags TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE links ADD COLUMN visit_count INTEGER NOT NULL DEFAULT 0",
			"ALTER TABLE links ADD COLUMN inserted_at TEXT NOT NULL",
			"ALTER TABLE links ADD COLUMN updated_at TEXT NOT NULL",
			"ALTER TABLE links ADD COLUMN deleted_at TEXT",
		}
		if !reflect.DeepEqual(alters, wantAlters) {
			t.Errorf("alters = %#v, want %#v", alters, wantAlters)
		}
	})

	t.Run("strips primary key and ensures unique index when backfilling all columns", func(t *testing.T) {
		cols := map[string]bool{}
		pk := map[string]bool{}
		indexCreated := false
		var alters []string
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, pk))
			case sql == "PRAGMA index_list(links)":
				rows := [][]any{}
				if indexCreated {
					rows = append(rows, []any{int64(0), "bmark_tui_links_short_alias_unique", int64(1), "c", int64(0)})
				}
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seq", "name", "unique", "origin", "partial"},
					Rows: rows,
				})
			case sql == "PRAGMA index_info('bmark_tui_links_short_alias_unique')":
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seqno", "cid", "name"},
					Rows: [][]any{{int64(0), int64(0), "short_alias"}},
				})
			case strings.HasPrefix(sql, "ALTER TABLE"):
				alters = append(alters, sql)
				cols[alterColumnName(sql)] = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case strings.HasPrefix(sql, "CREATE UNIQUE INDEX"):
				indexCreated = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		if err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil)); err != nil {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
		if len(alters) != 7 || alters[0] != "ALTER TABLE links ADD COLUMN short_alias TEXT" {
			t.Fatalf("alters = %#v", alters)
		}
		if !indexCreated {
			t.Fatal("EnsureSchema did not create the unique short_alias index")
		}
	})

	t.Run("complete schema issues no alters", func(t *testing.T) {
		cols := map[string]bool{}
		pk := map[string]bool{"short_alias": true}
		for _, col := range remoteColumns {
			cols[col.Name] = true
		}
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			if strings.HasPrefix(sql, "CREATE TABLE") {
				return http.StatusOK, pipelineBody(t, resultSpec{})
			}
			if sql == "PRAGMA table_info(links)" {
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, pk))
			}
			t.Fatalf("unexpected SQL: %s", sql)
			return http.StatusOK, pipelineBody(t)
		})
		if err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil)); err != nil {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
		if len(hs.recorded()) != 2 {
			t.Fatalf("requests = %d, want 2", len(hs.recorded()))
		}
	})

	t.Run("table without primary key receives unique index", func(t *testing.T) {
		cols := map[string]bool{}
		for _, col := range remoteColumns {
			cols[col.Name] = true
		}
		indexCreated := false
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, map[string]bool{}))
			case sql == "PRAGMA index_list(links)":
				rows := [][]any{}
				if indexCreated {
					rows = append(rows, []any{int64(0), "bmark_tui_links_short_alias_unique", int64(1), "c", int64(0)})
				}
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seq", "name", "unique", "origin", "partial"},
					Rows: rows,
				})
			case sql == "PRAGMA index_info('bmark_tui_links_short_alias_unique')":
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seqno", "cid", "name"},
					Rows: [][]any{{int64(0), int64(0), "short_alias"}},
				})
			case strings.HasPrefix(sql, "CREATE UNIQUE INDEX"):
				indexCreated = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		if err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil)); err != nil {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
		if !indexCreated {
			t.Fatal("EnsureSchema did not create unique index")
		}
		if len(hs.recorded()) != 6 {
			t.Fatalf("requests = %d, want 6", len(hs.recorded()))
		}
	})

	t.Run("partial unique index is not sufficient", func(t *testing.T) {
		cols := map[string]bool{}
		for _, col := range remoteColumns {
			cols[col.Name] = true
		}
		created := false
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, map[string]bool{}))
			case sql == "PRAGMA index_list(links)":
				rows := [][]any{
					{int64(0), "partial_alias", int64(1), "c", int64(1)},
				}
				if created {
					rows = append(rows, []any{int64(1), "full_alias", int64(1), "c", int64(0)})
				}
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seq", "name", "unique", "origin", "partial"},
					Rows: rows,
				})
			case strings.HasPrefix(sql, "PRAGMA index_info("):
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seqno", "cid", "name"},
					Rows: [][]any{{int64(0), int64(0), "short_alias"}},
				})
			case strings.HasPrefix(sql, "CREATE UNIQUE INDEX"):
				created = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		if err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil)); err != nil {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
		if !created {
			t.Fatal("EnsureSchema accepted a partial unique index without creating a full one")
		}
	})

	t.Run("create error aborts before pragma", func(t *testing.T) {
		hs := newHranaServer(t, func(_ capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{Err: "create denied"})
		})
		err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "create denied" {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
		if len(hs.recorded()) != 1 {
			t.Fatalf("requests = %d, want 1", len(hs.recorded()))
		}
	})

	t.Run("pragma error returned", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			if strings.HasPrefix(sql, "CREATE TABLE") {
				return http.StatusOK, pipelineBody(t, resultSpec{})
			}
			return http.StatusOK, pipelineBody(t, resultSpec{Err: "pragma denied"})
		})
		err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "pragma denied" {
			t.Fatalf("EnsureSchema() error = %v", err)
		}
	})

	t.Run("non-duplicate alter failure propagates", func(t *testing.T) {
		cols := map[string]bool{"short_alias": true, "original_url": true}
		pk := map[string]bool{"short_alias": true}
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, pk))
			case strings.HasPrefix(sql, "ALTER TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{Err: "not authorized"})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
		if err == nil || !strings.Contains(err.Error(), "add remote column tags") {
			t.Fatalf("EnsureSchema() error = %v, want add remote column error", err)
		}
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) {
			t.Fatalf("EnsureSchema() error = %v, want wrapped RemoteError", err)
		}
		if len(hs.recorded()) != 3 {
			t.Fatalf("requests = %d, want 3", len(hs.recorded()))
		}
	})

	t.Run("duplicate alter tolerated only if column exists", func(t *testing.T) {
		cols := map[string]bool{"short_alias": true, "original_url": true}
		pk := map[string]bool{"short_alias": true}
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, pk))
			case strings.HasPrefix(sql, "ALTER TABLE"):
				if alterColumnName(sql) == "tags" {
					return http.StatusOK, pipelineBody(t, resultSpec{Err: "duplicate column name: tags"})
				}
				cols[alterColumnName(sql)] = true
				return http.StatusOK, pipelineBody(t, resultSpec{})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || !strings.Contains(remoteErr.Message, "missing column tags") {
			t.Fatalf("EnsureSchema() error = %v, want missing column tags", err)
		}
	})

	t.Run("malformed pragma response errors", func(t *testing.T) {
		tests := []struct {
			name string
			spec resultSpec
		}{
			{
				name: "missing name column",
				spec: resultSpec{Cols: []string{"cid", "type"}, Rows: [][]any{}},
			},
			{
				name: "short row",
				spec: resultSpec{Cols: []string{"cid", "name"}, Rows: [][]any{{int64(0)}}},
			},
			{
				name: "invalid name cell",
				spec: resultSpec{Cols: []string{"cid", "name"}, Rows: [][]any{{int64(0), int64(7)}}},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
					sql := req.Statements[0].SQL
					if strings.HasPrefix(sql, "CREATE TABLE") {
						return http.StatusOK, pipelineBody(t, resultSpec{})
					}
					return http.StatusOK, pipelineBody(t, tt.spec)
				})
				err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
				var remoteErr *RemoteError
				if !errors.As(err, &remoteErr) || !strings.Contains(remoteErr.Message, "malformed schema response") {
					t.Fatalf("EnsureSchema() error = %v, want malformed schema response", err)
				}
			})
		}
	})

	t.Run("malformed index metadata errors", func(t *testing.T) {
		cols := map[string]bool{}
		for _, col := range remoteColumns {
			cols[col.Name] = true
		}
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			switch {
			case strings.HasPrefix(sql, "CREATE TABLE"):
				return http.StatusOK, pipelineBody(t, resultSpec{})
			case sql == "PRAGMA table_info(links)":
				return http.StatusOK, pipelineBody(t, schemaInfoResult(cols, map[string]bool{}))
			case sql == "PRAGMA index_list(links)":
				return http.StatusOK, pipelineBody(t, resultSpec{
					Cols: []string{"seq", "name"},
					Rows: [][]any{{int64(0), "idx"}},
				})
			default:
				t.Fatalf("unexpected SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t)
		})
		err := NewHTTPClient().EnsureSchema(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || !strings.Contains(remoteErr.Message, "malformed schema response") {
			t.Fatalf("EnsureSchema() error = %v, want malformed schema response", err)
		}
	})
}

func TestHTTPClientInspectSchemaReadOnly(t *testing.T) {
	t.Parallel()

	t.Run("existing schema", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			sql := req.Statements[0].SQL
			if sql != "PRAGMA table_info(links)" {
				t.Fatalf("dry-run issued non-read-only SQL: %s", sql)
			}
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"cid", "name"},
				Rows: [][]any{{int64(0), "short_alias"}, {int64(1), "deleted_at"}},
			})
		})
		columns, exists, err := NewHTTPClient().InspectSchema(context.Background(), hs.config("tok", nil))
		if err != nil {
			t.Fatalf("InspectSchema() error = %v", err)
		}
		if !exists || !columns["short_alias"] || !columns["deleted_at"] || len(columns) != 2 {
			t.Fatalf("InspectSchema() = (%#v, %v)", columns, exists)
		}
		exists, err = NewHTTPClient().SchemaExists(context.Background(), hs.config("tok", nil))
		if err != nil || !exists {
			t.Fatalf("SchemaExists() = (%v, %v)", exists, err)
		}
		if len(hs.recorded()) != 2 {
			t.Fatalf("requests = %d, want 2", len(hs.recorded()))
		}
	})

	t.Run("malformed schema response", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"cid"},
				Rows: [][]any{{int64(0)}},
			})
		})
		columns, exists, err := NewHTTPClient().InspectSchema(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || !strings.Contains(remoteErr.Message, "malformed schema response") {
			t.Fatalf("InspectSchema() error = %v, want malformed schema response", err)
		}
		if exists || columns != nil {
			t.Fatalf("InspectSchema() = (%#v, %v), want zero values", columns, exists)
		}
	})

	t.Run("absent schema", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			if req.Statements[0].SQL != "PRAGMA table_info(links)" {
				t.Fatalf("dry-run issued non-read-only SQL: %s", req.Statements[0].SQL)
			}
			return http.StatusOK, pipelineBody(t, resultSpec{Cols: []string{"cid", "name"}, Rows: [][]any{}})
		})
		exists, err := NewHTTPClient().SchemaExists(context.Background(), hs.config("tok", nil))
		if err != nil {
			t.Fatalf("SchemaExists() error = %v", err)
		}
		if exists {
			t.Fatal("SchemaExists() = true, want false")
		}
	})
}

func TestHTTPClientFetchLinks(t *testing.T) {
	t.Parallel()

	key := bytes.Repeat([]byte{0x42}, 32)
	wrongKey := bytes.Repeat([]byte{0x43}, 32)
	encURL, err := EncryptField("https://encrypted.example", key, "enc:original_url")
	if err != nil {
		t.Fatalf("EncryptField: %v", err)
	}
	encTags, err := EncryptField("secret", key, "enc:tags")
	if err != nil {
		t.Fatalf("EncryptField: %v", err)
	}
	mixedURL, err := EncryptField("https://mixed.example", key, "mixed:original_url")
	if err != nil {
		t.Fatalf("EncryptField: %v", err)
	}

	responseRows := [][]any{
		{"enc", encURL, encTags, int64(3), "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil},
		{"legacy", "https://legacy.example", "dev", int64(1), "2026-01-02T00:00:00", "2026-01-02T00:00:00", nil},
		{"mixed", mixedURL, "cleartext-tags", int64(2), "2026-01-03T00:00:00", "2026-01-03T00:00:00", nil},
		{"empty", "https://empty.example", "", int64(0), "2026-01-04T00:00:00", "2026-01-04T00:00:00", nil},
	}
	wantSQL := "SELECT short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at FROM links"

	t.Run("decrypts rows and records cleartext metadata", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			if req.Statements[0].SQL != wantSQL {
				t.Fatalf("fetch SQL = %q", req.Statements[0].SQL)
			}
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at"},
				Rows: responseRows,
			})
		})
		links, meta, err := NewHTTPClient().FetchLinks(context.Background(), hs.config("tok", key))
		if err != nil {
			t.Fatalf("FetchLinks() error = %v", err)
		}
		if len(links) != 4 {
			t.Fatalf("links = %d, want 4", len(links))
		}
		if links[0]["original_url"] != "https://encrypted.example" || links[0]["tags"] != "secret" {
			t.Errorf("encrypted row = %#v", links[0])
		}
		if links[1]["original_url"] != "https://legacy.example" || links[1]["tags"] != "dev" {
			t.Errorf("legacy row = %#v", links[1])
		}
		if links[2]["original_url"] != "https://mixed.example" || links[2]["tags"] != "cleartext-tags" {
			t.Errorf("mixed row = %#v", links[2])
		}
		if links[3]["tags"] != "" {
			t.Errorf("empty row = %#v", links[3])
		}
		wantMeta := map[string][]string{
			"empty":  {"original_url"},
			"legacy": {"original_url", "tags"},
			"mixed":  {"tags"},
		}
		if !reflect.DeepEqual(meta.CleartextFields, wantMeta) {
			t.Errorf("CleartextFields = %#v, want %#v", meta.CleartextFields, wantMeta)
		}
		if !reflect.DeepEqual(meta.CleartextAliases, []string{"empty", "legacy", "mixed"}) {
			t.Errorf("CleartextAliases = %#v", meta.CleartextAliases)
		}
	})

	t.Run("cleartext without key passes through and has no metadata", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at"},
				Rows: responseRows[1:2],
			})
		})
		links, meta, err := NewHTTPClient().FetchLinks(context.Background(), hs.config("tok", nil))
		if err != nil {
			t.Fatalf("FetchLinks() error = %v", err)
		}
		if len(links) != 1 || links[0]["original_url"] != "https://legacy.example" {
			t.Fatalf("links = %#v", links)
		}
		if len(meta.CleartextFields) != 0 || len(meta.CleartextAliases) != 0 {
			t.Fatalf("meta = %#v, want empty", meta)
		}
	})

	t.Run("encrypted remote without key errors", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at"},
				Rows: responseRows[0:1],
			})
		})
		links, _, err := NewHTTPClient().FetchLinks(context.Background(), hs.config("tok", nil))
		if !errors.Is(err, ErrRemoteEncrypted) {
			t.Fatalf("FetchLinks() error = %v, want ErrRemoteEncrypted", err)
		}
		if links != nil {
			t.Fatalf("links = %#v, want nil on error", links)
		}
	})

	t.Run("wrong key aborts whole fetch", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{
				Cols: []string{"short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at"},
				Rows: [][]any{
					{"legacy", "https://legacy.example", "dev", int64(1), "2026-01-02T00:00:00", "2026-01-02T00:00:00", nil},
					{"enc", encURL, encTags, int64(3), "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil},
				},
			})
		})
		links, _, err := NewHTTPClient().FetchLinks(context.Background(), hs.config("tok", wrongKey))
		if !errors.Is(err, ErrDecryptionFailed) {
			t.Fatalf("FetchLinks() error = %v, want ErrDecryptionFailed", err)
		}
		if links != nil {
			t.Fatalf("links = %#v, want nil (no partial rows)", links)
		}
	})
}

func TestHTTPClientUpsertLinks(t *testing.T) {
	t.Parallel()

	key := bytes.Repeat([]byte{0x42}, 32)
	wantSQL := "INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(short_alias) DO UPDATE SET original_url = excluded.original_url, tags = excluded.tags, visit_count = excluded.visit_count, inserted_at = excluded.inserted_at, updated_at = excluded.updated_at, deleted_at = excluded.deleted_at"

	t.Run("empty list sends no request", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			t.Fatal("server called for empty upsert")
			return http.StatusOK, nil
		})
		count, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", key), nil)
		if err != nil || count != 0 {
			t.Fatalf("UpsertLinks(empty) = (%d, %v)", count, err)
		}
		if len(hs.recorded()) != 0 {
			t.Fatalf("requests = %d, want 0", len(hs.recorded()))
		}
	})

	t.Run("encrypts and upserts all rows in one transactional batch", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			return http.StatusOK, batchPipelineBody(t, len(req.BatchSteps))
		})
		links := []RemoteLink{
			{
				"short_alias":  "gh",
				"original_url": "https://github.com/a?b=1&c=2",
				"tags":         "dev,go",
				"visit_count":  int64(5),
				"inserted_at":  "2026-01-01T00:00:00",
				"updated_at":   "2026-01-02T00:00:00",
				"deleted_at":   nil,
			},
			{
				"short_alias":  "hex",
				"original_url": "https://hex.pm",
				"tags":         "",
				"visit_count":  int64(0),
				"inserted_at":  "2026-01-03T00:00:00",
				"updated_at":   "2026-01-03T00:00:00",
				"deleted_at":   "2026-01-04T00:00:00",
			},
		}
		count, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", key), links)
		if err != nil {
			t.Fatalf("UpsertLinks() error = %v", err)
		}
		if count != 2 {
			t.Fatalf("count = %d, want 2", count)
		}
		recorded := hs.recorded()
		if len(recorded) != 1 {
			t.Fatalf("requests = %d, want 1", len(recorded))
		}
		req := recorded[0]
		if !req.BatchOp || len(req.BatchSteps) != 5 || len(req.Statements) != 0 || !req.CloseOp {
			t.Fatalf("batch = %v steps = %d statements = %d close = %v", req.BatchOp, len(req.BatchSteps), len(req.Statements), req.CloseOp)
		}
		if req.BatchSteps[0].SQL != "BEGIN" || req.BatchSteps[3].SQL != "COMMIT" || req.BatchSteps[4].SQL != "ROLLBACK" {
			t.Fatalf("transaction wrapper steps = %#v", req.BatchSteps)
		}
		if req.Authorization != "Bearer tok" {
			t.Errorf("authorization = %q", req.Authorization)
		}
		for i := 1; i <= 2; i++ {
			stmt := req.BatchSteps[i]
			if stmt.SQL != wantSQL {
				t.Errorf("statement %d SQL = %q", i, stmt.SQL)
			}
			if len(stmt.Args) != 7 {
				t.Fatalf("statement %d args = %#v", i, stmt.Args)
			}
		}

		args := req.BatchSteps[1].Args
		if args[0] != "gh" || args[3] != int64(5) || args[6] != nil {
			t.Errorf("non-sensitive args = %#v", args)
		}
		encryptedURL, ok := args[1].(string)
		if !ok || !IsEncrypted(encryptedURL) {
			t.Fatalf("url arg not encrypted: %#v", args[1])
		}
		encryptedTags, ok := args[2].(string)
		if !ok || !IsEncrypted(encryptedTags) {
			t.Fatalf("tags arg not encrypted: %#v", args[2])
		}
		plainURL, err := DecryptField(encryptedURL, key, LinkAAD("gh", "original_url"))
		if err != nil || plainURL != "https://github.com/a?b=1&c=2" {
			t.Errorf("decrypted url = (%q, %v)", plainURL, err)
		}
		plainTags, err := DecryptField(encryptedTags, key, LinkAAD("gh", "tags"))
		if err != nil || plainTags != "dev,go" {
			t.Errorf("decrypted tags = (%q, %v)", plainTags, err)
		}

		args2 := req.BatchSteps[2].Args
		if args2[2] != "" {
			t.Errorf("empty tags changed: %#v", args2[2])
		}
		if args2[6] != "2026-01-04T00:00:00" {
			t.Errorf("deleted_at = %#v", args2[6])
		}
	})

	t.Run("nil key leaves fields cleartext", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			return http.StatusOK, batchPipelineBody(t, len(req.BatchSteps))
		})
		links := []RemoteLink{{
			"short_alias": "gh", "original_url": "https://github.com", "tags": "dev",
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00",
			"updated_at": "2026-01-01T00:00:00", "deleted_at": nil,
		}}
		if _, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", nil), links); err != nil {
			t.Fatalf("UpsertLinks() error = %v", err)
		}
		args := hs.recorded()[0].BatchSteps[1].Args
		if args[1] != "https://github.com" || args[2] != "dev" {
			t.Fatalf("args = %#v, want cleartext", args)
		}
	})

	t.Run("invalid key length errors without request", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			t.Fatal("server called with invalid key")
			return http.StatusOK, nil
		})
		links := []RemoteLink{{
			"short_alias": "gh", "original_url": "https://github.com", "tags": "dev",
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00",
			"updated_at": "2026-01-01T00:00:00", "deleted_at": nil,
		}}
		if _, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", []byte("short")), links); err == nil {
			t.Fatal("UpsertLinks() error = nil, want key length error")
		}
		if len(hs.recorded()) != 0 {
			t.Fatalf("requests = %d, want 0", len(hs.recorded()))
		}
	})

	t.Run("remote error propagates", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			return http.StatusOK, batchPipelineBodyWithError(t, len(req.BatchSteps), 1, "constraint failed")
		})
		links := []RemoteLink{{
			"short_alias": "gh", "original_url": "https://github.com", "tags": "",
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00",
			"updated_at": "2026-01-01T00:00:00", "deleted_at": nil,
		}}
		_, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", nil), links)
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "constraint failed" {
			t.Fatalf("UpsertLinks() error = %v", err)
		}
	})
	t.Run("malformed batch response errors", func(t *testing.T) {
		links := []RemoteLink{{
			"short_alias": "gh", "original_url": "https://github.com", "tags": "",
			"visit_count": int64(1), "inserted_at": "2026-01-01T00:00:00",
			"updated_at": "2026-01-01T00:00:00", "deleted_at": nil,
		}}
		bodies := []string{
			`{"results":[{"type":"ok","response":{"type":"batch","result":{"step_results":[]}}},{"type":"ok","response":{"type":"close"}}]}`,
			`{"results":[{"type":"ok","response":{"type":"batch","result":{"step_errors":[]}}},{"type":"ok","response":{"type":"close"}}]}`,
			`{"results":[{"type":"ok","response":{"type":"batch","result":{"step_results":[null],"step_errors":[null]}}},{"type":"ok","response":{"type":"close"}}]}`,
		}
		for i, body := range bodies {
			hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
				return http.StatusOK, []byte(body)
			})
			_, err := NewHTTPClient().UpsertLinks(context.Background(), hs.config("tok", nil), links)
			var remoteErr *RemoteError
			if !errors.As(err, &remoteErr) {
				t.Fatalf("case %d: UpsertLinks() error = %v, want RemoteError", i, err)
			}
		}
	})
}

func TestHTTPClientPurgeTombstones(t *testing.T) {
	t.Parallel()

	t.Run("deletes and returns affected count", func(t *testing.T) {
		hs := newHranaServer(t, func(req capturedRequest) (int, []byte) {
			if len(req.Statements) != 1 || req.Statements[0].SQL != "DELETE FROM links WHERE deleted_at IS NOT NULL" {
				t.Fatalf("statements = %#v", req.Statements)
			}
			return http.StatusOK, pipelineBody(t, resultSpec{Affected: affected(4)})
		})
		count, err := NewHTTPClient().PurgeTombstones(context.Background(), hs.config("tok", nil))
		if err != nil {
			t.Fatalf("PurgeTombstones() error = %v", err)
		}
		if count != 4 {
			t.Fatalf("count = %d, want 4", count)
		}
	})

	t.Run("statement error propagates", func(t *testing.T) {
		hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
			return http.StatusOK, pipelineBody(t, resultSpec{Err: "delete failed"})
		})
		_, err := NewHTTPClient().PurgeTombstones(context.Background(), hs.config("tok", nil))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "delete failed" {
			t.Fatalf("PurgeTombstones() error = %v", err)
		}
	})
}

func TestHTTPClientURLJoinsTrailingSlash(t *testing.T) {
	t.Parallel()

	hs := newHranaServer(t, func(capturedRequest) (int, []byte) {
		return http.StatusOK, pipelineBody(t, resultSpec{})
	})
	cfg := Config{URL: hs.server.URL + "///", AuthToken: "tok"}
	if _, err := NewHTTPClient().Execute(context.Background(), cfg, []Statement{{SQL: "SELECT 1"}}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := hs.recorded()[0].Path; got != "/v2/pipeline" {
		t.Fatalf("path = %q, want /v2/pipeline", got)
	}
}

func TestHTTPClientDefaultTimeout(t *testing.T) {
	t.Parallel()

	if DefaultTimeout != 30*time.Second {
		t.Fatalf("DefaultTimeout = %s, want 30s", DefaultTimeout)
	}
	if NewHTTPClient().HTTP.Timeout != DefaultTimeout {
		t.Fatalf("NewHTTPClient timeout = %s", NewHTTPClient().HTTP.Timeout)
	}
}
