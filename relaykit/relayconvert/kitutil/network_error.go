package kitutil

import (
	"crypto/tls"
	"errors"
	"net"
	"net/url"

	"github.com/MoeForge/moego/regexp"
)

const NetworkErrorMessage = "Network connection failed or server not responding"

// SDK、缓存与旧记录可能只剩下文本，整段替换连接错误以免残留地址和查询参数。
var credentialDiagnostic = regexp.MustCompile(`(?i)\b(?:bearer\s+[^\s,;]+|(?:authorization|proxy-authorization|x-api-key|api[_-]?key|access_token|refresh_token|client_secret|password|cookie|set-cookie|signature|x-amz-signature)["']?\s*[:=]\s*[^\s,;]+)|\b(?:https?|wss?)://[^\s/]+@`)

var networkDiagnostic = regexp.MustCompile(`(?i)\b(?:dial|read|write|accept|connect|proxyconnect) (?:tcp[46]?|udp[46]?|unix(?:gram|packet)?)\b` +
	`|\bdial failed to (?:wss?|https?)://|\b(?:connect|getaddrinfo|getnameinfo) (?:ECONNREFUSED|ECONNRESET|ETIMEDOUT|ENOTFOUND|EAI_AGAIN|EHOSTUNREACH|ENETUNREACH)\b` +
	`|\b(?:failed to|unable to|could not|cannot) connect to (?:server at |host )?["']?(?:[a-z0-9.-]+:[0-9]+|(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b|(?:rediss?|https?|wss?)://)` +
	`|\blookup \S+(?: on \S+|: (?:no such host|server misbehaving|i/o timeout))` +
	`|\b[a-z][a-z0-9.-]*:[0-9]+(?:\s*:\s*|\s+)(?:connect(?:ion)?|i/o timeout|no route|unreachable|timed out)\b` +
	`|\b(?:get|head|post|put|patch|delete|options|connect|parse) "(?:https?|wss?|rediss?|socks5h?)://[^"]*":` +
	`|\b(?:moved|ask) [0-9]+ \S+:[0-9]+|\bx509:|\btls: (?:failed to verify|first record|bad certificate)|\bproxyconnect\b|\b(?:redis|rediss|postgres|postgresql|mysql|socks5h?)://` +
	`|\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}:[0-9]+\b|\[[a-f0-9:.]*:[a-f0-9:.]*(?:%[^\]\s]+)?\]:[0-9]+\b`)

// PublicErrorText 仅处理错误字段，不应用于正常响应或用户输入。
func PublicErrorText(message string) string {
	if credentialDiagnostic.MatchString(message) {
		return NetworkErrorMessage
	}
	return PublicConnectionText(message)
}

// PublicConnectionText 供已有独立凭据脱敏规则的健康样本复用。
func PublicConnectionText(message string) string {
	if networkDiagnostic.MatchString(message) {
		return NetworkErrorMessage
	}
	return message
}

// IsNetworkError 在错误链尚未格式化时识别传输错误，包括只返回 EOF 的 URL 请求。
func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}
	var urlErr *url.Error
	var opErr *net.OpError
	var dnsErr *net.DNSError
	var addrErr *net.AddrError
	var tlsErr *tls.CertificateVerificationError
	return errors.As(err, &urlErr) || errors.As(err, &opErr) || errors.As(err, &dnsErr) ||
		errors.As(err, &addrErr) || errors.As(err, &tlsErr) || PublicErrorText(err.Error()) != err.Error()
}
