// Package bases implements the pure Atlas Bases query language: parsing,
// validation, canonical printing, type-aware comparisons, formulas, grouping,
// totals and page/layout assembly. It performs no I/O.
package bases

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

const (
	MaxQueryBytes   = 16 * 1024
	MaxColumns      = 64
	MaxKeys         = 128
	MaxExprNodes    = 512
	MaxExprDepth    = 16
	PageLimit       = 100
	MaxDataBytes    = 32 * 1024 * 1024
	maxNumberBits   = 4096
	DefaultViewName = "TABLE"
)

// Stable error codes exposed through the bridge and diagnostics.
const (
	CodeSyntax = "BASES_SYNTAX"
	CodeLimit  = "BASES_LIMIT"
	CodeScope  = "BASES_SCOPE"
	CodeValue  = "BASES_VALUE"
	CodeCursor = "BASES_CURSOR"
)

// Error is a language or validation error. Line and Column are 1-based when
// the error comes from query text; structured Definition errors use zero.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s (%d:%d)", e.Message, e.Line, e.Column)
	}
	return e.Message
}

func syntaxError(line, column int, format string, args ...any) *Error {
	return &Error{Code: CodeSyntax, Message: fmt.Sprintf(format, args...), Line: line, Column: column}
}

func limitError(line, column int, format string, args ...any) *Error {
	return &Error{Code: CodeLimit, Message: fmt.Sprintf(format, args...), Line: line, Column: column}
}

func scopeError(line, column int, format string, args ...any) *Error {
	return &Error{Code: CodeScope, Message: fmt.Sprintf(format, args...), Line: line, Column: column}
}

func valueError(line, column int, format string, args ...any) *Error {
	return &Error{Code: CodeValue, Message: fmt.Sprintf(format, args...), Line: line, Column: column}
}

var ErrCursorExpired = errors.New("bases cursor expired")

// Definition is the structured, serializable form of one atlas-query block.
type Definition struct {
	From    string      `json:"from"`
	Where   []Condition `json:"where,omitempty"`
	Select  []Column    `json:"select"`
	GroupBy string      `json:"groupBy,omitempty"`
	OrderBy []Order     `json:"orderBy,omitempty"`
	Totals  []Total     `json:"totals,omitempty"`
	View    View        `json:"view"`
}

type Condition struct {
	Field string  `json:"field"`
	Op    string  `json:"op"`
	Value Literal `json:"value"`
}

type Literal struct {
	Kind string `json:"kind"` // string | number | boolean | date
	Text string `json:"text"`
}

type Column struct {
	Field   string `json:"field,omitempty"`   // direct source property
	Formula string `json:"formula,omitempty"` // arithmetic expression
	Name    string `json:"name,omitempty"`    // unique result key for a formula
	Label   string `json:"label,omitempty"`   // display label for a direct property
}

type Order struct {
	Key  string `json:"key"`
	Desc bool   `json:"desc,omitempty"`
}

type Total struct {
	Func string `json:"func"` // SUM | COUNT | AVG
	Key  string `json:"key,omitempty"`
	Star bool   `json:"star,omitempty"`
}

type View struct {
	Type  string `json:"type"` // TABLE | KANBAN | CALENDAR | GALLERY
	Field string `json:"field,omitempty"`
}

// Value is a typed cell value transported through the bridge. Numbers use
// canonical decimal text so large integers never pass through JavaScript
// floating point. Error cells carry a stable Code and a localized Message.
type Value struct {
	Kind    string  `json:"kind"` // null | string | number | boolean | date | list | error
	Text    string  `json:"text,omitempty"`
	Items   []Value `json:"items,omitempty"`
	Code    string  `json:"code,omitempty"`
	Message string  `json:"message,omitempty"`
}

func NullValue() Value { return Value{Kind: "null"} }

func ErrorValue(code, message string) Value {
	return Value{Kind: "error", Code: code, Message: message}
}

func ListValue(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{Kind: "list", Items: items}
}

// Present reports whether a cell holds a value for COUNT and presence checks.
// Zero, false and an empty string are present; absent, null and errors are not.
func (v Value) Present() bool {
	return v.Kind != "" && v.Kind != "null" && v.Kind != "error"
}

func (v Value) scalar() bool {
	switch v.Kind {
	case "string", "number", "boolean", "date":
		return true
	default:
		return false
	}
}

func (v Value) compareKey() (string, bool) {
	if !v.scalar() {
		return "", false
	}
	return v.Kind + "\x00" + v.Text, true
}

// Row is one source document passed to evaluation.
type Row struct {
	FileID      string           `json:"fileId,omitempty"`
	Path        string           `json:"path"`
	Title       string           `json:"title"`
	Revision    string           `json:"revision"`
	PathOrder   string           `json:"-"`
	Values      map[string]Value `json:"-"`
	HeaderErr   bool             `json:"headerError,omitempty"`
	FieldErrors int              `json:"-"`
	Group       *Value           `json:"group,omitempty"`
}

// OutputRow is a materialized row with selected values in column order.
type OutputRow struct {
	FileID   string  `json:"fileId,omitempty"`
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Revision string  `json:"revision"`
	Values   []Value `json:"values"`
	Group    *Value  `json:"group,omitempty"`
}

type ColumnMeta struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Computed bool   `json:"computed"`
	Editable bool   `json:"editable"`
}

type Diagnostic struct {
	Path    string `json:"path"`
	Key     string `json:"key,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type TotalResult struct {
	Func    string `json:"func"`
	Key     string `json:"key,omitempty"`
	Star    bool   `json:"star,omitempty"`
	Value   Value  `json:"value"`
	Partial bool   `json:"partial,omitempty"`
	Skipped int    `json:"skipped,omitempty"`
}

type Group struct {
	Value      Value         `json:"value"`
	Key        string        `json:"key"`
	Rows       []OutputRow   `json:"rows"`
	Count      int           `json:"count"`
	Totals     []TotalResult `json:"totals,omitempty"`
	HasMore    bool          `json:"hasMore,omitempty"`
	NextOffset int           `json:"nextOffset,omitempty"`
}

type KanbanColumn struct {
	Key        string      `json:"key"`
	Value      Value       `json:"value"`
	Title      string      `json:"title"`
	Rows       []OutputRow `json:"rows"`
	Count      int         `json:"count"`
	HasMore    bool        `json:"hasMore,omitempty"`
	NextOffset int         `json:"nextOffset,omitempty"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

type CalendarDay struct {
	Date string      `json:"date"`
	Rows []OutputRow `json:"rows"`
}

type CalendarNoDate struct {
	Row     OutputRow `json:"row"`
	Value   Value     `json:"value"`
	Invalid bool      `json:"invalid,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

type CalendarPage struct {
	Month            string           `json:"month"`
	Days             []CalendarDay    `json:"days"`
	HasMore          bool             `json:"hasMore,omitempty"`
	NextOffset       int              `json:"nextOffset,omitempty"`
	MonthCount       int              `json:"monthCount"`
	NoDate           []CalendarNoDate `json:"noDate"`
	NoDateCount      int              `json:"noDateCount"`
	NoDateHasMore    bool             `json:"noDateHasMore,omitempty"`
	NoDateNextOffset int              `json:"noDateNextOffset,omitempty"`
	NoDateComplete   bool             `json:"noDateComplete,omitempty"`
	NextCursor       string           `json:"nextCursor,omitempty"`
	NoDateNextCursor string           `json:"noDateNextCursor,omitempty"`
}

// PageOptions is decoded from an opaque bridge cursor by index.Service.
type PageOptions struct {
	Kind   string // "" (initial), table, gallery, kanban, month, nodate
	Target string // kanban column key or calendar month
	Offset int
	Month  string // requested initial calendar month, YYYY-MM
}

type Page struct {
	View        View           `json:"view"`
	Columns     []ColumnMeta   `json:"columns"`
	Rows        []OutputRow    `json:"rows"`
	Groups      []Group        `json:"groups,omitempty"`
	Totals      []TotalResult  `json:"totals,omitempty"`
	Diagnostics []Diagnostic   `json:"diagnostics"`
	IssueCount  int            `json:"issueCount"`
	TotalRows   int            `json:"totalRows"`
	HasMore     bool           `json:"hasMore,omitempty"`
	NextOffset  int            `json:"nextOffset,omitempty"`
	Kanban      []KanbanColumn `json:"kanban,omitempty"`
	Calendar    *CalendarPage  `json:"calendar,omitempty"`
	Target      string         `json:"target,omitempty"`
	CursorKind  string         `json:"cursorKind,omitempty"`
	NextCursor  string         `json:"nextCursor,omitempty"`
}

// Query is a fully validated and compiled atlas-query definition.
type Query struct {
	Def          Definition
	conditions   []compiledCondition
	columns      []compiledColumn
	groupBy      string
	order        []compiledOrder
	totals       []compiledTotal
	viewType     string
	viewField    string
	formulaNames map[string]struct{}
	sourceFields map[string]struct{}
	allKeys      map[string]struct{}
}

type compiledCondition struct {
	field   string
	op      string
	literal Literal
	number  *big.Rat
}

type compiledColumn struct {
	meta    ColumnMeta
	field   string
	formula *exprNode
	def     Column
}

type compiledOrder struct {
	key  string
	desc bool
}

type compiledTotal struct {
	fn   string
	key  string
	star bool
}

type exprKind uint8

const (
	exprNumber exprKind = iota
	exprField
	exprAdd
	exprSub
	exprMul
	exprDiv
	exprNeg
	exprPos
)

type exprNode struct {
	kind  exprKind
	rat   *big.Rat
	field string
	left  *exprNode
	right *exprNode
}

// Parse parses and validates query text.
func (q *Query) Format() string {
	return Format(q.Def)
}

// Scope returns the validated FROM folder (or "." for the whole vault).
func (q *Query) Scope() string { return q.Def.From }

// Columns returns metadata for selected columns in display order.
func (q *Query) Columns() []ColumnMeta {
	columns := make([]ColumnMeta, len(q.columns))
	for index, column := range q.columns {
		columns[index] = column.meta
	}
	return columns
}

// HasDirectColumn reports whether key is a directly editable source column in
// SELECT (not a computed formula or a hidden property).
func (q *Query) HasDirectColumn(key string) bool {
	for _, column := range q.columns {
		if column.formula == nil && column.field == key && column.meta.Editable {
			return true
		}
	}
	return false
}

// ValidateScope validates the relative folder syntax accepted by FROM.
func ValidateScope(value string) error {
	return validateScopePath(value, token{line: 1, col: 1})
}

// SourceFields returns every source property key the query needs.
func (q *Query) SourceFields() []string {
	keys := make([]string, 0, len(q.sourceFields))
	for key := range q.sourceFields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Format prints the canonical representation of a validated Definition.
func Format(def Definition) string {
	var out strings.Builder
	out.WriteString("FROM ")
	out.WriteString(quoteString(def.From))
	conditions := def.Where
	if len(conditions) > 0 {
		out.WriteString("\nWHERE ")
		for i, cond := range conditions {
			if i > 0 {
				out.WriteString(" AND ")
			}
			out.WriteString(formatKey(cond.Field))
			out.WriteByte(' ')
			out.WriteString(cond.Op)
			out.WriteByte(' ')
			out.WriteString(formatLiteral(cond.Value))
		}
	}
	out.WriteString("\nSELECT ")
	for i, col := range def.Select {
		if i > 0 {
			out.WriteString(", ")
		}
		if col.Formula != "" {
			out.WriteString(strings.TrimSpace(col.Formula))
			out.WriteString(" AS ")
			out.WriteString(formatKey(col.Name))
		} else {
			out.WriteString(formatKey(col.Field))
			if col.Label != "" {
				out.WriteString(" AS ")
				out.WriteString(quoteString(col.Label))
			}
		}
	}
	if def.GroupBy != "" {
		out.WriteString("\nGROUP BY ")
		out.WriteString(formatKey(def.GroupBy))
	}
	if len(def.OrderBy) > 0 {
		out.WriteString("\nORDER BY ")
		for i, order := range def.OrderBy {
			if i > 0 {
				out.WriteString(", ")
			}
			out.WriteString(formatKey(order.Key))
			if order.Desc {
				out.WriteString(" DESC")
			} else {
				out.WriteString(" ASC")
			}
		}
	}
	if len(def.Totals) > 0 {
		out.WriteString("\nTOTALS ")
		for i, total := range def.Totals {
			if i > 0 {
				out.WriteString(", ")
			}
			out.WriteString(total.Func)
			out.WriteByte('(')
			if total.Star {
				out.WriteByte('*')
			} else {
				out.WriteString(formatKey(total.Key))
			}
			out.WriteByte(')')
		}
	}
	viewType := def.View.Type
	if viewType == "" {
		viewType = DefaultViewName
	}
	out.WriteString("\nVIEW ")
	out.WriteString(viewType)
	if def.View.Field != "" {
		out.WriteString(" BY ")
		out.WriteString(formatKey(def.View.Field))
	}
	return out.String()
}

func formatLiteral(lit Literal) string {
	switch lit.Kind {
	case "number":
		return lit.Text
	case "boolean":
		return lit.Text
	case "date":
		return "DATE " + quoteString(lit.Text)
	default:
		return quoteString(lit.Text)
	}
}

func quoteString(value string) string {
	// JSON escaping matches the grammar's required double-quoted literals.
	return quoteJSON(value)
}

func formatKey(key string) string {
	if isSimpleKey(key) {
		return key
	}
	return "[" + quoteString(key) + "]"
}

// sortedKeys returns map keys in deterministic order.
func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
