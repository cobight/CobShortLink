package model

import "errors"

// AppError 是携带稳定机器码和用户可见消息的
// 领域错误。处理函数会将 Code 映射为 HTTP 状态码。
type AppError struct {
	Code    string
	Message string
	// Data 携带可选的非敏感补充数据（例如位置验证失败时的距离/半径），随错误响应一起返回。
	Data map[string]any
}

func (e *AppError) Error() string { return e.Message }

func NewError(code, message string) *AppError {
	return &AppError{Code: code, Message: message}
}

var (
	ErrNotFound         = &AppError{Code: "not_found", Message: "资源不存在"}
	ErrConflict         = &AppError{Code: "conflict", Message: "资源冲突"}
	ErrInUse            = &AppError{Code: "in_use", Message: "资源仍被引用"}
	ErrInvalid          = &AppError{Code: "invalid_argument", Message: "参数不合法"}
	ErrUnauthorized     = &AppError{Code: "unauthorized", Message: "请先登录"}
	ErrForbidden        = &AppError{Code: "forbidden", Message: "没有操作权限"}
	ErrPasswordRequired = &AppError{Code: "password_change_required", Message: "请先修改密码"}
	ErrRateLimited      = &AppError{Code: "rate_limited", Message: "尝试过于频繁，请稍后再试"}
	ErrDisabled         = &AppError{Code: "disabled", Message: "账号已停用"}
)

// ErrorCode 提取 AppError 的机器码；err 不是
// 领域错误时返回空字符串。
func ErrorCode(err error) string {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

// ErrorMessage 返回 err 的用户可见消息；未知错误回退到
// 通用文案，避免泄露堆栈。
func ErrorMessage(err error) string {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr.Message
	}
	return "服务器内部错误"
}

func Is(err error, target *AppError) bool {
	return errors.Is(err, target)
}
