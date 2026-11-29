package gemini

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeminiTextGenerationHandlerRewritesMappedModelVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body := `{"candidates":[{"content":{"parts":[{"text":"ok"}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"totalTokenCount":15},"modelVersion":"gemini-3.1-flash-image-portrait-2k"}`

	t.Run("mapped channel rewrites modelVersion to requested model", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-flash-image-preview:generateContent", nil)

		info := &relaycommon.RelayInfo{
			RelayFormat:     types.RelayFormatGemini,
			OriginModelName: "gemini-3.1-flash-image-preview",
			ChannelMeta: &relaycommon.ChannelMeta{
				UpstreamModelName: "nano-banana-2",
				IsModelMapped:     true,
			},
		}
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}

		usage, apiErr := GeminiTextGenerationHandler(c, info, resp)
		require.Nil(t, apiErr)
		require.NotNil(t, usage)
		assert.Equal(t, "gemini-3.1-flash-image-preview", ojson.GetBytes(w.Body.Bytes(), "modelVersion").Str)
		require.NotNil(t, info.ResponseModel)
		assert.Equal(t, "gemini-3.1-flash-image-portrait-2k", info.ResponseModel.ReturnedModel)
	})

	t.Run("unmapped channel preserves upstream modelVersion", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-flash-image-preview:generateContent", nil)

		info := &relaycommon.RelayInfo{
			RelayFormat:     types.RelayFormatGemini,
			OriginModelName: "gemini-3.1-flash-image-preview",
			ChannelMeta: &relaycommon.ChannelMeta{
				UpstreamModelName: "gemini-3.1-flash-image-preview",
				IsModelMapped:     false,
			},
		}
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}

		usage, apiErr := GeminiTextGenerationHandler(c, info, resp)
		require.Nil(t, apiErr)
		require.NotNil(t, usage)
		assert.Equal(t, "gemini-3.1-flash-image-portrait-2k", ojson.GetBytes(w.Body.Bytes(), "modelVersion").Str)
	})
}
