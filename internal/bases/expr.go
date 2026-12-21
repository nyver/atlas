package bases

import (
	"math/big"
)

func (p *parser) countExprNode(tok token) error {
	p.nodeCount++
	if p.nodeCount > MaxExprNodes {
		return limitError(tok.line, tok.col, "Выражение содержит более %d узлов.", MaxExprNodes)
	}
	return nil
}

func (p *parser) parseExpression() (*exprNode, error) {
	return p.parseAdd(0)
}

func (p *parser) parseAdd(depth int) (*exprNode, error) {
	left, err := p.parseMul(depth)
	if err != nil {
		return nil, err
	}
	for {
		tok := p.peek()
		if tok.kind != tokPlus && tok.kind != tokMinus {
			return left, nil
		}
		p.next()
		right, err := p.parseMul(depth)
		if err != nil {
			return nil, err
		}
		if err := p.countExprNode(tok); err != nil {
			return nil, err
		}
		kind := exprAdd
		if tok.kind == tokMinus {
			kind = exprSub
		}
		left = &exprNode{kind: kind, left: left, right: right}
	}
}

func (p *parser) parseMul(depth int) (*exprNode, error) {
	left, err := p.parseUnary(depth)
	if err != nil {
		return nil, err
	}
	for {
		tok := p.peek()
		if tok.kind != tokStar && tok.kind != tokSlash {
			return left, nil
		}
		p.next()
		right, err := p.parseUnary(depth)
		if err != nil {
			return nil, err
		}
		if err := p.countExprNode(tok); err != nil {
			return nil, err
		}
		kind := exprMul
		if tok.kind == tokSlash {
			kind = exprDiv
		}
		left = &exprNode{kind: kind, left: left, right: right}
	}
}

func (p *parser) parseUnary(depth int) (*exprNode, error) {
	tok := p.peek()
	if tok.kind != tokPlus && tok.kind != tokMinus {
		return p.parsePrimary(depth)
	}
	if depth+1 > MaxExprDepth {
		return nil, limitError(tok.line, tok.col, "Глубина выражения не может превышать %d.", MaxExprDepth)
	}
	p.next()
	operand, err := p.parseUnary(depth + 1)
	if err != nil {
		return nil, err
	}
	if err := p.countExprNode(tok); err != nil {
		return nil, err
	}
	kind := exprNeg
	if tok.kind == tokPlus {
		kind = exprPos
	}
	return &exprNode{kind: kind, left: operand}, nil
}

func (p *parser) parsePrimary(depth int) (*exprNode, error) {
	tok := p.peek()
	switch tok.kind {
	case tokNumber:
		p.next()
		rat, err := parseDecimalRat(tok.text)
		if err != nil {
			if typed, ok := err.(*Error); ok {
				typed.Line, typed.Column = tok.line, tok.col
				return nil, typed
			}
			return nil, valueError(tok.line, tok.col, "Некорректное число в формуле.")
		}
		if err := p.countExprNode(tok); err != nil {
			return nil, err
		}
		return &exprNode{kind: exprNumber, rat: rat}, nil
	case tokIdent:
		if isReserved(tok.text) {
			return nil, syntaxError(tok.line, tok.col, "Неожиданное слово %q в формуле. Функции и ключевые слова в выражениях недоступны.", tok.text)
		}
		p.next()
		p.query.sourceFields[tok.text] = struct{}{}
		p.query.allKeys[tok.text] = struct{}{}
		if err := p.countExprNode(tok); err != nil {
			return nil, err
		}
		return &exprNode{kind: exprField, field: tok.text}, nil
	case tokKey:
		p.next()
		p.query.sourceFields[tok.text] = struct{}{}
		p.query.allKeys[tok.text] = struct{}{}
		if err := p.countExprNode(tok); err != nil {
			return nil, err
		}
		return &exprNode{kind: exprField, field: tok.text}, nil
	case tokLParen:
		if depth+1 > MaxExprDepth {
			return nil, limitError(tok.line, tok.col, "Глубина выражения не может превышать %d.", MaxExprDepth)
		}
		p.next()
		node, err := p.parseAdd(depth + 1)
		if err != nil {
			return nil, err
		}
		if !p.acceptToken(tokRParen) {
			next := p.peek()
			return nil, syntaxError(next.line, next.col, "Не закрыта скобка в формуле.")
		}
		return node, nil
	default:
		return nil, syntaxError(tok.line, tok.col, "Ожидалось число, имя свойства или скобка в формуле.")
	}
}

func expressionDepth(node *exprNode) int {
	if node == nil {
		return 0
	}
	left := expressionDepth(node.left)
	right := expressionDepth(node.right)
	return 1 + max(left, right)
}

type cell struct {
	value Value
	num   *big.Rat
}

func errorCell(code, message string) cell {
	return cell{value: ErrorValue(code, message)}
}

func numberCell(rat *big.Rat) cell {
	copied := new(big.Rat).Set(rat)
	return cell{value: Value{Kind: "number", Text: formatDisplayRat(copied)}, num: copied}
}

func valueCell(value Value) cell {
	if value.Kind == "number" {
		if rat, err := parseDecimalRat(value.Text); err == nil {
			return cell{value: value, num: rat}
		}
	}
	return cell{value: value}
}

func formatErrorCell(code, message string) cell {
	return cell{value: Value{Kind: "error", Code: code, Message: message}}
}

func evalExpression(node *exprNode, values map[string]Value) cell {
	if node == nil {
		return formatErrorCell("FORMULA", "Пустая формула.")
	}
	switch node.kind {
	case exprNumber:
		return numberCell(node.rat)
	case exprField:
		value, ok := values[node.field]
		if !ok || value.Kind == "" || value.Kind == "null" {
			return formatErrorCell("MISSING_VALUE", "Значение отсутствует.")
		}
		if value.Kind == "error" {
			message := value.Message
			if message == "" {
				message = "Исходное значение содержит ошибку."
			}
			return formatErrorCell("SOURCE_ERROR", message)
		}
		if value.Kind != "number" {
			return formatErrorCell("NOT_NUMBER", "Значение не является числом.")
		}
		rat, err := parseDecimalRat(value.Text)
		if err != nil {
			return formatErrorCell("NOT_NUMBER", "Значение не является числом.")
		}
		return cell{value: value, num: rat}
	case exprPos:
		operand := evalExpression(node.left, values)
		if operand.value.Kind == "error" {
			return operand
		}
		return operand
	case exprNeg:
		operand := evalExpression(node.left, values)
		if operand.value.Kind == "error" {
			return operand
		}
		negated := new(big.Rat).Neg(operand.num)
		if !ratLimitOK(negated) {
			return formatErrorCell("NUMBER_LIMIT", "Результат превышает допустимый размер.")
		}
		return numberCell(negated)
	case exprAdd, exprSub, exprMul, exprDiv:
		left := evalExpression(node.left, values)
		if left.value.Kind == "error" {
			return left
		}
		right := evalExpression(node.right, values)
		if right.value.Kind == "error" {
			return right
		}
		if !ratLimitOK(left.num) || !ratLimitOK(right.num) {
			return formatErrorCell("NUMBER_LIMIT", "Операнд превышает допустимый размер.")
		}
		result := new(big.Rat)
		switch node.kind {
		case exprAdd:
			result.Add(left.num, right.num)
		case exprSub:
			result.Sub(left.num, right.num)
		case exprMul:
			result.Mul(left.num, right.num)
		case exprDiv:
			if right.num.Sign() == 0 {
				return formatErrorCell("DIVISION_BY_ZERO", "Деление на ноль.")
			}
			result.Quo(left.num, right.num)
		}
		if !ratLimitOK(result) {
			return formatErrorCell("NUMBER_LIMIT", "Результат превышает допустимый размер.")
		}
		return numberCell(result)
	default:
		return formatErrorCell("FORMULA", "Неподдерживаемая операция формулы.")
	}
}
