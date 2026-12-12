# Changelog

Defuddle Go is a port of the [Defuddle](https://github.com/kepano/defuddle) TypeScript library that extracts clean, readable content from web pages. This changelog covers the Go port; releases are also published on the [GitHub releases page](https://github.com/dotcommander/defuddle/releases).

All notable changes to this project will be documented in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

---

## [Unreleased]

---

## [v0.20.1] — 2026-12-12

### Security

- Remove URL credentials, query strings, and fragments from fetch diagnostics.
- Harden replacement of existing output files against permission changes and concurrent writers.

### Fixed

- Report Markdown conversion failures instead of silently returning HTML.
- Make input and output operations respond to cancellation, including named FIFO input.

---

## [v0.20.0] — 2026-12-10

### Added

- Add `extractors.NewBuiltinRegistry()` so callers can build an isolated registry preloaded with built-in extractors and extend it without mutating global `DefaultRegistry` (new registrations still evaluate before DOM-gated catchalls).
- Add typed `Domains` (`[]string`) and `URLPatterns` (`[]*regexp.Regexp`) fields to `extractors.ExtractorMapping` alongside legacy `Patterns`, with defensive cloning at registry boundaries.
- Add `Options.Registry` to override the extractor registry per parse call (or pass `extractors.NewRegistry()` to disable built-in extractors for a call).
- Add `task check-cli-standalone` to verify `cmd/defuddle` builds standalone with `GOWORK=off`.

### Changed

- Inject `context.Context` (`kong.BindTo`) and I/O streams (`Deps`) into CLI commands (`parse`, `batch`, `extractors`) instead of storing parent contexts on option structs and writing directly to global stdio, enabling parallel CLI command tests.
- Document isolated extractor registries and typed mapping patterns in `docs/extractors.md`.

---

## [v0.19.0] — 2026-12-09

### Added

- Export public type aliases for element processing options (`CodeBlockProcessingOptions`, `ImageProcessingOptions`, `HeadingProcessingOptions`, `MathProcessingOptions`, `FootnoteProcessingOptions`, `RoleProcessingOptions`) and debug structures (`DebugInfo`, `DebugProcessingStep`) from the root `defuddle` package.
- Support redesigned X/Twitter tweet DOM structures, including `article` fallback containers, redesigned author extraction, and Snowflake ID UTC date derivation.
- Support Substack `<script id="preloads-json">` and `window._preloads = JSON.parse(...)` payloads.
- Extract inline LaTeXML (arXiv) footnotes (`span.ltx_note.ltx_role_footnote`) and render arXiv equation tables in Markdown output.
- Preserve multi-image `<figure>` groups and enclosing image links during image standardization and Markdown rendering.

### Changed

- Preserve the final post-redirect browser frame URL when rendering with `--render` and `--render-auto` so relative URLs and metadata resolve against the navigated page.
- Forward `--user-agent` and custom `User-Agent` headers through Chrome's User-Agent setting rather than custom request headers, avoiding stripped headers on cross-origin subrequests.
- Upgrade library, CLI, and linter dependencies (`goquery` v1.14.0, `kong` v1.17.0, `chromedp` v0.24.8, `cdproto` v0.161.4, `golang.org/x/net` v0.64.0, `golangci-lint` v2.16.0 with `modernize`), remove the `golang.org/x/sync` direct dependency from the root module, and strip debug symbols in `task build`.

### Security

- Harden `SanitizeUnsafe` to remove active SVG animation and template elements (`animate*`, `set`, `discard`, `template`) while preserving MathML context, and reject unsafe schemes in lazy image `src` and `srcset` attributes.
- Compare same-origin hosts in CLI header scoping using IDNA ASCII normalization and IPv6-aware address parsing.

### Fixed

- Ignore aborted per-request CDP `-32602` interception errors during Chrome header scoping, and treat Linux `ENOTSUP`/`EOPNOTSUPP` xattr errors as empty extended attributes on filesystems without xattr support.
- Fix Bluesky thread grouping when the root handle is missing, C2 Wiki URL host/path validation, Hacker News author selectors, and stale YouTube player-response filtering.
- Improve lazy-image `srcset` selection for CDN URLs containing commas, wrap preformatted and multi-line `<code>` blocks cleanly, preserve footnote references in headings, and avoid stripping empty links inside Markdown code fences.

---

## [v0.18.0] — 2026-12-09

### Added

- Extract pkg.go.dev package documentation or a single symbol with its signature, documentation, examples, import path, and version.
- Parse an existing HTTP response with `ParseResponse`. Successful HTTP parses expose the final URL, status code, ETag, and Last-Modified value. HTTP status errors expose the raw Retry-After header.
- Iterate over concurrent URL results as they finish with `ParseFromURLsSeq`. Each result includes its original input index.
- Use `Options.PreserveBody` to process the whole body. Runnable Go examples cover local HTML, table extraction, and cancellation.

### Changed

- Sync staged regular-file output before publishing it and sync its parent directory afterward on Unix.
- Reorganize the documentation around installation, CLI use, and the Go API.

---

## [v0.17.0] — 2026-12-02

### Changed

- Stream batch JSONL in input order with bounded concurrency. The overall timeout now covers waiting for input and output.
- Make Chrome's `networkidle` wait for tracked requests to finish before starting the idle interval.

### Security

- Keep custom HTTP headers on the source origin during redirects and Chrome rendering. Integrations that relied on forwarding credentials to a different origin must request that origin directly.
- Enforce the rendered HTML size limit before transferring the snapshot from Chrome, and keep invalid header and proxy values out of error messages.
- Stage regular-file output before replacing the destination, preserving its ownership and access controls or leaving the original intact when those checks fail.

### Fixed

- Report stdout write failures from parse, batch, and extractor commands.
- Index rich-content markers in one pass, preserving document order during restoration.
- Isolate extractor registry patterns from caller mutations and ignore nil regular expressions.

---

## [v0.16.2] — 2026-11-20

### Fixed

- Preserve nested task lists, footnotes, callouts, code fences, images, and tables when converting HTML to Markdown.
- Improve extraction on Substack, GitHub, YouTube, and social and conversation sites. Preserve more article text and metadata when normalizing HTML.
- Harden HTML escaping and URL sanitization for extracted content.
- Apply CLI headers and proxy settings when using browser rendering, report fetch timeouts consistently, and honor interrupts.

---

## [v0.16.1] — 2026-10-31

### Fixed

- Recover a single clean semantic article when generic extraction retains surrounding
  clutter or drops its heading. Leave ambiguous or internally noisy articles on
  the normal extraction path, and preserve site-specific and explicit selection.

### Changed

- Refresh library and CLI dependencies, including the Chrome rendering API.

---

## [v0.16.0] — 2026-10-04

### Changed

- Replace generic scoring, clutter removal, and retry passes with go-trafilatura
  v2.2.6 and its native fallback. Retain Defuddle's public library/CLI, site
  extractors, metadata, Markdown, and Chrome-free library boundary. Accept the
  measured accuracy tradeoff to reduce extraction-engine maintenance.
- A matching `ContentSelector` processes the first subtree before site dispatch;
  a miss continues normal extraction. The five removal fields are deprecated:
  individual combinations have no effect, while all five false bypass extraction
  and preserve `--no-clutter-removal`. `RemoveImages` applies on every path.
- Preserve selected code whitespace/language, supported math, and unambiguous
  local footnotes through a bounded adapter. The six processor gates retain their
  false defaults. Invalid markers and upstream failures recover from a processed,
  marker-free body snapshot, with reasons recorded in debug steps.
- `--render-auto` escalation now defaults to `networkidle` when `--render-wait`
  is unset: the JS-shell pages it escalates on hydrate after the load event,
  so the previous `load` default usually re-captured the same un-hydrated
  shell. An explicit `--render-wait` value is honored unchanged on every path.
- `--property` output now ends with a trailing newline, matching the upstream
  CLI's `console.log` shape.
- An unwritable `--output` destination (for example a missing directory) now
  exits `2` (validation) instead of `3` (not found).

### Fixed

- Preserve the HTML atom identity on reconstructed heading links so selectors
  and downstream processing recognize the generated anchor.
- `--render` / `--render-auto` with a file or stdin source now print a one-line
  warning to stderr and parse statically, instead of silently ignoring the
  render flags.

- `defuddle parse <file>` now resolves relative URLs in extracted content
  against a `file://` URL derived from the input path (matching the TypeScript
  CLI's local-file behavior) instead of fabricating malformed bases; parsing
  from stdin leaves relative URLs untouched.
- `--proxy` now validates its scheme (`http`, `https`, `socks5`) before any
  request; other schemes fail as invalid input (exit 2) instead of surfacing
  a connection error later.

### Added

- Isolated saved-HTML comparison tooling for Defuddle, Trafilatura, and Readability,
  including a local corpus evaluator protocol adapter.

### Documentation

- Refresh configuration, library, getting-started, extractor, and limitations
  references for engine dispatch, rich recovery, and release sequencing.
- Corrected the `--version` output example in `docs/cli.md` to the actual
  `<version> (commit: <hash>, built: <date>)` format and documented local-file
  relative-URL resolution and `--proxy` scheme validation.

---

## [v0.15.0] — 2026-10-04

### Security

- Remove `script` elements from extracted content in every namespace; the
  previous MathML exemption no longer spares scripts embedded in math
  annotations, while surrounding MathML semantics are preserved.
- Escape attribute values and generated markup in code-block, footnote, math,
  callout, and standardization output instead of interpolating raw values.

### Added

- `defuddle parse --property language` prints the detected page language.
- Processor options (`CodeOptions`, `ImageOptions`, `HeadingOptions`,
  `MathOptions`, `FootnoteOptions`, `RoleOptions`) now reach their stages;
  non-nil role and footnote options run scoped to the extracted content,
  including footnote section placement inside it.

### Fixed

- Honor caller cancellation and deadline semantics across fetching, parsing,
  retries, rendering, and automatic-render fallback; expired deadlines wrap
  `defuddle.ErrTimeout`, and a canceled context never degrades into fallback
  output.
- Resolve relative URLs against the final response URL after redirects for
  static URL parses, and decode fetched HTML by its declared charset in the
  CLI before parsing. Batch parsing bases each page on its own final URL,
  preserves input order, and no longer mutates the caller's options.
- Fail oversized rendered snapshots with `defuddle.ErrTooLarge` instead of
  parsing truncated HTML; `--render-auto` still falls back to the static
  fetch for render-stage size errors.
- Give every parse pass a fresh working document so extractor mutations
  cannot leak into retries or later `Parse` calls, and run nested extractor
  parsing through the generic pipeline.
- Reevaluate extractor DOM eligibility on every lookup instead of caching by
  URL, so later mappings can serve documents a constructor declines;
  `ClearCache` remains a compatibility no-op.
- Resolve `srcset` and `data-srcset` candidates — including comma-bearing
  data URLs — without corrupting descriptors, and sanitize lazy candidate
  lists.
- Strip JSON-LD comments only outside quoted strings.
- Resolve React streaming suspense boundaries with balanced markers, flatten
  shadow-DOM templates by moving nodes, and keep hidden wrappers that contain
  recognized math.
- Remove empty Markdown links without touching code spans, fences, or
  balanced and quoted destinations, and restore complex-link child topology
  even when rendering panics.
- Accept `name="dc.creator"` author metadata alongside the `property` form,
  deduplicate citation and Dublin Core authors, and suppress broad navigation
  byline heuristics.
- Guard removal heuristics against missing text positions, non-shared trees,
  and non-HTTP page URLs; oversized stdin lines report a usage error.
- Descend to a specific child candidate only when it is the unique match at
  its selector index, extract tables without absorbing nested tables' rows,
  and reject table-based fallback candidates holding under half the body's
  words (upstream parity).
- Preserve embedded media and unwrap inline buttons when exact-selector
  removal drops button elements.
- Parse fetch content types strictly so parameters such as `charset=` no
  longer trigger false `ErrNotHTML` rejections, and map wrapped network
  errors to the CLI's upstream exit class.

---

## [v0.14.0] — 2026-08-20

### Added

- Expose safe, labeled YouTube caption-track links from watch-page player data,
  including explicit labels for automatically generated captions.
- Extract YouTube timed-text responses as escaped, whitespace-normalized
  transcripts with adjacent-cue deduplication and bounded output.

### Changed

- Fill missing YouTube title, description, author, and publication metadata
  from the inline player response without overriding stronger page metadata.
- Retire prebuilt archive publishing; the supported CLI distribution path is
  now `go install` from the versioned CLI module.

---

## [v0.13.3] — 2026-07-19

### Security

- Harden URL sanitization against whitespace-obfuscated schemes and executable
  HTML, XML, SVG, PDF, and JavaScript `data:` media types across ordinary URL
  attributes and `srcset` candidates.
- Remove active HTML elements and unsafe root attributes consistently from
  generic, fallback, and site-extractor output while preserving MathML scripts.

### Changed

- Render compact tree-style CLI help with command summaries and
  command-specific flags grouped last, with regression coverage against the
  documented synopsis.
- Split oversized parser, extractor, and internal implementation files into
  focused source units, consolidate partial selectors, and use domain-oriented
  filenames without changing the public library API.

---

## [v0.13.2] — 2026-07-14

### Fixed

- Restore the transient `go.work.sum` update produced by tagged-workspace CLI
  tests before GoReleaser's clean-tree validation.

---

## [v0.13.1] — 2026-07-14

### Fixed

- Run root-release CLI tests against the tagged workspace. Standalone
  `GOWORK=off` verification remains the post-publication gate before the CLI
  module tag, when the new root module checksum is available.

---

## [v0.13.0] — 2026-07-14

### Added

- `Options.Headers` for request headers shared by `ParseFromURL` and
  `ParseFromURLs`, including conditional cache validators.

### Changed

- `Options.Client` now accepts the standard library's `*http.Client`, removing
  the public dependency on `github.com/kaptinlin/requests`. This is a breaking
  API change for callers that supplied a custom requests client.
- The CLI now uses Kong instead of Cobra while preserving the `parse` (`p`),
  `batch`, and `extractors` commands, their flags, and typed exit behavior.
- Release automation now verifies the CLI module with `GOWORK=off` after it is
  pinned to the newly published library version and before its module tag is
  created.

### Removed

- The library's `github.com/kaptinlin/requests` dependency and the CLI's Cobra
  dependency.

---

## [v0.12.0] — 2026-07-02

### Added

- Typed CLI exit codes for usage, input, network, render, and extraction
  failures.
- `--render-auto` to detect JavaScript shell pages and render them only when
  needed, with a static-HTML fallback when Chrome is unavailable.

### Changed

- Updated library dependencies and the Go toolchain requirement to 1.26.4.

---

## [v0.11.0] — 2026-06-24

### Added
- `ExtractTables(html string) ([]Table, error)` plus the `Table` type (`{Caption, Headers, Rows}`): parse an HTML fragment into structured tables, reading header text directly from `<thead>`/`<th>` cells (falling back to the first row of `<th>` cells).
- CLI `--tables-json`: emit every table detected in the parsed content as structured JSON (`[{caption, headers, rows}]`), so consumers can select columns by header name instead of by position.
- CLI `--render-wait-for <css-selector>`: block the `--render` snapshot until a node matching the selector becomes visible (bounded by the render timeout) — for tables hydrated by JS after the load event.
- CLI `--render-settle <dur>`: extra settle delay applied after load before the `--render` snapshot, for SPAs that have no stable selector to wait on.

---

## [v0.10.0] — 2026-06-24

### Added

- `ErrNotModified` sentinel: `ParseFromURL` now returns `ErrNotModified` (test with `errors.Is`) when a conditional request — a caller-supplied `If-None-Match` / `If-Modified-Since` header — gets an HTTP 304 response, instead of surfacing it as a generic `HTTPStatusError`.

### Security

- Block `data:image/svg+xml` URIs in the content sanitizer. An SVG data-URI (which can embed `<script>`) in an attribute such as `<img src>` previously passed through `Result.Content` verbatim; it is now stripped, matching the existing handling of other dangerous `data:` subtypes (`data:text/html`, `data:text/javascript`, `data:application/javascript`). Benign image data-URIs (`data:image/png`, etc.) are preserved.

---

## [v0.8.0] — 2026-06-16

### Added

- Opt-in JavaScript rendering for the CLI: `defuddle parse --render` (alias `--js`) renders a page in headless Chrome (via chromedp) before extraction — for JS-heavy / single-page sites that return little or no content from a static fetch. Tune with `--render-wait` (`load` or `networkidle`), `--render-timeout`, `--render-user-agent`, and `--chrome-path`. Requires an existing Chrome/Chromium install; no browser is bundled. Without `--render`, behavior is unchanged (static HTTP fetch, no JS execution).

### Changed

- The CLI is now a separate Go module (`github.com/dotcommander/defuddle/cmd/defuddle`) so the library module stays dependency-light — chromedp never enters the library's module graph. Install the CLI with `go install github.com/dotcommander/defuddle/cmd/defuddle@latest`; import the library with `go get github.com/dotcommander/defuddle`.

### Documentation

- Rewrote the CLI reference (`docs/cli.md`) to cover every command, flag, input/output mode, the JSON output shape, and exit codes.
- Documented `--render` across the README and docs, and added a Documentation index to the README.

---

## [v0.7.3] — 2026-06-10

### Fixed

- Sanitize site-specific extractor output before returning `Result.Content`, matching the generic parser sanitizer path.
- Honor `ProcessCode`, `ProcessImages`, `ProcessHeadings`, `ProcessMath`, `ProcessFootnotes`, and `ProcessRoles` options during standardization.
- Cap `ParseFromURL` response reads before buffering the body, returning `ErrTooLarge` for oversized responses.
- Return structured `ErrHTTPStatus` / `HTTPStatusError` for non-2xx URL fetches instead of parsing error pages.
- Resolve implicit metadata URLs against the final redirect target while preserving an explicit caller-supplied `Options.URL`.
- Sync selected upstream parser fixes from `kepano/defuddle`: ChatGPT split assistant messages, YouTube JSON-LD video metadata selection, markdown link destinations with spaces, and weekday-aware byline cleanup.

### Changed

- `task verify` now runs `govulncheck ./...` through the new `task vuln` gate.

---

## [v0.7.2] — 2026-05-29

### Fixed

- `fix(extractors/grok): extract body inner HTML instead of full document wrapper`

### Changed

- `refactor(scoring): single-pass anchor metrics in scoreNonContentBlock`

---

### Fixed

- `fix(metadata): Language field now populated in buildMetadata` — `getLanguage` was called in `metadata.Extract` but the result was not forwarded through `buildMetadata`, causing `Result.Language` to always be empty. The field now correctly reflects the page's `<html lang>`, `content-language` meta, `og:locale`, or Schema.org `inLanguage`.

### Changed

- `docs: rewrite quickstart to lead with CLI and ParseFromURL; add ParseFromString as primary single-call form`
- `docs: rewrite custom extractor example with working CanExtract selector and Variables usage`
- `docs: add Limitations section to README and new docs/limitations.md`
- `docs: add docs/recipes.md with six concrete workflows (batch, vault, RAG, cookies, headless)`
- `docs: rewrite error sentinels in docs/library.md as a table with trigger and handling guidance`
- `docs: document all 12 Metadata fields including Language`
- `defuddle: HTTP client default timeout unified to 30s (was 10s) to match the CLI default; eliminates surprise when ParseFromURL is called without a custom client`

### Removed

- `errors: drop unused ErrNoContent sentinel — it had no triggering code path; callers branching on it via errors.Is were dead code`

---

## [v0.5.3] — 2026-04-25

### Changed

- `ParseFromURLs` now uses `errgroup.WithContext` with `g.SetLimit(limit)` in place of a hand-rolled semaphore and `sync.WaitGroup`. Per-slot error semantics are preserved.
- `internal/standardize`: replaced `\w` regex character class with an `isWordChar` ASCII helper function, eliminating per-call allocations.
- `internal/constants`: `GetInlineElements` and `GetAllowedEmptyElements` now use `slices.Collect(maps.Keys(...))` followed by `slices.Sort` to produce deterministic ordering without manual accumulation.
- `golang.org/x/sync` promoted to a direct module dependency.

### Removed

- GitHub Actions workflow files removed from the repository.

---

## [v0.5.2]

### Changed

- Pre-compiled CSS selectors and regex fast-path: cascadia matchers are now cached at package init, and a combined-alternation regex serves as an O(1) reject filter for footnote scoring, avoiding repeated compilation.

### Fixed

- Subdomain-aware same-site hostname matching: link removal now uses `publicsuffix.EffectiveTLDPlusOne` instead of `strings.TrimPrefix(host, "www.")`, correctly treating `news.example.com` and `example.com` as the same site.

---

## [v0.5.1]

### Changed

- Extractor registry split from a single `registry.go` into per-category files: `registry_conversation.go`, `registry_news.go`, `registry_social.go`, `registry_tech.go`, and `registry_catchall.go`. No behavior change — organizational refactor only.

---

## [v0.5.0]

### Added

- **Wikipedia** extractor (`*.wikipedia.org`) — article body with section structure.
- **Medium** extractor (`medium.com`) — articles with author and publication metadata.
- **NYTimes** extractor (`nytimes.com`) — news articles with author and section metadata.
- **LWN** extractor (`lwn.net`) — Linux Weekly News articles and subscriber content.
- **C2 Wiki** extractor (`c2.com`) — wiki pages.
- **X oEmbed** extractor (`publish.twitter.com`, `publish.x.com`) — embedded tweet markup.
- **LeetCode** extractor (`leetcode.com`) — problem statements and editorial content.
- **Discourse** extractor (DOM-signature, any host) — forum topics and reply threads.
- **LinkedIn** extractor (`linkedin.com`) — posts and articles.
- Upstream extractor sync checker script for tracking parity with the TypeScript library.

---

## Earlier releases

See the [git history](https://github.com/dotcommander/defuddle/commits/main) for changes prior to v0.5.0. Curated notes are not available for those releases.
