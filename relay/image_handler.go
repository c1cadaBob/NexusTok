package relay

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relay/requestplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting/model_setting"

	"github.com/gin-gonic/gin"
)

func ImageHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	imageReq, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.ImageRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(imageReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to ImageRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	var requestBody io.Reader

	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if !strings.Contains(c.Request.Header.Get("Content-Type"), gin.MIMEMultipartPOSTForm) {
			if err := validateOutboundImageCount(storage, nil, info.ApiType, imageReq.N); err != nil {
				return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
		}
		if apiErr := requestplugin.CheckPassThrough(c, info, storage); apiErr != nil {
			return apiErr
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		if apiErr := requestplugin.CheckMapped(c, info); apiErr != nil {
			return apiErr
		}
		convertedRequest, err := adaptor.ConvertImageRequest(c, info, *request)
		if err != nil {
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) {
				return apiErr
			}
			return newConvertRequestFailedError(c, info, err)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

		switch convertedRequest.(type) {
		case *bytes.Buffer:
			requestBody = convertedRequest.(io.Reader)
		default:
			jsonData, err := common.Marshal(convertedRequest)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}

			jsonData, apiErr := prepareJSONRequest(c, info, jsonData)
			if apiErr != nil {
				return apiErr
			}

			if err := validateOutboundImageCount(nil, jsonData, info.ApiType, imageReq.N); err != nil {
				return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			defer closer.Close()
			jsonData = nil
			requestBody = body
		}
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	var httpResp *http.Response
	if resp != nil {
		httpResp = resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			if httpResp.StatusCode == http.StatusCreated && info.ApiType == constant.APITypeReplicate {
				// replicate channel returns 201 Created when using Prefer: wait, treat it as success.
				httpResp.StatusCode = http.StatusOK
			} else {
				newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
				// reset status code 重置状态码
				service.ResetStatusCode(newAPIError, statusCodeMappingStr)
				return newAPIError
			}
		}
	}

	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}

	imageN := uint(1)
	if request.N != nil {
		imageN = *request.N
	}

	if usage.(*dto.Usage).TotalTokens == 0 {
		usage.(*dto.Usage).TotalTokens = 1
	}
	if usage.(*dto.Usage).PromptTokens == 0 {
		usage.(*dto.Usage).PromptTokens = 1
	}

	quality := request.Quality
	if quality == "" {
		quality = "standard"
	}

	var logContent []string

	if len(request.Size) > 0 {
		logContent = append(logContent, fmt.Sprintf("大小 %s", request.Size))
	}
	if len(quality) > 0 {
		logContent = append(logContent, fmt.Sprintf("品质 %s", quality))
	}
	if info.BillingImageCount > 0 {
		imageN = uint(info.BillingImageCount)
	}
	if imageN > 0 {
		logContent = append(logContent, fmt.Sprintf("生成数量 %d", imageN))
	}

	service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), logContent)
	return nil
}

// 请求入口将零值按一张处理。这里保留零值表示字段缺失，以识别重复的数量字段。
type outboundImageCount uint

func (n *outboundImageCount) UnmarshalJSON(data []byte) error {
	if *n != 0 {
		return errors.New("n must be provided once")
	}
	var value uint
	if err := common.Unmarshal(data, &value); err != nil || value > dto.MaxImageN {
		return fmt.Errorf("n must be an integer between 1 and %d", dto.MaxImageN)
	}
	*n = outboundImageCount(max(value, 1))
	return nil
}

// 本站在渠道转换前按入口数量预扣，不能让透传或参数覆盖悄悄改变计费数量。
func validateOutboundImageCount(storage common.BodyStorage, data []byte, apiType int, requested *uint) error {
	type counts struct {
		N outboundImageCount `json:"n"`
	}
	var outbound struct {
		counts
		Parameters counts `json:"parameters"`
	}
	var target any = &outbound.counts
	if apiType == constant.APITypeAli {
		target = &outbound
	}
	var err error
	if storage != nil {
		err = common.UnmarshalStoredJSON(storage, target, true)
	} else {
		err = common.UnmarshalNoCopy(data, target)
	}
	if err != nil {
		return fmt.Errorf("invalid image billing parameters: %w", err)
	}
	expected := uint(1)
	if requested != nil {
		expected = max(*requested, 1)
	}
	// 只有明确使用 n 的协议才对缺失字段应用默认值，其他协议可能使用不同的数量字段。
	if outbound.N == 0 && (apiType == constant.APITypeOpenAI || (storage != nil && apiType != constant.APITypeAli)) {
		outbound.N = 1
	}
	if apiType == constant.APITypeAli && outbound.Parameters.N == 0 && outbound.N == 0 {
		outbound.Parameters.N = 1
	}
	for _, count := range []outboundImageCount{outbound.N, outbound.Parameters.N} {
		if count != 0 && uint(count) != expected {
			return errors.New("outbound image count does not match the requested count")
		}
	}
	return nil
}
