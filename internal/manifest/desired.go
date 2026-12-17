// Package manifest holds the types that describe the desired Omnismith schema.
// It is a reduced copy of the omnistat package: only the types that the
// schema reconciler reads.
//
// Everything here is pure: no I/O, no SDK.
package manifest

// Kind is the semantic kind of an attribute.
type Kind string

// The kinds that the reconciler can create.
const (
	KindText      Kind = "text"
	KindNumber    Kind = "number"
	KindBoolean   Kind = "boolean"
	KindDate      Kind = "date"
	KindDatetime  Kind = "datetime"
	KindList      Kind = "list"
	KindMetric    Kind = "metric"
	KindReference Kind = "reference"
)

// Desired is the schema that the application wants to exist.
type Desired struct {
	Templates  []DesiredTemplate
	Attributes []DesiredAttribute
}

// DesiredTemplate is a template that must exist.
type DesiredTemplate struct {
	Slug        string
	Name        string
	Description string
}

// DesiredAttribute is an attribute that must exist and be bound to Templates.
type DesiredAttribute struct {
	Slug        string
	Name        string
	Description string
	Kind        Kind
	// Options are the ordered choices of a list attribute.
	Options []string
	// Templates are the slugs of the templates that the attribute must be bound to.
	Templates []string
	// Target and Display are set for a reference: the template that it
	// points to and the attribute that shows the referenced record.
	Target  string
	Display string
}
