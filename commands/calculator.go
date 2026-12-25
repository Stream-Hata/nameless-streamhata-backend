package commands

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

type calcToken struct{ text string }
type calcValue struct {
	n  float64
	fn string
}
type calcParser struct {
	tokens []calcToken
	pos    int
}

func calculateChatExpression(source string) (string, bool) {
	source = strings.TrimSpace(source)
	if source == "" || len(source) > 256 {
		return "", false
	}
	tokens, ok := tokenizeCalc(source)
	if !ok {
		return "", false
	}
	hasOperator := false
	for _, token := range tokens {
		if _, exists := calcPrecedence[token.text]; exists {
			hasOperator = true
			break
		}
		if token.text == "(" || token.text == "~" || token.text == "+" || token.text == "-" {
			hasOperator = true
			break
		}
	}
	if !hasOperator {
		return "", false
	}
	parser := calcParser{tokens: tokens}
	value, ok := parser.parse(0)
	if !ok || parser.pos != len(tokens) || value.fn != "" || math.IsNaN(value.n) || math.IsInf(value.n, 0) {
		return "", false
	}
	if value.n == math.Trunc(value.n) && math.Abs(value.n) < 1e15 {
		return strconv.FormatInt(int64(value.n), 10), true
	}
	return strconv.FormatFloat(value.n, 'f', -1, 64), true
}

func tokenizeCalc(source string) ([]calcToken, bool) {
	var tokens []calcToken
	for index := 0; index < len(source); {
		if unicode.IsSpace(rune(source[index])) {
			index++
			continue
		}
		if (source[index] >= '0' && source[index] <= '9') || source[index] == '.' {
			start := index
			dots := 0
			for index < len(source) && ((source[index] >= '0' && source[index] <= '9') || source[index] == '.') {
				if source[index] == '.' {
					dots++
				}
				index++
			}
			if dots > 1 {
				return nil, false
			}
			tokens = append(tokens, calcToken{text: source[start:index]})
			continue
		}
		if unicode.IsLetter(rune(source[index])) || source[index] == '_' {
			start := index
			index++
			for index < len(source) && (unicode.IsLetter(rune(source[index])) || unicode.IsDigit(rune(source[index])) || source[index] == '_') {
				index++
			}
			tokens = append(tokens, calcToken{text: source[start:index]})
			continue
		}
		matched := ""
		for _, operator := range []string{"<<<", ">>>", "**", "<<", ">>", "|>", "<|"} {
			if strings.HasPrefix(source[index:], operator) {
				matched = operator
				break
			}
		}
		if matched == "" {
			if !strings.ContainsRune("+-*/%&|^~(),", rune(source[index])) {
				return nil, false
			}
			matched = source[index : index+1]
		}
		tokens = append(tokens, calcToken{text: matched})
		index += len(matched)
	}
	return tokens, len(tokens) > 0
}

var calcPrecedence = map[string]int{
	"|>": 1, "<|": 1, "|": 2, "^": 3, "&": 4,
	"<<<": 5, ">>>": 5, "<<": 5, ">>": 5,
	"+": 6, "-": 6, "*": 7, "/": 7, "%": 7, "**": 8,
}

func (parser *calcParser) parse(min int) (calcValue, bool) {
	left, ok := parser.primary()
	if !ok {
		return calcValue{}, false
	}
	for parser.pos < len(parser.tokens) {
		operator := parser.tokens[parser.pos].text
		precedence, exists := calcPrecedence[operator]
		if !exists || precedence < min {
			break
		}
		parser.pos++
		next := precedence + 1
		if operator == "**" {
			next = precedence
		}
		right, valid := parser.parse(next)
		if !valid {
			return calcValue{}, false
		}
		left, valid = calcApply(operator, left, right)
		if !valid {
			return calcValue{}, false
		}
	}
	return left, true
}

func (parser *calcParser) primary() (calcValue, bool) {
	if parser.pos >= len(parser.tokens) {
		return calcValue{}, false
	}
	token := parser.tokens[parser.pos].text
	parser.pos++
	if token == "+" || token == "-" || token == "~" {
		value, ok := parser.parse(9)
		if !ok || value.fn != "" {
			return calcValue{}, false
		}
		switch token {
		case "-":
			value.n = -value.n
		case "~":
			value.n = float64(^int64(value.n))
		}
		return value, true
	}
	if token == "(" {
		value, ok := parser.parse(0)
		if !ok || parser.pos >= len(parser.tokens) || parser.tokens[parser.pos].text != ")" {
			return calcValue{}, false
		}
		parser.pos++
		return value, true
	}
	if number, err := strconv.ParseFloat(token, 64); err == nil {
		return calcValue{n: number}, true
	}
	if token == ")" || token == "," {
		return calcValue{}, false
	}
	if parser.pos >= len(parser.tokens) || parser.tokens[parser.pos].text != "(" {
		return calcValue{fn: token}, true
	}
	parser.pos++
	args := make([]float64, 0, 3)
	if parser.pos < len(parser.tokens) && parser.tokens[parser.pos].text != ")" {
		for {
			arg, ok := parser.parse(0)
			if !ok || arg.fn != "" {
				return calcValue{}, false
			}
			args = append(args, arg.n)
			if parser.pos >= len(parser.tokens) || parser.tokens[parser.pos].text != "," {
				break
			}
			parser.pos++
		}
	}
	if parser.pos >= len(parser.tokens) || parser.tokens[parser.pos].text != ")" {
		return calcValue{}, false
	}
	parser.pos++
	result, ok := calcCall(token, args)
	return calcValue{n: result}, ok
}

func calcApply(operator string, left, right calcValue) (calcValue, bool) {
	if operator == "|>" {
		if left.fn != "" || right.fn == "" {
			return calcValue{}, false
		}
		result, ok := calcCall(right.fn, []float64{left.n})
		return calcValue{n: result}, ok
	}
	if operator == "<|" {
		if left.fn != "" && right.fn == "" {
			result, ok := calcCall(left.fn, []float64{right.n})
			return calcValue{n: result}, ok
		}
		if left.fn == "" && right.fn != "" {
			result, ok := calcCall(right.fn, []float64{left.n})
			return calcValue{n: result}, ok
		}
		return calcValue{}, false
	}
	if left.fn != "" || right.fn != "" {
		return calcValue{}, false
	}
	a, b := left.n, right.n
	switch operator {
	case "+":
		return calcValue{n: a + b}, true
	case "-":
		return calcValue{n: a - b}, true
	case "*":
		return calcValue{n: a * b}, true
	case "/":
		if b == 0 {
			return calcValue{}, false
		}
		return calcValue{n: a / b}, true
	case "%":
		if b == 0 {
			return calcValue{}, false
		}
		return calcValue{n: math.Mod(a, b)}, true
	case "**":
		return calcValue{n: math.Pow(a, b)}, true
	case "&", "|", "^":
		leftInt, leftOK := calcInteger(a)
		rightInt, rightOK := calcInteger(b)
		if !leftOK || !rightOK {
			return calcValue{}, false
		}
		if operator == "&" {
			return calcValue{n: float64(leftInt & rightInt)}, true
		}
		if operator == "|" {
			return calcValue{n: float64(leftInt | rightInt)}, true
		}
		return calcValue{n: float64(leftInt ^ rightInt)}, true
	case "<<", ">>", ">>>", "<<<":
		leftInt, leftOK := calcInteger(a)
		shift, shiftOK := calcInteger(b)
		if !leftOK || !shiftOK || shift < 0 || shift > 63 {
			return calcValue{}, false
		}
		if operator == "<<" {
			return calcValue{n: float64(leftInt << uint(shift))}, true
		}
		if operator == ">>" {
			return calcValue{n: float64(leftInt >> uint(shift))}, true
		}
		value := uint64(leftInt)
		if operator == ">>>" {
			return calcValue{n: float64(value >> uint(shift))}, true
		}
		return calcValue{n: float64(value<<uint(shift) | value>>(64-uint(shift)&63))}, true
	default:
		return calcValue{}, false
	}
}

func calcCall(name string, args []float64) (float64, bool) {
	name = strings.ToLower(name)
	if len(args) == 1 {
		value := args[0]
		switch name {
		case "abs":
			return math.Abs(value), true
		case "double":
			return value * 2, true
		case "sqrt":
			if value < 0 {
				return 0, false
			}
			return math.Sqrt(value), true
		case "floor":
			return math.Floor(value), true
		case "ceil":
			return math.Ceil(value), true
		case "round":
			return math.Round(value), true
		case "trunc":
			return math.Trunc(value), true
		case "sin":
			return math.Sin(value), true
		case "cos":
			return math.Cos(value), true
		case "tan":
			return math.Tan(value), true
		case "log":
			if value <= 0 {
				return 0, false
			}
			return math.Log10(value), true
		case "ln":
			if value <= 0 {
				return 0, false
			}
			return math.Log(value), true
		case "exp":
			return math.Exp(value), true
		}
	}
	if len(args) == 2 {
		a, b := args[0], args[1]
		switch name {
		case "min":
			return math.Min(a, b), true
		case "max":
			return math.Max(a, b), true
		case "pow":
			return math.Pow(a, b), true
		}
	}
	if len(args) == 3 && name == "clamp" {
		return math.Max(args[1], math.Min(args[0], args[2])), true
	}
	return 0, false
}

func calcInteger(value float64) (int64, bool) {
	const int64Limit = 9223372036854775808.0
	if math.Trunc(value) != value || value < -int64Limit || value >= int64Limit {
		return 0, false
	}
	return int64(value), true
}
