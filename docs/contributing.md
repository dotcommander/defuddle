# Contributing to Defuddle

Use this guide when changing Defuddle itself. For embedding the library in another application, see the [Go library guide](library.md).

## Development setup

Install Go 1.26.4 or later and the Task CLI (`task`). From a fresh checkout:

```sh
git clone https://github.com/dotcommander/defuddle.git
cd defuddle
task build
```

The root module contains the library. The separate `cmd/defuddle` module owns the CLI and its Chrome dependencies. The repository's `go.work` makes the CLI use the local library during development. A successful workspace build checks the checkout. The [release guide](release.md) covers module pins, standalone checks, and tags.

## Commands

Run these from the repository root.

| Command | Purpose |
|---------|---------|
| `task build` | Build `bin/defuddle` from the local CLI and library. |
| `task dev` | Prepare dependencies, format, and vet. |
| `go test -run '^Example' .` | Run the public Go examples against local fixtures. |
| `task test` | Run race-enabled tests in both modules. |
| `task bench` | Run root-module benchmarks with allocation counts. |
| `task lint` | Run the configured lint checks. |
| `task verify` | Run the project's full verification target. |

## Where to change extraction

The root parser handles explicit selection and whole-body mode before site dispatch. Register a built-in extractor in its category under `extractors/`. Keep DOM-gated catchalls last. Test a new extractor against both its site fixture and the public parse entry point so signature formatting, sanitization, and Markdown conversion are covered.

For generic pages the parser saves a processed body snapshot before calling Trafilatura. It restores selected code, math, and referenced footnotes before sanitizing and serializing the result. Invalid preservation markers or unusable engine output trigger recovery from the snapshot. Extraction dispatch and finalization live in [defuddle_pipeline.go](../defuddle_pipeline.go).

## Pull Requests

- Run `task verify` before submitting — all checks must pass
- Keep changes focused on a single concern
- Follow the existing code style and patterns
- Maintain API compatibility with the original TypeScript Defuddle library — same inputs should produce the same outputs

## License

By contributing, you agree that your code will be licensed under the MIT License.
