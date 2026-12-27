package common

import (
	"errors"
	"strings"

	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
	"github.com/tidwall/gjson"
)

// PublicError 只在响应与诊断写入边界转换错误，重试和状态判断使用原始错误链。
func PublicError(err error) error {
	if kitutil.IsNetworkError(err) {
		return errors.New(kitutil.NetworkErrorMessage)
	}
	return err
}

func PublicErrorText(message string) string {
	return kitutil.PublicErrorText(message)
}

// PublicErrorFieldsJSON 只替换诊断字段，保留业务 URL、大整数及其原始编码。
func PublicErrorFieldsJSON(raw string) string {
	return publicErrorJSON(raw, false)
}

// PublicDiagnosticJSON 用于整个对象都是诊断数据的失败响应。
func PublicDiagnosticJSON(raw string) string {
	return publicErrorJSON(raw, true)
}

func publicErrorJSON(raw string, diagnostic bool) string {
	if raw == "" {
		return raw
	}
	if !kitutil.Valid(StringToByteSlice(raw)) {
		if PublicErrorText(raw) != raw {
			return "{}"
		}
		return raw
	}

	var out strings.Builder
	last := 0
	replace := func(value gjson.Result, replacement string) {
		out.WriteString(raw[last:value.Index])
		out.WriteString(replacement)
		last = value.Index + len(value.Raw)
	}
	var visit func(gjson.Result, bool)
	visit = func(value gjson.Result, diagnostic bool) {
		switch value.Type {
		case gjson.JSON:
			hideCoordinates := diagnostic
			checkedCoordinates := diagnostic
			value.ForEach(func(key, child gjson.Result) bool {
				switch strings.ToLower(key.Str) {
				case "error", "errors", "error_code", "error_type", "code", "end_error", "plugin_errors", "database_error", "error_message", "errormessage",
					"last_error", "lasterror", "error_description", "reason", "fail_reason", "failreason",
					"status_reason", "reject_reason", "message", "detail", "description", "content_parts", "error_summary", "error_detail", "error_text", "disabled_reason":
					visit(child, true)
				case "address", "host", "hostname", "ip", "port", "url", "endpoint", "authorization", "cookie",
					"token", "access_token", "refresh_token", "api_key", "password", "client_secret":
					// 有些服务把地址、端口和错误消息作为同级字段返回。
					if !checkedCoordinates {
						checkedCoordinates = true
						for _, name := range []string{"message", "error", "reason", "fail_reason"} {
							field := value.Get(name)
							if field.Type == gjson.String && PublicErrorText(field.Str) != field.Str {
								hideCoordinates = true
								break
							}
						}
					}
					if hideCoordinates {
						replace(child, "null")
					} else if child.Type == gjson.JSON {
						visit(child, false)
					}
				case "result":
					// 成功任务的 result 可能是媒体链接。
					if child.Type == gjson.String && !strings.HasPrefix(child.Str, "http://") && !strings.HasPrefix(child.Str, "https://") && !strings.HasPrefix(child.Str, "data:") {
						visit(child, true)
					} else {
						visit(child, diagnostic)
					}
				default:
					visit(child, diagnostic)
				}
				return true
			})
		case gjson.String:
			if diagnostic {
				if public := PublicErrorText(value.Str); public != value.Str {
					encoded, _ := Marshal(public)
					replace(value, string(encoded))
				}
			}
		}
	}
	root := gjson.Parse(raw)
	visit(root, diagnostic || root.Type == gjson.String)
	if last == 0 {
		return raw
	}
	out.WriteString(raw[last:])
	return out.String()
}
