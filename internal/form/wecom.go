package form

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// WecomWebhookHost 和 WecomWebhookPath 是企业微信机器人 Webhook 的唯一允许目标，运行期用于防 SSRF。
	WecomWebhookHost = "qyapi.weixin.qq.com"
	WecomWebhookPath = "/cgi-bin/webhook/send"

	// MaxWecomWebhookURLLength 与 MaxWecomSecretLength 限制敏感配置长度。
	MaxWecomWebhookURLLength = 512
	MaxWecomSecretLength     = 256

	// WecomMarkdownMaxBytes 是企业微信机器人 markdown 内容上限（约 4096 字节）。
	WecomMarkdownMaxBytes = 4096
	// DefaultWecomTimeout 是单次请求企业微信的超时时间。
	DefaultWecomTimeout = 10 * time.Second

	wecomTruncatedSuffix = "\n> 内容过长，已截断；请登录 CobShortLink 后台查看完整提交记录。"
)

var wecomKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{6,256}$`)

// ValidateWecomWebhookURL 校验企业微信机器人 Webhook，只允许 https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...。
// 错误信息不回显原始 URL 或 key，避免日志与接口响应泄露敏感配置。
func ValidateWecomWebhookURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", invalidf("Webhook URL 不能为空")
	}
	if len(value) > MaxWecomWebhookURLLength {
		return "", invalidf("Webhook URL 长度不能超过 %d 字节", MaxWecomWebhookURLLength)
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", invalidf("Webhook URL 格式不正确，仅支持 https://%s%s?key=...", WecomWebhookHost, WecomWebhookPath)
	}
	if u.Scheme != "https" {
		return "", invalidf("Webhook URL 必须使用 https 协议")
	}
	if u.User != nil || u.Host != WecomWebhookHost {
		return "", invalidf("Webhook URL 仅支持企业微信机器人域名 %s", WecomWebhookHost)
	}
	if u.EscapedPath() != WecomWebhookPath {
		return "", invalidf("Webhook URL 路径必须为 %s", WecomWebhookPath)
	}
	if u.Fragment != "" {
		return "", invalidf("Webhook URL 不能包含片段")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 1 {
		return "", invalidf("Webhook URL 查询参数只允许 key")
	}
	keys, ok := q["key"]
	if !ok || len(keys) != 1 || !wecomKeyRe.MatchString(keys[0]) {
		return "", invalidf("Webhook URL 缺少合法的 key 参数")
	}
	return value, nil
}

// ValidateWecomSecret 校验企业微信机器人加签 Secret，允许为空表示不加签。
func ValidateWecomSecret(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if len(value) > MaxWecomSecretLength {
		return "", invalidf("加签 Secret 长度不能超过 %d 字节", MaxWecomSecretLength)
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", invalidf("加签 Secret 不能包含空白或控制字符")
		}
	}
	return value, nil
}

// MaskWecomWebhookURL 返回可展示的 Webhook 掩码，只保留 key 尾部最多 4 位。
func MaskWecomWebhookURL(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host != WecomWebhookHost {
		return "****"
	}
	key := u.Query().Get("key")
	masked := "****"
	if len(key) > 4 {
		masked = "****" + key[len(key)-4:]
	}
	return "https://" + WecomWebhookHost + WecomWebhookPath + "?key=" + masked
}

// WecomSignature 按企业微信机器人官方加签算法计算 HMAC-SHA256 Base64 签名。
func WecomSignature(timestampMillis int64, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestampMillis, 10) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// BuildWecomSignedURL 给 Webhook URL 追加 timestamp 与 sign 查询参数（base64 参数经 URL 编码）。
func BuildWecomSignedURL(webhookURL, secret string, at time.Time) (string, error) {
	value, err := ValidateWecomWebhookURL(webhookURL)
	if err != nil {
		return "", err
	}
	if secret == "" {
		return value, nil
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", invalidf("Webhook URL 格式不正确")
	}
	timestamp := at.UnixMilli()
	q := u.Query()
	q.Set("timestamp", strconv.FormatInt(timestamp, 10))
	q.Set("sign", WecomSignature(timestamp, secret))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// WecomSendResult 是调用企业微信机器人接口后得到的响应信息。
type WecomSendResult struct {
	ResponseCode int
	ErrCode      int
	ErrMsg       string
}

// WecomSender 封装企业微信机器人消息发送；Client 可注入测试用 Transport，但目标域名仍强制校验。
type WecomSender struct {
	Client  *http.Client
	Timeout time.Duration
}

// NewWecomSender 创建企业微信发送器，未提供 client 时使用带超时的默认客户端。
func NewWecomSender(client *http.Client) *WecomSender {
	if client == nil {
		client = &http.Client{Timeout: DefaultWecomTimeout}
	}
	return &WecomSender{Client: client, Timeout: DefaultWecomTimeout}
}

type wecomMarkdownPayload struct {
	MsgType  string `json:"msgtype"`
	Markdown struct {
		Content string `json:"content"`
	} `json:"markdown"`
}

type wecomResponse struct {
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

// sanitizeWecomText 从错误文本中清除 Webhook URL、key 与 secret，并限制长度。
func sanitizeWecomText(text, webhookURL, secret string) string {
	if text == "" {
		return ""
	}
	out := text
	if webhookURL != "" {
		out = strings.ReplaceAll(out, webhookURL, "[已脱敏]")
	}
	if secret != "" {
		out = strings.ReplaceAll(out, secret, "[已脱敏]")
	}
	if key := webhookKey(webhookURL); key != "" {
		out = strings.ReplaceAll(out, key, "[已脱敏]")
	}
	// 防止错误文本中带有其他形态的 key 参数或 URL。
	keyParamRe := regexp.MustCompile(`key=[^&\s"']+`)
	out = keyParamRe.ReplaceAllString(out, "key=[已脱敏]")
	out = strings.ReplaceAll(out, "http://", "[已脱敏]://")
	out = strings.ReplaceAll(out, "https://", "[已脱敏]://")
	out = strings.TrimSpace(out)
	if utf8.RuneCountInString(out) > 300 {
		runes := []rune(out)
		out = string(runes[:300])
	}
	return out
}

func webhookKey(webhookURL string) string {
	u, err := url.Parse(strings.TrimSpace(webhookURL))
	if err != nil {
		return ""
	}
	return u.Query().Get("key")
}

// Send 使用已校验的 Webhook 发送 Markdown 消息；返回企业微信响应码与错误原因（错误信息已脱敏）。
func (s *WecomSender) Send(ctx context.Context, webhookURL, secret, markdown string, at time.Time) (WecomSendResult, error) {
	result := WecomSendResult{}
	validURL, err := ValidateWecomWebhookURL(webhookURL)
	if err != nil {
		return result, err
	}
	if secret != "" {
		if _, err := ValidateWecomSecret(secret); err != nil {
			return result, err
		}
	}
	target, err := BuildWecomSignedURL(validURL, secret, at)
	if err != nil {
		return result, err
	}
	payload := wecomMarkdownPayload{MsgType: "markdown"}
	payload.Markdown.Content = markdown
	body, err := json.Marshal(payload)
	if err != nil {
		return result, invalidf("构造企业微信消息失败")
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = DefaultWecomTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return result, invalidf("构造企业微信请求失败")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	// 复制客户端并禁用重定向，避免 3xx 跳转到非企业微信地址形成 SSRF。
	copied := *client
	copied.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := copied.Do(req)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return result, invalidf("请求企业微信超时")
		}
		return result, invalidf("请求企业微信失败，请检查网络或 Webhook 配置")
	}
	defer resp.Body.Close()
	result.ResponseCode = resp.StatusCode
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var parsed wecomResponse
	parsedOK := readErr == nil && len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &parsed) == nil
	if parsedOK {
		result.ErrCode = parsed.ErrCode
		result.ErrMsg = sanitizeWecomText(parsed.ErrMsg, webhookURL, secret)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("企业微信接口返回 HTTP %d", resp.StatusCode)
		if result.ErrMsg != "" {
			msg += "：" + result.ErrMsg
		}
		return result, invalidf("%s", msg)
	}
	if !parsedOK {
		return result, invalidf("企业微信响应格式异常")
	}
	if parsed.ErrCode != 0 {
		errMsg := result.ErrMsg
		if errMsg == "" {
			errMsg = "未知错误"
		}
		return result, invalidf("企业微信返回错误（errcode=%d）：%s", parsed.ErrCode, errMsg)
	}
	return result, nil
}

// truncateUTF8Bytes 按字节预算安全截断 UTF-8 字符串，不产生半个字符。
func truncateUTF8Bytes(content string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(content) <= maxBytes {
		return content
	}
	total := 0
	for i, r := range content {
		size := utf8.RuneLen(r)
		if total+size > maxBytes {
			return content[:i]
		}
		total += size
	}
	return content
}

// TruncateWecomMarkdown 将 Markdown 内容限制在企业微信 4096 字节内，超限时安全截断并提示到后台查看完整记录。
func TruncateWecomMarkdown(content string) string {
	if len(content) <= WecomMarkdownMaxBytes {
		return content
	}
	suffix := wecomTruncatedSuffix
	if len(suffix) >= WecomMarkdownMaxBytes {
		return truncateUTF8Bytes(content, WecomMarkdownMaxBytes)
	}
	body := truncateUTF8Bytes(content, WecomMarkdownMaxBytes-len(suffix))
	return body + suffix
}

// BuildTestNotificationMarkdown 生成发送测试用的 Markdown 消息（不包含公开链接与敏感凭证）。
func BuildTestNotificationMarkdown(formName string, at time.Time) string {
	name := fieldDisplayText(formName)
	if name == "" {
		name = "未命名表单"
	}
	lines := []string{
		"### 企业微信通知测试",
		"> 表单：" + name,
		"> 时间：" + formatLocalTime(at.Unix()),
		"",
		"测试消息发送成功，后续新增提交将按企业微信机器人配置推送通知。",
	}
	return TruncateWecomMarkdown(strings.Join(lines, "\n"))
}
