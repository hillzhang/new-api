package ctyun

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelType2APITypeForCtyun(t *testing.T) {
	apiType, ok := common.ChannelType2APIType(constant.ChannelTypeCtyun)
	assert.True(t, ok)
	assert.Equal(t, constant.APITypeCtyun, apiType)
	assert.Equal(t, "Ctyun", constant.GetChannelTypeName(constant.ChannelTypeCtyun))
}

func TestGetRequestURLNormalizesBaseURL(t *testing.T) {
	adaptor := &Adaptor{}
	cases := []struct {
		baseURL string
		want    string
	}{
		{"https://ai.ctaigw.cn", "https://ai.ctaigw.cn/v1/images/generations"},
		{"https://ai.ctaigw.cn/", "https://ai.ctaigw.cn/v1/images/generations"},
		{"https://ai.ctaigw.cn/v1", "https://ai.ctaigw.cn/v1/images/generations"},
		{"https://ai.ctaigw.cn/v1/", "https://ai.ctaigw.cn/v1/images/generations"},
	}

	for _, tc := range cases {
		info := &relaycommon.RelayInfo{
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelType:    constant.ChannelTypeCtyun,
				ChannelBaseUrl: tc.baseURL,
			},
			RequestURLPath: "/v1/images/generations",
		}
		got, err := adaptor.GetRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, tc.want, got)
	}
}

func TestConvertImageRequestTracksInputImagesAndPreservesExtra(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	rawBody := `{
		"model": "doubao-seedream-5.5",
		"prompt": "test prompt",
		"size": "2K",
		"image": ["https://example.com/a.png", "https://example.com/b.png"],
		"sequential_image_generation": "auto",
		"output_format": "png",
		"watermark": false
	}`
	var req dto.ImageRequest
	require.NoError(t, json.Unmarshal([]byte(rawBody), &req))

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeCtyun,
		},
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}

	converted, err := (&Adaptor{}).ConvertImageRequest(c, info, req)
	require.NoError(t, err)

	val, exists := c.Get(ctxKeyInputImageCount)
	require.True(t, exists)
	assert.Equal(t, 2, val)

	encoded, err := common.Marshal(converted)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"sequential_image_generation":"auto"`)
	assert.Contains(t, string(encoded), `"output_format":"png"`)
}

func TestCtyunImageHandlerExtractsUsageCountAndPixels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	respJSON := `{
		"model": "doubao-seedream-4.5",
		"created": 1757321139,
		"data": [
			{"url": "https://aaaa.ctyun.cn/001.jpg", "size": "3104x1312"}
		],
		"usage": {
			"generated_images": 1,
			"output_tokens": 20000,
			"total_tokens": 20000
		}
	}`
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(respJSON)),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeCtyun,
		},
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}
	info.PriceData.UsePrice = true

	usageAny, apiErr := (&Adaptor{}).DoResponse(c, resp, info)
	require.Nil(t, apiErr)
	usage, ok := usageAny.(*dto.Usage)
	require.True(t, ok)
	assert.Equal(t, 20000, usage.CompletionTokens)
	assert.Equal(t, 20000, usage.TotalTokens)

	pixels, exists := c.Get(ctxKeyMaxOutputPixels)
	require.True(t, exists)
	assert.Equal(t, int64(3104*1312), pixels)
	assert.Equal(t, float64(1), info.PriceData.OtherRatios()["n"])
}

func TestCtyunImageHandlerTieredExprBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	exprStr := `len <= 2610000 ? tier("std", img * 0.01 + img_o * 0.026) : tier("hd", img * 0.01 + img_o * 0.046)`

	cases := []struct {
		name         string
		size         string
		inputCount   int
		outputCount  int
		wantTier     string
		wantQuota    int // QuotaPerUnit=500000 -> $1 = 500000
	}{
		{
			name:        "<= 261万像素 (1024x1024), 2 input + 1 output",
			size:        "1024x1024",
			inputCount:  2,
			outputCount: 1,
			wantTier:    "std",
			// 2*0.01 + 1*0.026 = $0.046 -> 0.046 * 500000 = 23000
			wantQuota: 23000,
		},
		{
			name:        "> 261万像素 (3104x1312), 1 input + 2 output",
			size:        "3104x1312",
			inputCount:  1,
			outputCount: 2,
			wantTier:    "hd",
			// 1*0.01 + 2*0.046 = $0.102 -> 0.102 * 500000 = 51000
			wantQuota: 51000,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set(ctxKeyInputImageCount, tc.inputCount)

			respJSON := `{"model":"doubao-seedream-5.5","created":1757321139,"data":[{"url":"https://a.jpg","size":"` + tc.size + `"}],"usage":{"generated_images":` + string(rune('0'+tc.outputCount)) + `,"output_tokens":20000,"total_tokens":20000}}`
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewBufferString(respJSON)),
			}

			snap := &billingexpr.BillingSnapshot{
				BillingMode:  "tiered_expr",
				ExprString:   exprStr,
				ExprHash:     billingexpr.ExprHashString(exprStr),
				GroupRatio:   1.0,
				QuotaPerUnit: 500_000,
			}
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType: constant.ChannelTypeCtyun,
				},
				RelayMode:             relayconstant.RelayModeImagesGenerations,
				TieredBillingSnapshot: snap,
			}

			usageAny, apiErr := (&Adaptor{}).DoResponse(c, resp, info)
			require.Nil(t, apiErr)
			usage := usageAny.(*dto.Usage)

			tr, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{
				P:    float64(usage.PromptTokens),
				C:    float64(usage.CompletionTokens),
				Len:  float64(usage.PromptTokens),
				Img:  float64(usage.PromptTokensDetails.ImageTokens),
				ImgO: float64(usage.CompletionTokenDetails.ImageTokens),
			}, billingexpr.RequestInput{})
			require.NoError(t, err)
			assert.Equal(t, tc.wantTier, tr.MatchedTier)
			assert.Equal(t, tc.wantQuota, tr.ActualQuotaAfterGroup)
		})
	}
}
