// Package api 提供 HTTP 路由与中间件。
package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// 业务错误码（与 T01 契约 §2 一致）。
const (
	CodeOK            = 0
	CodeBadRequest    = 40001 // 参数错误
	CodeUnauthorized  = 40100 // 未授权
	CodeForbidden     = 40300 // 禁止访问
	CodeNotFound      = 40400 // 资源不存在
	CodeDeviceUnknown = 40401 // 设备未注册
	CodeConflict      = 40900 // 冲突
	CodeInternal      = 50000 // 服务端内部错误
	CodeUpstream      = 50001 // 上游服务失败
	CodeUnavailable   = 50300 // 服务不可用
)

// httpStatus 将业务码映射为 HTTP 状态码（T01 契约 §1.3）。
var httpStatus = map[int]int{
	CodeOK:            http.StatusOK,
	CodeBadRequest:    http.StatusBadRequest,
	CodeUnauthorized:  http.StatusUnauthorized,
	CodeForbidden:     http.StatusForbidden,
	CodeNotFound:      http.StatusNotFound,
	CodeDeviceUnknown: http.StatusNotFound,
	CodeConflict:      http.StatusConflict,
	CodeInternal:      http.StatusInternalServerError,
	CodeUpstream:      http.StatusBadGateway,
	CodeUnavailable:   http.StatusServiceUnavailable,
}

// OK 返回成功响应 {code:0, msg:"ok", data:...}。
func OK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{"code": CodeOK, "msg": "ok", "data": data})
}

// Err 返回错误响应 {code, msg, data:null}，HTTP 状态码按业务码映射。
func Err(c *gin.Context, code int, msg string) {
	status := httpStatus[code]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	c.JSON(status, gin.H{"code": code, "msg": msg, "data": nil})
}
