package openai

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type realtimeFrame struct {
	client bool
	data   []byte
	err    error
}

// 两个读协程只传递帧，由同一处理循环转发、更新会话和结算，断开时等待两端退出。
func OpenaiRealtimeHandler(c *gin.Context, info *relaycommon.RelayInfo) (*types.NewAPIError, *dto.RealtimeUsage) {
	if info == nil || info.ClientWs == nil || info.TargetWs == nil {
		return types.NewError(errors.New("实时语音连接无效"), types.ErrorCodeBadResponse), nil
	}
	info.IsStream = true
	info.StreamStatus = relaycommon.NewStreamStatus()
	frames := make(chan realtimeFrame)
	done := make(chan struct{})
	var readers sync.WaitGroup
	for _, conn := range []*websocket.Conn{info.ClientWs, info.TargetWs} {
		readers.Go(func() {
			for {
				_, data, err := conn.ReadMessage()
				select {
				case frames <- realtimeFrame{client: conn == info.ClientWs, data: data, err: err}:
				case <-done:
					return
				}
				if err != nil {
					return
				}
			}
		})
	}
	defer func() {
		close(done)
		_ = info.TargetWs.Close()
		// 控制器仍可能需要写入错误事件，先只中断客户端读操作。
		_ = info.ClientWs.UnderlyingConn().SetReadDeadline(time.Now())
		readers.Wait()
	}()

	var usage realtimeUsage
	var failure *types.NewAPIError
	reason := relaycommon.StreamEndReasonHandlerStop
loop:
	for {
		select {
		case <-c.Request.Context().Done():
			reason = relaycommon.StreamEndReasonClientGone
			break loop
		case frame := <-frames:
			if frame.err != nil {
				if websocket.IsCloseError(frame.err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
					reason = relaycommon.StreamEndReasonDone
				} else if frame.client {
					reason = relaycommon.StreamEndReasonClientGone
				} else {
					reason = relaycommon.StreamEndReasonScannerErr
					failure = types.NewErrorWithStatusCode(errors.New("实时语音上游连接已中断"), types.ErrorCodeBadResponse, http.StatusBadGateway)
				}
				break loop
			}
			if failure = usage.forward(c, info, frame); failure != nil {
				if failure.StatusCode == 499 {
					reason = relaycommon.StreamEndReasonClientGone
				}
				break loop
			}
		}
	}
	if reason == relaycommon.StreamEndReasonClientGone {
		c.Set("stream_write_failed", true)
		failure = types.NewErrorWithStatusCode(errors.New("客户端连接已中断"), types.ErrorCodeBadResponse, 499)
	}
	if failure != nil {
		types.ErrOptionWithSkipRetry()(failure)
		info.StreamStatus.RecordError("实时语音会话中断")
	}
	info.StreamStatus.SetEndReason(reason, nil)
	// 未收到 response.done 的尾段只合并一次，不再单独扣款。
	addRealtimeUsage(info, &usage.total, usage.local)
	return failure, &usage.total
}

type realtimeUsage struct {
	local dto.RealtimeUsage
	total dto.RealtimeUsage
}

// 只合并非负用量，防止上游异常数值抵消已有的消费或在累加时回绕。
func addRealtimeUsage(info *relaycommon.RelayInfo, dst *dto.RealtimeUsage, src dto.RealtimeUsage) {
	add := func(a, b int) int {
		n, clamp := common.QuotaFromFloatChecked(float64(a) + float64(max(0, b)))
		if clamp != nil && info.QuotaClamp == nil {
			info.QuotaClamp = clamp
		}
		return n
	}
	dst.InputTokenDetails.TextTokens = add(dst.InputTokenDetails.TextTokens, src.InputTokenDetails.TextTokens)
	dst.InputTokenDetails.AudioTokens = add(dst.InputTokenDetails.AudioTokens, src.InputTokenDetails.AudioTokens)
	dst.InputTokenDetails.CachedTokens = add(dst.InputTokenDetails.CachedTokens, src.InputTokenDetails.CachedTokens)
	dst.OutputTokenDetails.TextTokens = add(dst.OutputTokenDetails.TextTokens, src.OutputTokenDetails.TextTokens)
	dst.OutputTokenDetails.AudioTokens = add(dst.OutputTokenDetails.AudioTokens, src.OutputTokenDetails.AudioTokens)
	dst.InputTokens = add(dst.InputTokens, src.InputTokens)
	dst.OutputTokens = add(dst.OutputTokens, src.OutputTokens)
	dst.TotalTokens = add(dst.TotalTokens, src.TotalTokens)
}

func (u *realtimeUsage) forward(c *gin.Context, info *relaycommon.RelayInfo, frame realtimeFrame) *types.NewAPIError {
	var event dto.RealtimeEvent
	if err := common.Unmarshal(frame.data, &event); err != nil {
		if frame.client {
			return types.NewErrorWithStatusCode(errors.New("实时语音请求格式无效"), types.ErrorCodeInvalidRequest, http.StatusBadRequest)
		}
		return types.NewErrorWithStatusCode(errors.New("实时语音上游响应格式无效"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}
	if info.AliasModel != "" {
		name := info.OriginModelName
		if frame.client {
			name = info.AliasModel
		}
		frame.data = service.RewriteProtocolModel(frame.data, name)
	}
	dst := info.TargetWs
	if frame.client {
		if event.Type == dto.RealtimeEventTypeSessionUpdate && event.Session != nil && event.Session.Tools != nil {
			info.RealtimeTools = event.Session.Tools
		}
	} else {
		dst = info.ClientWs
		info.SetFirstResponseTime()
		switch event.Type {
		case dto.RealtimeEventTypeSessionUpdated, dto.RealtimeEventTypeSessionCreated:
			if session := event.Session; session != nil {
				info.InputAudioFormat = common.GetStringIfEmpty(session.InputAudioFormat, info.InputAudioFormat)
				info.OutputAudioFormat = common.GetStringIfEmpty(session.OutputAudioFormat, info.OutputAudioFormat)
			}
		case dto.RealtimeEventTypeError:
			return types.NewErrorWithStatusCode(errors.New("实时语音上游返回错误"), types.ErrorCodeBadResponse, http.StatusBadGateway)
		}
	}

	complete := !frame.client && event.Type == dto.RealtimeEventTypeResponseDone
	var delta dto.RealtimeUsage
	if complete && event.Response != nil && event.Response.Usage != nil {
		delta = *event.Response.Usage
		if delta.TotalTokens <= 0 {
			var clamp *common.QuotaClamp
			delta.TotalTokens, clamp = common.QuotaFromFloatChecked(float64(max(0, delta.InputTokens)) + float64(max(0, delta.OutputTokens)))
			if clamp != nil && info.QuotaClamp == nil {
				info.QuotaClamp = clamp
			}
		}
		if delta.InputTokenDetails.TextTokens == 0 && delta.InputTokenDetails.AudioTokens == 0 {
			delta.InputTokenDetails.TextTokens = delta.InputTokens
		}
		if delta.OutputTokenDetails.TextTokens == 0 && delta.OutputTokenDetails.AudioTokens == 0 {
			delta.OutputTokenDetails.TextTokens = delta.OutputTokens
		}
	} else {
		text, audio, err := service.CountTokenRealtime(info, event, info.UsageModelName())
		if err != nil {
			if frame.client {
				return types.NewErrorWithStatusCode(errors.New("实时语音输入无效"), types.ErrorCodeInvalidRequest, http.StatusBadRequest)
			}
			return types.NewErrorWithStatusCode(errors.New("实时语音输出无效"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
		}
		delta.TotalTokens = text + audio
		if frame.client || complete || event.Type == dto.RealtimeEventConversationItemCreated {
			delta.InputTokens = delta.TotalTokens
			delta.InputTokenDetails.TextTokens = text
			delta.InputTokenDetails.AudioTokens = audio
		} else {
			delta.OutputTokens = delta.TotalTokens
			delta.OutputTokenDetails.TextTokens = text
			delta.OutputTokenDetails.AudioTokens = audio
		}
		if complete {
			addRealtimeUsage(info, &delta, u.local)
		}
	}
	if complete {
		info.IsFirstRequest = false
		addRealtimeUsage(info, &u.total, delta)
		u.local = dto.RealtimeUsage{}
		if err := service.PreWssConsumeQuota(c, info, &u.total); err != nil {
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
				return types.NewErrorWithStatusCode(errors.New("实时语音额度不足"), apiErr.GetErrorCode(), http.StatusForbidden)
			}
			return types.NewErrorWithStatusCode(errors.New("实时语音额度预留失败"), types.ErrorCodeUpdateDataError, http.StatusInternalServerError)
		}
		var terminal struct {
			Response struct {
				Status string `json:"status"`
			} `json:"response"`
		}
		if err := common.Unmarshal(frame.data, &terminal); err != nil || terminal.Response.Status == "failed" {
			return types.NewErrorWithStatusCode(errors.New("实时语音上游生成失败"), types.ErrorCodeBadResponse, http.StatusBadGateway)
		}
	}
	if constant.StreamingTimeout > 0 {
		_ = dst.SetWriteDeadline(time.Now().Add(time.Duration(constant.StreamingTimeout) * time.Second))
	}
	if err := dst.WriteMessage(websocket.TextMessage, frame.data); err != nil {
		if !frame.client {
			return types.NewErrorWithStatusCode(errors.New("客户端连接已中断"), types.ErrorCodeBadResponse, 499)
		}
		return types.NewErrorWithStatusCode(errors.New("实时语音上游写入失败"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	if !complete {
		addRealtimeUsage(info, &u.local, delta)
	}
	return nil
}
