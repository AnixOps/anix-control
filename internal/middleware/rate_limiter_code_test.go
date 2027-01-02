package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestRateLimiterErrorCode(t *testing.T) {
	for _, coded := range []bool{false, true} {
		options := []RateLimiterOption{WithTestModeBypass(false)}
		if coded {
			options = append(options, WithErrorCode())
		}
		router := gin.New()
		router.GET("/", NewRateLimiter(1, 1, options...).Middleware(), func(c *gin.Context) { c.Status(http.StatusOK) })
		var recorder *httptest.ResponseRecorder
		for range 2 {
			recorder = httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
		}
		assert.Equal(t, http.StatusTooManyRequests, recorder.Code)
		assert.Equal(t, "1", recorder.Header().Get("Retry-After"))
		if coded {
			assert.Contains(t, recorder.Body.String(), `"error":{"code":"rate_limited"`)
		} else {
			assert.NotContains(t, recorder.Body.String(), `"error"`)
		}
	}
}
