package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

const validJSONEscapes = `"\/bfnrt`

func RepairJSON(raw string) string {
	var b strings.Builder
	b.Grow(len(raw) + 8)
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			b.WriteByte(c)
			if c == '"' {
				inString = true
			}
			continue
		}
		switch c {
		case '"':
			b.WriteByte(c)
			inString = false
		case '\\':
			if i+1 >= len(raw) {
				b.WriteString(`\\`)
				continue
			}
			next := raw[i+1]
			if next == 'u' {
				if i+5 < len(raw) && isHex4(raw[i+2:i+6]) {
					b.WriteString(raw[i : i+6])
					i += 5
					continue
				}
				b.WriteString(`\\`)
				continue
			}
			if strings.IndexByte(validJSONEscapes, next) >= 0 {
				b.WriteByte('\\')
				b.WriteByte(next)
				i++
				continue
			}
			b.WriteString(`\\`)
		default:
			if c <= 0x1f {
				switch c {
				case '\b':
					b.WriteString(`\b`)
				case '\f':
					b.WriteString(`\f`)
				case '\n':
					b.WriteString(`\n`)
				case '\r':
					b.WriteString(`\r`)
				case '\t':
					b.WriteString(`\t`)
				default:
					fmt.Fprintf(&b, `\u%04x`, c)
				}
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func ParseJSONWithRepair(raw string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err == nil {
		return v, nil
	} else {
		repaired := RepairJSON(raw)
		if repaired != raw {
			if rerr := json.Unmarshal([]byte(repaired), &v); rerr == nil {
				return v, nil
			}
		}
		return nil, err
	}
}

func ParseToolCallArguments(raw string) ToolCall {
	if strings.TrimSpace(raw) == "" {
		return ToolCall{Type: "toolCall", Arguments: map[string]any{}}
	}
	v, err := ParseJSONWithRepair(raw)
	if err == nil {
		if m, ok := v.(map[string]any); ok {
			return ToolCall{Type: "toolCall", Arguments: m}
		}
		err = errors.New("Tool arguments must be a JSON object")
	}
	return ToolCall{
		Type:           "toolCall",
		Arguments:      map[string]any{},
		ArgumentsError: fmt.Sprintf("%s\n\nReceived arguments:\n%s", err.Error(), raw),
	}
}

func ParseStreamingJSON(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}
	}
	if v, err := ParseJSONWithRepair(raw); err == nil {
		if m, ok := v.(map[string]any); ok {
			return m
		}
	}
	p := &lenientParser{s: raw}
	p.skipSpaceAndCommas()
	v, ok := p.parseValue(0)
	if !ok || v == nil {
		return map[string]any{}
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

type lenientParser struct {
	s string
	i int
}

func (p *lenientParser) skipSpaceAndCommas() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r', ',':
			p.i++
		default:
			return
		}
	}
}

func (p *lenientParser) parseValue(depth int) (any, bool) {
	if depth > 128 {
		return nil, false
	}
	p.skipSpaceAndCommas()
	if p.i >= len(p.s) {
		return nil, false
	}
	switch p.s[p.i] {
	case '{':
		return p.parseObject(depth + 1)
	case '[':
		return p.parseArray(depth + 1)
	case '"', '\'':
		s := p.parseString()
		return s, true
	case 't':
		return p.parseLiteral("true")
	case 'f':
		return p.parseLiteral("false")
	case 'n':
		v, ok := p.parseLiteral("null")
		if ok && v == nil {
			return nil, true
		}
		return v, ok
	default:
		return p.parseNumberOrWord()
	}
}

func (p *lenientParser) parseObject(depth int) (map[string]any, bool) {
	p.i++
	out := map[string]any{}
	for {
		p.skipSpaceAndCommas()
		if p.i >= len(p.s) {
			return out, true
		}
		if p.s[p.i] == '}' {
			p.i++
			return out, true
		}
		start := p.i
		var key string
		if p.s[p.i] == '"' || p.s[p.i] == '\'' {
			key = p.parseString()
		} else {
			for p.i < len(p.s) {
				c := p.s[p.i]
				if c == ':' || c == '}' || c == '{' || c == '[' || c == ']' || c == ',' || c == '"' || c == ' ' || c == '\n' || c == '\r' || c == '\t' {
					break
				}
				p.i++
			}
			key = p.s[start:p.i]
		}
		p.skipSpace()
		if p.i < len(p.s) && p.s[p.i] == ':' {
			p.i++
		}
		p.skipSpace()
		if p.i >= len(p.s) || p.s[p.i] == '}' || p.s[p.i] == ',' {
			if key != "" {
				return out, true
			}
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
				continue
			}
			return out, true
		}
		val, ok := p.parseValue(depth)
		if key != "" && ok {
			out[key] = val
		}
		if p.i == start {
			p.i++
		}
	}
}

func (p *lenientParser) skipSpace() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *lenientParser) parseArray(depth int) ([]any, bool) {
	p.i++
	var out []any
	for {
		p.skipSpaceAndCommas()
		if p.i >= len(p.s) {
			return out, true
		}
		if p.s[p.i] == ']' {
			p.i++
			return out, true
		}
		start := p.i
		v, ok := p.parseValue(depth)
		if ok {
			out = append(out, v)
		}
		if p.i == start {
			p.i++
		}
	}
}

func (p *lenientParser) parseString() string {
	quote := p.s[p.i]
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		if c == quote {
			return b.String()
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if p.i >= len(p.s) {
			return b.String()
		}
		esc := p.s[p.i]
		p.i++
		switch esc {
		case '"', '\\', '/', '\'':
			b.WriteByte(esc)
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			if p.i+4 <= len(p.s) && isHex4(p.s[p.i:p.i+4]) {
				r, _ := strconv.ParseUint(p.s[p.i:p.i+4], 16, 16)
				p.i += 4
				decoded := rune(r)
				if utf16.IsSurrogate(decoded) && p.i+6 <= len(p.s) && p.s[p.i:p.i+2] == `\u` && isHex4(p.s[p.i+2:p.i+6]) {
					r2, _ := strconv.ParseUint(p.s[p.i+2:p.i+6], 16, 16)
					pair := utf16.DecodeRune(decoded, rune(r2))
					if pair != 0xFFFD {
						b.WriteRune(pair)
						p.i += 6
						continue
					}
				}
				b.WriteRune(decoded)
			} else {
				b.WriteString(`\u`)
			}
		default:
			b.WriteByte('\\')
			b.WriteByte(esc)
		}
	}
	return b.String()
}

func (p *lenientParser) parseLiteral(target string) (any, bool) {
	start := p.i
	for p.i < len(p.s) && ((p.s[p.i] >= 'a' && p.s[p.i] <= 'z') || (p.s[p.i] >= 'A' && p.s[p.i] <= 'Z')) {
		p.i++
	}
	word := strings.ToLower(p.s[start:p.i])
	if word == "" {
		return nil, false
	}
	if word == target {
		switch target {
		case "true":
			return true, true
		case "false":
			return false, true
		default:
			return nil, true
		}
	}
	if strings.HasPrefix(target, word) {
		switch target {
		case "true":
			return true, true
		case "false":
			return false, true
		default:
			return nil, true
		}
	}
	return nil, false
}

func (p *lenientParser) parseNumberOrWord() (any, bool) {
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			p.i++
			continue
		}
		break
	}
	if p.i > start {
		raw := p.s[start:p.i]
		for len(raw) > 0 {
			if isValidJSONNumber(raw) {
				v, err := strconv.ParseFloat(raw, 64)
				if err == nil {
					return v, true
				}
			}
			raw = raw[:len(raw)-1]
		}
		p.i = start
	}
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			break
		}
		p.i++
	}
	return nil, false
}

func isValidJSONNumber(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '-' {
		i++
		if i >= len(s) {
			return false
		}
	}
	if s[i] == '0' {
		i++
	} else if s[i] >= '1' && s[i] <= '9' {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	} else {
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}

type JSONPath []any

type JSONChange struct {
	Kind  string   `json:"kind"`
	Path  JSONPath `json:"path"`
	Value any      `json:"value,omitempty"`
	Text  string   `json:"text,omitempty"`
}

type StreamingJSONParser struct {
	mu  sync.Mutex
	raw strings.Builder
}

func (p *StreamingJSONParser) Append(text string) []JSONChange {
	p.mu.Lock()
	before := p.snapshotLocked()
	p.raw.WriteString(text)
	after := p.parseLocked()
	p.mu.Unlock()
	return diffJSONValues(before, after)
}

func (p *StreamingJSONParser) parseLocked() any {
	if strings.TrimSpace(p.raw.String()) == "" {
		return nil
	}
	if v, err := ParseJSONWithRepair(p.raw.String()); err == nil {
		return v
	}
	pp := &lenientParser{s: p.raw.String()}
	return pp.parseValueRoot()
}

func (p *lenientParser) parseValueRoot() any {
	v, ok := p.parseValue(0)
	if !ok {
		return nil
	}
	return v
}

func (p *StreamingJSONParser) snapshotLocked() any {
	return deepCopyValue(p.parseLocked())
}

func (p *StreamingJSONParser) Snapshot() any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.parseLocked()
}

func diffJSONValues(before, after any) []JSONChange {
	bm, bIsMap := before.(map[string]any)
	am, aIsMap := after.(map[string]any)
	if bIsMap && aIsMap {
		var changes []JSONChange
		for k, av := range am {
			bv, exists := bm[k]
			if !exists {
				changes = append(changes, JSONChange{Kind: "set", Path: JSONPath{k}, Value: deepCopyValue(av)})
				continue
			}
			bs, bStr := bv.(string)
			as, aStr := av.(string)
			if bStr && aStr && strings.HasPrefix(as, bs) && len(as) > len(bs) {
				changes = append(changes, JSONChange{Kind: "append", Path: JSONPath{k}, Text: as[len(bs):]})
				continue
			}
			if !jsonValuesEqual(bv, av) {
				changes = append(changes, JSONChange{Kind: "set", Path: JSONPath{k}, Value: deepCopyValue(av)})
			}
		}
		return changes
	}
	if jsonValuesEqual(before, after) {
		return nil
	}
	return []JSONChange{{Kind: "set", Path: JSONPath{}, Value: deepCopyValue(after)}}
}

func jsonValuesEqual(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

type ToolCallArgumentsStream struct {
	raw strings.Builder
}

func (s *ToolCallArgumentsStream) Text() string { return s.raw.String() }

func (s *ToolCallArgumentsStream) Append(delta string) map[string]any {
	s.raw.WriteString(delta)
	return ParseStreamingJSON(s.raw.String())
}

func (s *ToolCallArgumentsStream) Replace(text string) (string, map[string]any) {
	cur := s.raw.String()
	delta := text
	if strings.HasPrefix(text, cur) {
		delta = strings.TrimPrefix(text, cur)
		s.raw.WriteString(delta)
	} else {
		s.raw.Reset()
		s.raw.WriteString(text)
	}
	return delta, ParseStreamingJSON(text)
}

func (s *ToolCallArgumentsStream) Finish() (map[string]any, string) {
	parsed := ParseToolCallArguments(s.raw.String())
	return parsed.Arguments, parsed.ArgumentsError
}
