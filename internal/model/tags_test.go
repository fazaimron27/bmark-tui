package model

import (
	"reflect"
	"testing"
)

func TestSplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "empty", input: "", want: []string{}},
		{name: "whitespace only", input: "  , ,, ", want: []string{}},
		{name: "trims and drops empty segments", input: " Elixir,db, elixir , ,DB ", want: []string{"Elixir", "db", "elixir", "DB"}},
		{name: "single tag", input: "go", want: []string{"go"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Split(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Split(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "downcases trims dedupes preserving first order", input: " Elixir,db, elixir , ,DB ", want: "elixir,db"},
		{name: "empty", input: "", want: ""},
		{name: "only separators", input: ",, ,", want: ""},
		{name: "uppercase and underscores", input: "Go,GO_lang,go-lang,GO", want: "go,go_lang,go-lang"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Normalize(tt.input); got != tt.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalizePtr(t *testing.T) {
	t.Parallel()

	if got := NormalizePtr(nil); got != nil {
		t.Fatalf("NormalizePtr(nil) = %v, want nil", got)
	}
	input := " Elixir,DB,elixir "
	got := NormalizePtr(&input)
	if got == nil || *got != "elixir,db" {
		t.Fatalf("NormalizePtr(%q) = %v, want elixir,db", input, got)
	}
	if input != " Elixir,DB,elixir " {
		t.Fatalf("NormalizePtr mutated input to %q", input)
	}
}

func TestValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tag  string
		want bool
	}{
		{tag: "a", want: true},
		{tag: "abc", want: true},
		{tag: "9bad", want: true},
		{tag: "a_b-c9", want: true},
		{tag: "UPPER", want: true},
		{tag: "Mixed-Case_1", want: true},
		{tag: "", want: false},
		{tag: "-bad", want: false},
		{tag: "_bad", want: false},
		{tag: "bad tag", want: false},
		{tag: "bad.tag", want: false},
		{tag: "bad,tag", want: false},
		{tag: "café", want: false},
		{tag: "日本語", want: false},
		{tag: "abc\n", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			t.Parallel()
			if got := Valid(tt.tag); got != tt.want {
				t.Fatalf("Valid(%q) = %v, want %v", tt.tag, got, tt.want)
			}
		})
	}
}

func TestLinkTagsList(t *testing.T) {
	t.Parallel()

	link := Link{Tags: "db, elixir,,go"}
	want := []string{"db", "elixir", "go"}
	if got := link.TagsList(); !reflect.DeepEqual(got, want) {
		t.Fatalf("TagsList() = %#v, want %#v", got, want)
	}
}
