package openai

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/tidwall/gjson"
)

const maxResponsesSearches = 10000

// 只解析已经通过响应 JSON 校验的数字。按十进制位移动小数点，避免浮点下溢把小数当成显式零。
func webSearchCount(raw string) (int, bool) {
	number, negative := strings.CutPrefix(raw, "-")
	var exponent int64
	if i := strings.IndexAny(number, "eE"); i >= 0 {
		// 超长指数按 ParseInt 的边界饱和，绝不按指数分配内存。
		exponent, _ = strconv.ParseInt(number[i+1:], 10, 32)
		number = number[:i]
	}
	whole, fraction, _ := strings.Cut(number, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, true
	}
	significant := strings.TrimRight(digits, "0")
	zeros := exponent + int64(len(digits)-len(significant)-len(fraction))
	if negative || zeros < 0 {
		return 0, false
	}
	if int64(len(significant))+zeros > int64(len(strconv.Itoa(maxResponsesSearches))) {
		return maxResponsesSearches + 1, true
	}
	count, err := strconv.Atoi(significant + strings.Repeat("0", int(zeros)))
	return count, err == nil
}

// 逐项事件和终帧可能只包含部分相同的调用。按工具分别对照两批次数与已知的不同标识数。
type responsesToolUsage struct {
	searches int
	reported *int
	counts   map[responsesToolKey]*responsesToolCount
}

type responsesToolKey struct{ kind, name string }

type responsesToolCount struct {
	done, final, identified int
	byID                    map[string]*responsesToolCall
}

type responsesToolCall struct {
	done, final bool
}

func (s *responsesToolUsage) observe(info *relaycommon.RelayInfo, item *dto.ResponsesOutput, index *int, event *dto.ResponsesStreamResponse) {
	key := responsesToolKey{kind: item.Type}
	switch item.Type {
	case dto.BuildInCallWebSearchCall:
		if s.searches > maxResponsesSearches {
			return
		}
		if info.ChannelMeta != nil && info.ChannelType == constant.ChannelTypeOpenAI {
			status := strings.TrimSpace(item.Status)
			action := strings.TrimSpace(gjson.GetBytes(item.Action, "type").String())
			if status != "" && !strings.EqualFold(status, "completed") || action != "" && !strings.EqualFold(action, "search") {
				return
			}
		}
	case dto.BuildInCallFunctionCall, dto.BuildInCallToolUse:
		if item.Name == "" {
			return
		}
		key.name = item.Name
		fallthrough
	case dto.BuildInCallFileSearchCall:
		if (event == nil || event.Type != dto.ResponsesOutputTypeItemAdded) && item.Status != "" && item.Status != "completed" {
			return
		}
	default:
		return
	}
	if s.counts == nil {
		s.counts = make(map[responsesToolKey]*responsesToolCount)
	}
	count := s.counts[key]
	if count == nil {
		count = &responsesToolCount{byID: make(map[string]*responsesToolCall)}
		s.counts[key] = count
	}
	id := item.ID
	if event != nil {
		id = cmp.Or(id, event.ItemID)
	}
	if !count.recordCall(id, item.CallId, index, event) {
		return
	}
	if item.Type == dto.BuildInCallWebSearchCall {
		s.searches++
	} else {
		info.CountBillableToolCall(item.Type, item.Name)
	}
}

// 同一调用可能依次使用 id、外层 item_id 和 call_id。位置仅用于同一批匿名事件去重。
// event 为空表示 JSON 或终帧的输出列表。新增事件只关联标识，完成事件才可计费。
func (count *responsesToolCount) recordCall(id, callID string, index *int, event *dto.ResponsesStreamResponse) bool {
	call := count.byID["id:"+id]
	if call == nil && callID != "" {
		call = count.byID["call:"+callID]
	}
	identified := id != "" || callID != ""
	position := ""
	if !identified && index != nil && *index >= 0 {
		position = "index:" + strconv.Itoa(*index)
		call = count.byID[position]
	}
	if call == nil {
		call = &responsesToolCall{}
	}
	if id != "" {
		count.byID["id:"+id] = call
	}
	if callID != "" {
		count.byID["call:"+callID] = call
	}
	if position != "" {
		count.byID[position] = call
	}
	if event != nil && event.Type == dto.ResponsesOutputTypeItemAdded {
		return false
	}
	before := max(count.done, count.final, count.identified)
	if identified && !call.done && !call.final {
		count.identified++
	}
	if event != nil && !call.done {
		call.done = true
		count.done++
	} else if event == nil && !call.final {
		call.final = true
		count.final++
	}
	return max(count.done, count.final, count.identified) > before
}

func (s *responsesToolUsage) snapshot(info *relaycommon.RelayInfo, raw []byte) {
	if info.ChannelMeta == nil || (info.ChannelType != constant.ChannelTypeOpenAI && info.ChannelType != constant.ChannelTypeAzure) {
		return
	}
	value := gjson.GetBytes(raw, "tool_usage.web_search.num_requests")
	if !value.Exists() {
		value = gjson.GetBytes(raw, "response.tool_usage.web_search.num_requests")
	}
	if value.Type == gjson.Number {
		if n, ok := webSearchCount(value.Raw); ok {
			s.reported = &n
		}
	}
}

func (s *responsesToolUsage) commit(info *relaycommon.RelayInfo) {
	count := s.searches
	if s.reported != nil {
		count = *s.reported
	}
	if count > maxResponsesSearches {
		clamp := &common.QuotaClamp{Op: "responses_web_search", Kind: common.QuotaClampOverflow, Original: float64(count), Clamped: maxResponsesSearches}
		common.SysError(clamp.Error())
		if info.QuotaClamp == nil {
			info.QuotaClamp = clamp
		}
		count = maxResponsesSearches
	}
	info.SetResponsesSearchCount(count, s.reported != nil && info.ChannelType == constant.ChannelTypeAzure)
}
