set dotenv-load

default:
    @just --list

pre-commit: generate tidy lint
pc: pre-commit

lint:
    @golangci-lint run --fix --build-tags it --timeout 5m

tidy:
    @go mod tidy

generate:
    @antlr4 -Dlanguage=Go Lexer.g4 Numscript.g4 -o internal/parser/antlrParser -package antlrParser
    @mv internal/parser/antlrParser/_lexer.go internal/parser/antlrParser/lexer.go
    @antlr4 -Dlanguage=Go IR.g4 -o internal/ir/internal/syntax/antlrParser -package antlrParser

tests:
    @go test -race -covermode=atomic \
        -coverprofile coverage.txt \
        ./...
test:
    @go test -race -covermode=atomic -coverprofile coverage.txt ./...

# The solver-backed tests skip without z3: this target fails instead.
prove-tests:
    @NUMSCRIPT_REQUIRE_Z3=1 go test -race ./internal/prove/... ./internal/cmd/...

# Build the browser WebAssembly binding (dist/numscript.wasm + wasm_exec.js +
# numscript.wasm.sha256). The wasm-v* release workflow publishes exactly this.
# wasm_exec.js is version-locked to the building toolchain, so always copy it
# from GOROOT rather than pinning a checked-in copy.
wasm:
    @mkdir -p dist
    @GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o dist/numscript.wasm ./cmd/wasm
    @cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" dist/wasm_exec.js
    @cd dist && (shasum -a 256 numscript.wasm 2>/dev/null || sha256sum numscript.wasm) > numscript.wasm.sha256
    @ls -lh dist

release-local:
    @goreleaser release --nightly --skip=publish --clean

release-ci:
    @goreleaser release --nightly --clean

release:
    @goreleaser release --clean

freeze-bytecode suffix="":
    @go test ./internal/compiler -run 'TestCompilerScripts|TestCompiledCorpusPassesVerify' -count=1
    @NUMSCRIPT_FREEZE_BYTECODE=1 NUMSCRIPT_FREEZE_SUFFIX={{suffix}} go test . -run TestFreezeBytecodeCorpus -count=1 -v
