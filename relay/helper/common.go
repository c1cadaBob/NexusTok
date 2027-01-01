package helper

import (
	"errors"
	"fmt"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"io"
	"net/http"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func FlushWriter(c *gin.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("flush panic recovered: %v", r)
		}
	}()

	if c == nil || c.Writer == nil {
		return nil
	}

	if requestContextDone(c) {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return errors.New("streaming error: flusher not found")
	}

	flusher.Flush()
	return nil
}

func requestContextDone(c *gin.Context) bool {
	return c != nil && c.Request != nil && c.Request.Context().Err() != nil
}

func SetEventStreamHeaders(c *gin.Context) {
	// 检查是否已经设置过头部
	if _, exists := c.Get("event_stream_headers_set"); exists {
		return
	}

	// 设置标志，表示头部已经设置过
	c.Set("event_stream_headers_set", true)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
}

func ClaudeData(c *gin.Context, resp dto.ClaudeResponse) error {
	data, err := common.Marshal(resp)
	if err != nil {
		return err
	}
	return writeEvent(c, resp.Type, string(data))
}

func ClaudeChunkData(c *gin.Context, resp dto.ClaudeResponse, data string) error {
	return writeEvent(c, resp.Type, data)
}
func ResponseChunkData(c *gin.Context, resp dto.ResponsesStreamResponse, data string) error {
	return writeEvent(c, resp.Type, data)
}
func StringData(c *gin.Context, str string) error { return writeEvent(c, "", str) }

// 在一次写入中发送完整事件，不能把渲染调用当作已交付。
func writeEvent(c *gin.Context, event, data string) error {
	if c == nil || c.Writer == nil {
		return errors.New("缺少流式响应写入器")
	}
	if requestContextDone(c) {
		return c.Request.Context().Err()
	}
	if strings.ContainsAny(event, "\r\n") {
		return errors.New("无效的流式事件类型")
	}
	if common.GetContextKeyString(c, constant.ContextKeyModelAlias) != "" && strings.Contains(data, "\"model") {
		data = string(service.RewriteProtocolModel([]byte(data), common.GetContextKeyString(c, constant.ContextKeyOriginalModel)))
	}
	frame := "data: " + strings.ReplaceAll(strings.ReplaceAll(data, "\r", "\\r"), "\n", "\ndata: ") + "\n\n"
	if event != "" {
		frame = "event: " + event + "\n" + frame
	}
	n, err := c.Writer.Write([]byte(frame))
	if err == nil && n != len(frame) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = FlushWriter(c)
	}
	if err != nil {
		c.Set("stream_write_failed", true)
		return err
	}
	c.Set("stream_frames_sent", c.GetInt("stream_frames_sent")+1)
	return nil
}

func DownstreamClosed(c *gin.Context) bool {
	return c != nil && (requestContextDone(c) || c.GetBool("stream_write_failed"))
}

// StreamFailure 统一处理协议错误、异常断流和客户端断开，不转发上游错误正文。
func StreamFailure(c *gin.Context, info *relaycommon.RelayInfo, failed bool, usage *dto.Usage) *types.NewAPIError {
	status := info.StreamStatus
	if status != nil && (status.EndReason == relaycommon.StreamEndReasonClientGone || status.EndReason == relaycommon.StreamEndReasonPingFail) {
		c.Set("stream_write_failed", true)
	}
	closed := DownstreamClosed(c)
	if !failed && !closed && (status == nil || status.IsNormalEnd()) {
		return nil
	}
	if status == nil {
		status = relaycommon.NewStreamStatus()
		info.StreamStatus = status
	}
	cause := errors.New("上游流式响应中断")
	code := http.StatusBadGateway
	if closed {
		cause = errors.New("客户端连接已中断")
		code = 499
	}
	status.RecordError(cause.Error())
	if !closed {
		info.Generation.Unfinished = true
	}
	if info.StreamOutputDelivered && usage != nil {
		info.PartialStreamUsage = usage
	}
	apiErr := types.NewErrorWithStatusCode(cause, types.ErrorCodeBadResponse, code)
	if closed || c.Writer.Written() {
		types.ErrOptionWithSkipRetry()(apiErr)
	}
	return apiErr
}

// 已经打开的事件流必须以目标协议的错误事件结束，不能追加普通 HTTP 错误正文。
func StreamErrorEvent(c *gin.Context, format types.RelayFormat) {
	if DownstreamClosed(c) {
		return
	}
	detail := gin.H{"type": "server_error", "message": "上游流式响应中断", "code": "upstream_stream_error"}
	event := ""
	body := gin.H{"error": detail}
	switch format {
	case types.RelayFormatClaude:
		event = "error"
		body["type"] = "error"
		detail["type"] = "api_error"
	case types.RelayFormatOpenAIResponses:
		event = "error"
		body = gin.H{"type": "error", "code": "server_error", "message": "上游流式响应中断"}
	case types.RelayFormatGemini:
		detail["code"] = 502
		detail["status"] = "UNAVAILABLE"
	}
	data, err := common.Marshal(body)
	if err == nil {
		_ = writeEvent(c, event, string(data))
	}
}

func PingData(c *gin.Context) error {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}

	if requestContextDone(c) {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	if _, err := c.Writer.Write([]byte(": PING\n\n")); err != nil {
		return fmt.Errorf("write ping data failed: %w", err)
	}
	return FlushWriter(c)
}

func ObjectData(c *gin.Context, object any) error {
	if object == nil {
		return errors.New("object is nil")
	}
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	return StringData(c, string(jsonData))
}

func Done(c *gin.Context) {
	_ = StringData(c, "[DONE]")
}

func WssString(c *gin.Context, ws *websocket.Conn, str string) error {
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", str))
	return ws.WriteMessage(1, []byte(str))
}

func WssObject(c *gin.Context, ws *websocket.Conn, object any) error {
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", jsonData))
	return ws.WriteMessage(1, jsonData)
}

func WssError(c *gin.Context, ws *websocket.Conn, openaiError types.OpenAIError) {
	if ws == nil {
		return
	}
	errorObj := &dto.RealtimeEvent{
		Type:    "error",
		EventId: GetLocalRealtimeID(c),
		Error:   &openaiError,
	}
	_ = WssObject(c, ws, errorObj)
}

func GetResponseID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("chatcmpl-%s", logID)
}

func GetLocalRealtimeID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("evt_%s", logID)
}

func GenerateStartEmptyResponse(id string, createAt int64, model string, systemFingerprint *string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: systemFingerprint,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				Delta: dto.ChatCompletionsStreamResponseChoiceDelta{
					Role:    "assistant",
					Content: common.GetPointer(""),
				},
			},
		},
	}
}

func GenerateStopResponse(id string, createAt int64, model string, finishReason string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				FinishReason: &finishReason,
			},
		},
	}
}

func GenerateFinalUsageResponse(id string, createAt int64, model string, usage dto.Usage) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices:           make([]dto.ChatCompletionsStreamResponseChoice, 0),
		Usage:             &usage,
	}
}
