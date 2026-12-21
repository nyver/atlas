package bases

import (
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrorMessage localizes stable value codes used by error cells and
// diagnostics. Unknown codes fall back to a generic unsupported-value text.
func ErrorMessage(code string) string {
	switch code {
	case "unsupported_object":
		return "Вложенные объекты не поддерживаются."
	case "unsupported_type":
		return "Тип значения не поддерживается."
	case "non_finite_number":
		return "Бесконечные и NaN числа не поддерживаются."
	case "invalid_date":
		return "Некорректная календарная дата."
	case "invalid_header":
		return "Заголовок YAML не читается."
	case "UNDEFINED":
		return "Значение отсутствует."
	case "DIVISION_BY_ZERO":
		return "Деление на ноль."
	case "MISSING_VALUE":
		return "Значение отсутствует."
	case "NOT_NUMBER":
		return "Значение не является числом."
	case "SOURCE_ERROR":
		return "Исходное значение содержит ошибку."
	case "NUMBER_LIMIT":
		return "Число превышает допустимый размер."
	default:
		return "Неподдерживаемое значение."
	}
}

func normalizeErrorValue(value Value) Value {
	if value.Kind == "error" || value.Kind == "" {
		if value.Kind == "" {
			value.Kind = "error"
		}
		if value.Message == "" {
			value.Message = ErrorMessage(value.Code)
		}
		if value.Code == "" {
			value.Code = "UNDEFINED"
		}
	}
	if value.Kind == "list" {
		for index := range value.Items {
			value.Items[index] = normalizeErrorValue(value.Items[index])
		}
	}
	return value
}

type evalRow struct {
	source   Row
	group    *Value
	groupKey string
	values   []cell
	computed map[string]cell
	order    int
}

type groupBucket struct {
	key   string
	value Value
	rows  []*evalRow
}

// Evaluation is the materialized filtered selection before pagination.
type Evaluation struct {
	query       *Query
	rows        []*evalRow
	groups      []*groupBucket
	groupTotals map[string][]TotalResult
	totals      []TotalResult
	diagnostics []Diagnostic
	issueCount  int
	columns     []ColumnMeta
}

// Evaluate filters, computes formulas, sorts, groups and totals all rows
// before any pagination happens.
func (q *Query) Evaluate(rows []Row) *Evaluation {
	eval := &Evaluation{query: q, diagnostics: []Diagnostic{}, columns: make([]ColumnMeta, len(q.columns))}
	for index, column := range q.columns {
		eval.columns[index] = column.meta
	}
	diagnosticDocs := map[string]struct{}{}
	for _, row := range rows {
		rowHasIssue := false
		if row.HeaderErr {
			eval.diagnostics = append(eval.diagnostics, Diagnostic{Path: row.Path, Code: "invalid_header",
				Message: ErrorMessage("invalid_header")})
			diagnosticDocs[row.Path] = struct{}{}
			rowHasIssue = true
		}
		for _, key := range sortedValueKeys(row.Values) {
			value := row.Values[key]
			if value.Kind == "error" {
				code := value.Code
				if code == "" {
					code = "unsupported_type"
				}
				eval.diagnostics = append(eval.diagnostics, Diagnostic{Path: row.Path, Key: key, Code: code,
					Message: ErrorMessage(code)})
				diagnosticDocs[row.Path] = struct{}{}
				rowHasIssue = true
			}
		}
		if row.FieldErrors > 0 {
			// Field errors outside the requested key plan still count as a
			// problematic document in this scope without leaking their values.
			diagnosticDocs[row.Path] = struct{}{}
			rowHasIssue = true
		}
		_ = rowHasIssue
	}
	eval.issueCount = len(diagnosticDocs)
	for _, row := range rows {
		row.Values = normalizeValueMap(row.Values)
		selected := make([]cell, len(q.columns))
		computed := make(map[string]cell)
		for index, column := range q.columns {
			if column.formula != nil {
				selected[index] = q.evalFormulaRow(column.formula, row)
				computed[column.meta.Key] = selected[index]
				continue
			}
			selected[index] = q.resolveSource(row, column.field)
		}
		if !q.matches(row) {
			continue
		}
		evalRow := &evalRow{source: row, values: selected, computed: computed, order: len(eval.rows)}
		eval.rows = append(eval.rows, evalRow)
	}

	// Sorting, optional grouping, and totals all operate on the full filtered set.
	if q.groupBy != "" {
		eval.buildGroups()
	} else {
		sort.SliceStable(eval.rows, func(i, j int) bool { return q.less(eval.rows[i], eval.rows[j]) })
	}
	if len(q.totals) > 0 {
		eval.totals = q.computeTotals(eval.rows)
		for _, group := range eval.groups {
			// Group totals are stored on a lightweight wrapper when paginated.
			_ = group
		}
		eval.groupTotals = make(map[string][]TotalResult, len(eval.groups))
		for _, group := range eval.groups {
			eval.groupTotals[group.key] = q.computeTotals(group.rows)
		}
	}
	return eval
}

func sortedValueKeys(values map[string]Value) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalizeValueMap(values map[string]Value) map[string]Value {
	out := make(map[string]Value, len(values))
	for key, value := range values {
		out[key] = normalizeErrorValue(value)
	}
	return out
}

func (q *Query) evalFormulaRow(node *exprNode, row Row) cell {
	if row.HeaderErr {
		return formatErrorCell("INVALID_HEADER", ErrorMessage("invalid_header"))
	}
	return evalExpression(node, normalizeValueMap(row.Values))
}

func (q *Query) resolveSource(row Row, key string) cell {
	if row.HeaderErr {
		return formatErrorCell("INVALID_HEADER", ErrorMessage("invalid_header"))
	}
	value, ok := row.Values[key]
	if !ok || value.Kind == "" {
		return cell{value: NullValue()}
	}
	value = normalizeErrorValue(value)
	return valueCell(value)
}

func (q *Query) resolveKey(row *evalRow, key string) cell {
	if _, computed := q.formulaNames[key]; computed {
		if value, ok := row.computed[key]; ok {
			return value
		}
	}
	return q.resolveSource(row.source, key)
}

func (q *Query) matches(row Row) bool {
	if len(q.conditions) == 0 {
		return true
	}
	for _, condition := range q.conditions {
		value := q.resolveSource(row, condition.field)
		if !compareCondition(value, condition) {
			return false
		}
	}
	return true
}

func compareCondition(value cell, condition compiledCondition) bool {
	v := value.value
	if !v.scalar() {
		return false
	}
	lit := condition.literal
	if v.Kind != lit.Kind {
		return false
	}
	var order int
	switch lit.Kind {
	case "number":
		left, err := parseDecimalRat(v.Text)
		if err != nil {
			return false
		}
		right := condition.number
		if right == nil {
			parsed, parseErr := parseDecimalRat(lit.Text)
			if parseErr != nil {
				return false
			}
			right = parsed
		}
		order = left.Cmp(right)
	case "boolean", "date", "string":
		order = strings.Compare(v.Text, lit.Text)
	default:
		return false
	}
	switch condition.op {
	case "=":
		return order == 0
	case "!=":
		return order != 0
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	case ">=":
		return order >= 0
	default:
		return false
	}
}

func (q *Query) less(left, right *evalRow) bool {
	for _, order := range q.order {
		cmp := compareOrderCells(q.resolveKey(left, order.key), q.resolveKey(right, order.key), order.desc)
		if cmp != 0 {
			return cmp < 0
		}
	}
	return left.source.Path < right.source.Path
}

// compareOrderCells implements mixed-type ordering. Empty and unsortable cells
// always sort last, in both ASC and DESC directions.
func compareOrderCells(left, right cell, desc bool) int {
	leftUnsortable := !left.value.scalar()
	rightUnsortable := !right.value.scalar()
	if leftUnsortable || rightUnsortable {
		if leftUnsortable && rightUnsortable {
			return 0
		}
		if leftUnsortable {
			return 1
		}
		return -1
	}
	leftRank := typeRank(left.value.Kind, desc)
	rightRank := typeRank(right.value.Kind, desc)
	if leftRank != rightRank {
		if leftRank < rightRank {
			return -1
		}
		return 1
	}
	cmp := 0
	switch left.value.Kind {
	case "number":
		leftRat, leftErr := parseDecimalRat(left.value.Text)
		rightRat, rightErr := parseDecimalRat(right.value.Text)
		if leftErr == nil && rightErr == nil {
			cmp = leftRat.Cmp(rightRat)
		} else {
			cmp = strings.Compare(left.value.Text, right.value.Text)
		}
	case "boolean":
		cmp = strings.Compare(left.value.Text, right.value.Text)
	case "date", "string":
		cmp = strings.Compare(left.value.Text, right.value.Text)
	}
	if desc {
		cmp = -cmp
	}
	return cmp
}

func typeRank(kind string, desc bool) int {
	rank := 0
	switch kind {
	case "number":
		rank = 0
	case "date":
		rank = 1
	case "string":
		rank = 2
	case "boolean":
		rank = 3
	default:
		rank = 4
	}
	if desc {
		return 3 - rank
	}
	return rank
}

func (q *Query) compareValues(left, right Value) int {
	leftCell, rightCell := cell{value: left}, cell{value: right}
	return compareOrderCells(leftCell, rightCell, false)
}

func (eval *Evaluation) buildGroups() {
	q := eval.query
	buckets := map[string]*groupBucket{}
	var order []*groupBucket
	for _, row := range eval.rows {
		groupCell := q.resolveKey(row, q.groupBy)
		key := "missing"
		value := NullValue()
		if groupCell.value.scalar() {
			key = groupCell.value.Kind + "\x00" + groupCell.value.Text
			value = groupCell.value
		}
		bucket := buckets[key]
		if bucket == nil {
			bucket = &groupBucket{key: key, value: value}
			buckets[key] = bucket
			order = append(order, bucket)
		}
		bucket.rows = append(bucket.rows, row)
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].key == "missing" && order[j].key != "missing" {
			return false
		}
		if order[j].key == "missing" && order[i].key != "missing" {
			return true
		}
		return q.compareValues(order[i].value, order[j].value) < 0
	})
	for _, bucket := range order {
		sort.SliceStable(bucket.rows, func(i, j int) bool { return q.less(bucket.rows[i], bucket.rows[j]) })
		groupValue := bucket.value
		for _, row := range bucket.rows {
			copied := groupValue
			row.group = &copied
			row.groupKey = bucket.key
		}
	}
	eval.groups = order
}

func (q *Query) computeTotals(rows []*evalRow) []TotalResult {
	results := make([]TotalResult, 0, len(q.totals))
	for _, total := range q.totals {
		result := TotalResult{Func: total.fn, Key: total.key, Star: total.star}
		if total.fn == "COUNT" && total.star {
			result.Value = Value{Kind: "number", Text: strconv.Itoa(len(rows))}
			results = append(results, result)
			continue
		}
		if total.fn == "COUNT" {
			count := 0
			for _, row := range rows {
				value := q.resolveKey(row, total.key).value
				if value.Present() {
					count++
				}
			}
			result.Value = Value{Kind: "number", Text: strconv.Itoa(count)}
			results = append(results, result)
			continue
		}
		// SUM and AVG use only finite numeric values. Missing/null are ignored;
		// present incompatible values and error cells mark the total partial.
		sum := new(big.Rat)
		numeric := 0
		skipped := 0
		for _, row := range rows {
			value := q.resolveKey(row, total.key).value
			if value.Kind == "" || value.Kind == "null" {
				continue
			}
			if value.Kind != "number" {
				skipped++
				continue
			}
			rat, err := parseDecimalRat(value.Text)
			if err != nil {
				skipped++
				continue
			}
			if !ratLimitOK(rat) {
				result.Value = ErrorValue("NUMBER_LIMIT", ErrorMessage("NUMBER_LIMIT"))
				result.Partial = true
				result.Skipped = skipped
				goto done
			}
			sum.Add(sum, rat)
			if !ratLimitOK(sum) {
				result.Value = ErrorValue("NUMBER_LIMIT", ErrorMessage("NUMBER_LIMIT"))
				result.Partial = true
				result.Skipped = skipped
				goto done
			}
			numeric++
		}
		result.Skipped = skipped
		result.Partial = skipped > 0
		if numeric == 0 {
			result.Value = NullValue()
		} else if total.fn == "SUM" {
			result.Value = Value{Kind: "number", Text: formatDisplayRat(sum)}
		} else {
			avg := new(big.Rat).Quo(sum, new(big.Rat).SetInt64(int64(numeric)))
			if !ratLimitOK(avg) {
				result.Value = ErrorValue("NUMBER_LIMIT", ErrorMessage("NUMBER_LIMIT"))
				result.Partial = true
			} else {
				result.Value = Value{Kind: "number", Text: formatDisplayRat(avg)}
			}
		}
	done:
		results = append(results, result)
	}
	return results
}

func (eval *Evaluation) outputRow(row *evalRow) OutputRow {
	values := make([]Value, len(row.values))
	for index, value := range row.values {
		values[index] = value.value
	}
	out := OutputRow{FileID: row.source.FileID, Path: row.source.Path, Title: row.source.Title,
		Revision: row.source.Revision, Values: values}
	if row.group != nil {
		copied := *row.group
		out.Group = &copied
	}
	return out
}

// Page paginates one evaluation. The caller maps offsets onto opaque cursors
// that are bound to the definition and index generation.
func (q *Query) Page(eval *Evaluation, options PageOptions) (Page, error) {
	if options.Offset < 0 {
		return Page{}, ErrCursorExpired
	}
	page := Page{View: View{Type: q.viewType, Field: q.viewField}, Columns: eval.columns,
		Rows: []OutputRow{}, Diagnostics: eval.diagnostics, IssueCount: eval.issueCount,
		Totals: eval.totals, TotalRows: len(eval.rows)}
	if page.Diagnostics == nil {
		page.Diagnostics = []Diagnostic{}
	}
	if page.Totals == nil {
		page.Totals = []TotalResult{}
	}
	if options.Kind != "" && options.Kind != "table" && options.Kind != "gallery" &&
		options.Kind != "kanban" && options.Kind != "month" && options.Kind != "nodate" {
		return Page{}, ErrCursorExpired
	}
	switch q.viewType {
	case "KANBAN":
		return q.kanbanPage(eval, page, options)
	case "CALENDAR":
		return q.calendarPage(eval, page, options)
	default:
		return q.tablePage(eval, page, options)
	}
}

func (q *Query) tablePage(eval *Evaluation, page Page, options PageOptions) (Page, error) {
	if options.Kind != "" && options.Kind != "table" && options.Kind != "gallery" {
		return Page{}, ErrCursorExpired
	}
	total := len(eval.rows)
	if options.Offset > total {
		return Page{}, ErrCursorExpired
	}
	limit := PageLimit
	if q.groupBy == "" {
		end := min(total, options.Offset+limit)
		page.Rows = make([]OutputRow, 0, end-options.Offset)
		for _, row := range eval.rows[options.Offset:end] {
			page.Rows = append(page.Rows, eval.outputRow(row))
		}
		page.HasMore = end < total
		if page.HasMore {
			page.NextOffset = end
		}
		return page, nil
	}
	// Grouped table pages flatten groups in group order and keep each group's
	// complete count and totals even when only part of it lands on this page.
	remainingSkip := options.Offset
	remainingTake := limit
	page.Groups = []Group{}
	emitted := 0
	for _, bucket := range eval.groups {
		if remainingSkip >= len(bucket.rows) {
			remainingSkip -= len(bucket.rows)
			continue
		}
		start := remainingSkip
		remainingSkip = 0
		if remainingTake == 0 {
			break
		}
		take := min(len(bucket.rows)-start, remainingTake)
		rows := make([]OutputRow, 0, take)
		for _, row := range bucket.rows[start : start+take] {
			rows = append(rows, eval.outputRow(row))
		}
		group := Group{Value: bucket.value, Key: bucket.key, Rows: rows, Count: len(bucket.rows),
			Totals: eval.groupTotals[bucket.key]}
		if group.Totals == nil {
			group.Totals = []TotalResult{}
		}
		if start+take < len(bucket.rows) {
			group.HasMore = true
		}
		page.Groups = append(page.Groups, group)
		emitted += take
		remainingTake -= take
	}
	page.Rows = nil
	page.HasMore = options.Offset+emitted < total
	if page.HasMore {
		page.NextOffset = options.Offset + emitted
	}
	return page, nil
}

func layoutColumn(value Value) (key, title string, columnValue Value) {
	value = normalizeErrorValue(value)
	if value.scalar() {
		return value.Kind + "\x00" + value.Text, value.Text, value
	}
	return "missing", "Без значения", NullValue()
}

func (q *Query) kanbanPage(eval *Evaluation, page Page, options PageOptions) (Page, error) {
	if options.Kind != "" && options.Kind != "kanban" {
		return Page{}, ErrCursorExpired
	}
	type bucket struct {
		key   string
		value Value
		title string
		rows  []*evalRow
	}
	buckets := map[string]*bucket{}
	var ordered []*bucket
	for _, row := range eval.rows {
		key, title, value := layoutColumn(q.resolveKey(row, q.viewField).value)
		item := buckets[key]
		if item == nil {
			item = &bucket{key: key, value: value, title: title}
			buckets[key] = item
			ordered = append(ordered, item)
		}
		item.rows = append(item.rows, row)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].key == "missing" && ordered[j].key != "missing" {
			return false
		}
		if ordered[j].key == "missing" && ordered[i].key != "missing" {
			return true
		}
		return q.compareValues(ordered[i].value, ordered[j].value) < 0
	})
	if options.Kind == "kanban" {
		item := buckets[options.Target]
		if item == nil || options.Offset > len(item.rows) {
			return Page{}, ErrCursorExpired
		}
		column := makeKanbanColumn(q, eval, item.key, item.value, item.title, item.rows, options.Offset)
		page.Kanban = []KanbanColumn{column}
		page.Target = item.key
		page.CursorKind = "kanban"
		page.HasMore = column.HasMore
		page.NextOffset = column.NextOffset
		return page, nil
	}
	page.Kanban = make([]KanbanColumn, 0, len(ordered))
	for _, item := range ordered {
		page.Kanban = append(page.Kanban, makeKanbanColumn(q, eval, item.key, item.value, item.title, item.rows, 0))
	}
	page.CursorKind = "kanban"
	return page, nil
}

func makeKanbanColumn(q *Query, eval *Evaluation, key string, value Value, title string, rows []*evalRow, offset int) KanbanColumn {
	limit := PageLimit
	end := min(len(rows), offset+limit)
	out := KanbanColumn{Key: key, Value: value, Title: title, Count: len(rows),
		Rows: make([]OutputRow, 0, end-offset)}
	for _, row := range rows[offset:end] {
		out.Rows = append(out.Rows, eval.outputRow(row))
	}
	out.HasMore = end < len(rows)
	if out.HasMore {
		out.NextOffset = end
	}
	return out
}

func calendarDate(value Value) (date string, valid, dateLike bool) {
	if value.Kind == "date" {
		if validDateText(value.Text) {
			return value.Text, true, true
		}
		return "", false, true
	}
	if value.Kind != "string" {
		return "", false, false
	}
	text := strings.TrimSpace(value.Text)
	if len(text) < 10 || text[4] != '-' || text[7] != '-' {
		return "", false, false
	}
	datePart := text[:10]
	if len(datePart) == 10 {
		dateLike = true
		for index, char := range datePart {
			if index == 4 || index == 7 {
				if char != '-' {
					return "", false, false
				}
				continue
			}
			if char < '0' || char > '9' {
				return "", false, false
			}
		}
	}
	if !validDateText(datePart) {
		return "", false, true
	}
	if len(text) == 10 {
		return datePart, true, true
	}
	// Accept valid ISO date-time strings using the written calendar day without
	// applying a timezone shift.
	if text[10] != 'T' && text[10] != ' ' {
		return "", false, true
	}
	if _, err := time.Parse(time.RFC3339, strings.Replace(text, " ", "T", 1)); err == nil {
		return datePart, true, true
	}
	return "", false, true
}

type calendarEntry struct {
	row   *evalRow
	date  string
	order int
}

type noDateEntry struct {
	row     *evalRow
	value   Value
	invalid bool
	reason  string
}

func validMonth(month string) bool {
	if len(month) != 7 || month[4] != '-' {
		return false
	}
	for index, char := range month {
		if index == 4 {
			continue
		}
		if char < '0' || char > '9' {
			return false
		}
	}
	year, _ := strconv.Atoi(month[:4])
	monthNumber, _ := strconv.Atoi(month[5:])
	return year >= 1 && year <= 9999 && monthNumber >= 1 && monthNumber <= 12
}

func buildDays(q *Query, eval *Evaluation, rows []*evalRow, dates []string, offset int) ([]CalendarDay, int) {
	days := []CalendarDay{}
	if len(dates) == 0 {
		return days, 0
	}
	for index, row := range rows {
		date := dates[index]
		if len(days) != 0 && days[len(days)-1].Date == date {
			days[len(days)-1].Rows = append(days[len(days)-1].Rows, eval.outputRow(row))
			continue
		}
		days = append(days, CalendarDay{Date: date, Rows: []OutputRow{eval.outputRow(row)}})
	}
	return days, offset
}

func (q *Query) calendarPage(eval *Evaluation, page Page, options PageOptions) (Page, error) {
	if options.Kind != "" && options.Kind != "month" && options.Kind != "nodate" {
		return Page{}, ErrCursorExpired
	}
	validEntries := make([]calendarEntry, 0, len(eval.rows))
	noDate := make([]noDateEntry, 0)
	for _, row := range eval.rows {
		raw := q.resolveKey(row, q.viewField)
		value := normalizeErrorValue(raw.value)
		date, ok, dateLike := calendarDate(value)
		if ok {
			validEntries = append(validEntries, calendarEntry{row: row, date: date, order: len(validEntries)})
			continue
		}
		entry := noDateEntry{row: row, value: value}
		switch {
		case value.Kind == "" || value.Kind == "null":
			entry.value = NullValue()
		case value.Kind == "error":
			entry.invalid = true
			entry.reason = value.Code
			if entry.reason == "" {
				entry.reason = "SOURCE_ERROR"
			}
		case dateLike:
			entry.invalid = true
			entry.reason = "INVALID_DATE"
		default:
			entry.invalid = true
			entry.reason = "NOT_DATE"
		}
		noDate = append(noDate, entry)
	}
	sort.SliceStable(validEntries, func(i, j int) bool {
		if validEntries[i].date != validEntries[j].date {
			return validEntries[i].date < validEntries[j].date
		}
		return validEntries[i].order < validEntries[j].order
	})
	monthRows := func(month string) ([]*evalRow, []string) {
		rows := []*evalRow{}
		dates := []string{}
		for _, entry := range validEntries {
			if strings.HasPrefix(entry.date, month+"-") {
				rows = append(rows, entry.row)
				dates = append(dates, entry.date)
			}
		}
		return rows, dates
	}
	limit := PageLimit
	offset := options.Offset
	if offset < 0 {
		return Page{}, ErrCursorExpired
	}
	calendar := &CalendarPage{Days: []CalendarDay{}, NoDate: []CalendarNoDate{}, NoDateComplete: true}
	calendar.NoDateCount = len(noDate)
	switch options.Kind {
	case "month":
		if !validMonth(options.Target) {
			return Page{}, ErrCursorExpired
		}
		rows, dates := monthRows(options.Target)
		if offset > len(rows) {
			return Page{}, ErrCursorExpired
		}
		end := min(len(rows), offset+limit)
		calendar.Month = options.Target
		calendar.MonthCount = len(rows)
		calendar.Days, _ = buildDays(q, eval, rows[offset:end], dates[offset:end], offset)
		calendar.HasMore = end < len(rows)
		if calendar.HasMore {
			calendar.NextOffset = end
		}
		page.Calendar = calendar
		page.Target = options.Target
		page.CursorKind = "month"
		page.HasMore = calendar.HasMore
		page.NextOffset = calendar.NextOffset
		return page, nil
	case "nodate":
		if offset > len(noDate) {
			return Page{}, ErrCursorExpired
		}
		end := min(len(noDate), offset+limit)
		calendar.NoDate = make([]CalendarNoDate, 0, end-offset)
		for _, entry := range noDate[offset:end] {
			calendar.NoDate = append(calendar.NoDate, CalendarNoDate{Row: eval.outputRow(entry.row),
				Value: entry.value, Invalid: entry.invalid, Reason: entry.reason})
		}
		calendar.NoDateHasMore = end < len(noDate)
		if calendar.NoDateHasMore {
			calendar.NoDateNextOffset = end
		}
		page.Calendar = calendar
		page.CursorKind = "nodate"
		page.HasMore = calendar.NoDateHasMore
		page.NextOffset = calendar.NoDateNextOffset
		return page, nil
	}
	// Initial calendar response selects the requested valid month or the earliest
	// month that actually contains dates, so a sparse vault opens on real data.
	month := ""
	if validMonth(options.Month) {
		month = options.Month
	}
	if len(validEntries) > 0 && month == "" {
		month = validEntries[0].date[:7]
	}
	calendar.Month = month
	if validMonth(month) {
		rows, dates := monthRows(month)
		calendar.MonthCount = len(rows)
		end := min(len(rows), limit)
		calendar.Days, _ = buildDays(q, eval, rows[:end], dates[:end], 0)
		calendar.HasMore = end < len(rows)
		if calendar.HasMore {
			calendar.NextOffset = end
		}
	}
	endNoDate := min(len(noDate), limit)
	calendar.NoDate = make([]CalendarNoDate, 0, endNoDate)
	for _, entry := range noDate[:endNoDate] {
		calendar.NoDate = append(calendar.NoDate, CalendarNoDate{Row: eval.outputRow(entry.row),
			Value: entry.value, Invalid: entry.invalid, Reason: entry.reason})
	}
	calendar.NoDateHasMore = endNoDate < len(noDate)
	if calendar.NoDateHasMore {
		calendar.NoDateNextOffset = endNoDate
	}
	page.Calendar = calendar
	page.CursorKind = "calendar"
	return page, nil
}
