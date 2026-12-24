# Generates cross-language compatibility fixtures consumed by the Go port.
# Run from the Elixir reference repo root (the script lives in the Go repo):
#   cd ../bmark
#   GO_COMPAT_DIR=../bmark-tui/testdata/compat \
#     MIX_ENV=test mix run --no-start ../bmark-tui/testdata/compat/scripts/gen_go_compat_vectors.exs
# Or from the Go repo root: make compat-vectors
alias Bmark.Sync
alias Bmark.Turso.Client
alias Bmark.Turso.Crypto

out_dir =
  System.get_env("GO_COMPAT_DIR") ||
    Path.expand("../bmark-tui/testdata/compat", File.cwd!())

File.mkdir_p!(out_dir)

write_json = fn name, data ->
  path = Path.join(out_dir, name)
  File.write!(path, Jason.encode!(data, pretty: true) <> "\n")
  IO.puts("wrote #{path}")
end

# ── Crypto vectors ───────────────────────────────────────────────────────────
passphrase = "correct horse battery staple"
salt = "bmark.turso.sync/v1"
key = Crypto.derive_key(passphrase)
key_hex = Base.encode16(key, case: :lower)

pinned_alias = "gh"
pinned_field = "original_url"
pinned_plaintext = "https://example.com/a?b=1"
pinned_envelope = "bm1:sciHB+DcPzpf4t6dgGDDfFdza320R/249m3xCIqbrHxG4FTSvLiMVuW9qIuxv7NwJlbUEJU="

encrypt_field = fn alias_name, field, plaintext ->
  aad = "#{alias_name}:#{field}"
  %{
    "alias" => alias_name,
    "field" => field,
    "aad" => aad,
    "plaintext" => plaintext,
    "envelope" => Crypto.encrypt_field(plaintext, key, aad)
  }
end

fields = [
  %{
    "name" => "url",
    "alias" => pinned_alias,
    "field" => pinned_field,
    "aad" => "#{pinned_alias}:#{pinned_field}",
    "plaintext" => pinned_plaintext,
    "envelope" => pinned_envelope
  },
  Map.put(encrypt_field.("gh", "tags", "dev,go"), "name", "tags"),
  Map.put(
    encrypt_field.("uni", "original_url", "https://example.com/日本語?q=✓"),
    "name",
    "unicode_url"
  ),
  Map.put(
    encrypt_field.("uni", "tags", "café,東京"),
    "name",
    "unicode_tags"
  ),
  %{
    "name" => "empty",
    "alias" => "gh",
    "field" => "original_url",
    "aad" => "gh:original_url",
    "plaintext" => "",
    "envelope" => ""
  }
]

tamper = fn envelope ->
  "bm1:" <> encoded = envelope
  raw = Base.decode64!(encoded)
  size = byte_size(raw)
  <<prefix::binary-size(size - 1), last>> = raw
  "bm1:" <> Base.encode64(prefix <> <<Bitwise.bxor(last, 0xFF)>>)
end

wrong_key = Crypto.derive_key("wrong passphrase")

failure_cases = [
  %{
    "name" => "wrong_key",
    "envelope" => pinned_envelope,
    "aad" => "gh:original_url",
    "passphrase" => "wrong passphrase",
    "key_hex" => Base.encode16(wrong_key, case: :lower),
    "expected" => "decryption_failed"
  },
  %{
    "name" => "wrong_alias",
    "envelope" => pinned_envelope,
    "aad" => "other:original_url",
    "passphrase" => passphrase,
    "key_hex" => key_hex,
    "expected" => "decryption_failed"
  },
  %{
    "name" => "wrong_field",
    "envelope" => pinned_envelope,
    "aad" => "gh:tags",
    "passphrase" => passphrase,
    "key_hex" => key_hex,
    "expected" => "decryption_failed"
  },
  %{
    "name" => "tampered_ciphertext",
    "envelope" => tamper.(pinned_envelope),
    "aad" => "gh:original_url",
    "passphrase" => passphrase,
    "key_hex" => key_hex,
    "expected" => "decryption_failed"
  },
  %{
    "name" => "truncated_payload",
    "envelope" => "bm1:" <> Base.encode64(binary_part(Base.decode64!(String.replace_prefix(pinned_envelope, "bm1:", "")), 0, 27)),
    "aad" => "gh:original_url",
    "passphrase" => passphrase,
    "key_hex" => key_hex,
    "expected" => "decryption_failed"
  },
  %{
    "name" => "malformed_base64",
    "envelope" => "bm1:not-valid-base64!!!",
    "aad" => "gh:original_url",
    "passphrase" => passphrase,
    "key_hex" => key_hex,
    "expected" => "decryption_failed"
  }
]

crypto_vectors = %{
  "passphrase" => passphrase,
  "salt" => salt,
  "derived_key_hex" => key_hex,
  "fields" => fields,
  "failure_cases" => failure_cases,
  "mixed_state_expectations" => %{
    "key_present_ciphertext" => "decrypt",
    "key_present_cleartext" => "passthrough",
    "key_absent_ciphertext" => "remote_encrypted",
    "key_absent_cleartext" => "passthrough"
  }
}
write_json.("crypto_vectors.json", crypto_vectors)

# ── Hrana request/response fixtures ─────────────────────────────────────────
statements = [
  {"SELECT 1", []},
  {"INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
   ["gh", "https://example.com/a?b=1&c=2", "", 5, "2026-01-01T00:00:00", "2026-01-02T00:00:00", nil]},
  {"UPDATE links SET visit_count = ? WHERE short_alias = ?", [-7, "gh"]},
  {"SELECT ?", [1.5]}
]
write_json.("hrana_request.json", Client.build_requests(statements))

write_json.("hrana_response_success.json", %{
  "results" => [
    %{
      "type" => "ok",
      "response" => %{
        "type" => "execute",
        "result" => %{
          "cols" => [%{"name" => "short_alias"}, %{"name" => "visit_count"}],
          "rows" => [
            [
              %{"type" => "text", "value" => "gh"},
              %{"type" => "integer", "value" => "7"}
            ]
          ]
        }
      }
    },
    %{
      "type" => "ok",
      "response" => %{
        "type" => "execute",
        "result" => %{"affected_row_count" => 3}
      }
    },
    %{"type" => "ok", "response" => %{"type" => "close"}}
  ]
})

write_json.("hrana_response_error.json", %{
  "results" => [
    %{"type" => "error", "error" => %{"message" => "no such table: links"}}
  ]
})

write_json.("hrana_response_close.json", %{
  "results" => [%{"type" => "ok", "response" => %{"type" => "close"}}]
})

write_json.("hrana_response_malformed.json", %{"unexpected" => true})

write_json.("hrana_response_unknown.json", %{
  "results" => [
    %{
      "type" => "ok",
      "response" => %{
        "type" => "execute",
        "result" => %{
          "cols" => [
            %{"name" => "a"},
            %{"name" => "b"},
            %{"name" => "c"},
            %{"name" => "d"}
          ],
          "rows" => [
            [
              %{"type" => "null"},
              %{"type" => "float", "value" => 1.25},
              %{"type" => "blob", "value" => "aGk="},
              %{"type" => "text", "value" => "ok"}
            ]
          ]
        }
      }
    },
    %{"type" => "ok", "response" => %{"type" => "close"}}
  ]
})

# ── Sync plan vectors ────────────────────────────────────────────────────────
row = fn alias_name, url, updated_at, opts ->
  %{
    "short_alias" => alias_name,
    "original_url" => url,
    "tags" => Keyword.get(opts, :tags, ""),
    "visit_count" => Keyword.get(opts, :visit_count, 0),
    "inserted_at" => Keyword.get(opts, :inserted_at, updated_at),
    "updated_at" => updated_at,
    "deleted_at" => Keyword.get(opts, :deleted_at)
  }
end

cases = [
  {"local_only", [row.("gh", "https://github.com", "2026-01-01T00:00:00", [])], []},
  {"remote_only", [], [row.("hex", "https://hex.pm", "2026-02-01T00:00:00", [visit_count: 4])]},
  {"identical", [row.("gh", "https://github.com", "2026-01-01T00:00:00", [visit_count: 3])],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [visit_count: 3])]},
  {"local_newer",
   [row.("gh", "https://new.example", "2026-06-01T00:00:00", [visit_count: 2])],
   [row.("gh", "https://old.example", "2026-01-01T00:00:00", [visit_count: 5])]},
  {"remote_newer",
   [row.("gh", "https://old.example", "2026-01-01T00:00:00", [visit_count: 2])],
   [row.("gh", "https://new.example", "2026-06-01T00:00:00", [visit_count: 5])]},
  {"ties_keep_local",
   [row.("gh", "https://local.example", "2026-01-01T00:00:00", [tags: "local"])],
   [row.("gh", "https://remote.example", "2026-01-01T00:00:00", [tags: "remote"])]},
  {"max_visits_both_differ",
   [row.("gh", "https://new.example", "2026-06-01T00:00:00", [visit_count: 2])],
   [row.("gh", "https://old.example", "2026-01-01T00:00:00", [visit_count: 9])]},
  {"inserted_at_anchor_local",
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [inserted_at: "2025-01-01T00:00:00"])],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [inserted_at: "2024-01-01T00:00:00"])]},
  {"tombstone_newer_wins",
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [])],
   [row.("gh", "https://github.com", "2026-06-01T00:00:00", [deleted_at: "2026-06-01T00:00:00"])]},
  {"live_newer_resurrects",
   [row.("gh", "https://new.example", "2026-06-01T00:00:00", [])],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [deleted_at: "2026-01-01T00:00:00"])]},
  {"blank_deleted_at_equivalence",
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [deleted_at: ""])],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [deleted_at: nil])]},
  {"nil_timestamps",
   [Map.put(row.("gh", "https://github.com", nil, []), "inserted_at", nil)],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [])]},
  {"malformed_timestamp_fallback",
   [row.("gh", "https://local.example", "not-a-date", [])],
   [row.("gh", "https://remote.example", "also-bad", [])]},
  {"malformed_timestamp_equal_fallback",
   [row.("gh", "https://local.example", "same-bad", [])],
   [row.("gh", "https://remote.example", "same-bad", [])]},
  {"duplicate_alias_last_wins",
   [row.("gh", "https://first.example", "2026-01-01T00:00:00", []),
    row.("gh", "https://second.example", "2026-02-01T00:00:00", [])],
   [row.("gh", "https://second.example", "2026-02-01T00:00:00", [])]},
  {"nil_tags_normalized",
   [Map.put(row.("gh", "https://github.com", "2026-01-01T00:00:00", []), "tags", nil)],
   [row.("gh", "https://github.com", "2026-01-01T00:00:00", [])]},
  {"both_sides_differ",
   [row.("gh", "https://new.example", "2026-06-01T00:00:00", [visit_count: 2])],
   [row.("gh", "https://old.example", "2026-01-01T00:00:00", [visit_count: 9])]}
]

sort_rows = fn rows -> Enum.sort_by(rows, & &1["short_alias"]) end

plan_vectors =
  Enum.map(cases, fn {name, local, remote} ->
    {to_pull, to_push, unchanged} = Sync.plan(local, remote)

    %{
      "name" => name,
      "local" => local,
      "remote" => remote,
      "expected" => %{
        "pull" => sort_rows.(to_pull),
        "push" => sort_rows.(to_push),
        "unchanged" => unchanged
      }
    }
  end)

write_json.("sync_plan_vectors.json", %{"cases" => plan_vectors})
