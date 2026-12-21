package bases

import (
	"math/big"
	"strings"
	"time"
)

func validDateText(value string) bool {
	if len(value) != 10 || value[4] != '-' || value[7] != '-' {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validateScopePath(value string, tok token) error {
	if value == "" {
		return scopeError(tok.line, tok.col, "Папка в FROM не может быть пустой. Для всей базы укажите \".\".")
	}
	if value == "." {
		return nil
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "\\") || strings.Contains(value, "\\") {
		return scopeError(tok.line, tok.col, "Путь в FROM должен быть относительным и использовать разделитель /.")
	}
	if len(value) >= 2 && value[1] == ':' {
		return scopeError(tok.line, tok.col, "Абсолютный путь в FROM запрещён.")
	}
	for _, r := range value {
		if r < 32 || r == 0 {
			return scopeError(tok.line, tok.col, "Путь в FROM содержит управляющий символ.")
		}
	}
	if strings.HasSuffix(value, "/") || strings.HasPrefix(value, "/") {
		return scopeError(tok.line, tok.col, "Путь в FROM должен быть папкой без завершающего /.")
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" {
			return scopeError(tok.line, tok.col, "Путь в FROM содержит пустой сегмент.")
		}
		if segment == "." || segment == ".." {
			return scopeError(tok.line, tok.col, "Путь в FROM не должен содержать сегменты . или ...")
		}
		// Reject characters that cannot name a file on Windows; Workspace will
		// still verify actual directory identity and real path boundaries.
		if strings.ContainsAny(segment, "<>:\"|?*") {
			return scopeError(tok.line, tok.col, "Путь в FROM содержит недопустимый для папки символ.")
		}
	}
	return nil
}

type parser struct {
	text      string
	tokens    []token
	pos       int
	nodeCount int
	query     *Query
}

// Parse parses and validates query text.
func Parse(text string) (*Query, error) {
	if len(text) > MaxQueryBytes {
		return nil, limitError(1, 1, "Запрос превышает предел %d КиБ.", MaxQueryBytes/1024)
	}
	tokens, err := lex(text)
	if err != nil {
		return nil, err
	}
	p := &parser{text: text, tokens: tokens, query: &Query{
		formulaNames: map[string]struct{}{}, sourceFields: map[string]struct{}{}, allKeys: map[string]struct{}{},
	}}
	return p.parse()
}

// ParseDefinition validates a structured Definition through the same parser as
// query text and returns the compiled query and its canonical definition.
func ParseDefinition(def Definition) (*Query, error) {
	if def.View.Type == "" {
		def.View.Type = DefaultViewName
	}
	for index := range def.Select {
		col := &def.Select[index]
		if col.Formula != "" && col.Field != "" {
			return nil, &Error{Code: CodeSyntax, Message: "Колонка не может одновременно задавать поле и формулу."}
		}
		if col.Formula == "" && col.Field == "" {
			return nil, &Error{Code: CodeSyntax, Message: "Колонка должна задавать поле или формулу."}
		}
		if col.Formula != "" && strings.TrimSpace(col.Name) == "" {
			return nil, &Error{Code: CodeSyntax, Message: "Для формулы обязательно уникальное имя после AS."}
		}
	}
	text := Format(def)
	query, err := Parse(text)
	if err != nil {
		if typed, ok := err.(*Error); ok {
			copied := *typed
			copied.Line, copied.Column = 0, 0
			return nil, &copied
		}
		return nil, err
	}
	return query, nil
}

func (p *parser) parse() (*Query, error) {
	if !p.acceptKeyword("FROM") {
		tok := p.peek()
		return nil, syntaxError(tok.line, tok.col, "Запрос должен начинаться с FROM \"папка\".")
	}
	fromTok := p.peek()
	if fromTok.kind != tokString {
		return nil, syntaxError(fromTok.line, fromTok.col, "После FROM ожидается путь в двойных кавычках.")
	}
	p.next()
	if err := validateScopePath(fromTok.text, fromTok); err != nil {
		return nil, err
	}
	p.query.Def.From = fromTok.text

	if p.acceptKeyword("WHERE") {
		if p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "После WHERE ожидается условие.")
		}
		for {
			condition, err := p.parseCondition()
			if err != nil {
				return nil, err
			}
			p.query.conditions = append(p.query.conditions, condition)
			p.query.Def.Where = append(p.query.Def.Where, Condition{Field: condition.field, Op: condition.op, Value: condition.literal})
			if p.acceptKeyword("AND") {
				if p.atClauseBoundary() {
					tok := p.peek()
					return nil, syntaxError(tok.line, tok.col, "После AND ожидается условие.")
				}
				continue
			}
			if !p.atClauseBoundary() {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "Ожидалось AND или следующая инструкция, получено %q.", tok.text)
			}
			break
		}
	}

	if !p.acceptKeyword("SELECT") {
		tok := p.peek()
		return nil, syntaxError(tok.line, tok.col, "Запрос должен содержать SELECT со списком колонок.")
	}
	if p.atClauseBoundary() {
		tok := p.peek()
		return nil, syntaxError(tok.line, tok.col, "SELECT не может быть пустым.")
	}
	for {
		if len(p.query.columns) >= MaxColumns {
			tok := p.peek()
			return nil, limitError(tok.line, tok.col, "Число колонок не может превышать %d.", MaxColumns)
		}
		column, err := p.parseColumn()
		if err != nil {
			return nil, err
		}
		p.query.columns = append(p.query.columns, column)
		p.query.Def.Select = append(p.query.Def.Select, column.def)
		if p.acceptToken(tokComma) {
			if p.atClauseBoundary() {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "После запятой в SELECT ожидается колонка.")
			}
			continue
		}
		if !p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "Ожидалась запятая или следующая инструкция, получено %q.", tok.text)
		}
		break
	}

	if p.acceptKeyword("GROUP") {
		if !p.acceptKeyword("BY") {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "После GROUP ожидается BY.")
		}
		key, err := p.parseKeyToken("GROUP BY")
		if err != nil {
			return nil, err
		}
		p.query.groupBy = key
		p.query.Def.GroupBy = key
		if !p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "GROUP BY поддерживает только одно исходное свойство.")
		}
	}

	if p.acceptKeyword("ORDER") {
		if !p.acceptKeyword("BY") {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "После ORDER ожидается BY.")
		}
		if p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "После ORDER BY ожидается ключ сортировки.")
		}
		for {
			key, err := p.parseKeyToken("ORDER BY")
			if err != nil {
				return nil, err
			}
			desc := false
			if p.acceptKeyword("DESC") {
				desc = true
			} else {
				p.acceptKeyword("ASC")
			}
			p.query.order = append(p.query.order, compiledOrder{key: key, desc: desc})
			p.query.Def.OrderBy = append(p.query.Def.OrderBy, Order{Key: key, Desc: desc})
			if p.acceptToken(tokComma) {
				if p.atClauseBoundary() {
					tok := p.peek()
					return nil, syntaxError(tok.line, tok.col, "После запятой в ORDER BY ожидается ключ.")
				}
				continue
			}
			if !p.atClauseBoundary() {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "Ожидалась запятая или следующая инструкция в ORDER BY, получено %q.", tok.text)
			}
			break
		}
	}

	if p.acceptKeyword("TOTALS") {
		if p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "После TOTALS ожидается SUM, COUNT или AVG.")
		}
		for {
			total, err := p.parseTotal()
			if err != nil {
				return nil, err
			}
			p.query.totals = append(p.query.totals, total)
			p.query.Def.Totals = append(p.query.Def.Totals, Total{Func: total.fn, Key: total.key, Star: total.star})
			if p.acceptToken(tokComma) {
				if p.atClauseBoundary() {
					tok := p.peek()
					return nil, syntaxError(tok.line, tok.col, "После запятой в TOTALS ожидается итог.")
				}
				continue
			}
			if !p.atClauseBoundary() {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "Ожидалась запятая или следующая инструкция в TOTALS, получено %q.", tok.text)
			}
			break
		}
	}

	if p.acceptKeyword("VIEW") {
		switch {
		case p.acceptKeyword("TABLE"):
			p.query.viewType = "TABLE"
		case p.acceptKeyword("GALLERY"):
			p.query.viewType = "GALLERY"
		case p.acceptKeyword("KANBAN"):
			p.query.viewType = "KANBAN"
			if !p.acceptKeyword("BY") {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "Для VIEW KANBAN укажите BY и поле раскладки.")
			}
			field, err := p.parseKeyToken("VIEW KANBAN BY")
			if err != nil {
				return nil, err
			}
			p.query.viewField = field
		case p.acceptKeyword("CALENDAR"):
			p.query.viewType = "CALENDAR"
			if !p.acceptKeyword("BY") {
				tok := p.peek()
				return nil, syntaxError(tok.line, tok.col, "Для VIEW CALENDAR укажите BY и поле даты.")
			}
			field, err := p.parseKeyToken("VIEW CALENDAR BY")
			if err != nil {
				return nil, err
			}
			p.query.viewField = field
		default:
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "Неизвестный вид представления. Допустимы TABLE, KANBAN, CALENDAR и GALLERY.")
		}
		if !p.atClauseBoundary() {
			tok := p.peek()
			return nil, syntaxError(tok.line, tok.col, "Лишние данные после VIEW: %q.", tok.text)
		}
	} else {
		p.query.viewType = DefaultViewName
	}
	p.query.Def.View = View{Type: p.query.viewType, Field: p.query.viewField}
	if p.query.viewType != "KANBAN" && p.query.viewType != "CALENDAR" && p.query.viewField != "" {
		tok := p.peek()
		return nil, syntaxError(tok.line, tok.col, "Поле BY допустимо только для KANBAN и CALENDAR.")
	}

	if p.peek().kind != tokEOF {
		tok := p.peek()
		return nil, syntaxError(tok.line, tok.col, "Неожиданный текст после запроса: %q. Поддерживается одна инструкция.", tok.text)
	}
	if err := p.finalize(); err != nil {
		return nil, err
	}
	return p.query, nil
}

func (p *parser) parseCondition() (compiledCondition, error) {
	field, err := p.parseKeyToken("WHERE")
	if err != nil {
		return compiledCondition{}, err
	}
	opTok := p.peek()
	if opTok.kind != tokOp {
		return compiledCondition{}, syntaxError(opTok.line, opTok.col, "После свойства в WHERE ожидается оператор сравнения.")
	}
	p.next()
	literal, number, err := p.parseLiteral()
	if err != nil {
		return compiledCondition{}, err
	}
	p.query.sourceFields[field] = struct{}{}
	p.query.allKeys[field] = struct{}{}
	return compiledCondition{field: field, op: opTok.text, literal: literal, number: number}, nil
}

func (p *parser) parseLiteral() (Literal, *big.Rat, error) {
	tok := p.peek()
	switch tok.kind {
	case tokString:
		p.next()
		return Literal{Kind: "string", Text: tok.text}, nil, nil
	case tokNumber:
		p.next()
		rat, err := parseDecimalRat(tok.text)
		if err != nil {
			return Literal{}, nil, valueError(tok.line, tok.col, "Некорректное конечное число в условии.")
		}
		return Literal{Kind: "number", Text: formatExactRat(rat)}, rat, nil
	case tokMinus, tokPlus:
		p.next()
		numberTok := p.peek()
		if numberTok.kind != tokNumber {
			return Literal{}, nil, syntaxError(tok.line, tok.col, "После знака числа ожидается числовой литерал.")
		}
		p.next()
		text := numberTok.text
		if tok.kind == tokMinus {
			text = "-" + text
		}
		rat, err := parseDecimalRat(text)
		if err != nil {
			return Literal{}, nil, valueError(numberTok.line, numberTok.col, "Некорректное конечное число в условии.")
		}
		return Literal{Kind: "number", Text: formatExactRat(rat)}, rat, nil
	case tokIdent:
		p.next()
		switch strings.ToUpper(tok.text) {
		case "TRUE":
			return Literal{Kind: "boolean", Text: "true"}, nil, nil
		case "FALSE":
			return Literal{Kind: "boolean", Text: "false"}, nil, nil
		case "DATE":
			dateTok := p.peek()
			if dateTok.kind != tokString {
				return Literal{}, nil, syntaxError(dateTok.line, dateTok.col, "После DATE ожидается дата в кавычках YYYY-MM-DD.")
			}
			p.next()
			if !validDateText(dateTok.text) {
				return Literal{}, nil, valueError(dateTok.line, dateTok.col, "Некорректная календарная дата. Используйте YYYY-MM-DD.")
			}
			return Literal{Kind: "date", Text: dateTok.text}, nil, nil
		default:
			return Literal{}, nil, syntaxError(tok.line, tok.col, "Ожидался литерал: строка, число, true, false или DATE \"YYYY-MM-DD\".")
		}
	default:
		return Literal{}, nil, syntaxError(tok.line, tok.col, "Ожидался литерал после оператора сравнения.")
	}
}

func (p *parser) parseColumn() (compiledColumn, error) {
	tok := p.peek()
	formula := false
	switch tok.kind {
	case tokLParen, tokNumber, tokPlus, tokMinus:
		formula = true
	case tokIdent:
		if isReserved(tok.text) {
			return compiledColumn{}, syntaxError(tok.line, tok.col, "Зарезервированное имя %q используйте как ключ в квадратных скобках: [\"%s\"].", tok.text, tok.text)
		}
		next := p.peekAt(1)
		formula = isArithmeticToken(next)
	case tokKey:
		formula = isArithmeticToken(p.peekAt(1))
	case tokString:
		return compiledColumn{}, syntaxError(tok.line, tok.col, "В SELECT колонка должна начинаться с имени свойства или выражения, а не со строки.")
	default:
		return compiledColumn{}, syntaxError(tok.line, tok.col, "Ожидалось имя свойства или выражение в SELECT.")
	}
	if formula {
		start := tok
		node, err := p.parseExpression()
		if err != nil {
			return compiledColumn{}, err
		}
		end := p.tokens[p.pos-1]
		raw := strings.TrimSpace(p.text[start.start:end.end])
		if !p.acceptKeyword("AS") {
			next := p.peek()
			return compiledColumn{}, syntaxError(next.line, next.col, "Для вычисляемой колонки обязательно укажите AS имя.")
		}
		nameTok := p.peek()
		var name string
		switch nameTok.kind {
		case tokKey:
			name = nameTok.text
			p.next()
		case tokIdent:
			if isReserved(nameTok.text) {
				return compiledColumn{}, syntaxError(nameTok.line, nameTok.col, "Имя формулы не может быть зарезервированным словом; используйте [\"имя\"].")
			}
			name = nameTok.text
			p.next()
		default:
			return compiledColumn{}, syntaxError(nameTok.line, nameTok.col, "После AS для формулы ожидается имя ключа результата.")
		}
		if name == "" {
			return compiledColumn{}, syntaxError(nameTok.line, nameTok.col, "Имя формулы не может быть пустым.")
		}
		if depth := expressionDepth(node); depth > MaxExprDepth {
			return compiledColumn{}, limitError(start.line, start.col, "Глубина выражения не может превышать %d.", MaxExprDepth)
		}
		p.query.formulaNames[name] = struct{}{}
		p.query.allKeys[name] = struct{}{}
		column := compiledColumn{formula: node, meta: ColumnMeta{Key: name, Label: name, Computed: true, Editable: false},
			def: Column{Formula: raw, Name: name}}
		return column, nil
	}
	field, err := p.parseKeyToken("SELECT")
	if err != nil {
		return compiledColumn{}, err
	}
	if field == "" {
		return compiledColumn{}, syntaxError(tok.line, tok.col, "Имя свойства не может быть пустым.")
	}
	label := ""
	if p.acceptKeyword("AS") {
		labelTok := p.peek()
		switch labelTok.kind {
		case tokString:
			label = labelTok.text
			p.next()
		case tokKey:
			label = labelTok.text
			p.next()
		default:
			return compiledColumn{}, syntaxError(labelTok.line, labelTok.col, "После AS ожидается подпись в двойных кавычках или имя.")
		}
	}
	p.query.sourceFields[field] = struct{}{}
	p.query.allKeys[field] = struct{}{}
	displayLabel := label
	if displayLabel == "" {
		displayLabel = field
	}
	return compiledColumn{field: field, meta: ColumnMeta{Key: field, Label: displayLabel, Computed: false, Editable: true},
		def: Column{Field: field, Label: label}}, nil
}

func (p *parser) parseTotal() (compiledTotal, error) {
	tok := p.peek()
	if tok.kind != tokIdent {
		return compiledTotal{}, syntaxError(tok.line, tok.col, "Ожидалась функция итогов SUM, COUNT или AVG.")
	}
	fn := strings.ToUpper(tok.text)
	if fn != "SUM" && fn != "COUNT" && fn != "AVG" {
		return compiledTotal{}, syntaxError(tok.line, tok.col, "Поддерживаются только SUM, COUNT и AVG; получено %q.", tok.text)
	}
	p.next()
	if !p.acceptToken(tokLParen) {
		next := p.peek()
		return compiledTotal{}, syntaxError(next.line, next.col, "После %s ожидается открывающая скобка.", fn)
	}
	total := compiledTotal{fn: fn}
	if p.acceptToken(tokStar) {
		if fn != "COUNT" {
			tok := p.tokens[p.pos-1]
			return compiledTotal{}, syntaxError(tok.line, tok.col, "Звёздочка допустима только в COUNT(*).")
		}
		total.star = true
	} else {
		key, err := p.parseKeyToken("TOTALS")
		if err != nil {
			return compiledTotal{}, err
		}
		total.key = key
	}
	if !p.acceptToken(tokRParen) {
		next := p.peek()
		return compiledTotal{}, syntaxError(next.line, next.col, "Ожидалась закрывающая скобка в TOTALS.")
	}
	return total, nil
}

var clauseStarters = map[string]bool{
	"FROM": true, "WHERE": true, "SELECT": true, "GROUP": true,
	"ORDER": true, "TOTALS": true, "VIEW": true,
}

func (p *parser) atClauseBoundary() bool {
	tok := p.peek()
	if tok.kind == tokEOF {
		return true
	}
	return tok.kind == tokIdent && clauseStarters[strings.ToUpper(tok.text)]
}

func isArithmeticToken(tok token) bool {
	switch tok.kind {
	case tokPlus, tokMinus, tokStar, tokSlash:
		return true
	default:
		return false
	}
}

func (p *parser) parseKeyToken(clause string) (string, error) {
	tok := p.peek()
	switch tok.kind {
	case tokKey:
		p.next()
		if tok.text == "" {
			return "", syntaxError(tok.line, tok.col, "Ключ в %s не может быть пустым.", clause)
		}
		return tok.text, nil
	case tokIdent:
		if isReserved(tok.text) {
			return "", syntaxError(tok.line, tok.col, "Зарезервированное слово %q в %s используйте как ключ в квадратных скобках: [\"%s\"].", tok.text, clause, tok.text)
		}
		p.next()
		return tok.text, nil
	default:
		return "", syntaxError(tok.line, tok.col, "В %s ожидалось имя свойства.", clause)
	}
}

func (p *parser) finalize() error {
	resultNames := map[string]struct{}{}
	// Resolve hidden source keys for ORDER BY, TOTALS and VIEW BY after all
	// computed names are known.
	for _, order := range p.query.order {
		if _, computed := p.query.formulaNames[order.key]; computed {
			p.query.allKeys[order.key] = struct{}{}
			continue
		}
		p.query.sourceFields[order.key] = struct{}{}
		p.query.allKeys[order.key] = struct{}{}
	}
	for _, total := range p.query.totals {
		if total.star {
			continue
		}
		if _, computed := p.query.formulaNames[total.key]; computed {
			p.query.allKeys[total.key] = struct{}{}
			continue
		}
		p.query.sourceFields[total.key] = struct{}{}
		p.query.allKeys[total.key] = struct{}{}
	}
	if p.query.groupBy != "" {
		if _, computed := p.query.formulaNames[p.query.groupBy]; computed {
			return &Error{Code: CodeSyntax, Message: "GROUP BY поддерживает только исходное свойство, а не формулу."}
		}
		p.query.sourceFields[p.query.groupBy] = struct{}{}
		p.query.allKeys[p.query.groupBy] = struct{}{}
	}
	if p.query.viewField != "" {
		if _, computed := p.query.formulaNames[p.query.viewField]; computed {
			p.query.allKeys[p.query.viewField] = struct{}{}
		} else {
			p.query.sourceFields[p.query.viewField] = struct{}{}
			p.query.allKeys[p.query.viewField] = struct{}{}
		}
	}
	for _, column := range p.query.columns {
		if _, exists := resultNames[column.meta.Key]; exists {
			return &Error{Code: CodeSyntax, Message: "Имена колонок должны быть уникальными; повторяется " + column.meta.Key + "."}
		}
		resultNames[column.meta.Key] = struct{}{}
	}
	for name := range p.query.formulaNames {
		if _, clash := p.query.sourceFields[name]; clash {
			return &Error{Code: CodeSyntax, Message: "Имя формулы " + name + " совпадает с используемым исходным полем."}
		}
	}
	if len(p.query.allKeys) > MaxKeys {
		return limitError(1, 1, "Запрос использует %d разных ключей; предел — %d.", len(p.query.allKeys), MaxKeys)
	}
	return nil
}

func (p *parser) peek() token { return p.tokens[p.pos] }

func (p *parser) peekAt(offset int) token {
	index := p.pos + offset
	if index >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[index]
}

func (p *parser) next() token {
	tok := p.tokens[p.pos]
	if tok.kind != tokEOF {
		p.pos++
	}
	return tok
}

func (p *parser) acceptToken(kind tokenKind) bool {
	if p.peek().kind == kind {
		p.next()
		return true
	}
	return false
}

func (p *parser) acceptKeyword(word string) bool {
	tok := p.peek()
	if tok.kind == tokIdent && strings.EqualFold(tok.text, word) {
		p.next()
		return true
	}
	return false
}
