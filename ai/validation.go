package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type schemaIssue struct {
	path []string
	msg  string
}

func ValidateToolCall(tools []Tool, call any) (map[string]any, error) {
	tc, err := extractToolCall(call)
	if err != nil {
		return nil, err
	}
	for _, tool := range tools {
		f := tool.ToolSchema()
		if f.Name == tc.Name {
			return ValidateToolArguments(tool, tc)
		}
	}
	return nil, fmt.Errorf("Tool %q not found", tc.Name)
}

func ValidateToolArguments(tool Tool, call any) (map[string]any, error) {
	var (
		tc  ToolCall
		err error
	)
	if m, ok := call.(map[string]any); ok {
		_, hasErrorField := m["argumentsError"]
		isEnvelope := hasErrorField
		if rawArgs, hasArgs := m["arguments"]; hasArgs && !isEnvelope {
			switch rawArgs.(type) {
			case map[string]any, string:
				isEnvelope = m["id"] != nil || m["name"] != nil || m["type"] == "toolCall"
			}
		}
		if isEnvelope {
			tc, err = extractToolCall(m)
		} else {
			tc = ToolCall{Type: "toolCall", Name: tool.ToolSchema().Name, Arguments: m}
		}
	} else {
		tc, err = extractToolCall(call)
	}
	if err != nil {
		return nil, err
	}
	name := tc.Name
	if name == "" {
		name = tool.ToolSchema().Name
	}
	if tc.ArgumentsError != "" {
		return nil, fmt.Errorf("Invalid arguments for tool %q: %s", name, tc.ArgumentsError)
	}
	args, cloneErr := cloneValidationMap(tc.Arguments, map[uintptr]bool{}, 0)
	if cloneErr != "" {
		return nil, fmt.Errorf("Validation failed for tool %q:\n  - root: %s", name, cloneErr)
	}
	root := schemaMap(tool.ToolSchema().Parameters)
	value, issues := applySchema(root, args, root, nil, &schemaWalkState{active: map[schemaRefVisit]bool{}})
	if len(issues) == 0 {
		if m, ok := value.(map[string]any); ok {
			return m, nil
		}
	}
	if len(issues) == 0 {
		issues = append(issues, schemaIssue{msg: "Tool arguments must be a JSON object"})
	}
	var lines []string
	for _, issue := range issues {
		p := "root"
		if len(issue.path) > 0 {
			p = strings.Join(issue.path, ".")
		}
		lines = append(lines, "  - "+p+": "+issue.msg)
	}
	recv, _ := json.MarshalIndent(tc.Arguments, "", "  ")
	return nil, fmt.Errorf("Validation failed for tool %q:\n%s\n\nReceived arguments:\n%s", name, strings.Join(lines, "\n"), recv)
}

func extractToolCall(call any) (ToolCall, error) {
	switch c := call.(type) {
	case ToolCall:
		if c.Arguments == nil {
			c.Arguments = map[string]any{}
		}
		return c, nil
	case *ToolCall:
		if c == nil {
			return ToolCall{}, errors.New("nil tool call")
		}
		return extractToolCall(*c)
	case Call:
		parsed := ParseToolCallArguments(c.Function.Arguments)
		parsed.ID = c.ID
		parsed.Name = c.Function.Name
		return parsed, nil
	case *Call:
		if c == nil {
			return ToolCall{}, errors.New("nil tool call")
		}
		return extractToolCall(*c)
	case string:
		return ParseToolCallArguments(c), nil
	case json.RawMessage:
		return ParseToolCallArguments(string(c)), nil
	case map[string]any:
		out := ToolCall{ID: stringValue(c["id"]), Type: "toolCall", Name: stringValue(c["name"]), ArgumentsError: stringValue(c["argumentsError"])}
		switch args := c["arguments"].(type) {
		case map[string]any:
			out.Arguments = cloneJSONMap(args)
			return out, nil
		case string:
			parsed := ParseToolCallArguments(args)
			out.Arguments = parsed.Arguments
			out.ArgumentsError = firstNonEmpty(out.ArgumentsError, parsed.ArgumentsError)
			return out, nil
		case nil:
			out.Arguments = map[string]any{}
			return out, nil
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return ToolCall{}, err
		}
		var tc struct {
			ID             string          `json:"id"`
			Name           string          `json:"name"`
			Arguments      json.RawMessage `json:"arguments"`
			ArgumentsError string          `json:"argumentsError"`
		}
		if err := json.Unmarshal(raw, &tc); err != nil || len(tc.Arguments) == 0 {
			return ToolCall{}, errors.New("invalid tool call map")
		}
		parsed := ParseToolCallArguments(string(tc.Arguments))
		return ToolCall{ID: tc.ID, Type: "toolCall", Name: tc.Name, Arguments: parsed.Arguments, ArgumentsError: firstNonEmpty(tc.ArgumentsError, parsed.ArgumentsError)}, nil
	default:
		return ToolCall{}, fmt.Errorf("unsupported tool call type %T", call)
	}
}

func schemaMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func schemaTypes(s map[string]any) []string {
	switch t := s["type"].(type) {
	case string:
		if t != "" {
			return []string{t}
		}
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, v := range t {
			if str, ok := v.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	if _, ok := s["properties"]; ok {
		return []string{"object"}
	}
	return nil
}

func resolveSchemaRef(ref string, root map[string]any) (map[string]any, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = root
	for _, part := range parts {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	m, ok := cur.(map[string]any)
	return m, ok
}

const maxSchemaDepth = 200

type schemaRefVisit struct {
	ref string
	ptr uintptr
}

type schemaWalkState struct {
	active map[schemaRefVisit]bool
	depth  int
}

func valueReferencePointer(value any) uintptr {
	if value == nil {
		return 0
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Map, reflect.Pointer, reflect.Slice:
		if rv.IsNil() {
			return 0
		}
		return rv.Pointer()
	default:
		return 0
	}
}

func cloneValidationMap(in map[string]any, active map[uintptr]bool, depth int) (map[string]any, string) {
	if in == nil {
		return map[string]any{}, ""
	}
	if depth >= maxSchemaDepth {
		return nil, "maximum argument nesting depth exceeded"
	}
	ptr := reflect.ValueOf(in).Pointer()
	if active[ptr] {
		return nil, "cyclic object reference is not allowed"
	}
	active[ptr] = true
	defer delete(active, ptr)
	out := make(map[string]any, len(in))
	for k, v := range in {
		cv, msg := cloneValidationValue(v, active, depth+1)
		if msg != "" {
			return nil, msg
		}
		out[k] = cv
	}
	return out, ""
}

func cloneValidationValue(v any, active map[uintptr]bool, depth int) (any, string) {
	switch x := v.(type) {
	case map[string]any:
		return cloneValidationMap(x, active, depth)
	case []any:
		if depth >= maxSchemaDepth {
			return nil, "maximum argument nesting depth exceeded"
		}
		ptr := valueReferencePointer(x)
		if ptr != 0 {
			if active[ptr] {
				return nil, "cyclic array reference is not allowed"
			}
			active[ptr] = true
			defer delete(active, ptr)
		}
		out := make([]any, len(x))
		for i, item := range x {
			cv, msg := cloneValidationValue(item, active, depth+1)
			if msg != "" {
				return nil, msg
			}
			out[i] = cv
		}
		return out, ""
	default:
		return v, ""
	}
}

func applySchema(s map[string]any, value any, root map[string]any, path []string, state *schemaWalkState) (any, []schemaIssue) {
	if s == nil {
		return value, nil
	}
	if state == nil {
		state = &schemaWalkState{active: map[schemaRefVisit]bool{}}
	}
	if state.depth >= maxSchemaDepth {
		return value, []schemaIssue{{path: path, msg: "maximum schema recursion depth exceeded"}}
	}
	state.depth++
	defer func() { state.depth-- }()
	if ref, ok := s["$ref"].(string); ok {
		target, found := resolveSchemaRef(ref, root)
		if !found {
			return value, []schemaIssue{{path: path, msg: "Unresolved $ref " + ref}}
		}
		visit := schemaRefVisit{ref: ref, ptr: valueReferencePointer(value)}
		if visit.ptr != 0 {
			if state.active[visit] {
				return value, []schemaIssue{{path: path, msg: "cyclic value reference rejected"}}
			}
			state.active[visit] = true
			defer delete(state.active, visit)
		}
		merged := map[string]any{}
		for k, v := range target {
			merged[k] = v
		}
		for k, v := range s {
			if k != "$ref" {
				merged[k] = v
			}
		}
		return applySchema(merged, value, root, path, state)
	}

	var issues []schemaIssue
	for _, rawSub := range schemaList(s["allOf"]) {
		if sub, ok := rawSub.(map[string]any); ok {
			var subIssues []schemaIssue
			value, subIssues = applySchema(sub, value, root, path, state)
			issues = append(issues, subIssues...)
		}
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		branches := schemaList(s[key])
		if len(branches) == 0 {
			continue
		}
		var matchedValue any
		matchedAny := false
		matchCount := 0
		for _, b := range branches {
			bm, ok := b.(map[string]any)
			if !ok {
				continue
			}
			cand, errs := applySchema(bm, deepCopyValue(value), root, path, state)
			if len(errs) == 0 {
				matchCount++
				if !matchedAny {
					matchedValue, matchedAny = cand, true
				}
			}
		}
		if matchCount > 0 && (key != "oneOf" || matchCount == 1) {
			value = matchedValue
		} else if key == "oneOf" && matchCount > 0 {
			issues = append(issues, schemaIssue{path: path, msg: "must match exactly one schema in oneOf"})
		} else {
			issues = append(issues, schemaIssue{path: path, msg: "must match a schema in " + key})
		}
	}
	if notSchema, ok := s["not"].(map[string]any); ok {
		if _, errs := applySchema(notSchema, deepCopyValue(value), root, path, state); len(errs) == 0 {
			issues = append(issues, schemaIssue{path: path, msg: "must not match schema"})
		}
	}
	if ifSchema, ok := s["if"].(map[string]any); ok {
		_, condErrs := applySchema(ifSchema, deepCopyValue(value), root, path, state)
		branch := "else"
		if len(condErrs) == 0 {
			branch = "then"
		}
		if sub, ok := s[branch].(map[string]any); ok {
			var subIssues []schemaIssue
			value, subIssues = applySchema(sub, value, root, path, state)
			issues = append(issues, subIssues...)
		}
	}

	types := schemaTypes(s)
	value = coerceToTypes(value, types)

	if m, ok := value.(map[string]any); ok {
		m = cloneJSONMap(m)
		value = m
		props, _ := s["properties"].(map[string]any)
		required := stringSet(s["required"])
		for k, rawSub := range props {
			sub, ok := rawSub.(map[string]any)
			if !ok {
				continue
			}
			v, exists := m[k]
			if !exists {
				continue
			}
			_, isRef := sub["$ref"]
			if v == nil && !required[k] && !isRef && !propAllowsNull(sub) {
				delete(m, k)
				continue
			}
			coerced, subIssues := applySchema(sub, v, root, appendPath(path, k), state)
			m[k] = coerced
			issues = append(issues, subIssues...)
		}
		if ap, exists := s["additionalProperties"]; exists {
			for k, val := range m {
				if _, known := props[k]; known {
					continue
				}
				switch rule := ap.(type) {
				case bool:
					if !rule {
						issues = append(issues, schemaIssue{path: appendPath(path, k), msg: "additional property is not allowed"})
					}
				case map[string]any:
					coerced, subIssues := applySchema(rule, val, root, appendPath(path, k), state)
					m[k] = coerced
					issues = append(issues, subIssues...)
				}
			}
		}
	}
	if arr, ok := value.([]any); ok {
		if itemSchema, ok := s["items"].(map[string]any); ok {
			arr = append([]any(nil), arr...)
			value = arr
			for i, item := range arr {
				coerced, subIssues := applySchema(itemSchema, item, root, appendPath(path, strconv.Itoa(i)), state)
				arr[i] = coerced
				issues = append(issues, subIssues...)
			}
		}
	}

	issues = append(issues, validateOwnKeywords(s, value, path)...)
	return value, issues
}

func schemaList(v any) []any {
	if v == nil {
		return nil
	}
	if list, ok := v.([]any); ok {
		return list
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

func validateOwnKeywords(s map[string]any, value any, path []string) []schemaIssue {
	var issues []schemaIssue
	types := schemaTypes(s)
	if len(types) > 0 {
		matched := false
		for _, t := range types {
			if matchType(value, t) {
				matched = true
				break
			}
		}
		if !matched {
			return append(issues, schemaIssue{path: path, msg: "expected type " + strings.Join(types, " or ")})
		}
	}
	if enumRaw, ok := s["enum"]; ok {
		found := false
		for _, item := range schemaList(enumRaw) {
			if enumEqual(item, value) {
				found = true
				break
			}
		}
		if !found {
			issues = append(issues, schemaIssue{path: path, msg: "must be one of the allowed values"})
		}
	}
	if c, ok := s["const"]; ok && !enumEqual(c, value) {
		issues = append(issues, schemaIssue{path: path, msg: "must be equal to constant value"})
	}
	if m, ok := value.(map[string]any); ok {
		for _, req := range stringSetKeys(s["required"]) {
			if _, exists := m[req]; !exists {
				issues = append(issues, schemaIssue{path: path, msg: "missing required property " + req})
			}
		}
		if minP, ok := toFloat(s["minProperties"]); ok && float64(len(m)) < minP {
			issues = append(issues, schemaIssue{path: path, msg: "must have at least the minimum number of properties"})
		}
		if maxP, ok := toFloat(s["maxProperties"]); ok && float64(len(m)) > maxP {
			issues = append(issues, schemaIssue{path: path, msg: "must have at most the maximum number of properties"})
		}
	}
	if arr, ok := value.([]any); ok {
		if minI, ok := toFloat(s["minItems"]); ok && float64(len(arr)) < minI {
			issues = append(issues, schemaIssue{path: path, msg: "must NOT have fewer items than required"})
		}
		if maxI, ok := toFloat(s["maxItems"]); ok && float64(len(arr)) > maxI {
			issues = append(issues, schemaIssue{path: path, msg: "must NOT have more items than allowed"})
		}
		if uniq, _ := s["uniqueItems"].(bool); uniq {
			for i := 0; i < len(arr); i++ {
				for j := i + 1; j < len(arr); j++ {
					if enumEqual(arr[i], arr[j]) {
						issues = append(issues, schemaIssue{path: appendPath(path, strconv.Itoa(j)), msg: "must NOT have duplicate items"})
					}
				}
			}
		}
	}
	return append(issues, validateScalarKeywords(s, value, path)...)
}

func validateScalarKeywords(s map[string]any, value any, path []string) []schemaIssue {
	var issues []schemaIssue
	if n, ok := toFloat(value); ok {
		if min, ok := toFloat(s["minimum"]); ok && n < min {
			issues = append(issues, schemaIssue{path: path, msg: fmt.Sprintf("must be >= %v", min)})
		}
		if max, ok := toFloat(s["maximum"]); ok && n > max {
			issues = append(issues, schemaIssue{path: path, msg: fmt.Sprintf("must be <= %v", max)})
		}
		if exMin, ok := toFloat(s["exclusiveMinimum"]); ok && n <= exMin {
			issues = append(issues, schemaIssue{path: path, msg: fmt.Sprintf("must be > %v", exMin)})
		}
		if exMax, ok := toFloat(s["exclusiveMaximum"]); ok && n >= exMax {
			issues = append(issues, schemaIssue{path: path, msg: fmt.Sprintf("must be < %v", exMax)})
		}
		if mult, ok := toFloat(s["multipleOf"]); ok && mult > 0 {
			q := n / mult
			if math.Abs(q-math.Round(q)) > 1e-9 {
				issues = append(issues, schemaIssue{path: path, msg: fmt.Sprintf("must be a multiple of %v", mult)})
			}
		}
	}
	if str, ok := value.(string); ok {
		runes := []rune(str)
		if minL, ok := toFloat(s["minLength"]); ok && float64(len(runes)) < minL {
			issues = append(issues, schemaIssue{path: path, msg: "string is shorter than minimum length"})
		}
		if maxL, ok := toFloat(s["maxLength"]); ok && float64(len(runes)) > maxL {
			issues = append(issues, schemaIssue{path: path, msg: "string is longer than maximum length"})
		}
		if pat, ok := s["pattern"].(string); ok {
			re, err := regexp.Compile(pat)
			if err != nil {
				issues = append(issues, schemaIssue{path: path, msg: "invalid schema pattern"})
			} else if !re.MatchString(str) {
				issues = append(issues, schemaIssue{path: path, msg: "string does not match pattern " + pat})
			}
		}
	}
	return issues
}

func propAllowsNull(rawSub any) bool {
	sub, ok := rawSub.(map[string]any)
	if !ok {
		return false
	}
	for _, t := range schemaTypes(sub) {
		if t == "null" {
			return true
		}
	}
	return false
}

func appendPath(path []string, elem string) []string {
	next := make([]string, len(path), len(path)+1)
	copy(next, path)
	return append(next, elem)
}

func stringSet(raw any) map[string]bool {
	out := map[string]bool{}
	switch list := raw.(type) {
	case []string:
		for _, v := range list {
			out[v] = true
		}
	case []any:
		for _, v := range list {
			if s, ok := v.(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

func coerceToTypes(v any, types []string) any {
	if len(types) == 0 {
		return v
	}
	for _, t := range types {
		if matchType(v, t) {
			return normalizeTypedValue(v, t)
		}
	}
	has := func(t string) bool {
		for _, x := range types {
			if x == t {
				return true
			}
		}
		return false
	}
	switch val := v.(type) {
	case string:
		trimmed := strings.TrimSpace(val)
		if has("object") && strings.HasPrefix(trimmed, "{") {
			if m, err := ParseJSONWithRepair(trimmed); err == nil {
				if mm, ok := m.(map[string]any); ok {
					return mm
				}
			}
		}
		if has("array") && strings.HasPrefix(trimmed, "[") {
			var arr []any
			if json.Unmarshal([]byte(trimmed), &arr) == nil {
				return arr
			}
		}
	}
	for _, t := range types {
		if next, ok := coercePrimitive(v, t); ok {
			return next
		}
	}
	return v
}

func coercePrimitive(v any, typ string) (any, bool) {
	switch typ {
	case "string":
		switch x := v.(type) {
		case nil:
			return "null", true
		case string:
			return x, true
		case bool:
			return strconv.FormatBool(x), true
		default:
			if n, ok := toFloat(v); ok {
				return strconv.FormatFloat(n, 'f', -1, 64), true
			}
		}
	case "number", "integer":
		var n float64
		switch x := v.(type) {
		case nil:
			n = 0
		case bool:
			if x {
				n = 1
			}
		case string:
			trimmed := strings.TrimSpace(x)
			if trimmed == "" {
				n = 0
			} else if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
				n = parsed
			} else if strings.EqualFold(trimmed, "false") {
				n = 0
			} else if strings.EqualFold(trimmed, "true") {
				n = 1
			} else {
				return nil, false
			}
		case json.Number:
			parsed, err := x.Float64()
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return nil, false
			}
			n = parsed
		default:
			parsed, ok := toFloat(v)
			if !ok {
				return nil, false
			}
			n = parsed
		}
		if typ == "integer" {
			n = math.Trunc(n)
		}
		return n, true
	case "boolean":
		switch x := v.(type) {
		case nil:
			return false, true
		case bool:
			return x, true
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true", "1":
				return true, true
			case "false", "0":
				return false, true
			}
		default:
			if n, ok := toFloat(v); ok {
				if n == 0 {
					return false, true
				}
				if n == 1 {
					return true, true
				}
			}
		}
	case "null":
		switch x := v.(type) {
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "undefined", "null", "", "0":
				return nil, true
			}
		case bool:
			if !x {
				return nil, true
			}
		default:
			if n, ok := toFloat(v); ok && n == 0 {
				return nil, true
			}
		}
	case "array":
		if v == nil {
			return []any{nil}, true
		}
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			out := make([]any, rv.Len())
			for i := range out {
				out[i] = rv.Index(i).Interface()
			}
			return out, true
		}
		return []any{v}, true
	}
	return nil, false
}

func normalizeTypedValue(v any, t string) any {
	if t == "array" && v != nil {
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			out := make([]any, rv.Len())
			for i := range out {
				out[i] = rv.Index(i).Interface()
			}
			return out
		}
	}
	return v
}

func matchType(v any, t string) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		if v == nil {
			return false
		}
		k := reflect.TypeOf(v).Kind()
		return k == reflect.Slice || k == reflect.Array
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := toFloat(v)
		return ok
	case "integer":
		n, ok := toFloat(v)
		return ok && math.Trunc(n) == n
	case "null":
		return v == nil
	default:
		return true
	}
}

func toFloat(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		f = float64(n)
	case int8:
		f = float64(n)
	case int16:
		f = float64(n)
	case int64:
		f = float64(n)
	case int32:
		f = float64(n)
	case uint:
		f = float64(n)
	case uint8:
		f = float64(n)
	case uint16:
		f = float64(n)
	case uint32:
		f = float64(n)
	case uint64:
		f = float64(n)
	case json.Number:
		parsed, err := n.Float64()
		if err != nil {
			return 0, false
		}
		f = parsed
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func validateOnly(s map[string]any, v any, root map[string]any, path []string, state *schemaWalkState) []schemaIssue {
	_, issues := applySchema(s, v, root, path, state)
	return issues
}

func stringSetKeys(raw any) []string {
	set := stringSet(raw)
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func enumEqual(a, b any) bool {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		return af == bf
	}
	return reflect.DeepEqual(a, b)
}
