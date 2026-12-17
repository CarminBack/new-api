package plugins_test

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAistarsLabResponsesProtocol(t *testing.T) {
	testVideoResponsesProtocol(t, videoResponsesTestCase{
		pluginKey: "aistarslab",
		model:     "seedance-720p-c47",
		requestBody: map[string]any{
			"model":   "seedance-720p-c47",
			"input":   "waves at sunset",
			"seconds": 8,
			"size":    "16:9",
		},
		wantAction: "generate",
		wantRequest: map[string]any{
			"model":   "seedance-720p-c47",
			"prompt":  "waves at sunset",
			"seconds": float64(8),
			"size":    "16:9",
		},
		wantUsageKeys:  []string{"seconds", "videos", "video_input"},
		wantVendorName: "aistarslab",
	})
}

func TestAistarsLabBuildSubmitRequestUsesProviderContract(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://api.video.aistarslab.com/openai/v1/",
		"apiKey":        "secret",
		"upstreamModel": "47:seedance-2.0",
		"requestBody": map[string]any{
			"model":   "seedance-720p-c47",
			"prompt":  "move between frames",
			"seconds": 7,
			"size":    "9:16",
			"images": []any{
				"https://cdn.example/first.png",
				"https://cdn.example/last.png",
			},
			"metadata": map[string]any{
				"mode_type": "image2video",
				"ignored":   "must-not-pass-through",
			},
		},
	})
	require.NoError(t, err)
	request := decodePluginMap(t, value)
	assert.Equal(t, "https://api.video.aistarslab.com/openai/v1/videos", request["url"])
	headers := request["headers"].(map[string]any)
	assert.Equal(t, "Bearer secret", headers["Authorization"])
	body := request["body"].(map[string]any)
	assert.Equal(t, "47:seedance-2.0", body["model"])
	assert.Equal(t, "7", body["seconds"])
	assert.Equal(t, float64(1), body["n"])
	metadata := body["metadata"].(map[string]any)
	assert.Equal(t, "image2video", metadata["mode_type"])
	assert.Equal(t, "720p", metadata["resolution"])
	assert.NotContains(t, metadata, "ignored")
}

func TestAistarsLabRejectsUnsupportedInputs(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	tests := []struct {
		name    string
		body    map[string]any
		message string
	}{
		{
			name: "unsupported reference scheme",
			body: map[string]any{
				"model":  "seedance-720p-c47",
				"prompt": "animate",
				"images": []any{"ftp://cdn.example/image.png"},
			},
			message: "reference image must be an http(s) URL",
		},
		{
			name: "channel 50 minimum duration",
			body: map[string]any{
				"model":   "seedance-720p-c50",
				"prompt":  "animate",
				"seconds": 3,
			},
			message: "seconds must be between 4 and 15",
		},
		{
			name: "channel 47 rejects frames mode",
			body: map[string]any{
				"model":  "seedance-720p-c47",
				"prompt": "animate",
				"images": []any{"https://cdn.example/first.png"},
				"metadata": map[string]any{
					"mode_type": "frames2video",
				},
			},
			message: "mode is not supported by the selected model",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
				"baseUrl":       "https://api.video.aistarslab.com/openai",
				"apiKey":        "secret",
				"upstreamModel": testCase.body["model"],
				"requestBody":   testCase.body,
			})
			require.ErrorContains(t, err, testCase.message)
		})
	}
}

func TestAistarsLabChannel50CurrentCapabilities(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	for _, model := range []string{"seedance-720p-c50", "seedance-720p-fast-c50"} {
		for _, ratio := range []string{"16:9", "9:16", "1:1", "4:3", "3:4"} {
			t.Run(model+"/"+ratio, func(t *testing.T) {
				images := make([]string, 9)
				for i := range images {
					images[i] = "https://cdn.example/image" + string(rune('a'+i)) + ".png"
				}
				value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"baseUrl":       "https://api.video.aistarslab.com/openai",
					"upstreamModel": "50:seedance-2.0",
					"requestBody": map[string]any{
						"model": model, "prompt": "animate references", "seconds": 4, "size": ratio,
						"images": images,
						"videos": []string{"https://cdn.example/a.mp4", "https://cdn.example/b.mp4", "https://cdn.example/c.mp4"},
						"audios": []string{"https://cdn.example/a.mp3", "https://cdn.example/b.mp3", "https://cdn.example/c.mp3"},
					},
				})
				require.NoError(t, err)
				body := decodePluginMap(t, value)["body"].(map[string]any)
				assert.Equal(t, "4", body["seconds"])
				assert.Equal(t, ratio, body["size"])
				metadata := body["metadata"].(map[string]any)
				assert.Equal(t, "720p", metadata["resolution"])
				assert.Len(t, metadata["images"], 9)
				assert.Len(t, metadata["videos"], 3)
				assert.Len(t, metadata["audios"], 3)
			})
		}
	}
}

func TestAistarsLabParsesTaskResult(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{}, map[string]any{
		"status":   "completed",
		"progress": 100,
		"metadata": map[string]any{"result_url": "https://cdn.example/result.mp4"},
	})
	require.NoError(t, err)
	result := decodePluginMap(t, value)
	assert.Equal(t, "SUCCESS", result["status"])
	assert.Equal(t, "100%", result["progress"])
	assert.Equal(t, "https://cdn.example/result.mp4", result["url"])
}

func TestAistarsLabReferenceVideoUsageFact(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	for _, testCase := range []struct {
		name      string
		body      map[string]any
		wantInput string
	}{
		{name: "without reference video", body: map[string]any{}, wantInput: "none"},
		{name: "metadata video", body: map[string]any{"metadata": map[string]any{"videos": []string{"https://cdn.example/reference.mp4"}}}, wantInput: "video"},
		{name: "top level videos", body: map[string]any{"videos": []string{"https://cdn.example/a.mp4", "https://cdn.example/b.mp4"}}, wantInput: "video"},
		{name: "content video", body: map[string]any{"metadata": map[string]any{"content": []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/reference.mp4"}}}}}, wantInput: "video"},
		{name: "empty references", body: map[string]any{"videos": []string{"", " "}}, wantInput: "none"},
		{name: "images and audio only", body: map[string]any{"images": []string{"https://cdn.example/a.png"}, "audios": []string{"https://cdn.example/a.mp3"}}, wantInput: "none"},
		{name: "client cannot spoof usage", body: map[string]any{"video_input": "video", "metadata": map[string]any{"video_input": "video"}}, wantInput: "none"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.body["model"] = "seedance-720p-c47"
			testCase.body["seconds"] = 5
			value, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
				"upstreamModel": "47:seedance-2.0",
				"requestBody":   testCase.body,
			})
			require.NoError(t, err)
			usage := decodePluginMap(t, value)
			assert.Equal(t, testCase.wantInput, usage["video_input"])
			assert.Equal(t, float64(5), usage["seconds"])
			assert.Equal(t, float64(1), usage["videos"])
		})
	}
}

func TestAistarsLabOfficial17ParameterContract(t *testing.T) {
	plugin := compileAistarsLabPlugin(t)
	caps := plugin.Meta.VideoCapabilities["seedance-720p-c47"]
	require.NotNil(t, caps.MaxPromptChars)
	assert.Equal(t, 15000, *caps.MaxPromptChars)

	t.Run("dotted metadata keys merge field-by-field and preserve nested empty arrays", func(t *testing.T) {
		value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":               "seedance-720p-c47",
				"prompt":              "dotted merge test",
				"image":               "https://cdn.example/first.png",
				"seconds":             " ",
				"duration":            9,
				"metadata":            map[string]any{"size": "9:16", "images": []any{}},
				"metadata.resolution": "720p",
				"metadata.size":       "1:1",
				"metadata.mode_type":  "image2video",
				"metadata.images":     "https://cdn.example/should-not-override-empty-nested.png",
				"metadata.videos":     "https://cdn.example/ref.mp4",
				"metadata.audios":     "https://cdn.example/ref.mp3",
			},
		})
		require.NoError(t, err)
		body := decodePluginMap(t, value)["body"].(map[string]any)
		assert.Equal(t, "9", body["seconds"])
		assert.Equal(t, "9:16", body["size"])
		assert.Equal(t, "720p", body["resolution"])
		meta := body["metadata"].(map[string]any)
		assert.Equal(t, "720p", meta["resolution"])
		assert.Equal(t, "image2video", meta["mode_type"])
		assert.Equal(t, []any{"https://cdn.example/first.png"}, meta["images"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp4"}, meta["videos"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp3"}, meta["audios"])
	})

	t.Run("seconds takes priority over duration and width/height converts to ratio", func(t *testing.T) {
		value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":    "seedance-720p-c47",
				"prompt":   strings.Repeat("a", 15000),
				"seconds":  "10",
				"duration": 6,
				"width":    1080,
				"height":   1920,
			},
		})
		require.NoError(t, err)
		body := decodePluginMap(t, value)["body"].(map[string]any)
		assert.Equal(t, "10", body["seconds"])
		assert.Equal(t, "9:16", body["size"])
	})

	t.Run("size priority beats width/height but invalid width is still rejected", func(t *testing.T) {
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":  "seedance-720p-c47",
				"prompt": "validate width even with size",
				"size":   "16:9",
				"width":  0,
			},
		})
		require.ErrorContains(t, err, "width must be a positive integer")
	})

	t.Run("video-only reference auto-infers image2video and text2video rejects video", func(t *testing.T) {
		value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":           "seedance-720p-c47",
				"prompt":          "video reference only",
				"metadata.videos": "https://cdn.example/ref.mp4",
			},
		})
		require.NoError(t, err)
		meta := decodePluginMap(t, value)["body"].(map[string]any)["metadata"].(map[string]any)
		assert.Equal(t, "image2video", meta["mode_type"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp4"}, meta["videos"])

		_, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":              "seedance-720p-c47",
				"prompt":             "invalid text2video with video",
				"metadata.mode_type": "text2video",
				"metadata.videos":    "https://cdn.example/ref.mp4",
			},
		})
		require.ErrorContains(t, err, "text2video does not accept reference images, videos or audios")
	})

	t.Run("prompt over 15000 chars rejected", func(t *testing.T) {
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":  "seedance-720p-c47",
				"prompt": strings.Repeat("a", 15001),
			},
		})
		require.ErrorContains(t, err, "prompt must be at most 15000 characters")
	})

	t.Run("top-level image precedes metadata.images", func(t *testing.T) {
		value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"baseUrl":       "https://api.video.aistarslab.com/openai",
			"apiKey":        "secret",
			"upstreamModel": "47:seedance-2.0",
			"requestBody": map[string]any{
				"model":           "seedance-720p-c47",
				"prompt":          "image order",
				"image":           "https://cdn.example/1.png",
				"metadata.images": []string{"https://cdn.example/2.png", "https://cdn.example/3.png"},
			},
		})
		require.NoError(t, err)
		meta := decodePluginMap(t, value)["body"].(map[string]any)["metadata"].(map[string]any)
		assert.Equal(t, []any{"https://cdn.example/1.png", "https://cdn.example/2.png", "https://cdn.example/3.png"}, meta["images"])
	})
}

func compileAistarsLabPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := builtinplugins.Source("aistarslab")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "aistarslab"})
	require.NoError(t, err)
	return plugin
}

func decodePluginMap(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := common.Marshal(value)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, common.Unmarshal(data, &decoded))
	return decoded
}
