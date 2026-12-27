package openai

import (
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

// 同一次请求的终帧是累计快照，不能和逐项事件相加。缺少上报时还需保留断流前已交付的事件。
type responsesSearchUsage struct {
	items    int
	seen     map[string]struct{}
	reported *int
}

func (s *responsesSearchUsage) observe(info *relaycommon.RelayInfo, item *dto.ResponsesOutput, index *int) {
	if item.Type != dto.BuildInCallWebSearchCall || s.items > maxResponsesSearches {
		return
	}
	if info.ChannelMeta != nil && info.ChannelType == constant.ChannelTypeOpenAI {
		status := strings.TrimSpace(item.Status)
		action := strings.TrimSpace(gjson.GetBytes(item.Action, "type").String())
		if status != "" && !strings.EqualFold(status, "completed") || action != "" && !strings.EqualFold(action, "search") {
			return
		}
	}
	key := item.ID
	if key == "" && index != nil && *index >= 0 {
		key = "#" + strconv.Itoa(*index)
	}
	if key != "" {
		if s.seen == nil {
			s.seen = make(map[string]struct{})
		}
		if _, ok := s.seen[key]; ok {
			return
		}
		s.seen[key] = struct{}{}
	}
	s.items++
}

func (s *responsesSearchUsage) snapshot(info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse, raw []byte) {
	if info.ChannelMeta != nil && (info.ChannelType == constant.ChannelTypeOpenAI || info.ChannelType == constant.ChannelTypeAzure) {
		value := gjson.GetBytes(raw, "tool_usage.web_search.num_requests")
		if !value.Exists() {
			value = gjson.GetBytes(raw, "response.tool_usage.web_search.num_requests")
		}
		if value.Type == gjson.Number {
			if n, ok := webSearchCount(value.Raw); ok {
				s.reported = &n
				return
			}
		}
	}
	if response == nil || s.reported != nil {
		return
	}
	var final responsesSearchUsage
	for i := range response.Output {
		final.observe(info, &response.Output[i], &i)
	}
	s.items = max(s.items, final.items)
}

func (s *responsesSearchUsage) commit(info *relaycommon.RelayInfo) {
	count := s.items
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
