package common

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func OK(c *gin.Context, data any) { c.JSON(http.StatusOK, Response{Message: "ok", Data: data}) }
func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, Response{Message: "ok", Data: data})
}
func Fail(c *gin.Context, status, code int, message string) {
	c.AbortWithStatusJSON(status, Response{Code: code, Message: message})
}

func InternalError(c *gin.Context, err error) {
	slog.ErrorContext(c.Request.Context(), "request failed", "path", c.FullPath(), "error", err)
	Fail(c, 500, 10000, "服务暂时不可用")
}

func BindJSON(c *gin.Context, input any) bool {
	if c.ContentType() != "application/json" {
		Fail(c, 415, 10001, "请使用 application/json")
		return false
	}
	if err := c.ShouldBindJSON(input); err != nil {
		Fail(c, 400, 10001, "请求参数无效")
		return false
	}
	return true
}
