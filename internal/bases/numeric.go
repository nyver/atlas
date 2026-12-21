package bases

import (
	"math/big"
	"strings"
)

const maxNumberExponent = 4096

// ParseNumberText validates a finite decimal cell input and returns its
// canonical exact decimal text. It is used by the vault when saving a typed
// numeric YAML property from a table cell.
func ParseNumberText(text string) (string, error) {
	rat, err := parseDecimalRat(text)
	if err != nil {
		return "", err
	}
	return formatExactRat(rat), nil
}

// parseDecimalRat parses a finite decimal with optional exponent exactly.
func parseDecimalRat(text string) (*big.Rat, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, valueError(0, 0, "Пустое число.")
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
			return nil, valueError(0, 0, "Некорректная экспонента числа.")
		}
		expSign := 1
		if expText[0] == '+' || expText[0] == '-' {
			if expText[0] == '-' {
				expSign = -1
			}
			expText = expText[1:]
		}
		if expText == "" {
			return nil, valueError(0, 0, "Некорректная экспонента числа.")
		}
		for _, digit := range expText {
			if digit < '0' || digit > '9' {
				return nil, valueError(0, 0, "Некорректная экспонента числа.")
			}
			exponent = exponent*10 + int(digit-'0')
			if exponent > maxNumberExponent {
				return nil, valueError(0, 0, "Экспонента числа превышает допустимый предел.")
			}
		}
		exponent *= expSign
	}
	fraction, dot, digits := 0, false, 0
	var mantissaText strings.Builder
	for _, char := range text {
		switch {
		case char >= '0' && char <= '9':
			mantissaText.WriteRune(char)
			digits++
			if dot {
				fraction++
			}
		case char == '.' && !dot:
			dot = true
		default:
			return nil, valueError(0, 0, "Допустимы только конечные десятичные числа.")
		}
	}
	if digits == 0 {
		return nil, valueError(0, 0, "Недопустимое число.")
	}
	mantissa, ok := new(big.Int).SetString(mantissaText.String(), 10)
	if !ok {
		return nil, valueError(0, 0, "Недопустимое число.")
	}
	if sign < 0 {
		mantissa.Neg(mantissa)
	}
	scale := exponent - fraction
	if scale > maxNumberExponent || scale < -maxNumberExponent {
		return nil, valueError(0, 0, "Число выходит за допустимый предел точности.")
	}
	ten := big.NewInt(10)
	if scale >= 0 {
		power := new(big.Int).Exp(ten, big.NewInt(int64(scale)), nil)
		mantissa.Mul(mantissa, power)
		rat := new(big.Rat).SetInt(mantissa)
		if !ratLimitOK(rat) {
			return nil, valueError(0, 0, "Число превышает допустимый размер.")
		}
		return rat, nil
	}
	power := new(big.Int).Exp(ten, big.NewInt(int64(-scale)), nil)
	rat := new(big.Rat).SetFrac(mantissa, power)
	if !ratLimitOK(rat) {
		return nil, valueError(0, 0, "Число превышает допустимый размер.")
	}
	return rat, nil
}

func ratLimitOK(rat *big.Rat) bool {
	if rat == nil {
		return false
	}
	return rat.Num().BitLen() <= maxNumberBits && rat.Denom().BitLen() <= maxNumberBits
}

func terminatingScale(denominator *big.Int) (int, bool) {
	den := new(big.Int).Set(denominator)
	twos, fives := 0, 0
	two, five := big.NewInt(2), big.NewInt(5)
	if den.Sign() == 0 {
		return 0, false
	}
	for {
		quotient, remainder := new(big.Int).QuoRem(den, two, new(big.Int))
		if remainder.Sign() != 0 {
			break
		}
		den, twos = quotient, twos+1
		if twos > maxNumberBits {
			return 0, false
		}
	}
	for {
		quotient, remainder := new(big.Int).QuoRem(den, five, new(big.Int))
		if remainder.Sign() != 0 {
			break
		}
		den, fives = quotient, fives+1
		if fives > maxNumberBits {
			return 0, false
		}
	}
	if den.Cmp(big.NewInt(1)) != 0 {
		return 0, false
	}
	if twos > fives {
		return twos, true
	}
	return fives, true
}

// formatExactRat prints terminating rationals without rounding. Nonterminating
// input falls back to a bounded display representation; stored YAML numbers
// are always terminating decimals and use the exact branch.
func formatExactRat(rat *big.Rat) string {
	if rat == nil {
		return ""
	}
	if rat.Sign() == 0 {
		return "0"
	}
	scale, exact := terminatingScale(rat.Denom())
	if !exact {
		return formatDisplayRat(rat)
	}
	negative := rat.Sign() < 0
	numerator := new(big.Int).Set(rat.Num())
	if negative {
		numerator.Abs(numerator)
	}
	if scale > 0 {
		two, five := big.NewInt(2), big.NewInt(5)
		twos, fives := 0, 0
		den := new(big.Int).Set(rat.Denom())
		for {
			quotient, remainder := new(big.Int).QuoRem(den, two, new(big.Int))
			if remainder.Sign() != 0 {
				break
			}
			den, twos = quotient, twos+1
		}
		for {
			quotient, remainder := new(big.Int).QuoRem(den, five, new(big.Int))
			if remainder.Sign() != 0 {
				break
			}
			den, fives = quotient, fives+1
		}
		if twos < scale {
			numerator.Mul(numerator, new(big.Int).Exp(two, big.NewInt(int64(scale-twos)), nil))
		}
		if fives < scale {
			numerator.Mul(numerator, new(big.Int).Exp(five, big.NewInt(int64(scale-fives)), nil))
		}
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

// formatDisplayRat rounds only nonterminating fractions for display. Exact
// representation remains in memory for comparisons and totals.
func formatDisplayRat(rat *big.Rat) string {
	if rat == nil {
		return ""
	}
	if rat.Sign() == 0 {
		return "0"
	}
	if rat.IsInt() {
		return rat.Num().String()
	}
	if _, exact := terminatingScale(rat.Denom()); exact {
		return formatExactRat(rat)
	}
	const precision = 12
	text := rat.FloatString(precision)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(text, "0")
		text = strings.TrimRight(text, ".")
	}
	if text == "-0" {
		return "0"
	}
	return text
}
