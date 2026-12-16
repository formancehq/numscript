# Compiler feature policy

Use `numscript.CompileWithOptions` to set feature flags for compilation. If you have a `ParseResult`, call its `CompileWithOptions` method.

| Option | Effect |
| --- | --- |
| `FeatureFlags` | Enables features alongside the script's `#![feature(...)]` declarations. |
| `DeniedFeatureFlags` | Forbids use of compiler-gated features. A denial takes precedence over both sources of enablement and applies to all branches, including branches the VM never runs. |

Both sets use flag names as map keys. The zero value of `CompileOptions` gives the same behavior as `Compile`. A declaration of a denied flag can appear in the script as long as the script does not use the feature.

The compiler accepts `experimental-scoped-function`, `experimental-overdraft-function`, `experimental-oneof`, and `experimental-asset-scaling` in `DeniedFeatureFlags`. Any other key returns `numscript.CompilerInvalidDeniedFeature` with the rejected `FlagName`.

To forbid `scoped()` in Ledger, compile the script at admission with this option.

```go
encoder, program, err := numscript.CompileWithOptions(source, numscript.CompileOptions{
    DeniedFeatureFlags: map[string]struct{}{"experimental-scoped-function": {}},
})
```

The compiler returns `numscript.CompilerDeniedFeature` by value. Use `errors.AsType[numscript.CompilerDeniedFeature](err)` to read the `FlagName` field and the source range from `GetRange()`.
