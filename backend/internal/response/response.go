package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

const ContextRequestIDKey = "request_id"

type APIResponse struct {
	Success   bool   `json:"success"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	RequestID string `json:"request_id"`
}

func RequestID(c *gin.Context) string {
	if v, ok := c.Get(ContextRequestIDKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func OK(c *gin.Context, message string, data any) {
	c.JSON(http.StatusOK, APIResponse{
		Success:   true,
		Message:   message,
		Data:      data,
		RequestID: RequestID(c),
	})
}

func Created(c *gin.Context, message string, data any) {
	c.JSON(http.StatusCreated, APIResponse{
		Success:   true,
		Message:   message,
		Data:      data,
		RequestID: RequestID(c),
	})
}

func Accepted(c *gin.Context, message string, data any) {
	c.JSON(http.StatusAccepted, APIResponse{
		Success:   true,
		Message:   message,
		Data:      data,
		RequestID: RequestID(c),
	})
}

func Error(c *gin.Context, status int, errorCode, message string) {
	c.JSON(status, APIResponse{
		Success:   false,
		Message:   message,
		ErrorCode: errorCode,
		RequestID: RequestID(c),
	})
}
