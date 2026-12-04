// Package middleware holds reusable Gin middleware.
package middleware

import "github.com/gin-gonic/gin"

// Logger is a thin wrapper so the logging backend can be swapped later.
func Logger() gin.HandlerFunc { return gin.Logger() }

// Recovery keeps a panic from taking down the process.
func Recovery() gin.HandlerFunc { return gin.Recovery() }

// Auth is a placeholder for future authentication/authorization.
// TODO: validate the token and put the caller identity into the context.
func Auth() gin.HandlerFunc { return func(c *gin.Context) { c.Next() } }

// CORS returns a permissive CORS middleware suitable for local dev.
// Production should restrict allowed origins.
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		c.Header("Access-Control-Max-Age", "86400")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}
