package turso

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readCompatFixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "compat", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func TestBuildRequestsMatchesElixirGolden(t *testing.T) {
	t.Parallel()

	statements := []Statement{
		{SQL: "SELECT 1"},
		{
			SQL: "INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			Args: []any{
				"gh", "https://example.com/a?b=1&c=2", "", 5,
				"2026-01-01T00:00:00", "2026-01-02T00:00:00", nil,
			},
		},
		{SQL: "UPDATE links SET visit_count = ? WHERE short_alias = ?", Args: []any{-7, "gh"}},
		{SQL: "SELECT ?", Args: []any{1.5}},
	}

	body, err := BuildRequests(statements)
	if err != nil {
		t.Fatalf("BuildRequests() error = %v", err)
	}
	if len(body.Requests) != len(statements)+1 {
		t.Fatalf("requests = %d, want %d", len(body.Requests), len(statements)+1)
	}
	if body.Requests[len(body.Requests)-1].Type != "close" {
		t.Fatalf("last request = %#v, want close", body.Requests[len(body.Requests)-1])
	}
	for i, req := range body.Requests[:len(statements)] {
		if req.Type != "execute" || req.Stmt == nil {
			t.Fatalf("request %d = %#v", i, req)
		}
		if req.Stmt.Args == nil {
			t.Fatalf("request %d args = nil, want empty slice", i)
		}
	}

	encoded, err := EncodeRequestBody(body)
	if err != nil {
		t.Fatalf("EncodeRequestBody() error = %v", err)
	}
	if !strings.Contains(string(encoded), "https://example.com/a?b=1&c=2") {
		t.Fatalf("request body HTML-escaped the URL: %s", encoded)
	}
	if strings.Contains(string(encoded), "\\u0026") {
		t.Fatalf("request body contains escaped ampersand: %s", encoded)
	}

	var got, want any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal generated body: %v", err)
	}
	if err := json.Unmarshal(readCompatFixture(t, "hrana_request.json"), &want); err != nil {
		t.Fatalf("unmarshal golden body: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("request body mismatch\n got: %s\nwant: %s", encoded, readCompatFixture(t, "hrana_request.json"))
	}
}

func TestBuildRequestsTypedValues(t *testing.T) {
	t.Parallel()

	body, err := BuildRequests([]Statement{{
		SQL: "SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?",
		Args: []any{
			nil, "text", int(1), int8(-2), int64(math.MaxInt64), uint(3), uint64(4),
			float32(1.5), float64(2.5), "",
		},
	}})
	if err != nil {
		t.Fatalf("BuildRequests() error = %v", err)
	}
	encoded, err := EncodeRequestBody(body)
	if err != nil {
		t.Fatalf("EncodeRequestBody() error = %v", err)
	}

	var decoded struct {
		Requests []struct {
			Stmt struct {
				Args []map[string]any `json:"args"`
			} `json:"stmt"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	args := decoded.Requests[0].Stmt.Args
	if len(args) != 10 {
		t.Fatalf("args = %d, want 10", len(args))
	}
	wantTypes := []string{"null", "text", "integer", "integer", "integer", "integer", "integer", "float", "float", "text"}
	for i, wantType := range wantTypes {
		if args[i]["type"] != wantType {
			t.Errorf("arg %d type = %v, want %s", i, args[i]["type"], wantType)
		}
		if wantType == "null" {
			if _, ok := args[i]["value"]; ok {
				t.Errorf("null arg includes value: %#v", args[i])
			}
		} else if _, ok := args[i]["value"]; !ok {
			t.Errorf("arg %d missing value: %#v", i, args[i])
		}
	}
	if args[2]["value"] != "1" || args[3]["value"] != "-2" || args[4]["value"] != "9223372036854775807" {
		t.Errorf("integer encodings = %#v", args[2:5])
	}
	if args[1]["value"] != "text" || args[9]["value"] != "" {
		t.Errorf("text encodings = %#v, %#v", args[1], args[9])
	}
	if args[7]["value"] != 1.5 || args[8]["value"] != 2.5 {
		t.Errorf("float encodings = %#v, %#v", args[7], args[8])
	}

	if _, err := BuildRequests([]Statement{{SQL: "x", Args: []any{true}}}); err == nil {
		t.Fatal("BuildRequests(bool) error = nil")
	}
	if _, err := BuildRequests([]Statement{{SQL: "x", Args: []any{uint64(math.MaxUint64)}}}); err == nil {
		t.Fatal("BuildRequests(uint overflow) error = nil")
	}
	if _, err := BuildRequests([]Statement{{SQL: "x", Args: []any{math.NaN()}}}); err == nil {
		t.Fatal("BuildRequests(NaN) error = nil")
	}
	if _, err := BuildRequests([]Statement{{SQL: "x", Args: []any{struct{}{}}}}); err == nil {
		t.Fatal("BuildRequests(struct) error = nil")
	}
}

func TestDecodeResultsFixtures(t *testing.T) {
	t.Parallel()

	t.Run("success with close skipped", func(t *testing.T) {
		results, err := DecodeResults(readCompatFixture(t, "hrana_response_success.json"))
		if err != nil {
			t.Fatalf("DecodeResults() error = %v", err)
		}
		if len(results) != 2 {
			t.Fatalf("results = %d, want 2", len(results))
		}
		first := results[0]
		if !reflect.DeepEqual(first.Cols, []string{"short_alias", "visit_count"}) {
			t.Fatalf("cols = %#v", first.Cols)
		}
		if len(first.Rows) != 1 || len(first.Rows[0]) != 2 {
			t.Fatalf("rows = %#v", first.Rows)
		}
		if first.Rows[0][0] != "gh" || first.Rows[0][1] != int64(7) {
			t.Fatalf("decoded row = %#v", first.Rows[0])
		}
		if first.Affected != 0 {
			t.Fatalf("first affected = %d, want 0", first.Affected)
		}
		second := results[1]
		if second.Affected != 3 {
			t.Fatalf("second affected = %d, want 3", second.Affected)
		}
		if len(second.Cols) != 0 || len(second.Rows) != 0 {
			t.Fatalf("second result = %#v, want empty cols/rows", second)
		}
	})

	t.Run("statement error", func(t *testing.T) {
		_, err := DecodeResults(readCompatFixture(t, "hrana_response_error.json"))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) {
			t.Fatalf("error = %v, want *RemoteError", err)
		}
		if remoteErr.Message != "no such table: links" {
			t.Fatalf("message = %q", remoteErr.Message)
		}
	})

	t.Run("close only", func(t *testing.T) {
		results, err := DecodeResults(readCompatFixture(t, "hrana_response_close.json"))
		if err != nil {
			t.Fatalf("DecodeResults() error = %v", err)
		}
		if len(results) != 0 {
			t.Fatalf("results = %#v, want empty", results)
		}
	})

	t.Run("malformed top-level", func(t *testing.T) {
		_, err := DecodeResults(readCompatFixture(t, "hrana_response_malformed.json"))
		var remoteErr *RemoteError
		if !errors.As(err, &remoteErr) || remoteErr.Message != "malformed pipeline response" {
			t.Fatalf("error = %v, want malformed pipeline response", err)
		}
	})

	t.Run("unknown typed value becomes nil", func(t *testing.T) {
		results, err := DecodeResults(readCompatFixture(t, "hrana_response_unknown.json"))
		if err != nil {
			t.Fatalf("DecodeResults() error = %v", err)
		}
		if len(results) != 1 {
			t.Fatalf("results = %d, want 1", len(results))
		}
		row := results[0].Rows[0]
		want := []any{nil, 1.25, nil, "ok"}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("row = %#v, want %#v", row, want)
		}
	})
}

func TestDecodeResultsEdgeCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		want    []Result
		wantErr bool
		errMsg  string
	}{
		{
			name: "absent optional fields",
			body: `{"results":[{"type":"ok","response":{"type":"execute","result":{}}},{"type":"ok","response":{"type":"close"}}]}`,
			want: []Result{{Cols: []string{}, Rows: [][]any{}}},
		},
		{
			name: "empty results array",
			body: `{"results":[]}`,
			want: []Result{},
		},
		{
			name: "null cols rows affected",
			body: `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":null,"rows":null,"affected_row_count":null}}}]}`,
			want: []Result{{Cols: []string{}, Rows: [][]any{}}},
		},
		{
			name: "float affected rounds",
			body: `{"results":[{"type":"ok","response":{"type":"execute","result":{"affected_row_count":3.0}}}]}`,
			want: []Result{{Cols: []string{}, Rows: [][]any{}, Affected: 3}},
		},
		{
			name: "integer missing value is nil",
			body: `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"integer"}]]}}}]}`,
			want: []Result{{Cols: []string{"x"}, Rows: [][]any{{nil}}}},
		},
		{
			name:    "invalid json",
			body:    `{`,
			wantErr: true,
			errMsg:  "malformed pipeline response",
		},
		{
			name:    "top level array",
			body:    `[]`,
			wantErr: true,
			errMsg:  "malformed pipeline response",
		},
		{
			name:    "results not array",
			body:    `{"results":{}}`,
			wantErr: true,
			errMsg:  "malformed pipeline response",
		},
		{
			name:    "result entry not object",
			body:    `{"results":[1]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "unknown result type",
			body:    `{"results":[{"type":"wat"}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "ok missing result",
			body:    `{"results":[{"type":"ok","response":{"type":"execute"}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "error missing message",
			body:    `{"results":[{"type":"error","error":{}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "integer parse failure",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"integer","value":"abc"}]]}}}]}`,
			wantErr: true,
			errMsg:  `invalid integer value "abc"`,
		},
		{
			name:    "integer non-string value",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"integer","value":7}]]}}}]}`,
			wantErr: true,
			errMsg:  "invalid integer value",
		},
		{
			name:    "float invalid value",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"float","value":"x"}]]}}}]}`,
			wantErr: true,
			errMsg:  "invalid float value",
		},
		{
			name:    "text invalid value",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"text","value":1}]]}}}]}`,
			wantErr: true,
			errMsg:  "invalid text value",
		},
		{
			name:    "row not array",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"rows":[{}]}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "cols not array",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":{}}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "cols entry missing name",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{}],"rows":[]}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "cols entry null name",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":null}],"rows":[]}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "cols entry non-string name",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":7}],"rows":[]}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "cols entry not object",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[1],"rows":[]}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
		{
			name:    "affected invalid",
			body:    `{"results":[{"type":"ok","response":{"type":"execute","result":{"affected_row_count":"x"}}}]}`,
			wantErr: true,
			errMsg:  "unexpected result shape",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeResults([]byte(tt.body))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("DecodeResults() error = nil, want %q", tt.errMsg)
				}
				var remoteErr *RemoteError
				if !errors.As(err, &remoteErr) || remoteErr.Message != tt.errMsg {
					t.Fatalf("error = %v, want message %q", err, tt.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeResults() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("results = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestRowsToMaps(t *testing.T) {
	t.Parallel()

	result := Result{
		Cols: []string{"a", "b", "a"},
		Rows: [][]any{
			{"one", int64(2), "override", "extra"},
			{"only-a"},
		},
	}
	got := RowsToMaps(result)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	if got[0]["a"] != "override" || got[0]["b"] != int64(2) || len(got[0]) != 2 {
		t.Fatalf("row 0 = %#v", got[0])
	}
	if got[1]["a"] != "only-a" || len(got[1]) != 1 {
		t.Fatalf("row 1 = %#v", got[1])
	}
	if _, ok := got[1]["b"]; ok {
		t.Fatalf("row 1 unexpectedly has b: %#v", got[1])
	}
}

func FuzzDecodeResults(f *testing.F) {
	f.Add([]byte(`{"results":[]}`))
	f.Add([]byte(`{"results":[{"type":"ok","response":{"type":"close"}}]}`))
	f.Add([]byte(`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"x"}],"rows":[[{"type":"integer","value":"1"}]]}}}]}`))
	f.Add([]byte(`{"results":[{"type":"error","error":{"message":"boom"}}]}`))
	f.Add([]byte(`not json`))

	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = DecodeResults(data)
	})
}
