# Getting Started

## Installation

Install the CLI:

```bash
go install github.com/dotcommander/defuddle/cmd/defuddle@latest
```

Or add the library to your project:

```bash
go get github.com/dotcommander/defuddle
```

## Quick Start

### CLI

Extract the main content from any web page:

```bash
defuddle parse https://example.com/article
```

Convert to markdown:

```bash
defuddle parse https://example.com/article --markdown
```

Get structured JSON output with metadata:

```bash
defuddle parse https://example.com/article --json
```

### Library

This complete program extracts Markdown from local HTML.

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/dotcommander/defuddle"
)

func main() {
    article, err := defuddle.ParseFromString(context.Background(),
        "<title>Release notes</title><article><p>Version two is ready.</p></article>",
        &defuddle.Options{Markdown: true})
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(article.Title)
    if article.ContentMarkdown != nil {
        fmt.Println(*article.ContentMarkdown)
    }
}
```

## What You Get Back

Every parse returns a `Result` containing:

- **Content** -- clean HTML with ads, navigation, and clutter removed
- **Title, Author, Published** -- extracted from meta tags, Schema.org, and page structure
- **Domain, Favicon, Image** -- site identity and social sharing image
- **WordCount** -- CJK-aware word count of the extracted content
- **SchemaOrgData** -- parsed JSON-LD structured data, when present
- **ParseTime** -- extraction time in milliseconds

## Core Concepts

### Automatic Content Detection

Defuddle first honors a matching content selector or extraction bypass, then tries
a supported site extractor. Other pages use Trafilatura v2.2.6 with native fallback
to select readable article content. Defuddle restores supported rich formatting,
resolves links, sanitizes HTML, and optionally converts it to Markdown. See the [content selection options](configuration.md#content-selection) for choosing a subtree or keeping the whole body.

### Site-Specific Extractors

For major platforms -- YouTube, Reddit, GitHub, ChatGPT, Claude, and others -- Defuddle uses purpose-built extractors that understand each site's DOM structure. When a URL matches a known platform, the site extractor runs instead of the general-purpose algorithm.

List all supported extractors:

```bash
defuddle extractors
```

Check which extractor matches a URL:

```bash
defuddle extractors --match https://www.youtube.com/watch?v=dQw4w9WgXcQ
```

### Markdown Conversion

Request markdown output to get clean, readable text suitable for LLMs, note-taking, or further processing:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    Markdown: true,
})
if err != nil {
    log.Fatal(err)
}
if result.ContentMarkdown != nil {
    fmt.Println(*result.ContentMarkdown)
}
```

```bash
defuddle parse https://example.com --markdown
```

### Batch Processing

Parse multiple URLs concurrently:

```bash
echo -e "https://example.com/a\nhttps://example.com/b" | defuddle batch
```

```go
results := defuddle.ParseFromURLs(ctx, urls, &defuddle.Options{
    MaxConcurrency: 10,
})
```

The CLI and `ParseFromURLs` deliver results in input order. Applications using v0.18.0 or later can also process pages as they finish with `ParseFromURLsSeq`. [Batch API examples](library.md#parse-multiple-urls)

## Next Steps

- [CLI Reference](cli.md) -- all commands, flags, and usage patterns
- [Library Usage](library.md) -- Go API with examples
- [Extractors](extractors.md) -- supported platforms and custom extraction
- [Configuration](configuration.md) -- all options, defaults, and tuning
