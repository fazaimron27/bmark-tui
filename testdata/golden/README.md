# Golden fixtures

`help.golden` and `completion_fish.golden` pin the Go binary's help text
(`bmark` prefix plus the added `tui` command) and fish completion script
(legacy `mix bmark` plus direct `bmark` blocks). `link.json.golden`,
`links.json.golden`, `tags.json.golden`, `list_table.golden`, and
`tags_table.golden` pin the JSON/table output shapes.

Update intentionally with:

```sh
UPDATE_GOLDEN=1 go test ./internal/cli
```

and review the diff. TUI view goldens live separately in
`internal/tui/testdata/golden/` and use `go test ./internal/tui -run
TestViewGoldens -update`.
