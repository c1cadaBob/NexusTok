// 请求补丁适配自 QuantumNous/new-api 的 pkg/requestpatch（bb30732），仅开放宿主支持的效果。
package requestpatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/tidwall/gjson"
	"golang.org/x/net/http/httpguts"
)

const (
	EffectJSONPatch   = "json.patch"
	EffectHeaderPatch = "header.patch"

	EffectReasoningSet = "reasoning.set"
)

const (
	MaxEffects    = 32
	MaxOperations = 512
	MaxHeaders    = 64
	maxDepth      = 128

	maxEffortLength = 32
)

type Effect struct {
	Type string

	Ops []Operation

	Set    map[string]string
	Remove []string

	Effort   string
	Override bool
}

type Operation struct {
	Op    string
	Path  string
	From  string
	Value json.RawMessage
}

func DecodeEffects(data []byte, allowed ...string) ([]Effect, error) {
	var items []json.RawMessage
	if err := common.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("effects must be an array")
	}
	if len(items) > MaxEffects {
		return nil, fmt.Errorf("effects must not exceed %d entries", MaxEffects)
	}
	effects := make([]Effect, 0, len(items))
	operations := 0
	for index, item := range items {
		members, err := objectMembers(item, fmt.Sprintf("effects[%d]", index))
		if err != nil {
			return nil, err
		}
		var effect Effect
		if err = decodeString(members["type"], &effect.Type); err != nil || effect.Type == "" {
			return nil, fmt.Errorf("effects[%d].type must be a string", index)
		}
		if !slices.Contains(allowed, effect.Type) {
			return nil, fmt.Errorf("effects[%d].type %q is not supported", index, effect.Type)
		}
		switch effect.Type {
		case EffectJSONPatch:
			if err = onlyMembers(members, fmt.Sprintf("effects[%d]", index), "type", "ops"); err != nil {
				return nil, err
			}
			effect.Ops, err = decodeOperations(members["ops"], index)
			if err != nil {
				return nil, err
			}
			operations += len(effect.Ops)
			if operations > MaxOperations {
				return nil, fmt.Errorf("effects must not exceed %d json.patch operations", MaxOperations)
			}
		case EffectHeaderPatch:
			if err = onlyMembers(members, fmt.Sprintf("effects[%d]", index), "type", "set", "remove"); err != nil {
				return nil, err
			}
			if raw, ok := members["set"]; ok && !isNull(raw) {
				if err = common.Unmarshal(raw, &effect.Set); err != nil {
					return nil, fmt.Errorf("effects[%d].set must map header names to strings", index)
				}
			}
			if raw, ok := members["remove"]; ok && !isNull(raw) {
				if err = common.Unmarshal(raw, &effect.Remove); err != nil {
					return nil, fmt.Errorf("effects[%d].remove must be an array of header names", index)
				}
			}
			if len(effect.Set)+len(effect.Remove) > MaxHeaders {
				return nil, fmt.Errorf("effects[%d] must not change more than %d headers", index, MaxHeaders)
			}
		case EffectReasoningSet:
			if err = onlyMembers(members, fmt.Sprintf("effects[%d]", index), "type", "effort", "override"); err != nil {
				return nil, err
			}
			if err = decodeString(members["effort"], &effect.Effort); err != nil || effect.Effort == "" || len(effect.Effort) > maxEffortLength {
				return nil, fmt.Errorf("effects[%d].effort must be a non-empty string of at most %d characters", index, maxEffortLength)
			}
			if raw, ok := members["override"]; ok && !isNull(raw) {
				if err = common.Unmarshal(raw, &effect.Override); err != nil {
					return nil, fmt.Errorf("effects[%d].override must be a boolean", index)
				}
			}
		default:
			return nil, fmt.Errorf("effects[%d].type %q is not supported", index, effect.Type)
		}
		effects = append(effects, effect)
	}
	return effects, nil
}

func decodeOperations(data json.RawMessage, effectIndex int) ([]Operation, error) {
	var items []json.RawMessage
	if err := common.Unmarshal(data, &items); err != nil || data == nil {
		return nil, fmt.Errorf("effects[%d].ops must be an array", effectIndex)
	}
	operations := make([]Operation, 0, len(items))
	for index, item := range items {
		subject := fmt.Sprintf("effects[%d].ops[%d]", effectIndex, index)
		members, err := objectMembers(item, subject)
		if err != nil {
			return nil, err
		}
		var operation Operation
		if err = decodeString(members["op"], &operation.Op); err != nil {
			return nil, fmt.Errorf("%s.op must be a string", subject)
		}
		if err = decodeString(members["path"], &operation.Path); err != nil {
			return nil, fmt.Errorf("%s.path must be a string", subject)
		}
		allowed := []string{"op", "path"}
		switch operation.Op {
		case "add", "replace", "test":
			raw, ok := members["value"]
			if !ok {
				return nil, fmt.Errorf("%s.value is required", subject)
			}
			operation.Value = raw
			allowed = append(allowed, "value")
		case "remove":
		case "move", "copy":
			if err = decodeString(members["from"], &operation.From); err != nil {
				return nil, fmt.Errorf("%s.from must be a string", subject)
			}
			allowed = append(allowed, "from")
		default:
			return nil, fmt.Errorf("%s.op %q is not supported", subject, operation.Op)
		}
		if err = onlyMembers(members, subject, allowed...); err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

func objectMembers(data json.RawMessage, subject string) (map[string]json.RawMessage, error) {
	var members map[string]json.RawMessage
	if err := common.Unmarshal(data, &members); err != nil || members == nil {
		return nil, fmt.Errorf("%s must be an object", subject)
	}
	return members, nil
}

func onlyMembers(members map[string]json.RawMessage, subject string, allowed ...string) error {
	for name := range members {
		known := false
		for _, candidate := range allowed {
			if name == candidate {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("%s has unknown member %q", subject, name)
		}
	}
	return nil
}

func decodeString(data json.RawMessage, target *string) error {
	if data == nil {
		return fmt.Errorf("missing")
	}
	return common.Unmarshal(data, target)
}

func isNull(data json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

func MaxBodyBytes() int64 {
	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	return int64(maxMB) << 20
}

// 在独立副本上依次应用全部效果，任一步失败都不写回宿主。
func Apply(body []byte, header http.Header, effects []Effect, protected func(name string) bool) ([]byte, http.Header, error) {
	nextHeader := header.Clone()
	if nextHeader == nil {
		nextHeader = http.Header{}
	}
	var document *node

	// 限制 copy 累计增加的体积，阻止补丁成倍扩张。
	size := int64(len(body))
	for index, effect := range effects {
		switch effect.Type {
		case EffectJSONPatch:
			if document == nil {
				parsed, err := parseDocument(body)
				if err != nil {
					return nil, nil, fmt.Errorf("effects[%d]: %w", index, err)
				}
				document = parsed
			}
			patched, err := applyOperations(document, effect.Ops, &size)
			if err != nil {
				return nil, nil, fmt.Errorf("effects[%d]: %w", index, err)
			}
			document = patched
		case EffectHeaderPatch:
			if err := applyHeaderPatch(nextHeader, effect, protected); err != nil {
				return nil, nil, fmt.Errorf("effects[%d]: %w", index, err)
			}
		default:
			return nil, nil, fmt.Errorf("effects[%d].type %q is not supported", index, effect.Type)
		}
	}
	if document == nil {
		return body, nextHeader, nil
	}
	if document.encodedSize(MaxBodyBytes()) > MaxBodyBytes() {
		return nil, nil, common.ErrRequestBodyTooLarge
	}
	var encoded bytes.Buffer
	encoded.Grow(len(body))
	document.encode(&encoded)
	return encoded.Bytes(), nextHeader, nil
}

var hopByHopHeaders = map[string]struct{}{
	"connection":          {},
	"keep-alive":          {},
	"proxy-connection":    {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
}

func IsProtectedHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "host", "content-length", "content-type", "content-encoding":
		return true
	}
	_, hopByHop := hopByHopHeaders[lower]
	return hopByHop
}

func applyHeaderPatch(header http.Header, effect Effect, protected func(name string) bool) error {
	check := func(name string) error {
		trimmed := strings.TrimSpace(name)
		if !httpguts.ValidHeaderFieldName(trimmed) {
			return fmt.Errorf("header name %q is invalid", name)
		}
		if IsProtectedHeader(trimmed) || (protected != nil && protected(trimmed)) {
			return fmt.Errorf("header %q is protected", trimmed)
		}
		return nil
	}
	for _, name := range effect.Remove {
		if err := check(name); err != nil {
			return err
		}
		header.Del(strings.TrimSpace(name))
	}
	for name, value := range effect.Set {
		if err := check(name); err != nil {
			return err
		}
		if !httpguts.ValidHeaderFieldValue(value) || len(value) > 8192 {
			return fmt.Errorf("header %q has an invalid or oversized value", strings.TrimSpace(name))
		}
		header.Set(strings.TrimSpace(name), value)
	}
	return nil
}

// 保留原始数字、字段顺序和嵌套结构，避免大整数经浮点数转换。
type node struct {
	kind    byte // 对象、数组和标量分别标记为左花括号、左方括号和零
	keys    []string
	rawKeys []string
	values  []*node
	raw     string
}

func parseDocument(body []byte) (*node, error) {
	if !gjson.ValidBytes(body) {
		return nil, fmt.Errorf("json.patch needs a JSON body")
	}
	return parseNode(gjson.ParseBytes(body), 0)
}

func parseValue(raw json.RawMessage) (*node, error) {
	if !gjson.ValidBytes(raw) {
		return nil, fmt.Errorf("value is not valid JSON")
	}
	return parseNode(gjson.ParseBytes(raw), 0)
}

func parseNode(value gjson.Result, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("JSON nests deeper than %d levels", maxDepth)
	}
	switch {
	case value.IsObject():
		parsed := &node{kind: '{'}
		var err error
		value.ForEach(func(key, member gjson.Result) bool {
			var child *node
			if child, err = parseNode(member, depth+1); err != nil {
				return false
			}
			parsed.keys = append(parsed.keys, key.String())
			parsed.rawKeys = append(parsed.rawKeys, key.Raw)
			parsed.values = append(parsed.values, child)
			return true
		})
		return parsed, err
	case value.IsArray():
		parsed := &node{kind: '['}
		var err error
		value.ForEach(func(_, item gjson.Result) bool {
			var child *node
			if child, err = parseNode(item, depth+1); err != nil {
				return false
			}
			parsed.values = append(parsed.values, child)
			return true
		})
		return parsed, err
	default:
		return &node{raw: strings.TrimSpace(value.Raw)}, nil
	}
}

func (n *node) clone() *node {
	cloned := &node{kind: n.kind, raw: n.raw}
	if n.kind == 0 {
		return cloned
	}
	cloned.keys = append([]string(nil), n.keys...)
	cloned.rawKeys = append([]string(nil), n.rawKeys...)
	cloned.values = make([]*node, len(n.values))
	for index, value := range n.values {
		cloned.values[index] = value.clone()
	}
	return cloned
}

func (n *node) encodedSize(limit int64) int64 {
	if n.kind == 0 {
		return int64(len(n.raw))
	}
	size := int64(2)
	for index, value := range n.values {
		if index > 0 {
			size++
		}
		if n.kind == '{' {
			size += int64(len(n.rawKeys[index])) + 1
		}
		if size += value.encodedSize(limit - size); size > limit {
			return size
		}
	}
	return size
}

func (n *node) encode(out *bytes.Buffer) {
	switch n.kind {
	case '{':
		out.WriteByte('{')
		for index, value := range n.values {
			if index > 0 {
				out.WriteByte(',')
			}
			out.WriteString(n.rawKeys[index])
			out.WriteByte(':')
			value.encode(out)
		}
		out.WriteByte('}')
	case '[':
		out.WriteByte('[')
		for index, value := range n.values {
			if index > 0 {
				out.WriteByte(',')
			}
			value.encode(out)
		}
		out.WriteByte(']')
	default:
		out.WriteString(n.raw)
	}
}

func (n *node) member(name string) int {
	for index, key := range n.keys {
		if key == name {
			return index
		}
	}
	return -1
}

func (n *node) setMember(name string, value *node) {
	if index := n.member(name); index >= 0 {
		n.values[index] = value
		return
	}
	encodedName, _ := common.Marshal(name)
	n.keys = append(n.keys, name)
	n.rawKeys = append(n.rawKeys, string(encodedName))
	n.values = append(n.values, value)
}

func (n *node) removeAt(index int) {
	if n.kind == '{' {
		n.keys = append(n.keys[:index], n.keys[index+1:]...)
		n.rawKeys = append(n.rawKeys[:index], n.rawKeys[index+1:]...)
	}
	n.values = append(n.values[:index], n.values[index+1:]...)
}

func parsePointer(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("path %q must be empty or start with /", pointer)
	}
	tokens := strings.Split(pointer[1:], "/")
	for index, token := range tokens {
		for position := 0; position < len(token); position++ {
			if token[position] != '~' {
				continue
			}
			if position+1 >= len(token) || (token[position+1] != '0' && token[position+1] != '1') {
				return nil, fmt.Errorf("path %q has an invalid ~ escape", pointer)
			}
		}
		tokens[index] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return tokens, nil
}

func arrayIndex(token string, length int, allowEnd bool) (int, error) {
	if token == "-" && allowEnd {
		return length, nil
	}
	if token == "" || (len(token) > 1 && token[0] == '0') {
		return 0, fmt.Errorf("array index %q is invalid", token)
	}
	for _, character := range token {
		if character < '0' || character > '9' {
			return 0, fmt.Errorf("array index %q is invalid", token)
		}
	}
	index, err := strconv.Atoi(token)
	if err != nil {
		return 0, fmt.Errorf("array index %q is invalid", token)
	}
	limit := length - 1
	if allowEnd {
		limit = length
	}
	if index > limit {
		return 0, fmt.Errorf("array index %d is out of range", index)
	}
	return index, nil
}

func resolve(root *node, tokens []string) (*node, error) {
	current := root
	for _, token := range tokens {
		switch current.kind {
		case '{':
			index := current.member(token)
			if index < 0 {
				return nil, fmt.Errorf("member %q does not exist", token)
			}
			current = current.values[index]
		case '[':
			index, err := arrayIndex(token, len(current.values), false)
			if err != nil {
				return nil, err
			}
			current = current.values[index]
		default:
			return nil, fmt.Errorf("cannot reference %q inside a scalar", token)
		}
	}
	return current, nil
}

func applyOperations(document *node, operations []Operation, size *int64) (*node, error) {
	root := document.clone()
	for index, operation := range operations {
		var err error
		root, err = applyOperation(root, operation, size)
		if err != nil {
			return nil, fmt.Errorf("ops[%d] %s %s: %w", index, operation.Op, operation.Path, err)
		}
	}
	return root, nil
}

func applyOperation(root *node, operation Operation, size *int64) (*node, error) {
	tokens, err := parsePointer(operation.Path)
	if err != nil {
		return nil, err
	}
	switch operation.Op {
	case "add":
		value, err := parseValue(operation.Value)
		if err != nil {
			return nil, err
		}
		return add(root, tokens, value)
	case "remove":
		if len(tokens) == 0 {
			return nil, fmt.Errorf("cannot remove the whole document")
		}
		_, err = remove(root, tokens)
		return root, err
	case "replace":
		value, err := parseValue(operation.Value)
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			return value, nil
		}
		parent, err := resolve(root, tokens[:len(tokens)-1])
		if err != nil {
			return nil, err
		}
		last := tokens[len(tokens)-1]
		switch parent.kind {
		case '{':
			index := parent.member(last)
			if index < 0 {
				return nil, fmt.Errorf("member %q does not exist", last)
			}
			parent.values[index] = value
		case '[':
			index, err := arrayIndex(last, len(parent.values), false)
			if err != nil {
				return nil, err
			}
			parent.values[index] = value
		default:
			return nil, fmt.Errorf("cannot replace %q inside a scalar", last)
		}
		return root, nil
	case "move":
		fromTokens, err := parsePointer(operation.From)
		if err != nil {
			return nil, err
		}
		if isProperPrefix(fromTokens, tokens) {
			return nil, fmt.Errorf("cannot move a value into itself")
		}
		if len(fromTokens) == 0 {
			if len(tokens) == 0 {
				return root, nil
			}
			return nil, fmt.Errorf("cannot move the whole document")
		}
		value, err := remove(root, fromTokens)
		if err != nil {
			return nil, err
		}
		return add(root, tokens, value)
	case "copy":
		fromTokens, err := parsePointer(operation.From)
		if err != nil {
			return nil, err
		}
		value, err := resolve(root, fromTokens)
		if err != nil {
			return nil, err
		}

		limit := MaxBodyBytes()
		if *size += value.encodedSize(limit - *size); *size > limit {
			return nil, fmt.Errorf("the patched body would exceed %d MB: %w", limit>>20, common.ErrRequestBodyTooLarge)
		}
		return add(root, tokens, value.clone())
	case "test":
		expected, err := parseValue(operation.Value)
		if err != nil {
			return nil, err
		}
		actual, err := resolve(root, tokens)
		if err != nil {
			return nil, err
		}
		if !equal(actual, expected) {
			return nil, fmt.Errorf("test failed")
		}
		return root, nil
	}
	return nil, fmt.Errorf("unsupported operation")
}

func isProperPrefix(prefix, tokens []string) bool {
	if len(prefix) >= len(tokens) {
		return false
	}
	for index := range prefix {
		if prefix[index] != tokens[index] {
			return false
		}
	}
	return true
}

func add(root *node, tokens []string, value *node) (*node, error) {
	if len(tokens) == 0 {
		return value, nil
	}
	parent, err := resolve(root, tokens[:len(tokens)-1])
	if err != nil {
		return nil, err
	}
	last := tokens[len(tokens)-1]
	switch parent.kind {
	case '{':
		parent.setMember(last, value)
	case '[':
		index, err := arrayIndex(last, len(parent.values), true)
		if err != nil {
			return nil, err
		}
		parent.values = append(parent.values, nil)
		copy(parent.values[index+1:], parent.values[index:])
		parent.values[index] = value
	default:
		return nil, fmt.Errorf("cannot add %q inside a scalar", last)
	}
	return root, nil
}

func remove(root *node, tokens []string) (*node, error) {
	parent, err := resolve(root, tokens[:len(tokens)-1])
	if err != nil {
		return nil, err
	}
	last := tokens[len(tokens)-1]
	switch parent.kind {
	case '{':
		index := parent.member(last)
		if index < 0 {
			return nil, fmt.Errorf("member %q does not exist", last)
		}
		removed := parent.values[index]
		parent.removeAt(index)
		return removed, nil
	case '[':
		index, err := arrayIndex(last, len(parent.values), false)
		if err != nil {
			return nil, err
		}
		removed := parent.values[index]
		parent.removeAt(index)
		return removed, nil
	default:
		return nil, fmt.Errorf("cannot remove %q inside a scalar", last)
	}
}

func equal(left, right *node) bool {
	if left.kind != right.kind {
		return false
	}
	switch left.kind {
	case '{':
		if len(left.keys) != len(right.keys) {
			return false
		}
		for index, key := range left.keys {
			other := right.member(key)
			if other < 0 || !equal(left.values[index], right.values[other]) {
				return false
			}
		}
		return true
	case '[':
		if len(left.values) != len(right.values) {
			return false
		}
		for index := range left.values {
			if !equal(left.values[index], right.values[index]) {
				return false
			}
		}
		return true
	}
	leftValue, rightValue := gjson.Parse(left.raw), gjson.Parse(right.raw)
	if leftValue.Type != rightValue.Type {
		return false
	}
	switch leftValue.Type {
	case gjson.String:
		return leftValue.String() == rightValue.String()
	case gjson.Number:
		leftNumber, leftOK := new(big.Rat).SetString(left.raw)
		rightNumber, rightOK := new(big.Rat).SetString(right.raw)
		return leftOK && rightOK && leftNumber.Cmp(rightNumber) == 0
	default:
		return left.raw == right.raw
	}
}
