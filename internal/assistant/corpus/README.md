# Numscript assistant corpus

The fixed context sent to the model on every request of the Numscript assistant, plus the test cases used to measure it.

| Path | Sent to the model | Content |
|---|---|---|
| `instructions.md` | yes (first) | Role, how to work, answer format |
| `language.md` | yes | Stable language reference |
| `experimental.md` | yes | Features behind feature flags |
| `mistakes.md` | yes | Wrong → right table |
| `examples/` | yes | Worked examples |
| `evals/` | **no** | Test cases for the assistant |

## Examples

Each example is three files with the same name:

- `<name>.md`: the request as a user would type it, then a short explanation.
- `<name>.num`: the script.
- `<name>.num.specs.json`: balances, variables and expected postings (`numscript test` format).

```
go run ./cmd/numscript test internal/assistant/corpus/examples
```

`numscript test` takes a directory or a `.num.specs.json` path, not a `.num` path.

## Evals

Each eval is a request plus the expected outcome, with no script:

- `<name>.md`: the request.
- `<name>.num.specs.json`: variables, balances and expected postings. The variable names in the specs are part of the request: the request says which inputs the script receives.

An eval passes when the assistant's script, saved as `<name>.num`, passes the specs. The current set is a draft: it should be extended with requests written by people who didn't write the corpus, ideally real customer cases.

## Adding an example

Add an example when an eval or a real conversation shows the assistant getting something wrong. Prefer one new example over a new paragraph of rules. Run the test command above before committing.
