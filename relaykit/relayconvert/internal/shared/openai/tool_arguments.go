package openai

import (
	"strings"

	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
)

// 流式工具参数的校验缓冲区最多保留 8 MiB。
const MaxToolCallBufferBytes = 8 << 20

// 是否允许省略无参调用的输入由源协议决定。
func IsToolArgumentObject(arguments string) bool {
	raw := kitutil.StringToByteSlice(strings.Trim(arguments, " \t\r\n"))
	return len(raw) >= 2 && raw[0] == '{' && raw[len(raw)-1] == '}' && kitutil.Valid(raw)
}
