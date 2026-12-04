# WebAssembly binding

The WebAssembly binding runs Numscript static analysis and execution in a browser, without a server. `cmd/wasm` is the `syscall/js` entry point, and `internal/wasmbinding` holds the logic and its tests.

Execution uses the interpreter against balances and metadata that the caller supplies. No ledger or network is involved.

## Build

```sh
just wasm
```

The recipe writes three files to `dist/`:

| File | Content |
| --- | --- |
| `numscript.wasm` | The binding, built with `GOOS=js GOARCH=wasm`. |
| `wasm_exec.js` | The Go runtime glue, copied from the toolchain that built `numscript.wasm`. |
| `numscript.wasm.sha256` | SHA-256 checksum of `numscript.wasm`. |

`wasm_exec.js` must come from the same Go version as `numscript.wasm`. Always load the pair from the same build or release, never a copy from another Go version.

## Releases

Pushing a tag `wasm-vX.Y.Z` runs `.github/workflows/wasm-release.yml`. The workflow runs `just wasm` in the Nix dev shell and attaches the three files to a GitHub prerelease for that tag. The tags are separate from the CLI `vX.Y.Z` tags.

A release is never overwritten. If a release already exists for the tag, the workflow fails. To publish different files, push a new tag.

## Loading

```html
<script src="wasm_exec.js"></script>
<script>
  const go = new Go();
  WebAssembly.instantiateStreaming(fetch("numscript.wasm"), go.importObject)
    .then(({ instance }) => {
      go.run(instance);
      // globalThis.__numscript is now available.
    });
</script>
```

`go.run` registers the functions on `globalThis.__numscript` and keeps the Go runtime alive for the lifetime of the page. Every function takes a string and returns a JSON string, except `version`, which returns a plain string. No function throws: a Go panic comes back as an error response that starts with `internal error:`.

## Functions

| Function | Argument | Returns |
| --- | --- | --- |
| `check(source)` | Script source | Diagnostics from parsing and type checking. |
| `getNeededVariables(source)` | Script source | Variables the script declares, with their types. |
| `run(input)` | JSON-encoded run input | Postings and metadata, or an error. |
| `version()` | None | The binding ABI version, currently `"1"`. |

`version()` changes when the function signatures or response shapes change. It is independent of the Numscript library version.

### check

```json
{
  "diagnostics": [
    {
      "range": {
        "start": { "line": 0, "character": 16 },
        "end": { "line": 0, "character": 20 }
      },
      "severity": 2,
      "message": "The variable '$amt' is never used",
      "id": 0
    }
  ]
}
```

- `line` and `character` are 0-based.
- `severity` uses the LSP values: 1 error, 2 warning, 3 information, 4 hint.
- `diagnostics` is an empty array when the script has no issues, or when the argument is not a string.

### getNeededVariables

```json
{ "ok": true, "variables": { "amt": "monetary", "dest": "account" } }
```

`variables` is always present on success, and is `{}` when the script declares no variables. On failure the response is `{ "ok": false, "error": "..." }`.

### run

Input:

```json
{
  "script": "vars { monetary $amt }\nsend $amt (\n source = @alice\n destination = @bob\n)\nset_tx_meta(\"k\", \"v\")\nset_account_meta(@bob, \"tier\", \"gold\")",
  "variables": { "amt": "USD/2 100" },
  "balances": { "alice": { "USD/2": 250 } },
  "metadata": { "alice": { "region": "eu" } },
  "featureFlags": []
}
```

| Field | Type | Content |
| --- | --- | --- |
| `script` | string | Script source. |
| `variables` | object | Variable name (without `$`) to value, in the same string format as the CLI inputs file. Optional. |
| `balances` | object | Account to asset to amount. Optional. |
| `metadata` | object | Account to key to value, all strings. Optional. |
| `featureFlags` | array of strings | Flags to enable, for example `experimental-oneof`. The full list is in `internal/flags/flags.go`. Optional. |

Balance amounts must be integers. Decimal and scientific notation are accepted only when the value is exactly an integer, so `1e21` is accepted and `10.5` is rejected.

Success:

```json
{
  "ok": true,
  "value": {
    "postings": [
      { "source": "alice", "destination": "bob", "amount": 100, "asset": "USD/2" }
    ],
    "txMeta": { "k": "v" },
    "accountsMeta": [{ "account": "bob", "key": "tier", "value": "gold" }],
    "deletedAccountsMeta": [{ "account": "bob", "key": "trial" }]
  }
}
```

`postings`, `txMeta`, `accountsMeta`, and `deletedAccountsMeta` are always present, and empty when the script produces nothing. `deletedAccountsMeta` lists the keys removed by `delete_account_metadata` (feature flag `experimental-delete-account-metadata`) and not set again later in the script. A posting can also carry `sourceScope`, `destinationScope`, and `color`, and an `accountsMeta` or `deletedAccountsMeta` row can carry `scope`.

Failure, when `alice` holds only 50 `USD/2`:

```json
{
  "ok": false,
  "error": "Not enough funds. Needed [USD/2 100] (only [USD/2 50] available)\n  0 | send [USD/2 100] (\n  1 |  source = @alice\n    |           ~~~~~~\n  2 |  destination = @bob\n"
}
```

For parse and runtime errors, `error` is the message followed by the source lines around the failing span. Invalid input JSON returns an `error` that starts with `invalid input:`.

### Amount precision

`amount` and balance amounts are JSON numbers with arbitrary precision. `JSON.parse` converts them to JavaScript numbers, which lose precision above 2^53 − 1. A host that handles larger amounts must build the input JSON text itself, and parse responses with a reviver that reads the source text, such as `JSON.parse` with the `context.source` argument, or a big-number JSON library.
