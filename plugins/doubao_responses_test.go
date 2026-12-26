package plugins_test

import (
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	builtinplugins "github.com/c1cadaBob/NexusTok/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoubaoResponsesProtocol(t *testing.T) {
	testVideoResponsesProtocol(t, videoResponsesTestCase{
		pluginKey: "doubao",
		model:     "doubao-seedance-2-0-260128",
		requestBody: map[string]any{
			"model": "doubao-seedance-2-0-260128",
			"input": []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "input_text", "text": "a running fox"},
				map[string]any{"type": "input_image", "image_url": "https://cdn.example/frame.png"},
			}}},
			"seconds": 6,
			"size":    "1920x1080",
		},
		wantAction: "image_to_video",
		wantRequest: map[string]any{
			"model":   "doubao-seedance-2-0-260128",
			"prompt":  "a running fox",
			"images":  []any{"https://cdn.example/frame.png"},
			"seconds": float64(6),
			"metadata": map[string]any{
				"resolution": "1080p",
			},
		},
		wantUsageKeys:  []string{"resolution", "tokens", "video_input"},
		wantVendorName: "doubao",
	})
}

func TestDoubaoVideoReferences(t *testing.T) {
	source, err := builtinplugins.Source("doubao")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "doubao"})
	require.NoError(t, err)
	const draft = `{"content":[{"type":"draft_task","draft_task":{"id":"task-public"}}]}`
	var metadata map[string]any
	require.NoError(t, common.UnmarshalJsonStr(draft, &metadata))
	for _, tc := range []struct {
		name    string
		body    map[string]any
		want    string
		isDraft bool
	}{
		{"JSON 首帧", map[string]any{"kind": "json", "value": map[string]any{"input_reference": " https://cdn.example/a "}}, `[{"type":"image_url","image_url":{"url":"https://cdn.example/a"},"role":"first_frame"}]`, false},
		{"表单首帧", map[string]any{"kind": "multipart", "fields": map[string]any{"image": []string{"https://cdn.example/b"}}}, `[{"type":"image_url","image_url":{"url":"https://cdn.example/b"},"role":"first_frame"}]`, false},
		{"JSON 草稿优先", map[string]any{"kind": "json", "value": map[string]any{"metadata": metadata, "image": "https://cdn.example/c"}}, `[{"type":"draft_task","draft_task":{"id":"task-upstream"}}]`, true},
		{"表单草稿", map[string]any{"kind": "multipart", "fields": map[string]any{"metadata": []string{draft}}}, `[{"type":"draft_task","draft_task":{"id":"task-upstream"}}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{"model": "doubao-seedance-2-0-260128", "body": tc.body})
			require.NoError(t, err)
			data, err := common.Marshal(value)
			require.NoError(t, err)
			var intent map[string]any
			require.NoError(t, common.Unmarshal(data, &intent))
			ctx := map[string]any{"requestBody": intent["requestBody"], "baseUrl": "https://upstream.invalid"}
			if tc.isDraft {
				require.Equal(t, []any{"task-public"}, intent["originTaskIds"])
				_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
				require.ErrorContains(t, err, "origin task is unavailable")
				ctx["originTasks"] = []any{map[string]any{"taskId": "task-public", "upstreamTaskId": "task-upstream"}}
			} else {
				assert.NotContains(t, intent, "originTaskIds")
			}
			desc, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
			require.NoError(t, err)
			data, err = common.Marshal(desc)
			require.NoError(t, err)
			var submit struct{ Body struct{ Content []any } }
			require.NoError(t, common.Unmarshal(data, &submit))
			content, err := common.Marshal(submit.Body.Content)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(content))
		})
	}
}
