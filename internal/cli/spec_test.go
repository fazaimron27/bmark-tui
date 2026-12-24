package cli

import (
	"reflect"
	"strings"
	"testing"
)

func TestSpecAliasMap(t *testing.T) {
	want := map[string]string{
		"a":      "add",
		"e":      "edit",
		"g":      "get",
		"o":      "open",
		"r":      "rm",
		"del":    "rm",
		"delete": "rm",
		"ls":     "list",
		"tg":     "tags",
		"ex":     "export",
		"im":     "import",
		"bk":     "backup",
		"sy":     "sync",
		"pu":     "purge",
		"c":      "completion",
	}
	if got := AliasMap(); !reflect.DeepEqual(got, want) {
		t.Fatalf("AliasMap() = %#v, want %#v", got, want)
	}
}

func TestSpecAliasesResolveToCommands(t *testing.T) {
	names := make(map[string]bool)
	for _, name := range CommandNames() {
		names[name] = true
	}
	for alias, canonical := range AliasMap() {
		if !names[canonical] {
			t.Errorf("alias %q maps to unknown command %q", alias, canonical)
		}
		if names[alias] {
			t.Errorf("alias %q collides with canonical command name", alias)
		}
	}
}

func TestSpecCommandWordsUnique(t *testing.T) {
	seen := make(map[string]bool)
	for _, word := range AllCommandWords() {
		if seen[word] {
			t.Errorf("duplicate command word %q", word)
		}
		seen[word] = true
	}
}

func TestSpecCommandsAndFlagsWellFormed(t *testing.T) {
	validType := map[FlagType]bool{
		FlagString:  true,
		FlagBoolean: true,
		FlagInteger: true,
	}

	for _, command := range Commands {
		if command.Name == "" || command.Desc == "" || len(command.Usage) == 0 {
			t.Errorf("command %#v is missing required metadata", command)
		}
		shorts := make(map[string]bool)
		longs := make(map[string]bool)
		for _, flag := range command.Flags {
			if !validType[flag.Type] {
				t.Errorf("%s flag %s has invalid type %q", command.Name, flag.Key, flag.Type)
			}
			if flag.Key == "" || flag.Long == "" || flag.Desc == "" {
				t.Errorf("%s flag %#v is missing required metadata", command.Name, flag)
			}
			if longs[flag.Long] {
				t.Errorf("%s has duplicate long flag %q", command.Name, flag.Long)
			}
			longs[flag.Long] = true
			if flag.Short != "" {
				if len(flag.Short) != 1 {
					t.Errorf("%s flag %s short %q must be one char", command.Name, flag.Key, flag.Short)
				}
				if shorts[flag.Short] {
					t.Errorf("%s has duplicate short flag %q", command.Name, flag.Short)
				}
				shorts[flag.Short] = true
			}
		}
	}
}

func TestSpecDerivedFlagMetadata(t *testing.T) {
	var listFlags []string
	for _, flag := range FlagsFor("list") {
		listFlags = append(listFlags, flag.Long+"/"+flag.Short+"/"+string(flag.Type))
	}
	want := []string{
		"prefix/p/string",
		"top/t/integer",
		"tag/T/string",
		"search/s/string",
		"sort/S/string",
		"json/j/boolean",
	}
	if !reflect.DeepEqual(listFlags, want) {
		t.Fatalf("list flags = %#v, want %#v", listFlags, want)
	}
	if got := SortValues(); !reflect.DeepEqual(got, []string{"alias", "visits", "recent", "created"}) {
		t.Fatalf("SortValues() = %#v", got)
	}
	if got := ModeValues(); !reflect.DeepEqual(got, []string{"skip", "upsert"}) {
		t.Fatalf("ModeValues() = %#v", got)
	}
	if FlagsFor("unknown") != nil {
		t.Fatal("FlagsFor(unknown) != nil")
	}
	if FlagValues("list", "unknown") != nil {
		t.Fatal("FlagValues unknown != nil")
	}
	if CommandByName("unknown") != nil {
		t.Fatal("CommandByName(unknown) != nil")
	}
}

func TestSpecUsageAndHelpCoverEveryCommand(t *testing.T) {
	usage := strings.Join(UsageLines(), "\n")
	help := HelpText()
	for _, name := range CommandNames() {
		if !strings.Contains(usage, name) {
			t.Errorf("usage lines missing command %q", name)
		}
		if !strings.Contains(help, "  bmark-tui ") {
			t.Fatal("help missing bmark-tui usage prefix")
		}
	}
	if !strings.Contains(usage, "tui") {
		t.Fatal("usage lines missing tui")
	}
	wantAliases := "a => add, e => edit, g => get, o => open, r|del|delete => rm, ls => list, tg => tags, ex => export, im => import, bk => backup, sy => sync, pu => purge, c => completion"
	if got := AliasesLine(); got != wantAliases {
		t.Fatalf("AliasesLine() = %q, want %q", got, wantAliases)
	}
	if !strings.Contains(help, "  "+wantAliases+"\n") {
		t.Fatalf("help missing aliases line: %q", help)
	}
}

func TestSpecIncludesTUIAndCompletionSubvalue(t *testing.T) {
	if CommandByName("tui") == nil {
		t.Fatal("tui command missing from spec")
	}
	completion := CommandByName("completion")
	if completion == nil || len(completion.Subvalues) != 1 || completion.Subvalues[0].Value != "fish" {
		t.Fatalf("completion spec = %#v", completion)
	}
}
