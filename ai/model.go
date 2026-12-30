// Package ai defines provider-neutral streaming turns.
package ai

import (
	"context"
)

type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Call struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type Message struct {
	Images             []Image           `json:"images,omitempty"`
	Role               string            `json:"role"`
	Content            string            `json:"content"`
	Reasoning          string            `json:"reasoning,omitempty"`
	ReasoningField     string            `json:"reasoning_field,omitempty"`
	ReasoningSignature string            `json:"reasoning_signature,omitempty"`
	Calls              []Call            `json:"tool_calls,omitempty"`
	CallID             string            `json:"tool_call_id,omitempty"`
	IsError            bool              `json:"-"`
	ToolName           string            `json:"-"`
	ThinkingBlocks     []ThinkingContent `json:"-"`
	Provider           string            `json:"-"`
	Model              string            `json:"-"`
	API                API               `json:"-"`
}
type Schema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}
type Tool struct {
	Type     string `json:"type"`
	Function Schema `json:"function"`

	Name                string         `json:"name,omitempty"`
	Description         string         `json:"description,omitempty"`
	Parameters          map[string]any `json:"parameters,omitempty"`
	ConstrainedSampling any            `json:"constrainedSampling,omitempty"`
}

type ToolDefinition = Tool

func (t Tool) ToolSchema() Schema {
	if t.Function.Name != "" || t.Function.Description != "" || t.Function.Parameters != nil {
		return t.Function
	}
	return Schema{Name: t.Name, Description: t.Description, Parameters: t.Parameters}
}

func (t Tool) SchemaParameters() map[string]any {
	return t.ToolSchema().Parameters
}

type Request struct {
	MaxOutputTokens int        `json:"max_completion_tokens,omitempty"`
	Effort          string     `json:"reasoning_effort,omitempty"`
	Temperature     *float64   `json:"temperature,omitempty"`
	ToolChoice      ToolChoice `json:"-"`
	ToolChoiceName  string     `json:"-"`
	ThinkingBudget  *int       `json:"-"`
	Progress        Emit       `json:"-"`
	Model           string     `json:"model"`
	Messages        []Message  `json:"messages"`
	Tools           []Tool     `json:"tools,omitempty"`
	CacheKey        string     `json:"-"`
	CacheAnchors    []int      `json:"-"`
	DisableTools    bool       `json:"-"`
}
type Result struct {
	Usage   Usage
	Message Message
	Tokens  int
	Stop    string
}
type Emit func(string) error
type Provider interface {
	Stream(context.Context, Request, Emit) (Result, error)
}
