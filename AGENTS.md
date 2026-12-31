# Numscript

## Versioning

Semantic versioning covers the Numscript language only: the syntax and semantics of features that are not behind a feature flag.

The Go module (`github.com/formancehq/numscript`) has no compatibility guarantee. Its exported API can change in any release, including a minor or patch release.

When deciding whether a change is breaking, judge only its effect on Numscript scripts. A change to the Go API alone is not breaking. A change to a feature behind a feature flag is not breaking.

The bytecode format is not covered either. It can change in a breaking way in any release; a breaking change is marked by its own version, `CurrentBytecodeVersion` in `internal/vm`.

## Writing Numscript

Always indent Numscript correctly, everywhere it appears: test suites, `.num` files, docs, code comments and PR descriptions. Put each variable, `source`, `destination` and clause on its own line, even in a short test script:

```numscript
vars {
  account $dest
}

send [USD/2 100] (
  source = @world
  destination = {
    max [USD/2 10] to @fees
    remaining to $dest
  }
)
```

Use two spaces per level. In a Go raw string, use tabs and indent the script with the surrounding code.
