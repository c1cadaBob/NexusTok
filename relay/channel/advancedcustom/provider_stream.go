package advancedcustom

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relay/channel"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
)

const awsStreamType = "application/vnd.amazon.eventstream"

type providerStream struct {
	converter *providerConverter
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	upstream  io.ReadCloser
	reader    *bufio.Reader
	kind      string
	limit     int
	idle      *time.Timer
	timeout   time.Duration
	done      bool
	pending   bytes.Buffer
	aggregate nativeCounters
}

// 事件流只预读到第一个输出，保留此时返回 HTTP 错误的机会。非流客户端允许插件聚合成一份响应。
func (v *providerConverter) convertStream(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, kind string) (*http.Response, error) {
	ctx, cancel := context.WithCancel(c.Request.Context())
	s := &providerStream{
		converter: v, ctx: ctx, cancel: cancel,
		upstream: resp.Body, kind: kind,
		limit: helper.StreamScannerBufferSize(), timeout: helper.StreamIdleTimeout(),
	}
	s.idle = time.AfterFunc(s.timeout, cancel)
	s.reader = bufio.NewReader(streamActivity{s})
	stopLeave := context.AfterFunc(ctx, func() { _ = s.Close() })
	stopPing := channel.StartStreamKeepAlive(c, info)
	defer stopPing()
	var status int
	var err error
	for s.pending.Len() == 0 && !s.done && status == 0 && err == nil {
		status, err = s.next(info.IsStream)
	}
	expired := !s.idle.Stop()
	s.idle = nil
	stopLeave()
	if expired || ctx.Err() != nil {
		err = errReadResponse
	}
	if err != nil || status != 0 || s.pending.Len() == 0 || !info.IsStream {
		_ = s.Close()
		switch {
		case c.Request.Context().Err() != nil:
			return nil, types.NewErrorWithStatusCode(errors.New("客户端连接已中断"), types.ErrorCodeReadResponseBodyFailed, 499, types.ErrOptionWithSkipRetry())
		case errors.Is(err, errConversion):
			return nil, v.failure(c.Request.Context(), "convertStreamEvent")
		case err != nil:
			return nil, types.NewErrorWithStatusCode(errReadResponse, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway)
		case status != 0:
			return jsonResponse(status, nil), nil
		case s.pending.Len() == 0:
			return nil, types.NewErrorWithStatusCode(errors.New("上游流式响应没有输出"), types.ErrorCodeEmptyResponse, http.StatusBadGateway)
		default:
			return jsonResponse(http.StatusOK, s.pending.Bytes()), nil
		}
	}
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK",
		Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body:   s, ContentLength: -1,
	}, nil
}

// 首次输出后，空闲超时、客户端断开和心跳均由原流式扫描器接管。
type streamActivity struct{ stream *providerStream }

func (r streamActivity) Read(p []byte) (int, error) {
	s := r.stream
	n, err := s.upstream.Read(p)
	if n > 0 && s.idle != nil {
		s.idle.Reset(s.timeout)
	}
	return n, err
}

func (s *providerStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.cancel()
		err = s.upstream.Close()
	})
	return err
}

func (s *providerStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s.pending.Len() == 0 {
		if s.done {
			return 0, io.EOF
		}
		status, err := s.next(true)
		if err != nil || status != 0 {
			s.pending.Reset()
			s.done = true
		}
		if err != nil {
			return 0, err
		}
		if status != 0 {
			return 0, errReadResponse
		}
		if s.pending.Len() == 0 {
			if s.done {
				return 0, io.EOF
			}
			// 被过滤的事件仍代表上游活跃，交给扫描器刷新空闲计时。
			p[0] = '\n'
			return 1, nil
		}
	}
	return s.pending.Read(p)
}

func (s *providerStream) next(stream bool) (int, error) {
	input, err := s.readEvent()
	if err != nil || s.ctx.Err() != nil {
		return 0, errReadResponse
	}
	if input == nil {
		return 0, nil
	}
	if input["done"] == true {
		s.done = true
	}
	data, _ := input["data"].(string)
	expected := s.converter.nativeUsage(data)
	if !stream && len(expected) > 0 {
		// 聚合时保留每个字段最后一次上报的值。完整响应的用量位于顶层。
		if s.aggregate == nil {
			s.aggregate = nativeCounters{}
		}
		for path, counter := range expected {
			path = strings.TrimPrefix(strings.TrimPrefix(path, "message."), "response.")
			s.aggregate[path] = counter
		}
	}
	result, status, err := s.converter.call(s.ctx, "convertStreamEvent", input, http.StatusOK)
	if s.ctx.Err() != nil {
		return 0, errReadResponse
	}
	if err != nil || status != 0 {
		return status, err
	}
	if state, ok := result["state"]; ok {
		next, err := common.Marshal(state)
		if err != nil || len(next) > s.limit {
			return 0, errConversion
		}
		s.converter.state = next
		delete(result, "state")
	}
	if len(result) == 0 && (!stream || len(expected) == 0) {
		return 0, nil
	}
	if !stream {
		body, err := convertedBody(result, s.aggregate)
		if err != nil {
			return 0, err
		}
		s.pending.Write(body)
		return 0, nil
	}
	events, ok := result["events"].([]any)
	if !ok || len(result) != 1 || len(events) > 1024 {
		return 0, errConversion
	}
	for i, raw := range events {
		event, ok := raw.(map[string]any)
		if !ok {
			return 0, errConversion
		}
		for k, field := range event {
			switch k {
			case "data":
			case "event":
				name, ok := field.(string)
				if !ok || strings.ContainsAny(name, "\r\n\x00") || len(name) > s.limit-s.pending.Len() {
					return 0, errConversion
				}
				if name != "" {
					s.pending.WriteString("event: " + name + "\n")
				}
			default:
				return 0, errConversion
			}
		}
		var data []byte
		if event["data"] == "[DONE]" {
			if i != len(events)-1 {
				return 0, errConversion
			}
			data = []byte("[DONE]")
			s.done = true
		} else {
			data, err = convertedObject(event["data"], int64(s.limit-s.pending.Len()), expected)
			if err != nil {
				return 0, err
			}
		}
		if len(data)+8 > s.limit-s.pending.Len() {
			return 0, errConversion
		}
		s.pending.WriteString("data: ")
		s.pending.Write(data)
		s.pending.WriteString("\n\n")
	}
	if !expected.complete() {
		return 0, errConversion
	}
	return 0, nil
}

// 空行、注释和未知 SSE 字段不作为脚本输入。多行 data 按 SSE 规则拼接并限制整帧大小。
func (s *providerStream) readEvent() (map[string]any, error) {
	if s.kind == awsStreamType {
		return s.readAmazonEvent()
	}
	var name string
	var data strings.Builder
	hasData := false
	for {
		if s.ctx.Err() != nil {
			return nil, errReadResponse
		}
		var line []byte
		var err error
		for {
			var part []byte
			part, err = s.reader.ReadSlice('\n')
			if len(part) > s.limit-len(line) {
				return nil, errReadResponse
			}
			line = append(line, part...)
			if err != bufio.ErrBufferFull {
				break
			}
		}
		if (err != nil && err != io.EOF) || !utf8.Valid(line) {
			return nil, errReadResponse
		}
		text := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		if s.kind != "text/event-stream" {
			if strings.TrimSpace(text) != "" {
				return map[string]any{"data": text}, nil
			}
		} else if text != "" {
			key, value, _ := strings.Cut(text, ":")
			value = strings.TrimPrefix(value, " ")
			switch key {
			case "event":
				name = value
			case "data":
				if hasData {
					data.WriteByte('\n')
				}
				if len(value) > s.limit-data.Len() {
					return nil, errReadResponse
				}
				hasData = true
				data.WriteString(value)
			}
			if len(name)+data.Len() > s.limit {
				return nil, errReadResponse
			}
			if err == nil && (hasData || name != "") {
				continue
			}
		}
		if hasData || name != "" {
			event := map[string]any{"data": data.String()}
			if name != "" {
				event["event"] = name
			}
			return event, nil
		}
		if err == io.EOF {
			return map[string]any{"done": true}, nil
		}
		return nil, nil
	}
}

// 先检查帧长，再由 AWS SDK 校验前导和消息的 CRC。只有完整消息之间的 EOF 才能正常收尾。
func (s *providerStream) readAmazonEvent() (map[string]any, error) {
	head, err := s.reader.Peek(4)
	if err == io.EOF && len(head) == 0 {
		return map[string]any{"done": true}, nil
	}
	if err != nil {
		return nil, errReadResponse
	}
	size := int64(binary.BigEndian.Uint32(head))
	if size < 16 || size > int64(s.limit) {
		return nil, errReadResponse
	}
	frame := &io.LimitedReader{R: s.reader, N: size}
	msg, err := eventstream.NewDecoder().Decode(frame, nil)
	if err != nil || frame.N != 0 || !utf8.Valid(msg.Payload) {
		return nil, errReadResponse
	}
	name, _ := msg.Headers.Get(":event-type").(eventstream.StringValue)
	kind, _ := msg.Headers.Get(":message-type").(eventstream.StringValue)
	data := string(msg.Payload)
	switch kind {
	case "exception":
		name, _ = msg.Headers.Get(":exception-type").(eventstream.StringValue)
	case "error":
		name, _ = msg.Headers.Get(":error-code").(eventstream.StringValue)
		if data == "" {
			message, _ := msg.Headers.Get(":error-message").(eventstream.StringValue)
			data = string(message)
		}
	}
	input := map[string]any{"data": data}
	if name != "" {
		input["event"] = string(name)
	}
	return input, nil
}
