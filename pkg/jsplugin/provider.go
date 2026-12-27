package jsplugin

import (
	"fmt"
	"slices"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
)

const ContextKeyProvider = "provider_plugin"

// 提供商沿用宿主的路由、转换和鉴权。开关只存渠道覆盖值，未覆盖时跟随插件默认值。
type ProviderRoute struct {
	dto.AdvancedCustomRoute
	DefaultEnabled *bool `json:"default_enabled,omitempty"`
	PassThrough    bool  `json:"pass_through_body_enabled,omitempty"`
}

func (r ProviderRoute) Key() string {
	if len(r.Models) == 0 {
		return r.IncomingPath
	}
	return r.IncomingPath + "|" + strings.Join(r.Models, ",")
}

// 声明保留脚本标识，传给高级自定义适配器的副本只含宿主转换器。
func (r ProviderRoute) hostRoute() dto.AdvancedCustomRoute {
	route := r.AdvancedCustomRoute
	if route.Converter == "plugin" {
		route.Converter = "none"
	} else {
		route.Converter = strings.TrimSuffix(route.Converter, "+plugin")
	}
	return route
}

func (r ProviderRoute) ConvertsResponse() bool {
	return r.Converter == "plugin" || strings.HasSuffix(r.Converter, "+plugin")
}

// 与已选路由精确对应，避免同一入口下不同模型或已关闭路由的能力串用。
func (m Meta) DeclaredRoute(route dto.AdvancedCustomRoute) ProviderRoute {
	for _, r := range m.Relay {
		if r.IncomingPath == route.IncomingPath && slices.Equal(r.Models, route.Models) {
			return r
		}
	}
	return ProviderRoute{}
}

func (r ProviderRoute) SupportsStream() bool {
	switch r.IncomingPath {
	case "/v1/chat/completions", "/v1/completions", "/v1/messages", "/v1/responses":
		return true
	}
	return strings.HasPrefix(r.IncomingPath, "/v1beta/models/") && (strings.HasSuffix(r.IncomingPath, ":generateContent") || strings.HasSuffix(r.IncomingPath, ":streamGenerateContent"))
}

func (m Meta) ProviderConfig(overrides map[string]bool) *dto.AdvancedCustomConfig {
	if len(m.Relay) == 0 {
		return nil
	}
	config := &dto.AdvancedCustomConfig{}
	for _, r := range m.Relay {
		enabled, ok := overrides[r.Key()]
		if !ok {
			enabled = r.DefaultEnabled == nil || *r.DefaultEnabled
		}
		if enabled {
			config.Routes = append(config.Routes, r.hostRoute())
		}
	}
	return config
}

func decodeProviderRoutes(raw any) ([]ProviderRoute, error) {
	routes, ok := raw.([]any)
	if !ok || len(routes) == 0 || len(routes) > 128 {
		return nil, fmt.Errorf("relay 必须包含 1 至 128 条路由")
	}
	for i, item := range routes {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("relay[%d] 必须是对象", i)
		}
		for k := range obj {
			switch k {
			case "incoming_path", "upstream_path", "models", "converter", "auth", "default_enabled", "pass_through_body_enabled":
			default:
				return nil, fmt.Errorf("relay[%d] 不支持字段 %q", i, k)
			}
		}
		if auth, exists := obj["auth"]; exists {
			fields, ok := auth.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("relay[%d].auth 必须是对象", i)
			}
			for k := range fields {
				if k != "type" && k != "name" && k != "value" {
					return nil, fmt.Errorf("relay[%d].auth 不支持字段 %q", i, k)
				}
			}
		}
	}
	data, err := common.Marshal(routes)
	if err != nil {
		return nil, err
	}
	var result []ProviderRoute
	if err = common.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func validateProviderRoutes(routes []ProviderRoute) error {
	config := dto.AdvancedCustomConfig{}
	keys := make(map[string]bool)
	for i, r := range routes {
		if !strings.HasPrefix(r.UpstreamPath, "/") || strings.HasPrefix(r.UpstreamPath, "//") || strings.ContainsAny(r.UpstreamPath, "\\#\r\n") || strings.Contains(r.UpstreamPath, "{config.") {
			return fmt.Errorf("relay[%d] 必须使用渠道同源路径", i)
		}
		if keys[r.Key()] || strings.TrimSpace(r.IncomingPath) != r.IncomingPath || strings.Contains(r.IncomingPath, "|") || slices.ContainsFunc(r.Models, func(m string) bool { return m == "" || m != strings.TrimSpace(m) }) {
			return fmt.Errorf("relay[%d] 的路由标识无效或重复", i)
		}
		keys[r.Key()] = true
		if r.ConvertsResponse() {
			if host, ok := strings.CutSuffix(r.Converter, "+plugin"); ok && (strings.TrimSpace(host) != host || host == "" || host == "none") {
				return fmt.Errorf("relay[%d] 需要有效的宿主转换器", i)
			}
			switch r.IncomingPath {
			case dto.AdvancedCustomModelListPath, "/v1/embeddings", "/v1/rerank", "/v1/responses/compact":
			default:
				if !r.SupportsStream() {
					return fmt.Errorf("relay[%d] 入口不支持插件响应转换", i)
				}
			}
		}
		if r.PassThrough {
			if r.Converter != "" && r.Converter != "none" {
				return fmt.Errorf("relay[%d] 透传不能同时启用协议转换", i)
			}
			// 仅已有原文发送分支的入口可承诺透传。
			switch r.IncomingPath {
			case "/v1/chat/completions", "/v1/completions", "/v1/messages", "/v1/responses", "/v1/responses/compact", "/v1/rerank", "/v1/images/generations", "/v1/images/edits":
			default:
				if !strings.HasPrefix(r.IncomingPath, "/v1beta/models/") || !(strings.HasSuffix(r.IncomingPath, ":generateContent") || strings.HasSuffix(r.IncomingPath, ":streamGenerateContent")) {
					return fmt.Errorf("relay[%d] 入口不支持原文透传", i)
				}
			}
		}
		config.Routes = append(config.Routes, r.hostRoute())
	}
	return config.Validate()
}
