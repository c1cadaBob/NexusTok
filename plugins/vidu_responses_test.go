package plugins_test

import (
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	builtinplugins "github.com/c1cadaBob/NexusTok/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestViduResponsesProtocol(t *testing.T) {
	testVideoResponsesProtocol(t, videoResponsesTestCase{
		pluginKey: "vidu",
		model:     "viduq2",
		requestBody: map[string]any{
			"model": "viduq2",
			"input": []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "input_text", "text": "move between frames"},
				map[string]any{"type": "input_image", "image_url": "https://cdn.example/first.png"},
				map[string]any{"type": "input_image", "image_url": "https://cdn.example/last.png"},
			}}},
			"seconds": 8,
			"size":    "720p",
		},
		wantAction: "first_tail_to_video",
		wantRequest: map[string]any{
			"model":    "viduq2",
			"prompt":   "move between frames",
			"images":   []any{"https://cdn.example/first.png", "https://cdn.example/last.png"},
			"duration": float64(8),
			"size":     "720p",
		},
		wantUsageKeys:       []string{"credits", "duration", "resolution"},
		wantSubmitUsageKeys: []string{"duration", "resolution"},
		wantVendorName:      "vidu",
	})
}

func TestViduResultAndArtifactURL(t *testing.T) {
	source, err := builtinplugins.Source("vidu")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "vidu"})
	require.NoError(t, err)
	const original = "https://cdn.example/original.mp4"
	const marked = "https://cdn.example/marked.mp4"
	for _, tc := range []struct{ watermark, want string }{{marked, marked}, {"", original}, {"  ", original}} {
		body := map[string]any{"state": "success", "creations": []any{map[string]any{"url": original, "watermarked_url": tc.watermark}}}
		result, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{}, body)
		require.NoError(t, err)
		raw, err := common.Marshal(result)
		require.NoError(t, err)
		assert.JSONEq(t, `{"status":"SUCCESS","reason":"","url":"`+tc.want+`"}`, string(raw))
		content, err := plugin.Engine.Call(t.Context(), "buildContentRequest", map[string]any{"artifactKey": "video", "data": body, "clientRequest": map[string]any{"method": "GET"}})
		require.NoError(t, err)
		raw, err = common.Marshal(content)
		require.NoError(t, err)
		assert.JSONEq(t, `{"method":"GET","credentialless":true,"url":"`+tc.want+`"}`, string(raw))
	}
}
