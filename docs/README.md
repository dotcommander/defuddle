# Defuddle documentation

## Using Defuddle

- [Getting started](getting-started.md) — install the CLI or library and run a first extraction.
- [CLI reference](cli.md) — parse URLs, files, or stdin, render JavaScript pages, and process batches as JSONL.
- [Go library](library.md) — parse HTML and HTTP responses, handle errors, and consume batch results.
- [Configuration](configuration.md) — select content, preserve the whole body, and enable formatting options.
- [Site extractors](extractors.md) — extract supported pages, including Go package declarations and examples.
- [Recipes](recipes.md) and [example programs](../examples/README.md) — use Defuddle in an application or shell pipeline.
- [Limitations](limitations.md) — identify unsupported inputs and diagnose incomplete output.
- [Changelog](../CHANGELOG.md) — check release availability and upcoming features.

## Developing Defuddle

- [Contributor guide](contributing.md) — build the checkout, run tests, and change an extractor.
- [Release guide](release.md) — prepare and verify the library and CLI modules.

## Credits

- [Defuddle](https://github.com/kepano/defuddle) by Steph Ango ([@kepano](https://github.com/kepano)) — the original TypeScript library
- [Defuddle CLI](https://github.com/kepano/defuddle-cli) by Steph Ango — the original CLI tool
- Inspired by Mozilla's [Readability](https://github.com/mozilla/readability) algorithm
