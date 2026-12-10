package defuddle

import (
	"net/http"

	"github.com/dotcommander/defuddle/extractors"
	"github.com/dotcommander/defuddle/internal/debug"
	"github.com/dotcommander/defuddle/internal/elements"
	"github.com/dotcommander/defuddle/internal/metadata"
)

// MetaTag represents a meta tag item from HTML
// This is an alias to the internal metadata.MetaTag type
type MetaTag = metadata.MetaTag

// Options represents configuration options for Defuddle parsing
// JavaScript original code:
//
//	export interface DefuddleOptions {
//	  debug?: boolean;
//	  url?: string;
//	  markdown?: boolean;
//	  separateMarkdown?: boolean;
//	  removeExactSelectors?: boolean;
//	  removePartialSelectors?: boolean;
//	}
type Options struct {
	// Enable debug logging
	Debug bool `json:"debug,omitempty"`

	// URL of the page being parsed
	URL string `json:"url,omitempty"`

	// PreserveBody processes the whole body without article extraction. A matching
	// ContentSelector still selects its subtree. Sanitization remains enabled.
	PreserveBody bool `json:"preserveBody,omitempty"`

	// Convert output to Markdown
	Markdown bool `json:"markdown,omitempty"`

	// Include Markdown in the response
	SeparateMarkdown bool `json:"separateMarkdown,omitempty"`

	// Deprecated: individual values are ignored. All five false bypass extraction.
	// nil retains extraction (the default).
	RemoveExactSelectors *bool `json:"removeExactSelectors,omitempty"`

	// Deprecated: individual values are ignored. All five false bypass extraction.
	// nil retains extraction (the default).
	RemovePartialSelectors *bool `json:"removePartialSelectors,omitempty"`

	// Remove images from the extracted content
	// Defaults to false.
	RemoveImages bool `json:"removeImages,omitempty"`

	// Deprecated: individual values are ignored. All five false bypass extraction.
	// nil retains extraction (the default).
	RemoveHiddenElements *bool `json:"removeHiddenElements,omitempty"`

	// Deprecated: individual values are ignored. All five false bypass extraction.
	// nil retains extraction (the default).
	RemoveLowScoring *bool `json:"removeLowScoring,omitempty"`

	// Deprecated: individual values are ignored. All five false bypass extraction.
	// nil retains extraction (the default).
	RemoveContentPatterns *bool `json:"removeContentPatterns,omitempty"`

	// CSS selector: first match bypasses site and generic extraction; misses continue normally.
	ContentSelector string `json:"contentSelector,omitempty"`

	// Element processing options
	ProcessCode      bool                        `json:"processCode,omitempty"`
	ProcessImages    bool                        `json:"processImages,omitempty"`
	ProcessHeadings  bool                        `json:"processHeadings,omitempty"`
	ProcessMath      bool                        `json:"processMath,omitempty"`
	ProcessFootnotes bool                        `json:"processFootnotes,omitempty"`
	ProcessRoles     bool                        `json:"processRoles,omitempty"`
	CodeOptions      *CodeBlockProcessingOptions `json:"codeOptions,omitempty"`
	ImageOptions     *ImageProcessingOptions     `json:"imageOptions,omitempty"`
	HeadingOptions   *HeadingProcessingOptions   `json:"headingOptions,omitempty"`
	MathOptions      *MathProcessingOptions      `json:"mathOptions,omitempty"`
	FootnoteOptions  *FootnoteProcessingOptions  `json:"footnoteOptions,omitempty"`
	RoleOptions      *RoleProcessingOptions      `json:"roleOptions,omitempty"`

	// Registry overrides the extractor registry used for this parse.
	// If nil, extractors.DefaultRegistry (with built-in extractors) is used.
	// Use extractors.NewBuiltinRegistry() to extend built-in extractors without
	// mutating global state, or extractors.NewRegistry() for a custom-only set.
	Registry *extractors.Registry `json:"-"`

	// Client is a custom HTTP client for fetching URLs.
	// If nil, a default client with standard User-Agent and 30s timeout is created.
	Client *http.Client `json:"-"`

	// Headers are cloned onto URL fetches and redirects within each original
	// HTTP origin (scheme, hostname, and effective port).
	Headers http.Header `json:"-"`

	// MaxConcurrency limits parallel URL fetches in ParseFromURLs.
	// Defaults to 5 if zero.
	MaxConcurrency int `json:"maxConcurrency,omitempty"`
}

// CodeBlockProcessingOptions configures code block standardization.
// This is an alias to the internal elements.CodeBlockProcessingOptions type.
type CodeBlockProcessingOptions = elements.CodeBlockProcessingOptions

// ImageProcessingOptions configures image standardization.
// This is an alias to the internal elements.ImageProcessingOptions type.
type ImageProcessingOptions = elements.ImageProcessingOptions

// HeadingProcessingOptions configures heading standardization.
// This is an alias to the internal elements.HeadingProcessingOptions type.
type HeadingProcessingOptions = elements.HeadingProcessingOptions

// MathProcessingOptions configures math element standardization.
// This is an alias to the internal elements.MathProcessingOptions type.
type MathProcessingOptions = elements.MathProcessingOptions

// FootnoteProcessingOptions configures footnote standardization.
// This is an alias to the internal elements.FootnoteProcessingOptions type.
type FootnoteProcessingOptions = elements.FootnoteProcessingOptions

// RoleProcessingOptions configures ARIA role standardization.
// This is an alias to the internal elements.RoleProcessingOptions type.
type RoleProcessingOptions = elements.RoleProcessingOptions

// DebugInfo contains detailed debugging information collected during parsing.
// This is an alias to the internal debug.Info type.
type DebugInfo = debug.Info

// DebugProcessingStep represents a step in the content processing pipeline.
// This is an alias to the internal debug.ProcessingStep type.
type DebugProcessingStep = debug.ProcessingStep

// Metadata represents extracted metadata from a document
// This is an alias to the internal metadata.Metadata type
type Metadata = metadata.Metadata

// HTTPMetadata describes the successful response used to extract a document.
// ETag and LastModified retain the original HTTP header values for revalidation.
type HTTPMetadata struct {
	URL          string
	StatusCode   int
	ETag         string
	LastModified string
}

// Result represents the complete response from Defuddle parsing
// JavaScript original code:
//
//	export interface DefuddleResponse extends DefuddleMetadata {
//	  content: string;
//	  contentMarkdown?: string;
//	  extractorType?: string;
//	  metaTags?: MetaTagItem[];
//	}
type Result struct {
	Metadata
	// HTTP is populated by ParseFromURL and ParseResponse. It is Go-only transport metadata.
	HTTP            *HTTPMetadata     `json:"-"`
	Content         string            `json:"content"`
	ContentMarkdown *string           `json:"contentMarkdown,omitempty"`
	ExtractorType   *string           `json:"extractorType,omitempty"`
	Variables       map[string]string `json:"variables,omitempty"`
	MetaTags        []MetaTag         `json:"metaTags,omitempty"`
	DebugInfo       *DebugInfo        `json:"debugInfo,omitempty"`
}

func (o *Options) wantsMarkdown() bool {
	return o.Markdown || o.SeparateMarkdown
}

// PtrBool returns a pointer to the given bool value.
// Use this to explicitly set *bool fields in Options (e.g., PtrBool(false) to disable defaults).
//
//go:fix inline
func PtrBool(v bool) *bool { return new(v) }

// BoolDefault returns the value pointed to by b, or defaultVal if b is nil.
func BoolDefault(b *bool, defaultVal bool) bool {
	if b == nil {
		return defaultVal
	}
	return *b
}

// ExtractorVariables represents variables extracted by site-specific extractors
// JavaScript original code:
//
//	export interface ExtractorVariables {
//	  [key: string]: string;
//	}
type ExtractorVariables map[string]string

// ExtractedContent represents content extracted by site-specific extractors
// JavaScript original code:
//
//	export interface ExtractedContent {
//	  title?: string;
//	  author?: string;
//	  published?: string;
//	  content?: string;
//	  contentHtml?: string;
//	  variables?: ExtractorVariables;
//	}
type ExtractedContent struct {
	Title       *string             `json:"title,omitempty"`
	Author      *string             `json:"author,omitempty"`
	Published   *string             `json:"published,omitempty"`
	Content     *string             `json:"content,omitempty"`
	ContentHTML *string             `json:"contentHtml,omitempty"`
	Variables   *ExtractorVariables `json:"variables,omitempty"`
}
