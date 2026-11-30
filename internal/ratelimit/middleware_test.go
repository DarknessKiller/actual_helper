package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"actual_helper/internal/ratelimit"
)

var _ = Describe("RateLimiter", func() {
	var handler http.Handler

	BeforeEach(func() {
		Expect(os.Unsetenv("RATE_LIMIT_RATE")).To(Succeed())
		Expect(os.Unsetenv("RATE_LIMIT_BURST")).To(Succeed())
		handler = ratelimit.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	})

	It("allows requests under the limit", func() {
		for i := 0; i < 10; i++ {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "192.168.1.1:12345"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			Expect(w.Code).To(Equal(http.StatusOK))
		}
	})

	It("blocks requests over the burst limit", func() {
		for i := 0; i < 10; i++ {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "192.168.1.2:12345"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
		}

		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.168.1.2:12345"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusTooManyRequests))
	})

	It("different IPs have independent limits", func() {
		for i := 0; i < 10; i++ {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "192.168.1.3:12345"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
		}

		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.168.1.4:12345"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
	})

	It("returns rate limit headers on rate limit", func() {
		for i := 0; i < 10; i++ {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "192.168.1.5:12345"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
		}

		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.168.1.5:12345"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusTooManyRequests))
		Expect(w.Header().Get("Retry-After")).ToNot(BeEmpty())
		Expect(w.Header().Get("X-RateLimit-Limit")).To(Equal("10"))
		Expect(w.Header().Get("X-RateLimit-Remaining")).To(Equal("0"))
	})

	It("falls back to the default burst when the env value is invalid", func() {
		Expect(os.Setenv("RATE_LIMIT_BURST", "0")).To(Succeed())
		DeferCleanup(os.Unsetenv, "RATE_LIMIT_BURST")

		h := ratelimit.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.168.1.7:12345"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("X-RateLimit-Limit")).To(Equal("10"))
	})

	It("falls back to the default rate when the env value is invalid", func() {
		for _, value := range []string{"0", "NaN"} {
			Expect(os.Setenv("RATE_LIMIT_RATE", value)).To(Succeed())
			DeferCleanup(os.Unsetenv, "RATE_LIMIT_RATE")

			h := ratelimit.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "192.168.1.8:12345"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			Expect(w.Code).To(Equal(http.StatusOK))
			Expect(w.Header().Get("X-RateLimit-Limit")).To(Equal("10"))
		}
	})

	It("returns X-RateLimit-Limit and X-RateLimit-Remaining on success", func() {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.168.1.6:12345"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		Expect(w.Header().Get("X-RateLimit-Limit")).To(Equal("10"))
		Expect(w.Header().Get("X-RateLimit-Remaining")).To(Equal("9"))
	})
})
