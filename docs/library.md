# Library Usage

## Go API additions in v0.18.0

| When you need to… | Go API |
|---|---|
| Extract a response your HTTP client already fetched | Pass it to `ParseResponse` and close the body in the caller. |
| Revalidate a cached page or handle rate limits | Save `result.HTTP.ETag` or `LastModified` after success. Inspect `HTTPStatusError.RetryAfter` after a failed request. |
| Process a large batch as pages finish | Range over `ParseFromURLsSeq` for each page and its input index. |
| Keep the whole body, including content outside the article | Set `Options{PreserveBody: true}`. Link resolution and sanitization still run. |

Runnable examples cover local HTML, table extraction, and cancellation. [Go examples](../example_test.go)

## Parse a URL

The simplest call: fetch, decode, and extract in one step.

```go
import (
    "context"
    "fmt"
    "log"
    "github.com/dotcommander/defuddle"
)

result, err := defuddle.ParseFromURL(context.Background(), "https://example.com/article", nil)
if err != nil {
    log.Fatal(err)
}
fmt.Println(result.Title)
fmt.Println(result.Content) // clean HTML
```

URL requests preserve caller cancellation: `errors.Is(err, context.Canceled)`
identifies cancellation, while expired deadlines match both
`context.DeadlineExceeded` and `defuddle.ErrTimeout`. Cancellation during parsing
is returned to the caller and never becomes body
recovery. Upstream extraction failures recover as described below; acquisition,
parsing, and serialization failures remain errors.

Unless an explicit `Options.URL` is supplied to a single-URL parse, relative
links resolve against the final response URL after redirects. Batch parsing
uses each response's final URL independently and records
the original input in `URLResult.URL`; a shared `Options.URL` does not replace
those per-page bases. Fetching does not mutate the caller's options.

## Parse an existing HTTP response

When another component already fetched a page, pass its response directly to
Defuddle. Use the same context for the HTTP request and parsing so cancellation
interrupts a blocked network read.

```go
resp, err := client.Do(req)
if err != nil {
    return err
}
defer resp.Body.Close()

article, err := defuddle.ParseResponse(req.Context(), resp, nil)
if err != nil {
    return err
}
fmt.Println(article.Title, article.HTTP.ETag)
```

Both HTTP entry points check status, document content type, the 5 MiB download
limit, and character encoding. They use the final request URL for relative links.
For a synthetic response with no request URL, supply `Options.URL` as its base.
Successful results expose `HTTP.URL`, `StatusCode`, `ETag` and `LastModified`.
HTTP metadata is available to Go callers and is omitted from serialized article JSON.

## Parse an HTML String

When you already have HTML (browser automation, local files, test fixtures):

```go
result, err := defuddle.ParseFromString(ctx, htmlString, &defuddle.Options{
    URL: "https://example.com/article", // enables relative URL resolution
})
if err != nil {
    log.Fatal(err)
}
```

### Two-step form

Use `NewDefuddle` + `Parse` when you need more control or want to inspect the document before parsing:

```go
d, err := defuddle.NewDefuddle(htmlString, &defuddle.Options{
    URL:      "https://example.com/article",
    Markdown: true,
})
if err != nil {
    log.Fatal(err)
}
result, err := d.Parse(ctx)
```

## Parse Multiple URLs

`ParseFromURLs` fetches and parses concurrently. It never returns an error — per-URL failures are stored in `URLResult.Err`.

```go
urls := []string{
    "https://example.com/article-1",
    "https://example.com/article-2",
    "https://example.com/article-3",
}

results := defuddle.ParseFromURLs(ctx, urls, &defuddle.Options{
    MaxConcurrency: 10,
    Markdown:       true,
})

for _, r := range results {
    if r.Err != nil {
        log.Printf("failed %s: %v", r.URL, r.Err)
        continue
    }
    fmt.Printf("%s (%d words)\n", r.Result.Title, r.Result.WordCount)
}
```

Default concurrency is 5. Set `MaxConcurrency` in `Options` to override.

Use `ParseFromURLsSeq` to consume pages as they finish. Each result carries its
original input index as the first iteration value. Breaking the loop cancels
and joins in-flight work. Parent context cancellation can end the sequence
before every input has yielded a result.

```go
for index, item := range defuddle.ParseFromURLsSeq(ctx, urls, opts) {
    if item.Err != nil {
        log.Printf("input %d: %v", index, item.Err)
        continue
    }
    fmt.Println(index, item.Result.Title)
}
```

## Get Markdown Output

Set `Markdown: true` to populate `ContentMarkdown` with the cleaned content converted to Markdown. `Content` always holds cleaned HTML:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    Markdown: true,
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(result.Content) // cleaned HTML
if result.ContentMarkdown != nil {
    fmt.Println(*result.ContentMarkdown) // Markdown
}
```

`SeparateMarkdown: true` behaves the same way — both flags cause `ContentMarkdown` to be populated alongside the HTML in `Content`:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    SeparateMarkdown: true,
})
fmt.Println(result.Content) // cleaned HTML
if result.ContentMarkdown != nil {
    fmt.Println(*result.ContentMarkdown) // Markdown
}
```

## Custom HTTP Client

Pass your own `*http.Client` to control timeouts, cookies, redirects, and proxies. Pass request defaults through `Options.Headers`:

```go
import (
    "net/http"
    "net/url"
    "time"
)

proxyURL, _ := url.Parse("http://proxy.example.com:8080")
transport := http.DefaultTransport.(*http.Transport).Clone()
transport.Proxy = http.ProxyURL(proxyURL)
client := &http.Client{Transport: transport, Timeout: 60 * time.Second}

result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    Client: client,
    Headers: http.Header{"User-Agent": []string{"MyApp/1.0"}},
})
```

Default HTTP client timeout: 30 seconds (both library and CLI). Override it with `Options.Client`.

Library URL fetches forward `Options.Headers` only within the submitted URL's HTTP origin (scheme, hostname, and effective port). Redirects to another origin lose those header names, including custom credentials. Your client's redirect callback still runs; the library reapplies this boundary after any destination or header changes. The client and header map remain caller-owned and unchanged.

Conditional requests are also caller-owned. If your cache has an ETag or
Last-Modified value, add `If-None-Match` or `If-Modified-Since` to
`Options.Headers`. When the server responds with `304 Not Modified`,
`ParseFromURL` returns `ErrNotModified` so callers can reuse their cached
result. Save the raw `result.HTTP.ETag` and `result.HTTP.LastModified` from
successful fetches to supply the next request. A non-success status other than
304 returns a `*defuddle.HTTPStatusError`. Use `errors.As` to inspect its
`StatusCode` and raw `RetryAfter` header (seconds or an HTTP date).

## Result Structure

```go
type Result struct {
    Metadata                         // embedded struct (see below)
    HTTP            *HTTPMetadata    // successful HTTP parses only, omitted from JSON
    Content         string           // cleaned HTML
    ContentMarkdown *string          // Markdown version (when Markdown or SeparateMarkdown is set)
    ExtractorType   *string          // name of site extractor used, if any
    Variables       map[string]string // extractor-specific metadata
    MetaTags        []MetaTag        // all collected meta tags
    DebugInfo       *debug.Info      // debug data (when Debug: true)
}

type Metadata struct {
    Title         string  // article title
    Description   string  // summary or meta description
    Domain        string  // hostname without www
    Favicon       string  // absolute favicon URL
    Image         string  // main article image URL
    Language      string  // BCP 47 language tag (e.g. "en", "pt-BR")
    ParseTime     int64   // parse duration in milliseconds
    Published     string  // publication date string
    Author        string  // author name(s), comma-separated
    Site          string  // site/publisher name
    SchemaOrgData any     // parsed JSON-LD from the page
    WordCount     int     // word count of extracted content
}
```

`Language` is populated from `<html lang>`, `content-language` meta, `og:locale`, or Schema.org `inLanguage`, in that priority order. The value is normalized to BCP 47 format (e.g. `en_US` → `en-US`).

## Content Control

### Disable Clutter Removal

Set `PreserveBody` to process the whole body, including sanitization, link
resolution, and any requested formatting. A matching `ContentSelector` still
takes precedence. Setting all five deprecated removal flags to false continues
to select the same behavior.

```go
result, err := defuddle.ParseFromString(ctx, htmlString, &defuddle.Options{
    PreserveBody: true,
})
```

### Force a Content Root

The first matching subtree takes precedence over site extractors and Trafilatura;
a miss continues normal extraction:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    ContentSelector: "article.post-body",
})
```

### Remove Images

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    RemoveImages: true,
})
```

## Element Processing

The six processor flags default to `false`. Enable normalization with these
flags; supported safe code, math, and local footnote markup is preserved even
with normalization disabled:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    ProcessCode:      true,
    ProcessMath:      true,
    ProcessFootnotes: true,
    ProcessImages:    true,
    ProcessHeadings:  true,
    ProcessRoles:     true,
})
```

The boolean flags above enable each processor with sensible defaults and are the supported external API. The fine-grained per-processor option structs (`CodeOptions`, `MathOptions`, `FootnoteOptions`, `ImageOptions`, `HeadingOptions`, `RoleOptions`) live in an internal package and are not part of the public external API — external modules cannot import them and their shape may change without notice.

## Debug Mode

Enable debug mode to inspect the extraction pipeline step by step:

```go
result, err := defuddle.ParseFromURL(ctx, url, &defuddle.Options{
    Debug: true,
})

info := result.DebugInfo
fmt.Printf("Extractor: %s\n", info.ExtractorUsed)
fmt.Printf("Elements: %d original, %d final, %d removed\n",
    info.Statistics.OriginalElementCount,
    info.Statistics.FinalElementCount,
    info.Statistics.RemovedElementCount,
)
for step, ns := range info.Timings {
    fmt.Printf("  %s: %dms\n", step, ns/1_000_000)
}
```

## Error Handling

Use `errors.Is` to match sentinel errors and `errors.As` to inspect HTTP status details.

| Sentinel | Trigger | How to handle |
|----------|---------|---------------|
| `ErrNotHTML` | `Content-Type` is not HTML, XML, or text | Skip or route to a different handler |
| `ErrTooLarge` | Response body exceeds 5 MiB | Reject or stream the URL separately |
| `ErrNotModified` | HTTP 304 | Reuse the cached result |
| `ErrHTTPStatus` | Other non-2xx response | Inspect `*HTTPStatusError` with `errors.As` |
| `ErrTimeout` | Fetch deadline exceeded | Retry with longer timeout or skip |

```go
result, err := defuddle.ParseFromURL(ctx, url, nil)
if err != nil {
    switch {
    case errors.Is(err, defuddle.ErrNotHTML):
        // URL returned non-HTML content (PDF, image, binary)
    case errors.Is(err, defuddle.ErrTooLarge):
        // Response exceeded 5 MiB
    case errors.Is(err, defuddle.ErrTimeout):
        // Request timed out
    default:
        // Network error, DNS failure, invalid URL, etc.
    }
}
```

## How content is selected

A matching `ContentSelector` selects its subtree first. With `PreserveBody`, a selector miss uses the whole body. Otherwise, Defuddle tries a site extractor and then generic article extraction. When the generic engine cannot produce usable content, Defuddle can recover the processed body, which may include navigation. Enable `Debug` and inspect `DebugInfo.ProcessingSteps` to see which path ran.

For executable examples of file input, tables, and cancellation, see the [package examples](../example_test.go).
