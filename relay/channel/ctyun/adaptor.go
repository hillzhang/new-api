package ctyun

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// Adaptor implements standard synchronous relay (chat, images, embeddings, etc.)
// for Tianyi Cloud (Ctyun) by embedding openai.Adaptor and adding Ctyun-specific
// URL normalization and Seedream image handling.
type Adaptor struct {
	openai.Adaptor
}

func (a *Adaptor) GetChannelName() string {
	return ChannelName
}

func (a *Adaptor) GetModelList() []string {
	return ModelList
}

func normalizeBaseURL(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	trimmed = strings.TrimSuffix(trimmed, "/v1")
	return strings.TrimRight(trimmed, "/")
}

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info != nil && info.ChannelBaseUrl != "" {
		info.ChannelBaseUrl = normalizeBaseURL(info.ChannelBaseUrl)
	}
	return a.Adaptor.GetRequestURL(info)
}

func (a *Adaptor) ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	return convertCtyunImageRequest(c, info, request)
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	if info != nil && (info.RelayMode == relayconstant.RelayModeImagesGenerations || info.RelayMode == relayconstant.RelayModeImagesEdits) {
		if info.IsStream {
			return openai.OpenaiImageStreamHandler(c, info, resp)
		}
		return ctyunImageHandler(c, info, resp)
	}
	return a.Adaptor.DoResponse(c, resp, info)
}

