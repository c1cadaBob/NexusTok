package claude

import (
	"maps"
	"reflect"
	"slices"

	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
)

func FunctionParametersToInputSchema(parameters any) map[string]any {
	params, _ := parameters.(map[string]any)
	schema, _ := MergeInputSchema(params)
	return schema
}

// MergeInputSchema 只展开顶层组合约束，并返回受影响的关键字供转换诊断使用。
func MergeInputSchema(params map[string]any) (map[string]any, []string) {
	schema := make(map[string]any, len(params)+2)
	maps.Copy(schema, params)
	if schema["type"] == nil {
		schema["type"] = "object"
	}
	if schema["properties"] == nil {
		schema["properties"] = map[string]any{}
	}
	var flattened []string
	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if _, ok := schema[key]; ok {
			flattened = append(flattened, key)
		}
	}
	if len(flattened) == 0 {
		return schema, nil
	}
	// 统一程序生成的切片类型，同时避免修改重试时复用的原始定义。
	normalized, err := kitutil.Any2Type[map[string]any](schema)
	if err != nil {
		return schema, nil
	}
	variants := make(map[string][]any)
	collect := func(branch map[string]any) []string {
		properties, _ := branch["properties"].(map[string]any)
		for name, prop := range properties {
			if !slices.ContainsFunc(variants[name], func(v any) bool { return reflect.DeepEqual(v, prop) }) {
				variants[name] = append(variants[name], prop)
			}
		}
		fields, _ := branch["required"].([]any)
		var required []string
		for _, field := range fields {
			if name, ok := field.(string); ok && !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
		return required
	}
	required := collect(normalized)
	for _, key := range flattened {
		branches, _ := normalized[key].([]any)
		var common []string
		for i, v := range branches {
			branch, _ := v.(map[string]any)
			names := collect(branch)
			if key == "allOf" {
				common = append(common, names...)
			} else if i == 0 {
				common = names
			} else {
				common = slices.DeleteFunc(common, func(name string) bool { return !slices.Contains(names, name) })
			}
		}
		for _, name := range common {
			if !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
		delete(schema, key)
	}
	properties := make(map[string]any, len(variants))
	for name, options := range variants {
		if len(options) == 1 {
			properties[name] = options[0]
		} else {
			properties[name] = map[string]any{"anyOf": options}
		}
	}
	schema["type"] = "object"
	schema["properties"] = properties
	if len(required) > 0 {
		schema["required"] = required
	} else {
		delete(schema, "required")
	}
	return schema, flattened
}
