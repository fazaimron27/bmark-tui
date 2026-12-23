package model

import (
	"net/url"
	"strings"
	"unicode"
)

// FieldError is a single validation failure attached to a link field.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError collects field errors in the same order Ecto reports them.
type ValidationError struct {
	Errors []FieldError
}

// Error formats errors like Bmark.CLI.Helpers.format_errors/1: errors for the
// same field are joined with ", " and fields are joined with "; ".
func (e *ValidationError) Error() string {
	order := make([]string, 0, len(e.Errors))
	byField := make(map[string][]string, len(e.Errors))
	for _, fieldErr := range e.Errors {
		if _, ok := byField[fieldErr.Field]; !ok {
			order = append(order, fieldErr.Field)
		}
		byField[fieldErr.Field] = append(byField[fieldErr.Field], fieldErr.Message)
	}

	parts := make([]string, 0, len(order))
	for _, field := range order {
		parts = append(parts, field+" "+strings.Join(byField[field], ", "))
	}
	return strings.Join(parts, "; ")
}

// DuplicateAliasError is the changeset error produced when a live alias
// collides with an existing one.
func DuplicateAliasError() *ValidationError {
	return &ValidationError{Errors: []FieldError{{Field: "short_alias", Message: "has already been taken"}}}
}

// ValidateLink validates the full data rules from Bmark.Link.changeset/2:
// required alias and URL, alias without whitespace, an http/https URL with a
// host, and valid tags. Uniqueness is enforced by the store.
func ValidateLink(shortAlias, originalURL, tags string) error {
	var fieldErrors []FieldError

	if isBlank(shortAlias) {
		fieldErrors = append(fieldErrors, FieldError{Field: "short_alias", Message: "can't be blank"})
	} else if containsWhitespace(shortAlias) {
		fieldErrors = append(fieldErrors, FieldError{Field: "short_alias", Message: "must not contain spaces"})
	}

	if isBlank(originalURL) {
		fieldErrors = append(fieldErrors, FieldError{Field: "original_url", Message: "can't be blank"})
	} else if !validURL(originalURL) {
		fieldErrors = append(fieldErrors, FieldError{Field: "original_url", Message: "must be a valid http or https URL"})
	}

	for _, tag := range Split(tags) {
		if !Valid(tag) {
			fieldErrors = append(fieldErrors, FieldError{Field: "tags", Message: "contains invalid tag '" + tag + "'"})
		}
	}

	if len(fieldErrors) == 0 {
		return nil
	}
	return &ValidationError{Errors: fieldErrors}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func containsWhitespace(value string) bool {
	for _, r := range value {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func validURL(value string) bool {
	if containsWhitespace(value) {
		return false
	}

	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return parsed.Hostname() != ""
}
