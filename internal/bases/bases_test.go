package bases

import (
	"errors"
	"strings"
	"testing"
)

func numValue(text string) Value { return Value{Kind: "number", Text: text} }

func evaluateQuery(t *testing.T, text string, rows []Row, options PageOptions) (*Query, Page) {
	t.Helper()
	query, err := Parse(text)
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	page, err := query.Page(query.Evaluate(rows), options)
	if err != nil {
		t.Fatalf("page %q: %v", text, err)
	}
	return query, page
}

func makeRows() []Row {
	return []Row{
		{Path: "Systems/FCD/data-loader.md", FileID: "id-loader", Title: "Data Loader", Revision: "rev1",
			Values: map[string]Value{"name": {Kind: "string", Text: "data-loader"}, "type": {Kind: "string", Text: "microservice"},
				"language": {Kind: "string", Text: "Java"}, "database": {Kind: "string", Text: "PostgreSQL"},
				"rps": numValue("40000"), "status": {Kind: "string", Text: "production"},
				"review_on": {Kind: "date", Text: "2028-02-29"}}},
		{Path: "Systems/FCD/composite-builder.md", FileID: "id-builder", Title: "Composite Builder", Revision: "rev2",
			Values: map[string]Value{"name": {Kind: "string", Text: "composite-builder"}, "type": {Kind: "string", Text: "microservice"},
				"language": {Kind: "string", Text: "Java"}, "database": {Kind: "string", Text: "Oracle"},
				"rps": numValue("15000"), "status": {Kind: "string", Text: "production"}}},
		{Path: "Systems/FCD/outbox-publisher.md", FileID: "id-outbox", Title: "Outbox Publisher", Revision: "rev3",
			Values: map[string]Value{"name": {Kind: "string", Text: "outbox-publisher"}, "type": {Kind: "string", Text: "microservice"},
				"language": {Kind: "string", Text: "Go"}, "database": {Kind: "string", Text: "PostgreSQL"},
				"rps": numValue("8000"), "status": {Kind: "string", Text: "development"}}},
		{Path: "Systems/FCD/API.md", FileID: "id-api", Title: "FCD API", Revision: "rev4",
			Values: map[string]Value{"type": {Kind: "string", Text: "api"}, "status": {Kind: "string", Text: "production"}}},
	}
}

func TestFCDRegistryQuery(t *testing.T) {
	text := "FROM \"Systems/FCD\"\nWHERE type = \"microservice\"\n  AND status = \"production\"\nSELECT name, language, database, rps\nORDER BY rps DESC"
	query, page := evaluateQuery(t, text, makeRows(), PageOptions{})
	if page.View.Type != "TABLE" || len(page.Rows) != 2 {
		t.Fatalf("rows: %+v view: %+v", page.Rows, page.View)
	}
	if page.Rows[0].Values[0].Text != "data-loader" || page.Rows[1].Values[0].Text != "composite-builder" {
		t.Fatalf("order: %+v", page.Rows)
	}
	if query.Scope() != "Systems/FCD" || len(query.Columns()) != 4 || !query.Columns()[0].Editable ||
		query.Columns()[0].Label != "name" || query.Columns()[1].Label != "language" {
		t.Fatalf("columns: %+v scope: %q", query.Columns(), query.Scope())
	}
}

func TestTypedValuesListsEscapingAndQuotedKeys(t *testing.T) {
	rows := []Row{{Path: "Note.md", Title: "Note", Revision: "r", Values: map[string]Value{
		"type":            {Kind: "string", Text: "microservice"},
		"rps":             numValue("40000"),
		"code":            {Kind: "string", Text: "0042"},
		"enabled":         {Kind: "boolean", Text: "false"},
		"tags":            ListValue([]Value{{Kind: "string", Text: "api"}, {Kind: "string", Text: "java"}}),
		"Команда проекта": {Kind: "string", Text: "Ядро"},
		"zero":            numValue("0"),
		"empty":           {Kind: "string", Text: ""},
		"review_on":       {Kind: "date", Text: "2028-02-29"},
	}}}
	_, page := evaluateQuery(t, `FROM "." WHERE ["Команда проекта"] = "Ядро" AND review_on > DATE "2028-02-29" SELECT type`, rows, PageOptions{})
	if len(page.Rows) != 0 {
		t.Fatalf("date greater than should fail: %+v", page.Rows)
	}
	text := `FROM "." WHERE ["Команда проекта"] = "Ядро" AND code = "0042" AND enabled = false AND rps >= 40000 AND review_on = DATE "2028-02-29" SELECT type, rps, code, enabled, tags, zero, empty, ["Команда проекта"]`
	_, page = evaluateQuery(t, text, rows, PageOptions{})
	if len(page.Rows) != 1 {
		t.Fatalf("rows: %+v", page.Rows)
	}
	values := page.Rows[0].Values
	if values[0].Kind != "string" || values[1].Text != "40000" || values[2].Text != "0042" ||
		values[3].Kind != "boolean" || values[3].Text != "false" || values[4].Kind != "list" || len(values[4].Items) != 2 ||
		values[5].Text != "0" || values[6].Kind != "string" || values[7].Text != "Ядро" {
		t.Fatalf("values: %+v", values)
	}
	q, err := Parse(`FROM "." WHERE type = "x\"; DROP TABLE files; --" SELECT type`)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := q.Page(q.Evaluate(rows), PageOptions{})
	if len(p.Rows) != 0 {
		t.Fatalf("literal should compare as text: %+v", p.Rows)
	}
	q2, _ := Parse(`FROM "." WHERE missing != "x" SELECT type`)
	p2, _ := q2.Page(q2.Evaluate(rows), PageOptions{})
	if len(p2.Rows) != 0 {
		t.Fatalf("missing passed !=: %+v", p2.Rows)
	}
}

func TestSortingMixedTypesAndNullsLast(t *testing.T) {
	rows := []Row{
		{Path: "d.md", Values: map[string]Value{"rps": numValue("8000")}},
		{Path: "a.md", Values: map[string]Value{"rps": numValue("40000")}},
		{Path: "c.md", Values: map[string]Value{"rps": numValue("8000")}},
		{Path: "b.md", Values: map[string]Value{"rps": {Kind: "string", Text: "9000"}}},
		{Path: "e.md", Values: map[string]Value{"rps": NullValue()}},
	}
	_, page := evaluateQuery(t, `FROM "." WHERE rps >= 8000 SELECT rps ORDER BY rps DESC`, rows, PageOptions{})
	if len(page.Rows) != 3 {
		t.Fatalf("filtered rows: %+v", page.Rows)
	}
	got := []string{}
	for _, row := range page.Rows {
		got = append(got, row.Path)
	}
	if strings.Join(got, ",") != "a.md,c.md,d.md" {
		t.Fatalf("DESC order: %v", got)
	}
	_, page = evaluateQuery(t, `FROM "." SELECT rps ORDER BY rps DESC`, rows, PageOptions{})
	if page.Rows[len(page.Rows)-1].Path != "e.md" {
		t.Fatalf("empty not last in DESC: %+v", page.Rows)
	}
	// Mixed-type ASC order is numbers, dates, strings, booleans.
	mixed := []Row{
		{Path: "bool.md", Values: map[string]Value{"v": {Kind: "boolean", Text: "false"}}},
		{Path: "str.md", Values: map[string]Value{"v": {Kind: "string", Text: "9"}}},
		{Path: "date.md", Values: map[string]Value{"v": {Kind: "date", Text: "2028-01-01"}}},
		{Path: "num.md", Values: map[string]Value{"v": numValue("1")}},
	}
	_, page = evaluateQuery(t, `FROM "." SELECT v ORDER BY v ASC`, mixed, PageOptions{})
	got = got[:0]
	for _, row := range page.Rows {
		got = append(got, row.Path)
	}
	if strings.Join(got, ",") != "num.md,date.md,str.md,bool.md" {
		t.Fatalf("mixed ASC order: %v", got)
	}
	_, page = evaluateQuery(t, `FROM "." SELECT v ORDER BY v DESC`, mixed, PageOptions{})
	got = got[:0]
	for _, row := range page.Rows {
		got = append(got, row.Path)
	}
	if strings.Join(got, ",") != "bool.md,str.md,date.md,num.md" {
		t.Fatalf("mixed DESC order: %v", got)
	}
}

func TestFormulasAliasesAndLocalErrors(t *testing.T) {
	rows := makeRows()
	rows[0].Values["replicas"] = numValue("2")
	rows[1].Values["replicas"] = numValue("0")
	rows[2].Values["replicas"] = Value{Kind: "string", Text: "3"}
	text := `FROM "Systems/FCD" WHERE type = "microservice" SELECT name AS "Микросервис", rps * 60 AS rpm, rps / replicas AS per_replica ORDER BY rpm DESC`
	query, page := evaluateQuery(t, text, rows, PageOptions{})
	if len(page.Rows) != 3 {
		t.Fatalf("rows: %+v", page.Rows)
	}
	if query.Columns()[0].Key != "name" || query.Columns()[0].Label != "Микросервис" || !query.Columns()[0].Editable ||
		query.Columns()[1].Label != "rpm" || query.Columns()[1].Editable || !query.Columns()[2].Computed ||
		!query.HasDirectColumn("name") || query.HasDirectColumn("rpm") {
		t.Fatalf("columns: %+v", query.Columns())
	}
	if page.Rows[0].Values[0].Text != "data-loader" || page.Rows[0].Values[1].Text != "2400000" ||
		page.Rows[1].Values[1].Text != "900000" || page.Rows[2].Values[1].Text != "480000" {
		t.Fatalf("formula order/values: %+v", page.Rows)
	}
	byName := map[string]OutputRow{}
	for _, row := range page.Rows {
		byName[row.Values[0].Text] = row
	}
	if cell := byName["data-loader"].Values[2]; cell.Kind != "number" || cell.Text != "20000" {
		t.Fatalf("division: %+v", cell)
	}
	if cell := byName["composite-builder"].Values[2]; cell.Kind != "error" || cell.Code != "DIVISION_BY_ZERO" || cell.Message == "" {
		t.Fatalf("zero division: %+v", cell)
	}
	if cell := byName["outbox-publisher"].Values[2]; cell.Kind != "error" || cell.Code != "NOT_NUMBER" {
		t.Fatalf("string divisor: %+v", cell)
	}
	bigQuery, err := Parse(`FROM "." SELECT 9007199254740993 + 1 AS big, -2 + 3 * 4 AS prec, (1 + 2) * 3 AS paren, 1 / 3 AS third`)
	if err != nil {
		t.Fatal(err)
	}
	bigPage, _ := bigQuery.Page(bigQuery.Evaluate(makeRows()), PageOptions{})
	values := bigPage.Rows[0].Values
	if values[0].Text != "9007199254740994" || values[1].Text != "10" || values[2].Text != "9" || !strings.HasPrefix(values[3].Text, "0.333333333333") {
		t.Fatalf("arithmetic: %+v", values)
	}
	if _, err := Parse(`FROM "." SELECT rps + 1 AS x, missing / 0 AS y`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`FROM "." SELECT rps AS rps`,
		`FROM "." SELECT rps, rps * 2 AS rps`,
		`FROM "." WHERE name = "a" SELECT rps * 2 AS name`,
		`FROM "." SELECT rps * 2`,
		`FROM "." SELECT (rps * 2) AS rps, rps AS rps`,
	} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestGroupsTotalsAcrossPages(t *testing.T) {
	rows := []Row{
		{Path: "a.md", Values: map[string]Value{"language": {Kind: "string", Text: "Java"}, "rps": numValue("40000")}},
		{Path: "b.md", Values: map[string]Value{"language": {Kind: "string", Text: "Java"}, "rps": numValue("15000")}},
		{Path: "c.md", Values: map[string]Value{"language": {Kind: "string", Text: "Go"}, "rps": numValue("8000")}},
	}
	query, err := Parse(`FROM "." SELECT name, rps GROUP BY language ORDER BY rps DESC TOTALS COUNT(*), SUM(rps), AVG(rps)`)
	if err != nil {
		t.Fatal(err)
	}
	eval := query.Evaluate(rows)
	values := func(totals []TotalResult) string {
		parts := make([]string, len(totals))
		for i, total := range totals {
			parts[i] = total.Value.Kind + ":" + total.Value.Text
		}
		return strings.Join(parts, ",")
	}
	if len(eval.totals) != 3 || values(eval.totals) != "number:3,number:63000,number:21000" {
		t.Fatalf("global totals: %s", values(eval.totals))
	}
	page, err := query.Page(eval, PageOptions{Kind: "table", Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Groups) != 2 || page.Groups[0].Value.Text != "Go" || page.Groups[0].Count != 1 ||
		values(page.Groups[0].Totals) != "number:1,number:8000,number:8000" ||
		page.Groups[1].Value.Text != "Java" || page.Groups[1].Count != 2 ||
		values(page.Groups[1].Totals) != "number:2,number:55000,number:27500" {
		t.Fatalf("groups: %+v", page.Groups)
	}
	if values(page.Totals) != "number:3,number:63000,number:21000" {
		t.Fatalf("page global totals: %s", values(page.Totals))
	}
	mixed := []Row{
		{Path: "z.md", Values: map[string]Value{"rps": numValue("0")}},
		{Path: "n.md", Values: map[string]Value{"rps": NullValue()}},
		{Path: "s.md", Values: map[string]Value{"rps": {Kind: "string", Text: "15"}}},
	}
	q2, err := Parse(`FROM "." SELECT rps GROUP BY language TOTALS COUNT(*), COUNT(rps), SUM(rps), AVG(rps)`)
	if err != nil {
		t.Fatal(err)
	}
	page2, _ := q2.Page(q2.Evaluate(mixed), PageOptions{})
	if len(page2.Groups) != 1 || page2.Groups[0].Value.Kind != "null" || page2.Groups[0].Count != 3 {
		t.Fatalf("missing group: %+v", page2.Groups)
	}
	groupTotals := page2.Groups[0].Totals
	if groupTotals[0].Value.Text != "3" || groupTotals[1].Value.Text != "2" ||
		groupTotals[2].Value.Text != "0" || !groupTotals[2].Partial || groupTotals[2].Skipped != 1 ||
		groupTotals[3].Value.Text != "0" || !groupTotals[3].Partial {
		t.Fatalf("mixed totals: %+v", groupTotals)
	}
	q3, _ := Parse(`FROM "." WHERE rps != 0 SELECT rps GROUP BY language TOTALS SUM(rps), AVG(rps)`)
	page3, _ := q3.Page(q3.Evaluate(mixed), PageOptions{})
	if len(page3.Rows) != 0 || len(page3.Groups) != 0 {
		t.Fatalf("!= must reject null/string: %+v", page3)
	}
	q4, _ := Parse(`FROM "." SELECT rps TOTALS SUM(rps), AVG(rps), COUNT(*)`)
	emptyPage, _ := q4.Page(q4.Evaluate([]Row{}), PageOptions{})
	if emptyPage.Totals[0].Value.Kind != "null" || emptyPage.Totals[1].Value.Kind != "null" || emptyPage.Totals[2].Value.Text != "0" {
		t.Fatalf("empty totals: %+v", emptyPage.Totals)
	}
	eval5 := q4.Evaluate(mixed[1:])
	if eval5.totals[0].Value.Kind != "null" || eval5.totals[1].Value.Kind != "null" {
		t.Fatalf("numeric totals should be absent: %+v", eval5.totals)
	}
	// Nonterminating formula values are sorted exactly by rational value.
	exact := []Row{
		{Path: "z.md", Values: map[string]Value{"rps": numValue("1"), "replicas": numValue("3")}},
		{Path: "a.md", Values: map[string]Value{"rps": numValue("1"), "replicas": numValue("2")}},
	}
	qExact, err := Parse(`FROM "." SELECT rps / replicas AS q ORDER BY q DESC`)
	if err != nil {
		t.Fatal(err)
	}
	pExact, _ := qExact.Page(qExact.Evaluate(exact), PageOptions{})
	if pExact.Rows[0].Path != "a.md" || pExact.Rows[1].Path != "z.md" {
		t.Fatalf("rational sort: %+v", pExact.Rows)
	}
}

func TestGroupedTablePaginationLimitsRowsNotTotals(t *testing.T) {
	rows := make([]Row, 0, 150)
	for i := 0; i < 150; i++ {
		rows = append(rows, Row{Path: "Note-" + string(rune('A'+i/26)) + string(rune('A'+i%26)) + ".md",
			Values: map[string]Value{"language": {Kind: "string", Text: "Java"}, "rps": numValue("10")}})
	}
	rows = append(rows, Row{Path: "Z.md", Values: map[string]Value{"language": {Kind: "string", Text: "Go"}, "rps": numValue("20")}})
	query, err := Parse(`FROM "." SELECT rps GROUP BY language TOTALS COUNT(*), SUM(rps)`)
	if err != nil {
		t.Fatal(err)
	}
	eval := query.Evaluate(rows)
	page, err := query.Page(eval, PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextOffset != 100 || len(page.Groups) != 2 || page.Groups[0].Count != 1 ||
		page.Groups[1].Count != 150 || len(page.Groups[1].Rows) != 99 || !page.Groups[1].HasMore ||
		page.Groups[1].Totals[0].Value.Text != "150" {
		t.Fatalf("page1: %+v", page.Groups)
	}
	if page.Totals[0].Value.Text != "151" || page.Totals[1].Value.Text != "1520" {
		t.Fatalf("global totals page1: %+v", page.Totals)
	}
	page2, err := query.Page(eval, PageOptions{Kind: "table", Offset: page.NextOffset})
	if err != nil {
		t.Fatal(err)
	}
	if page2.HasMore || len(page2.Groups) != 1 || len(page2.Groups[0].Rows) != 51 || page2.Groups[0].Count != 150 {
		t.Fatalf("page2: %+v", page2.Groups)
	}
	if page2.Totals[0].Value.Text != "151" {
		t.Fatalf("global totals page2: %+v", page2.Totals)
	}
}

func TestSyntaxLimitsAndScopes(t *testing.T) {
	cases := []struct {
		query string
		code  string
	}{
		{`FROM "Systems/FCD" SELECT COUNT(rps)`, CodeSyntax},
		{`FROM "Systems/FCD" SELECT rps; SELECT name`, CodeSyntax},
		{`FROM "Systems/FCD" WHERE rps = SELECT rps`, CodeSyntax},
		{`FROM "Systems/FCD" WHERE rps == 1 SELECT rps`, CodeSyntax},
		{`FROM "Systems/FCD" WHERE rps = "unterminated SELECT rps`, CodeSyntax},
		{`FROM "/abs" SELECT rps`, CodeScope},
		{`FROM "Systems/../FCD" SELECT rps`, CodeScope},
		{`FROM "Systems\\FCD" SELECT rps`, CodeScope},
		{`FROM "Systems/FCD" SELECT rps`, ""},
	}
	for _, test := range cases {
		_, err := Parse(test.query)
		if test.code == "" {
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", test.query, err)
			}
			continue
		}
		var typed *Error
		if !errors.As(err, &typed) || typed.Code != test.code || typed.Line < 1 || typed.Column < 1 {
			t.Fatalf("query %q: want %s with position, got %#v", test.query, test.code, err)
		}
	}
	if _, err := Parse(strings.Repeat(" ", MaxQueryBytes+1) + `FROM "." SELECT rps`); err == nil {
		t.Fatal("oversized query accepted")
	}
	columns := make([]string, 0, MaxColumns+1)
	for i := 0; i <= MaxColumns; i++ {
		columns = append(columns, "f"+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	if _, err := Parse(`FROM "." SELECT ` + strings.Join(columns, ", ")); err == nil {
		t.Fatal("too many columns accepted")
	}
	deep := strings.Repeat("(", MaxExprDepth+1) + "rps" + strings.Repeat(")", MaxExprDepth+1)
	if _, err := Parse(`FROM "." SELECT ` + deep + ` AS x`); err == nil {
		t.Fatal("deep expression accepted")
	}
	huge := strings.Builder{}
	huge.WriteString(`FROM "." SELECT `)
	for i := 0; i < MaxExprNodes; i++ {
		if i > 0 {
			huge.WriteString(" + ")
		}
		huge.WriteString("1")
	}
	huge.WriteString(" AS total")
	if _, err := Parse(huge.String()); err == nil {
		t.Fatal("too many expression nodes accepted")
	}
	unknown := make([]string, 0, MaxKeys+1)
	for i := 0; i <= MaxKeys; i++ {
		unknown = append(unknown, "k"+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	if _, err := Parse(`FROM "." SELECT ` + strings.Join(unknown, ", ")); err == nil {
		t.Fatal("too many keys accepted")
	}
}

func TestRoundTripAllViewsAndDefinitionValidation(t *testing.T) {
	queries := []string{
		`FROM "Systems/FCD" WHERE type = "microservice" AND rps >= 100 SELECT name AS "Микросервис", rps * 60 AS rpm GROUP BY language ORDER BY rpm DESC, name ASC TOTALS COUNT(*), SUM(rps), AVG(rpm) VIEW TABLE`,
		`FROM "Systems/FCD" SELECT name, status VIEW KANBAN BY status`,
		`FROM "Systems/FCD" SELECT name, review_on VIEW CALENDAR BY review_on`,
		`FROM "Systems/FCD" SELECT name, rps VIEW GALLERY`,
		`FROM "." SELECT ["service name"] AS "Сервис", ["rps"] * 2 AS doubled VIEW GALLERY`,
	}
	for _, text := range queries {
		query, err := Parse(text)
		if err != nil {
			t.Fatalf("parse %q: %v", text, err)
		}
		printed := query.Format()
		again, err := Parse(printed)
		if err != nil {
			t.Fatalf("reparse printed %q: %v", printed, err)
		}
		if again.Format() != printed {
			t.Fatalf("roundtrip changed:\n%s\n%s", printed, again.Format())
		}
		fromDef, err := ParseDefinition(query.Def)
		if err != nil {
			t.Fatalf("definition roundtrip: %v", err)
		}
		if fromDef.Format() != printed {
			t.Fatalf("definition roundtrip changed:\n%s\n%s", printed, fromDef.Format())
		}
	}
	for _, bad := range []string{
		`FROM "." SELECT rps VIEW KANBAN`,
		`FROM "." SELECT rps VIEW CALENDAR`,
		`FROM "." SELECT rps VIEW TABLE BY status`,
		`FROM "." SELECT rps * AS x`,
		`FROM "." SELECT rps TOTALS SUM(*)`,
		`FROM "." WHERE rps = DATE "2027-02-29" SELECT rps`,
	} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestKanbanCalendarGalleryAndDiagnostics(t *testing.T) {
	rows := makeRows()
	rows[2].Values["note"] = Value{Kind: "error", Code: "unsupported_object"}
	rows = append(rows, Row{Path: "Bad.md", HeaderErr: true, Values: map[string]Value{"name": {Kind: "string", Text: "random"}}})
	rows = append(rows, Row{Path: "MissingStatus.md", Values: map[string]Value{
		"type": {Kind: "string", Text: "microservice"}, "name": {Kind: "string", Text: "no-status"}}})
	if _, err := Parse(`FROM "." WHERE type IN "x" SELECT name`); err == nil {
		t.Fatal("IN must be rejected")
	}
	kanbanQuery, err := Parse(`FROM "." WHERE type = "microservice" SELECT name, status VIEW KANBAN BY status`)
	if err != nil {
		t.Fatal(err)
	}
	kanbanPage, err := kanbanQuery.Page(kanbanQuery.Evaluate(rows), PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]int{}
	for _, column := range kanbanPage.Kanban {
		titles[column.Title] = column.Count
	}
	if len(kanbanPage.Kanban) != 3 || titles["production"] != 2 || titles["development"] != 1 || titles["Без значения"] != 1 {
		t.Fatalf("kanban counts: %+v columns: %+v", titles, kanbanPage.Kanban)
	}
	// Kanban pagination cursor targets one column and keeps its full count.
	for _, column := range kanbanPage.Kanban {
		if column.Title == "production" {
			columnPage, err := kanbanQuery.Page(kanbanQuery.Evaluate(rows), PageOptions{Kind: "kanban", Target: column.Key, Offset: 1})
			if err != nil || len(columnPage.Kanban) != 1 || len(columnPage.Kanban[0].Rows) != 1 || columnPage.Kanban[0].Count != 2 {
				t.Fatalf("kanban cursor page: %+v %v", columnPage.Kanban, err)
			}
		}
	}
	calendarRows := []Row{
		{Path: "a.md", Values: map[string]Value{"name": {Kind: "string", Text: "Leap"}, "review_on": {Kind: "date", Text: "2028-02-29"}}},
		{Path: "b.md", Values: map[string]Value{"name": {Kind: "string", Text: "Invalid"}, "review_on": {Kind: "string", Text: "2027-02-29"}}},
		{Path: "c.md", Values: map[string]Value{"name": {Kind: "string", Text: "Missing"}}},
	}
	calQuery, err := Parse(`FROM "." SELECT name, review_on TOTALS COUNT(*) VIEW CALENDAR BY review_on`)
	if err != nil {
		t.Fatal(err)
	}
	calPage, err := calQuery.Page(calQuery.Evaluate(calendarRows), PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if calPage.Calendar == nil || calPage.Calendar.Month != "2028-02" || len(calPage.Calendar.Days) != 1 ||
		calPage.Calendar.Days[0].Date != "2028-02-29" || len(calPage.Calendar.Days[0].Rows) != 1 {
		t.Fatalf("calendar month: %+v", calPage.Calendar)
	}
	if len(calPage.Calendar.NoDate) != 2 || !calPage.Calendar.NoDate[0].Invalid ||
		calPage.Calendar.NoDate[0].Reason != "INVALID_DATE" || calPage.Calendar.NoDate[1].Invalid {
		t.Fatalf("calendar no-date: %+v", calPage.Calendar.NoDate)
	}
	if calPage.Totals[0].Value.Text != "3" {
		t.Fatalf("calendar totals: %+v", calPage.Totals)
	}
	calMonth, err := calQuery.Page(calQuery.Evaluate(calendarRows), PageOptions{Kind: "month", Target: "2028-02"})
	if err != nil || calMonth.Calendar == nil || len(calMonth.Calendar.Days) != 1 {
		t.Fatalf("month navigation: %+v %v", calMonth.Calendar, err)
	}
	galleryQuery, err := Parse(`FROM "." SELECT name, rps VIEW GALLERY`)
	if err != nil {
		t.Fatal(err)
	}
	gallery, err := galleryQuery.Page(galleryQuery.Evaluate(makeRows()), PageOptions{})
	if err != nil || len(gallery.Rows) != 4 || gallery.View.Type != "GALLERY" {
		t.Fatalf("gallery: %+v %v", gallery, err)
	}
	diagQuery, err := Parse(`FROM "." WHERE status = "production" SELECT name`)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := diagQuery.Page(diagQuery.Evaluate(rows), PageOptions{})
	if page.IssueCount != 2 || len(page.Diagnostics) != 2 {
		t.Fatalf("diagnostics were filtered away: %+v", page.Diagnostics)
	}
	for _, row := range page.Rows {
		if row.Path == "Bad.md" || row.Path == "Systems/FCD/outbox-publisher.md" || row.Path == "MissingStatus.md" {
			t.Fatalf("invalid row passed filter: %+v", row)
		}
	}
}
