package openai

import (
	"encoding/json"
	"maps"

	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
)

// JSONSchemaFields 展开多余的包装层。外层显式值优先，保留原始属性顺序。
func JSONSchemaFields(fields map[string]json.RawMessage) map[string]json.RawMessage {
	if raw, ok := fields["json_schema"]; ok {
		var nested map[string]json.RawMessage
		if kitutil.Unmarshal(raw, &nested) == nil && nested != nil {
			delete(fields, "json_schema")
			maps.Copy(nested, fields)
			fields = nested
		}
	}
	delete(fields, "type")
	return fields
}
