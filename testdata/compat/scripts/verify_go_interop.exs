# Verifies reverse-interop fixtures produced by the Go helper
# (internal/compat/cmd/compatgen in the bmark-tui repo).
#
# Run from the Elixir reference repo root (the script lives in the Go repo):
#   MIX_ENV=test mix run --no-start ../bmark-tui/testdata/compat/scripts/verify_go_interop.exs <dir>
# or with GO_INTEROP_DIR set:
#   GO_INTEROP_DIR=../bmark-tui/tmp/interop MIX_ENV=test \
#     mix run --no-start ../bmark-tui/testdata/compat/scripts/verify_go_interop.exs
# Or from the Go repo root: make compat-verify
#
# The directory must contain go_db.sqlite3, go_crypto.json, and go_hrana.json.

defmodule GoInteropVerifier do
  alias Bmark.Turso.Client
  alias Bmark.Turso.Crypto
  alias Exqlite.Sqlite3

  @expected_columns ~w(id short_alias original_url tags visit_count inserted_at updated_at deleted_at)
  @expected_migrations [20260423000000, 20260710000000]

  @expected_rows [
    [
      "gh",
      "https://github.com",
      "dev,git",
      3,
      "2026-01-01T00:00:00",
      "2026-01-01T00:00:00",
      nil
    ],
    [
      "hex",
      "https://hex.pm",
      "elixir,package",
      1,
      "2026-01-02T03:04:05",
      "2026-01-02T03:04:05",
      nil
    ],
    [
      "old",
      "https://old.example",
      "gone",
      0,
      "2026-01-01T00:00:00",
      "2026-03-01T12:00:00",
      "2026-03-01T12:00:00"
    ],
    [
      "uni",
      "https://example.com/日本語?q=✓",
      "unicode",
      7,
      "2026-02-01T00:00:00",
      "2026-02-02T03:04:05",
      nil
    ]
  ]

  def run(out_dir) do
    verify_db(Path.join(out_dir, "go_db.sqlite3"))
    verify_crypto(read_json(out_dir, "go_crypto.json"))
    verify_hrana(read_json(out_dir, "go_hrana.json"))
  end

  defp verify_db(path) do
    check(File.exists?(path), "missing #{path}")
    {:ok, conn} = Sqlite3.open(path, [:readonly])

    try do
      columns =
        conn
        |> query("PRAGMA table_info(links)")
        |> Enum.map(fn [_cid, name, _type, _notnull, _default, _pk] -> name end)

      check(
        columns == @expected_columns,
        "go_db.sqlite3 links columns = #{inspect(columns)}, want #{inspect(@expected_columns)}"
      )

      # The local schema keeps an integer primary key id and a partial unique
      # alias index; make sure Go created the Ecto-compatible schema.
      indexes =
        conn
        |> query("PRAGMA index_list(links)")
        |> Enum.map(fn [_seq, name | _rest] -> name end)

      check(
        "links_short_alias_index" in indexes,
        "go_db.sqlite3 missing links_short_alias_index; indexes=#{inspect(indexes)}"
      )

      migrations =
        conn
        |> query("SELECT version FROM schema_migrations ORDER BY version")
        |> Enum.map(fn [version] -> version end)

      check(
        migrations == @expected_migrations,
        "go_db.sqlite3 migrations = #{inspect(migrations)}, want #{inspect(@expected_migrations)}"
      )

      rows =
        query(
          conn,
          "SELECT short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at " <>
            "FROM links ORDER BY short_alias ASC"
        )

      check(
        rows == @expected_rows,
        "go_db.sqlite3 rows mismatch\n got: #{inspect(rows)}\nwant: #{inspect(@expected_rows)}"
      )

      IO.puts("OK go_db.sqlite3: schema, migrations, and #{length(rows)} rows verified")
    after
      _ = Sqlite3.close(conn)
    end
  end

  defp verify_crypto(crypto) do
    passphrase = crypto["passphrase"]
    key = Crypto.derive_key(passphrase)
    key_hex = Base.encode16(key, case: :lower)

    check(
      key_hex == crypto["derived_key_hex"],
      "derived key mismatch: Elixir=#{key_hex} Go=#{inspect(crypto["derived_key_hex"])}"
    )

    wrong_key = Crypto.derive_key("wrong passphrase")
    fields = crypto["fields"]
    check(is_list(fields) and fields != [], "go_crypto.json has no fields")

    Enum.each(fields, fn field ->
      name = field["name"]
      aad = field["aad"]

      check(
        aad == "#{field["alias"]}:#{field["field"]}",
        "#{name}: AAD #{inspect(aad)} does not match alias/field"
      )

      if field["plaintext"] == "" do
        check(field["envelope"] == "", "#{name}: empty plaintext must pass through unchanged")
      else
        check(
          String.starts_with?(field["envelope"], "bm1:"),
          "#{name}: envelope missing bm1: prefix: #{inspect(field["envelope"])}"
        )

        check(
          Crypto.decrypt_field(field["envelope"], key, aad) == {:ok, field["plaintext"]},
          "#{name}: Elixir could not decrypt Go envelope with correct key/AAD"
        )

        check(
          Crypto.decrypt_field(field["envelope"], wrong_key, aad) == {:error, :decryption_failed},
          "#{name}: wrong key was not rejected"
        )

        wrong_alias_aad = "other:" <> field["field"]

        check(
          Crypto.decrypt_field(field["envelope"], key, wrong_alias_aad) ==
            {:error, :decryption_failed},
          "#{name}: wrong alias AAD was not rejected"
        )

        wrong_field = if field["field"] == "tags", do: "original_url", else: "tags"

        check(
          Crypto.decrypt_field(field["envelope"], key, "#{field["alias"]}:#{wrong_field}") ==
            {:error, :decryption_failed},
          "#{name}: wrong field AAD was not rejected"
        )
      end
    end)

    IO.puts(
      "OK go_crypto.json: derived key matches; #{length(fields)} fields decrypted; wrong key/AAD rejected"
    )
  end

  defp verify_hrana(hrana) do
    statements =
      Enum.map(hrana["statements"], fn %{"sql" => sql, "args" => args} -> {sql, args} end)

    check(statements != [], "go_hrana.json has no statements")
    expected = Client.build_requests(statements)
    actual = hrana["request"]

    check(
      actual == expected,
      "go_hrana.json request mismatch\n got: #{inspect(actual)}\nwant: #{inspect(expected)}"
    )

    check(
      List.last(actual["requests"]) == %{"type" => "close"},
      "go_hrana.json request is missing the trailing close op"
    )

    IO.puts(
      "OK go_hrana.json: #{length(statements)} statements match Client.build_requests/1"
    )
  end

  defp read_json(out_dir, name) do
    path = Path.join(out_dir, name)
    check(File.exists?(path), "missing #{path}")
    path |> File.read!() |> Jason.decode!()
  end

  defp query(conn, sql, params \\ []) do
    {:ok, stmt} = Sqlite3.prepare(conn, sql)
    :ok = Sqlite3.bind(stmt, params)
    rows = collect_rows(conn, stmt, [])
    :ok = Sqlite3.release(conn, stmt)
    rows
  end

  defp collect_rows(conn, stmt, acc) do
    case Sqlite3.step(conn, stmt) do
      {:row, row} -> collect_rows(conn, stmt, [row | acc])
      :done -> Enum.reverse(acc)
      {:error, reason} -> raise("sqlite step failed: #{inspect(reason)}")
    end
  end

  defp check(true, _message), do: :ok
  defp check(false, message), do: raise("VERIFY FAILED: #{message}")
end

out_dir =
  System.argv()
  |> List.first()
  |> Kernel.||(System.get_env("GO_INTEROP_DIR"))
  |> Kernel.||(Path.expand("../bmark-tui/tmp/interop", File.cwd!()))

GoInteropVerifier.run(out_dir)
IO.puts("Go → Elixir interop verification passed (#{out_dir})")
