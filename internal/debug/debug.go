// Package debug provides debugging functionality for the defuddle content extraction system.
// It tracks removed elements, processing steps, timing information, and parsing statistics.
package debug

import (
	"time"
)

// Info contains detailed debugging information about the parsing process
type Info struct {
	RemovedElements []RemovedElement `json:"removedElements"`
	ProcessingSteps []ProcessingStep `json:"processingSteps"`
	Timings         map[string]int64 `json:"timings"` // Duration in nanoseconds
	Statistics      Statistics       `json:"statistics"`
	ExtractorUsed   string           `json:"extractorUsed,omitempty"`
}

// RemovedElement represents an element that was removed during processing
type RemovedElement struct {
	Selector    string `json:"selector"`
	Reason      string `json:"reason"`
	Count       int    `json:"count"`
	ElementType string `json:"elementType"`
	TextContent string `json:"textContent,omitempty"`
}

// ProcessingStep represents a step in the content processing pipeline
type ProcessingStep struct {
	Step             string        `json:"step"`
	Description      string        `json:"description"`
	Duration         time.Duration `json:"duration"`
	ElementsAffected int           `json:"elementsAffected"`
	Details          string        `json:"details,omitempty"`
}

// Statistics contains parsing statistics
type Statistics struct {
	OriginalElementCount int `json:"originalElementCount"`
	FinalElementCount    int `json:"finalElementCount"`
	RemovedElementCount  int `json:"removedElementCount"`
	WordCount            int `json:"wordCount"`
	CharacterCount       int `json:"characterCount"`
	ImageCount           int `json:"imageCount"`
	LinkCount            int `json:"linkCount"`
}

// Debugger provides debugging functionality for the parsing process
type Debugger struct {
	enabled         bool
	processingSteps []ProcessingStep
	timings         map[string]time.Time
	durations       map[string]time.Duration
	extractorUsed   string
}

// NewDebugger creates a new debugger instance
func NewDebugger(enabled bool) *Debugger {
	if !enabled {
		return &Debugger{}
	}
	return &Debugger{
		enabled:         true,
		processingSteps: make([]ProcessingStep, 0),
		timings:         make(map[string]time.Time),
		durations:       make(map[string]time.Duration),
	}
}

// IsEnabled returns whether debugging is enabled
func (d *Debugger) IsEnabled() bool {
	return d.enabled
}

// StartTimer starts a timer for the given operation
func (d *Debugger) StartTimer(operation string) {
	if !d.enabled {
		return
	}
	d.timings[operation] = time.Now()
}

// EndTimer ends a timer for the given operation
func (d *Debugger) EndTimer(operation string) {
	if !d.enabled {
		return
	}
	if startTime, exists := d.timings[operation]; exists {
		d.durations[operation] = time.Since(startTime)
		delete(d.timings, operation)
	}
}

// AddProcessingStep records a processing step
func (d *Debugger) AddProcessingStep(step, description string, elementsAffected int, details string) {
	if !d.enabled {
		return
	}

	var duration time.Duration
	if d, exists := d.durations[step]; exists {
		duration = d
	}

	d.processingSteps = append(d.processingSteps, ProcessingStep{
		Step:             step,
		Description:      description,
		Duration:         duration,
		ElementsAffected: elementsAffected,
		Details:          details,
	})
}

// SetExtractorUsed sets the name of the extractor that was used
func (d *Debugger) SetExtractorUsed(extractor string) {
	if !d.enabled {
		return
	}
	d.extractorUsed = extractor
}

// GetInfo returns the collected debug information
func (d *Debugger) GetInfo() *Info {
	if !d.enabled {
		return nil
	}

	// Convert durations to nanoseconds for JSON serialization
	timings := make(map[string]int64)
	for operation, duration := range d.durations {
		timings[operation] = duration.Nanoseconds()
	}

	return &Info{
		RemovedElements: []RemovedElement{},
		ProcessingSteps: d.processingSteps,
		Timings:         timings,
		Statistics:      Statistics{},
		ExtractorUsed:   d.extractorUsed,
	}
}
