package turso

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// Statement is one SQL statement and its positional arguments for a Hrana
// execute request.
type Statement struct {
	SQL  string
	Args []any
}

// RequestBody is the JSON payload posted to /v2/pipeline.
type RequestBody struct {
	Requests []Request `json:"requests"`
}

// Request is one pipeline operation: an execute request, a transactional
// batch request, or the trailing close op.
type Request struct {
	Type  string         `json:"type"`
	Stmt  *StatementBody `json:"stmt,omitempty"`
	Batch *BatchBody     `json:"batch,omitempty"`
}

// BatchBody is a Hrana batch, which executes steps sequentially on one stream.
// A batch is not implicitly transactional; BuildBatchRequests wraps statements
// in explicit BEGIN/COMMIT/ROLLBACK steps with Hrana conditions.
type BatchBody struct {
	Steps []BatchStep `json:"steps"`
}

// BatchStep is one statement in a batch. When Condition is present the step
// runs only if the condition evaluates true; otherwise both its result and
// error entries are null.
type BatchStep struct {
	Stmt      *StatementBody  `json:"stmt"`
	Condition *BatchCondition `json:"condition,omitempty"`
}

// BatchCondition is a Hrana batch condition expression.
type BatchCondition struct {
	Type  string           `json:"type"`
	Step  *int             `json:"step,omitempty"`
	Cond  *BatchCondition  `json:"cond,omitempty"`
	Conds []BatchCondition `json:"conds,omitempty"`
}

// StatementBody is the encoded statement inside an execute request.
type StatementBody struct {
	SQL  string       `json:"sql"`
	Args []TypedValue `json:"args"`
}

// TypedValue is a Hrana typed value. Null omits the value field; all other
// variants include it.
type TypedValue struct {
	Type  string
	Value any
}

// MarshalJSON encodes the typed value with the exact Hrana key shape. It
// disables HTML escaping so URLs keep literal '&' like Jason/Req.
func (v TypedValue) MarshalJSON() ([]byte, error) {
	if v.Type == "null" {
		return marshalNoEscape(struct {
			Type string `json:"type"`
		}{Type: "null"})
	}
	return marshalNoEscape(struct {
		Type  string `json:"type"`
		Value any    `json:"value"`
	}{Type: v.Type, Value: v.Value})
}

func marshalNoEscape(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Result is one decoded execute result. Close ops are omitted.
type Result struct {
	Cols     []string
	Rows     [][]any
	Affected int64
}

// BuildRequests wraps statements as execute ops with typed args and appends
// the trailing close op. Unsupported Go argument types return an error.
func BuildRequests(statements []Statement) (RequestBody, error) {
	requests := make([]Request, 0, len(statements)+1)
	for _, stmt := range statements {
		body, err := buildStatementBody(stmt)
		if err != nil {
			return RequestBody{}, err
		}
		requests = append(requests, Request{
			Type: "execute",
			Stmt: &body,
		})
	}
	requests = append(requests, Request{Type: "close"})
	return RequestBody{Requests: requests}, nil
}

// BatchTransactionSteps returns the number of batch steps BuildBatchRequests
// emits for statements: BEGIN, one step per statement, COMMIT, and ROLLBACK.
func BatchTransactionSteps(statements int) int {
	return statements + 3
}

// BuildBatchRequests wraps statements in one Hrana batch request that executes
// an explicit transaction on a single stream. BEGIN runs first; each statement
// is conditioned on the previous step succeeding; COMMIT runs only after the
// last statement succeeds; ROLLBACK runs whenever COMMIT did not succeed. A
// failed or interrupted transaction therefore never leaves partial writes.
func BuildBatchRequests(statements []Statement) (RequestBody, error) {
	steps := make([]BatchStep, 0, BatchTransactionSteps(len(statements)))
	begin := StatementBody{SQL: "BEGIN", Args: []TypedValue{}}
	steps = append(steps, BatchStep{Stmt: &begin})

	previousStep := 0
	for _, stmt := range statements {
		body, err := buildStatementBody(stmt)
		if err != nil {
			return RequestBody{}, err
		}
		stepIndex := previousStep
		steps = append(steps, BatchStep{
			Stmt:      &body,
			Condition: okCondition(stepIndex),
		})
		previousStep++
	}

	commit := StatementBody{SQL: "COMMIT", Args: []TypedValue{}}
	commitIndex := len(steps)
	steps = append(steps, BatchStep{
		Stmt:      &commit,
		Condition: okCondition(previousStep),
	})

	rollback := StatementBody{SQL: "ROLLBACK", Args: []TypedValue{}}
	rollbackStep := commitIndex
	steps = append(steps, BatchStep{
		Stmt: &rollback,
		Condition: &BatchCondition{
			Type: "not",
			Cond: okCondition(rollbackStep),
		},
	})

	requests := []Request{
		{Type: "batch", Batch: &BatchBody{Steps: steps}},
		{Type: "close"},
	}
	return RequestBody{Requests: requests}, nil
}

func okCondition(step int) *BatchCondition {
	return &BatchCondition{Type: "ok", Step: &step}
}

func buildStatementBody(stmt Statement) (StatementBody, error) {
	args := make([]TypedValue, 0, len(stmt.Args))
	for _, arg := range stmt.Args {
		encoded, err := encodeValue(arg)
		if err != nil {
			return StatementBody{}, err
		}
		args = append(args, encoded)
	}
	return StatementBody{SQL: stmt.SQL, Args: args}, nil
}

func encodeValue(value any) (TypedValue, error) {
	switch v := value.(type) {
	case nil:
		return TypedValue{Type: "null"}, nil
	case string:
		return TypedValue{Type: "text", Value: v}, nil
	case int:
		return TypedValue{Type: "integer", Value: strconv.FormatInt(int64(v), 10)}, nil
	case int8:
		return TypedValue{Type: "integer", Value: strconv.FormatInt(int64(v), 10)}, nil
	case int16:
		return TypedValue{Type: "integer", Value: strconv.FormatInt(int64(v), 10)}, nil
	case int32:
		return TypedValue{Type: "integer", Value: strconv.FormatInt(int64(v), 10)}, nil
	case int64:
		return TypedValue{Type: "integer", Value: strconv.FormatInt(v, 10)}, nil
	case uint:
		return encodeUint(uint64(v))
	case uint8:
		return encodeUint(uint64(v))
	case uint16:
		return encodeUint(uint64(v))
	case uint32:
		return encodeUint(uint64(v))
	case uint64:
		return encodeUint(v)
	case float32:
		return TypedValue{Type: "float", Value: float64(v)}, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return TypedValue{}, fmt.Errorf("turso: unsupported float value %v", v)
		}
		return TypedValue{Type: "float", Value: v}, nil
	default:
		return TypedValue{}, fmt.Errorf("turso: unsupported argument type %T", value)
	}
}

func encodeUint(v uint64) (TypedValue, error) {
	if v > math.MaxInt64 {
		return TypedValue{}, fmt.Errorf("turso: integer %d overflows int64", v)
	}
	return TypedValue{Type: "integer", Value: strconv.FormatUint(v, 10)}, nil
}

// EncodeRequestBody serializes a request body without HTML escaping, matching
// Jason/Req output for URLs containing '&'.
func EncodeRequestBody(body RequestBody) ([]byte, error) {
	return marshalNoEscape(body)
}

// DecodeResults decodes a pipeline response body into one Result per execute
// request, skipping the close op. Malformed top-level payloads, statement
// errors, and unexpected result shapes return *RemoteError.
func DecodeResults(body []byte) ([]Result, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, &RemoteError{Message: "malformed pipeline response"}
	}
	rawResults, ok := top["results"]
	if !ok {
		return nil, &RemoteError{Message: "malformed pipeline response"}
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(rawResults, &entries); err != nil {
		return nil, &RemoteError{Message: "malformed pipeline response"}
	}

	results := make([]Result, 0, len(entries))
	for _, entry := range entries {
		var result map[string]json.RawMessage
		if err := json.Unmarshal(entry, &result); err != nil {
			return nil, &RemoteError{Message: "unexpected result shape"}
		}

		var resultType string
		if rawType, ok := result["type"]; ok {
			if err := json.Unmarshal(rawType, &resultType); err != nil {
				return nil, &RemoteError{Message: "unexpected result shape"}
			}
		}

		switch resultType {
		case "ok":
			var response map[string]json.RawMessage
			rawResponse, ok := result["response"]
			if !ok || json.Unmarshal(rawResponse, &response) != nil {
				return nil, &RemoteError{Message: "unexpected result shape"}
			}
			var responseType string
			if rawRespType, ok := response["type"]; ok {
				_ = json.Unmarshal(rawRespType, &responseType)
			}
			if responseType == "close" {
				continue
			}
			rawResult, ok := response["result"]
			if !ok {
				return nil, &RemoteError{Message: "unexpected result shape"}
			}
			decoded, err := decodeResult(rawResult)
			if err != nil {
				return nil, err
			}
			results = append(results, decoded)
		case "error":
			var errObj struct {
				Message *string `json:"message"`
			}
			rawErr, ok := result["error"]
			if !ok || json.Unmarshal(rawErr, &errObj) != nil || errObj.Message == nil {
				return nil, &RemoteError{Message: "unexpected result shape"}
			}
			return nil, &RemoteError{Message: *errObj.Message}
		default:
			return nil, &RemoteError{Message: "unexpected result shape"}
		}
	}
	return results, nil
}

// DecodeBatchResult validates the response to a pipeline containing one batch
// request with expectedSteps steps. Any batch step error is returned as a
// *RemoteError; the first error in step order wins so an original statement
// failure is not masked by a later rollback error.
func DecodeBatchResult(body []byte, expectedSteps int) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return &RemoteError{Message: "malformed pipeline response"}
	}
	rawResults, ok := top["results"]
	if !ok {
		return &RemoteError{Message: "malformed pipeline response"}
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(rawResults, &entries); err != nil {
		return &RemoteError{Message: "malformed pipeline response"}
	}

	batchResponses := 0
	for _, entry := range entries {
		var result map[string]json.RawMessage
		if err := json.Unmarshal(entry, &result); err != nil {
			return &RemoteError{Message: "unexpected result shape"}
		}
		var resultType string
		if rawType, ok := result["type"]; ok {
			if err := json.Unmarshal(rawType, &resultType); err != nil {
				return &RemoteError{Message: "unexpected result shape"}
			}
		}
		switch resultType {
		case "ok":
			var response map[string]json.RawMessage
			rawResponse, ok := result["response"]
			if !ok || json.Unmarshal(rawResponse, &response) != nil {
				return &RemoteError{Message: "unexpected result shape"}
			}
			var responseType string
			if rawRespType, ok := response["type"]; ok {
				_ = json.Unmarshal(rawRespType, &responseType)
			}
			if responseType == "close" {
				continue
			}
			if responseType != "batch" {
				return &RemoteError{Message: "unexpected result shape"}
			}
			rawResult, ok := response["result"]
			if !ok {
				return &RemoteError{Message: "unexpected result shape"}
			}
			if err := decodeBatchResult(rawResult, expectedSteps); err != nil {
				return err
			}
			batchResponses++
		case "error":
			var errObj struct {
				Message *string `json:"message"`
			}
			rawErr, ok := result["error"]
			if !ok || json.Unmarshal(rawErr, &errObj) != nil || errObj.Message == nil {
				return &RemoteError{Message: "unexpected result shape"}
			}
			return &RemoteError{Message: *errObj.Message}
		default:
			return &RemoteError{Message: "unexpected result shape"}
		}
	}
	if batchResponses != 1 {
		return &RemoteError{Message: "malformed pipeline response: unexpected result count"}
	}
	return nil
}

func decodeBatchResult(raw json.RawMessage, expectedSteps int) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return &RemoteError{Message: "unexpected result shape"}
	}

	rawErrors, ok := obj["step_errors"]
	if !ok {
		return &RemoteError{Message: "unexpected result shape"}
	}
	var errors []json.RawMessage
	if err := json.Unmarshal(rawErrors, &errors); err != nil {
		return &RemoteError{Message: "unexpected result shape"}
	}
	if len(errors) != expectedSteps {
		return &RemoteError{Message: "malformed pipeline response: unexpected result count"}
	}
	for _, rawErr := range errors {
		if isJSONNull(rawErr) {
			continue
		}
		var errObj struct {
			Message *string `json:"message"`
		}
		if err := json.Unmarshal(rawErr, &errObj); err != nil || errObj.Message == nil {
			return &RemoteError{Message: "unexpected result shape"}
		}
		return &RemoteError{Message: *errObj.Message}
	}

	rawResults, ok := obj["step_results"]
	if !ok {
		return &RemoteError{Message: "unexpected result shape"}
	}
	var results []json.RawMessage
	if err := json.Unmarshal(rawResults, &results); err != nil {
		return &RemoteError{Message: "unexpected result shape"}
	}
	if len(results) != expectedSteps {
		return &RemoteError{Message: "malformed pipeline response: unexpected result count"}
	}
	return nil
}

func decodeResult(raw json.RawMessage) (Result, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return Result{}, &RemoteError{Message: "unexpected result shape"}
	}

	cols := make([]string, 0)
	if rawCols, ok := obj["cols"]; ok && !isJSONNull(rawCols) {
		var colEntries []json.RawMessage
		if err := json.Unmarshal(rawCols, &colEntries); err != nil {
			return Result{}, &RemoteError{Message: "unexpected result shape"}
		}
		for _, entry := range colEntries {
			var col struct {
				Name *string `json:"name"`
			}
			if err := json.Unmarshal(entry, &col); err != nil || col.Name == nil {
				return Result{}, &RemoteError{Message: "unexpected result shape"}
			}
			cols = append(cols, *col.Name)
		}
	}

	rows := make([][]any, 0)
	if rawRows, ok := obj["rows"]; ok && !isJSONNull(rawRows) {
		var rowEntries []json.RawMessage
		if err := json.Unmarshal(rawRows, &rowEntries); err != nil {
			return Result{}, &RemoteError{Message: "unexpected result shape"}
		}
		for _, rawRow := range rowEntries {
			var cells []json.RawMessage
			if err := json.Unmarshal(rawRow, &cells); err != nil {
				return Result{}, &RemoteError{Message: "unexpected result shape"}
			}
			row := make([]any, 0, len(cells))
			for _, rawCell := range cells {
				value, err := decodeValue(rawCell)
				if err != nil {
					return Result{}, err
				}
				row = append(row, value)
			}
			rows = append(rows, row)
		}
	}

	var affected int64
	if rawAffected, ok := obj["affected_row_count"]; ok && !isJSONNull(rawAffected) {
		parsed, err := parseAffected(rawAffected)
		if err != nil {
			return Result{}, &RemoteError{Message: "unexpected result shape"}
		}
		affected = parsed
	}

	return Result{Cols: cols, Rows: rows, Affected: affected}, nil
}

func parseAffected(raw json.RawMessage) (int64, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var num json.Number
	if err := dec.Decode(&num); err != nil {
		return 0, err
	}
	if value, err := num.Int64(); err == nil {
		return value, nil
	}
	value, err := num.Float64()
	if err != nil {
		return 0, err
	}
	return int64(value), nil
}

func decodeValue(raw json.RawMessage) (any, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, nil
	}
	rawType, ok := obj["type"]
	if !ok {
		return nil, nil
	}
	var valueType string
	if err := json.Unmarshal(rawType, &valueType); err != nil {
		return nil, nil
	}

	switch valueType {
	case "null":
		return nil, nil
	case "integer":
		rawValue, ok := obj["value"]
		if !ok {
			return nil, nil
		}
		var text string
		if err := json.Unmarshal(rawValue, &text); err != nil {
			return nil, &RemoteError{Message: "invalid integer value"}
		}
		parsed, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, &RemoteError{Message: fmt.Sprintf("invalid integer value %q", text)}
		}
		return parsed, nil
	case "float":
		rawValue, ok := obj["value"]
		if !ok {
			return nil, nil
		}
		var value float64
		if err := json.Unmarshal(rawValue, &value); err != nil {
			return nil, &RemoteError{Message: "invalid float value"}
		}
		return value, nil
	case "text":
		rawValue, ok := obj["value"]
		if !ok {
			return nil, nil
		}
		var value string
		if err := json.Unmarshal(rawValue, &value); err != nil {
			return nil, &RemoteError{Message: "invalid text value"}
		}
		return value, nil
	default:
		return nil, nil
	}
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// RowsToMaps zips column names with decoded cell values. Missing row cells
// leave their column absent, extra cells are ignored, and duplicate column
// names overwrite in order, matching Enum.zip/Map.new behavior.
func RowsToMaps(result Result) []map[string]any {
	maps := make([]map[string]any, 0, len(result.Rows))
	for _, row := range result.Rows {
		m := make(map[string]any, len(result.Cols))
		for i, col := range result.Cols {
			if i >= len(row) {
				break
			}
			m[col] = row[i]
		}
		maps = append(maps, m)
	}
	return maps
}
