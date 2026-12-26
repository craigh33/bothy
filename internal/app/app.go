// Package app exposes Bothy operations and workspace data to interactive clients.
package app

// Client uses the Bothy executable for operations that need a private process environment.
type Client struct {
	Binary string
	Home   string
}

// Tool describes an operation available to an interactive client.
type Tool struct {
	ID, Group, Title, Description, Confirm string
	Fields                                 []Field
	Interactive                            bool
}

// Field describes a text input or an enumerated choice.
type Field struct {
	Key, Label, Hint string
	Choices          []string
	Required         bool
	Default          string
}
