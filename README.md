# Defuddle Go

> **Archived:** This repository is archived and no longer maintained. Use one of the alternatives below instead.

## Alternatives

- **[markusmobius/go-trafilatura](https://github.com/markusmobius/go-trafilatura)** (v2.2.6, Apache-2.0) — Best replacement if you want to stay in Go. A native Go port of [adbar/trafilatura](https://github.com/adbar/trafilatura) 2.2 with built-in fallback extraction, configurable tables/images/links, JSON-LD/date/language metadata, separate comments output, and a CLI with `batch`, `feed`, and `sitemap` subcommands.
- **[kepano/defuddle](https://github.com/kepano/defuddle)** — The upstream TypeScript original that `dotcommander/defuddle` was ported from. It now ships the CLI directly in the main repo (`defuddle-cli` was archived in March 2026), handles footnotes, math, code blocks, callouts, and schema.org metadata cleanly, and can fall back for JS/SPA pages. Install via `npm install -g defuddle` or run `npx defuddle parse <url>`.
- **[go-shiori/go-readability](https://github.com/go-shiori/go-readability)** or **[Murrough-Foley/rs-trafilatura](https://github.com/Murrough-Foley/rs-trafilatura)** — Lighter classic Readability in Go, or a Rust port of trafilatura if you want native speed outside Go.

Defuddle extracts readable content from web pages as HTML, Markdown, or JSON. Use it as a CLI or a Go library. It is a Go port of [Defuddle](https://github.com/kepano/defuddle).

## CLI

```sh
go install github.com/dotcommander/defuddle/cmd/defuddle@latest
defuddle parse https://example.com --markdown
```

## Go library

```sh
go get github.com/dotcommander/defuddle
```

Start with a [runnable Go example](docs/getting-started.md#library) or browse the [documentation](docs/README.md).

[MIT license](LICENSE)
