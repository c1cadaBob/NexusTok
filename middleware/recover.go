package middleware

import (
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"

	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/gin-gonic/gin"
)

// RelayPanicRecover 只记录请求关联信息和代码位置，避免回显异常值、请求头和正文。
func RelayPanicRecover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				_, file, line, _ := runtime.Caller(2)
				logger.LogError(c, fmt.Sprintf("请求处理异常，类型 %T，位置 %s:%d", recovered, filepath.Base(file), line))
				c.Abort()
				if c.Writer.Written() {
					return
				}
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{"message": "Internal server error", "type": "new_api_panic"},
				})
			}
		}()
		c.Next()
	}
}
