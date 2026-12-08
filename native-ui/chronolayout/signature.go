package chronolayout

import (
	"math"
	"strconv"
	"strings"
)

// componentSignature matches JSON.stringify byte-for-byte for valid UTF-8 IDs
// and finite numbers. Unpaired UTF-16 surrogates are unsupported at Go's UTF-8
// boundary. The returned string is an opaque cache key for Go/JavaScript cache
// round trips.
func componentSignature(group componentInput) string {
	var encoded strings.Builder
	encoded.WriteString("[[")
	for index, node := range group.nodes {
		if index > 0 {
			encoded.WriteByte(',')
		}
		encoded.WriteByte('[')
		appendJSONString(&encoded, node.ID)
		encoded.WriteByte(',')
		encoded.WriteString(formatJSNumber(node.Width))
		encoded.WriteByte(',')
		encoded.WriteString(formatJSNumber(node.Height))
		encoded.WriteByte(']')
	}
	encoded.WriteString("],[")
	for index, edge := range group.edges {
		if index > 0 {
			encoded.WriteByte(',')
		}
		encoded.WriteByte('[')
		appendJSONString(&encoded, edge.ID)
		encoded.WriteByte(',')
		appendJSONString(&encoded, edge.Source)
		encoded.WriteByte(',')
		appendJSONString(&encoded, edge.Target)
		encoded.WriteByte(',')
		encoded.WriteString(formatJSNumber(edge.PairingOrder))
		encoded.WriteByte(']')
	}
	encoded.WriteString("]]")
	return encoded.String()
}

func appendJSONString(encoded *strings.Builder, value string) {
	encoded.WriteByte('"')
	for _, char := range value {
		switch char {
		case '"':
			encoded.WriteString(`\"`)
		case '\\':
			encoded.WriteString(`\\`)
		case '\b':
			encoded.WriteString(`\b`)
		case '\f':
			encoded.WriteString(`\f`)
		case '\n':
			encoded.WriteString(`\n`)
		case '\r':
			encoded.WriteString(`\r`)
		case '\t':
			encoded.WriteString(`\t`)
		default:
			if char < 0x20 {
				encoded.WriteString(`\u00`)
				encoded.WriteByte(lowerHex[byte(char)>>4])
				encoded.WriteByte(lowerHex[byte(char)&0x0f])
			} else {
				// JSON.stringify does not HTML-escape or escape U+2028/U+2029.
				encoded.WriteRune(char)
			}
		}
	}
	encoded.WriteByte('"')
}

const lowerHex = "0123456789abcdef"

// formatJSNumber applies JSON.stringify's number spelling to a finite float.
// Go and JavaScript choose the same shortest round-tripping digits, but use
// different cutoffs for decimal versus exponent notation.
func formatJSNumber(value float64) string {
	if value == 0 {
		return "0"
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "null"
	}
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	shortest := strconv.FormatFloat(value, 'g', -1, 64)
	mantissa := shortest
	exponent := 0
	if at := strings.IndexByte(shortest, 'e'); at >= 0 {
		mantissa = shortest[:at]
		exponent, _ = strconv.Atoi(shortest[at+1:])
	}
	decimalPosition := len(mantissa) + exponent
	if at := strings.IndexByte(mantissa, '.'); at >= 0 {
		decimalPosition = at + exponent
		mantissa = mantissa[:at] + mantissa[at+1:]
	}
	leadingZeroes := 0
	for leadingZeroes < len(mantissa) && mantissa[leadingZeroes] == '0' {
		leadingZeroes++
	}
	mantissa = mantissa[leadingZeroes:]
	decimalPosition -= leadingZeroes
	significantExponent := decimalPosition - 1

	if significantExponent >= -6 && significantExponent < 21 {
		switch {
		case decimalPosition <= 0:
			return sign + "0." + strings.Repeat("0", -decimalPosition) + mantissa
		case decimalPosition >= len(mantissa):
			return sign + mantissa + strings.Repeat("0", decimalPosition-len(mantissa))
		default:
			return sign + mantissa[:decimalPosition] + "." + mantissa[decimalPosition:]
		}
	}

	coefficient := mantissa[:1]
	if len(mantissa) > 1 {
		coefficient += "." + mantissa[1:]
	}
	exponentSign := ""
	if significantExponent >= 0 {
		exponentSign = "+"
	}
	return sign + coefficient + "e" + exponentSign + strconv.Itoa(significantExponent)
}
