package document

import (
	"bytes"
	"io"
	"math/big"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Typed top-level YAML values used by Atlas Bases. They are stored in the
// derived index separately from the legacy Properties DTO so existing search,
// assistant and logging consumers never receive arbitrary note metadata.
const (
	PropertyString  = "string"
	PropertyNumber  = "number"
	PropertyBoolean = "boolean"
	PropertyDate    = "date"
	PropertyNull    = "null"
	PropertyList    = "list"
	PropertyError   = "error"
)

const (
	PropertyErrorObject   = "unsupported_object"
	PropertyErrorType     = "unsupported_type"
	PropertyErrorNumber   = "non_finite_number"
	PropertyErrorDate     = "invalid_date"
	PropertyErrorHeader   = "invalid_header"
	maxYAMLNumberExponent = 4096
)

// PropertyItem is one scalar element of a flat YAML list.
type PropertyItem struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
}

// PropertyValue is a canonical typed YAML scalar or flat list. For list values
// Text is empty and Items holds the typed elements. For errors Code describes
// the unsupported input and Text stays empty.
type PropertyValue struct {
	Kind  string         `json:"kind"`
	Text  string         `json:"text,omitempty"`
	Items []PropertyItem `json:"items,omitempty"`
	Code  string         `json:"code,omitempty"`
}

func headerPropertyValue(node *yaml.Node) PropertyValue {
	switch node.Kind {
	case yaml.MappingNode:
		return PropertyValue{Kind: PropertyError, Code: PropertyErrorObject}
	case yaml.SequenceNode:
		items := make([]PropertyItem, 0, len(node.Content))
		for _, child := range node.Content {
			if child.Kind != yaml.ScalarNode {
				return PropertyValue{Kind: PropertyError, Code: PropertyErrorType}
			}
			kind, text, code := scalarPropertyValue(child)
			if code != "" {
				return PropertyValue{Kind: PropertyError, Code: code}
			}
			items = append(items, PropertyItem{Kind: kind, Text: text})
		}
		return PropertyValue{Kind: PropertyList, Items: items}
	case yaml.ScalarNode:
		kind, text, code := scalarPropertyValue(node)
		if code != "" {
			return PropertyValue{Kind: PropertyError, Code: code}
		}
		return PropertyValue{Kind: kind, Text: text}
	default:
		return PropertyValue{Kind: PropertyError, Code: PropertyErrorType}
	}
}

func scalarPropertyValue(node *yaml.Node) (kind, text, code string) {
	if node == nil || node.Kind != yaml.ScalarNode {
		return "", "", PropertyErrorType
	}
	switch node.ShortTag() {
	case "!!null":
		return PropertyNull, "", ""
	case "!!str":
		return PropertyString, node.Value, ""
	case "!!bool":
		value, ok := parseYAMLBool(node.Value)
		if !ok {
			return "", "", PropertyErrorType
		}
		if value {
			return PropertyBoolean, "true", ""
		}
		return PropertyBoolean, "false", ""
	case "!!int":
		rat, ok := parseYAMLInt(node.Value)
		if !ok {
			return "", "", PropertyErrorNumber
		}
		return PropertyNumber, formatRatExact(rat), ""
	case "!!float":
		rat, ok := parseYAMLFloat(node.Value)
		if !ok {
			return "", "", PropertyErrorNumber
		}
		return PropertyNumber, formatRatExact(rat), ""
	case "!!timestamp":
		value := strings.TrimSpace(node.Value)
		if validDate(value) {
			return PropertyDate, value, ""
		}
		// A timestamp with a time component remains a plain ISO string. The
		// Calendar view can still interpret a valid ISO date prefix as a day.
		if _, err := time.Parse(time.RFC3339, value); err == nil {
			return PropertyString, value, ""
		}
		return "", "", PropertyErrorDate
	default:
		return "", "", PropertyErrorType
	}
}

func parseYAMLBool(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		// YAML 1.1 spellings that yaml.v3 still resolves to !!bool.
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "yes", "y", "on":
			return true, true
		case "no", "n", "off":
			return false, true
		}
		return false, false
	}
}

func validDate(value string) bool {
	if len(value) != 10 {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func cleanYAMLNumber(value string) string {
	return strings.ReplaceAll(strings.TrimSpace(value), "_", "")
}

func parseYAMLInt(value string) (*big.Rat, bool) {
	text := cleanYAMLNumber(value)
	if text == "" {
		return nil, false
	}
	sign := 1
	if text[0] == '+' || text[0] == '-' {
		if text[0] == '-' {
			sign = -1
		}
		text = text[1:]
	}
	base := 10
	digits := text
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(lower, "0x"):
		base, digits = 16, text[2:]
	case strings.HasPrefix(lower, "0o"):
		base, digits = 8, text[2:]
	case strings.HasPrefix(lower, "0b"):
		base, digits = 2, text[2:]
	case len(text) > 1 && text[0] == '0':
		base, digits = 8, text[1:]
	}
	if digits == "" {
		return nil, false
	}
	integer, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return nil, false
	}
	if sign < 0 {
		integer.Neg(integer)
	}
	return new(big.Rat).SetInt(integer), true
}

func parseYAMLFloat(value string) (*big.Rat, bool) {
	text := strings.ToLower(cleanYAMLNumber(value))
	switch text {
	case "", ".nan", ".inf", "+.inf", "-.inf", "nan", "inf", "+inf", "-inf":
		return nil, false
	}
	return parseDecimalRat(text)
}

// parseDecimalRat parses a finite decimal with an optional exponent exactly.
func parseDecimalRat(text string) (*big.Rat, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, false
	}
	sign := 1
	if text[0] == '+' || text[0] == '-' {
		if text[0] == '-' {
			sign = -1
		}
		text = text[1:]
	}
	exponent := 0
	if at := strings.IndexAny(text, "eE"); at >= 0 {
		expText := text[at+1:]
		text = text[:at]
		if expText == "" {
			return nil, false
		}
		expSign := 1
		if expText[0] == '+' || expText[0] == '-' {
			if expText[0] == '-' {
				expSign = -1
			}
			expText = expText[1:]
		}
		if expText == "" {
			return nil, false
		}
		for _, digit := range expText {
			if digit < '0' || digit > '9' {
				return nil, false
			}
			exponent = exponent*10 + int(digit-'0')
			if exponent > maxYAMLNumberExponent {
				return nil, false
			}
		}
		exponent *= expSign
	}
	fraction := 0
	dot := false
	var digits strings.Builder
	for _, char := range text {
		switch {
		case char >= '0' && char <= '9':
			digits.WriteRune(char)
			if dot {
				fraction++
			}
		case char == '.' && !dot:
			dot = true
		default:
			return nil, false
		}
	}
	if digits.Len() == 0 {
		return nil, false
	}
	mantissa, ok := new(big.Int).SetString(digits.String(), 10)
	if !ok {
		return nil, false
	}
	if sign < 0 {
		mantissa.Neg(mantissa)
	}
	scale := exponent - fraction
	if exponent > maxYAMLNumberExponent || scale > maxYAMLNumberExponent || -scale > maxYAMLNumberExponent {
		return nil, false
	}
	ten := big.NewInt(10)
	if scale >= 0 {
		power := new(big.Int).Exp(ten, big.NewInt(int64(scale)), nil)
		mantissa.Mul(mantissa, power)
		return new(big.Rat).SetInt(mantissa), true
	}
	power := new(big.Int).Exp(ten, big.NewInt(int64(-scale)), nil)
	return new(big.Rat).SetFrac(mantissa, power), true
}

// formatRatExact prints a terminating decimal without rounding. If the
// denominator contains other primes (possible only for computed values), the
// fallback uses a bounded exact fraction representation.
func formatRatExact(rat *big.Rat) string {
	if rat == nil {
		return ""
	}
	if rat.Sign() == 0 {
		return "0"
	}
	den := new(big.Int).Set(rat.Denom())
	twos, fives := 0, 0
	two, five := big.NewInt(2), big.NewInt(5)
	zero := new(big.Int)
	for {
		quotient, remainder := new(big.Int).QuoRem(den, two, new(big.Int))
		if remainder.Cmp(zero) != 0 {
			break
		}
		den, twos = quotient, twos+1
	}
	for {
		quotient, remainder := new(big.Int).QuoRem(den, five, new(big.Int))
		if remainder.Cmp(zero) != 0 {
			break
		}
		den, fives = quotient, fives+1
	}
	if den.Cmp(big.NewInt(1)) != 0 {
		return rat.RatString()
	}
	scale := max(twos, fives)
	numerator := new(big.Int).Set(rat.Num())
	if twos < scale {
		numerator.Mul(numerator, new(big.Int).Exp(two, big.NewInt(int64(scale-twos)), nil))
	}
	if fives < scale {
		numerator.Mul(numerator, new(big.Int).Exp(five, big.NewInt(int64(scale-fives)), nil))
	}
	negative := numerator.Sign() < 0
	if negative {
		numerator.Abs(numerator)
	}
	digits := numerator.String()
	if scale == 0 {
		if negative {
			return "-" + digits
		}
		return digits
	}
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale-len(digits)+1) + digits
	}
	whole := digits[:len(digits)-scale]
	fractional := strings.TrimRight(digits[len(digits)-scale:], "0")
	var out strings.Builder
	if negative {
		out.WriteByte('-')
	}
	out.WriteString(whole)
	if fractional != "" {
		out.WriteByte('.')
		out.WriteString(fractional)
	}
	return out.String()
}

// readHeader parses YAML once for both legacy Properties and typed Bases
// properties. Duplicate keys and invalid headers make the whole row unusable
// for Bases while legacy consumers keep their previous behavior.
func readHeader(source []byte, invalid bool) (Properties, []Link, map[string]PropertyValue, bool) {
	props := Properties{Invalid: invalid, Aliases: []string{}, Tags: []string{}, Systems: []string{}}
	values := map[string]PropertyValue{}
	if invalid {
		return props, nil, values, true
	}
	if len(strings.TrimSpace(string(source))) == 0 {
		return props, nil, values, false
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	if err := decoder.Decode(&root); err != nil || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode ||
		decoder.Decode(&trailing) != io.EOF || !validYAML(&root, 0) {
		props.Invalid = true
		return props, nil, map[string]PropertyValue{}, true
	}
	var links []Link
	entries := root.Content[0].Content
	seen := make(map[string]struct{}, len(entries)/2)
	duplicate := false
	for i := 0; i+1 < len(entries); i += 2 {
		keyNode, value := entries[i], entries[i+1]
		if keyNode.Kind != yaml.ScalarNode {
			props.Invalid = true
			return props, nil, map[string]PropertyValue{}, true
		}
		key := keyNode.Value
		if _, exists := seen[key]; exists {
			duplicate = true
		}
		seen[key] = struct{}{}
		values[key] = headerPropertyValue(value)
		switch key {
		case "title":
			props.Title = scalar(value)
		case "kind":
			props.Kind = scalar(value)
		case "status":
			props.Status = scalar(value)
		case "owner":
			props.Owner = scalar(value)
		case "review_on":
			props.ReviewOn = scalar(value)
		case "aliases":
			props.Aliases = scalars(value)
		case "tags":
			props.Tags = scalars(value)
		case "systems":
			props.Systems = scalars(value)
		}
		if key != "owner" && key != "systems" {
			continue
		}
		nodes := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			nodes = value.Content
		}
		for _, node := range nodes {
			raw := scalar(node)
			if strings.HasPrefix(raw, "[[") && strings.HasSuffix(raw, "]]") {
				target, label, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(raw, "[["), "]]"), "|")
				links = append(links, Link{strings.TrimSpace(target), label, "property", true, node.Line + 1})
			}
		}
	}
	if duplicate {
		props.Invalid = true
		return props, links, map[string]PropertyValue{}, true
	}
	return props, links, values, false
}
