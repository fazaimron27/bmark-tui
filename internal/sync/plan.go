package sync

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

// Link is a string-keyed sync row, matching the Elixir plan's map shape.
type Link = turso.RemoteLink

// PlanOptions adds the encryption-forcing input to the pure merge plan.
type PlanOptions struct {
	// ForcePushAliases lists aliases whose remote rows had legacy cleartext
	// sensitive fields while encryption was enabled. They must be pushed even
	// if otherwise unchanged so the remote copy gets encrypted.
	ForcePushAliases []string
	// EncryptionEnabled is true when a key was configured. When false,
	// ForcePushAliases is ignored.
	EncryptionEnabled bool
}

// PlanResult is the pure reconciliation result. An alias may appear in both
// Pull and Push when both sides differ from the merged row. Unchanged counts
// aliases needing neither write. (The function Plan returns this type because Go
// does not allow a type and function to share the name Plan.)
type PlanResult struct {
	Pull      []Link
	Push      []Link
	Unchanged int
}

// Plan computes the last-writer-wins reconciliation between local and remote
// rows keyed by short_alias. Duplicate aliases in an input slice use last-wins
// semantics (Elixir Map.new). Aliases are processed in sorted order for
// deterministic output. Unparseable visit_count values return an error rather
// than panicking (documented Go deviation).
func Plan(local, remote []Link, opts PlanOptions) (PlanResult, error) {
	localByAlias := indexByAlias(local)
	remoteByAlias := indexByAlias(remote)

	aliasSet := make(map[string]bool, len(localByAlias)+len(remoteByAlias))
	for alias := range localByAlias {
		aliasSet[alias] = true
	}
	for alias := range remoteByAlias {
		aliasSet[alias] = true
	}
	aliases := make([]string, 0, len(aliasSet))
	for alias := range aliasSet {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	forcePush := make(map[string]bool, len(opts.ForcePushAliases))
	for _, alias := range opts.ForcePushAliases {
		forcePush[alias] = true
	}

	result := PlanResult{Pull: make([]Link, 0), Push: make([]Link, 0)}
	for _, alias := range aliases {
		local := localByAlias[alias]
		remote := remoteByAlias[alias]

		merged, err := merge(local, remote)
		if err != nil {
			return PlanResult{}, fmt.Errorf("sync: alias %q: %w", alias, err)
		}

		pull, err := differs(local, merged)
		if err != nil {
			return PlanResult{}, fmt.Errorf("sync: alias %q: %w", alias, err)
		}
		push, err := differs(remote, merged)
		if err != nil {
			return PlanResult{}, fmt.Errorf("sync: alias %q: %w", alias, err)
		}

		if opts.EncryptionEnabled && forcePush[alias] && needsEncryption(merged) {
			push = true
		}

		if pull {
			result.Pull = append(result.Pull, cloneLink(merged))
		}
		if push {
			result.Push = append(result.Push, cloneLink(merged))
		}
		if !pull && !push {
			result.Unchanged++
		}
	}
	return result, nil
}

func indexByAlias(links []Link) map[string]Link {
	byAlias := make(map[string]Link, len(links))
	for _, link := range links {
		byAlias[linkAlias(link)] = link
	}
	return byAlias
}

func linkAlias(link map[string]any) string {
	value, ok := link["short_alias"]
	if !ok || value == nil {
		return ""
	}
	if alias, ok := value.(string); ok {
		return alias
	}
	return fmt.Sprint(value)
}

func merge(local, remote Link) (Link, error) {
	if remote == nil {
		return normalizeLinkTags(cloneLink(local)), nil
	}
	if local == nil {
		return normalizeLinkTags(cloneLink(remote)), nil
	}

	localVisits, err := toInt(local["visit_count"])
	if err != nil {
		return nil, err
	}
	remoteVisits, err := toInt(remote["visit_count"])
	if err != nil {
		return nil, err
	}
	visits := localVisits
	if remoteVisits > visits {
		visits = remoteVisits
	}

	insertedAt := local["inserted_at"]
	if insertedAt == nil {
		insertedAt = remote["inserted_at"]
	}

	winner := local
	if compareUpdatedAt(local["updated_at"], remote["updated_at"]) < 0 {
		winner = remote
	}

	tags := normalizeTags(winner["tags"])

	return Link{
		"short_alias":  local["short_alias"],
		"original_url": winner["original_url"],
		"tags":         tags,
		"visit_count":  visits,
		"inserted_at":  insertedAt,
		"updated_at":   winner["updated_at"],
		"deleted_at":   winner["deleted_at"],
	}, nil
}

func normalizeTags(value any) any {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return model.Normalize(text)
	}
	return value
}

func normalizeLinkTags(link Link) Link {
	if link == nil {
		return nil
	}
	link["tags"] = normalizeTags(link["tags"])
	return link
}

func differs(row, merged Link) (bool, error) {
	if row == nil {
		return true, nil
	}

	rowVisits, err := toInt(row["visit_count"])
	if err != nil {
		return false, err
	}
	mergedVisits, err := toInt(merged["visit_count"])
	if err != nil {
		return false, err
	}
	if rowVisits != mergedVisits {
		return true, nil
	}
	if !reflect.DeepEqual(orEmpty(row["original_url"]), orEmpty(merged["original_url"])) {
		return true, nil
	}
	if !reflect.DeepEqual(orEmpty(row["tags"]), orEmpty(merged["tags"])) {
		return true, nil
	}
	if !reflect.DeepEqual(blank(row["deleted_at"]), blank(merged["deleted_at"])) {
		return true, nil
	}
	return compareUpdatedAt(row["updated_at"], merged["updated_at"]) != 0, nil
}

func toInt(value any) (int64, error) {
	switch v := value.(type) {
	case nil:
		return 0, nil
	case int:
		return int64(v), nil
	case int8:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case int64:
		return v, nil
	case uint:
		if uint64(v) > 1<<63-1 {
			return 0, fmt.Errorf("visit_count overflows int64: %d", v)
		}
		return int64(v), nil
	case uint8:
		return int64(v), nil
	case uint16:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case uint64:
		if v > 1<<63-1 {
			return 0, fmt.Errorf("visit_count overflows int64: %d", v)
		}
		return int64(v), nil
	case string:
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid visit_count %q", v)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("invalid visit_count type %T", value)
	}
}

func orEmpty(value any) any {
	if value == nil {
		return ""
	}
	if b, ok := value.(bool); ok && !b {
		return ""
	}
	return value
}

func blank(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok && text == "" {
		return nil
	}
	return value
}

// compareUpdatedAt returns -1, 0, or 1 for lt/eq/gt. Missing timestamps sort
// oldest. Both parseable timestamps compare chronologically; otherwise equal
// values are eq and unequal values are gt, reproducing Elixir's asymmetric
// fallback exactly.
func compareUpdatedAt(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}

	ta, okA := parseTimestamp(a)
	tb, okB := parseTimestamp(b)
	if okA && okB {
		return ta.Compare(tb)
	}
	if reflect.DeepEqual(a, b) {
		return 0
	}
	return 1
}

func parseTimestamp(value any) (time.Time, bool) {
	switch v := value.(type) {
	case time.Time:
		return v.UTC(), true
	case string:
		parsed, err := store.ParseTime(v)
		if err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func needsEncryption(merged Link) bool {
	for _, field := range []string{"original_url", "tags"} {
		value, ok := merged[field]
		if !ok || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok || text == "" {
			continue
		}
		if !turso.IsEncrypted(text) {
			return true
		}
	}
	return false
}

func cloneLink(link Link) Link {
	out := make(Link, len(link))
	for k, v := range link {
		out[k] = v
	}
	return out
}
