package httpapi

import "net/http"

func corsWithOrigins(next http.Handler, origins []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		w.Header().Add("Vary", "Origin")

		if origin != "" {
			allowed := false

			for _, candidate := range origins {
				if origin == candidate && origin != nullValue {
					allowed = true
				}
			}

			if !allowed {
				w.Header().Set("Content-Type", "application/json")
				writeError(
					w,
					&Error{
						Code:    PermissionDenied,
						Message: "origin forbidden",
					},
				)

				return
			}

			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "POST, GET, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, Authorization")
			w.Header().Set("Access-Control-Expose-Headers", "Location, Retry-After")
			w.Header().Set("Access-Control-Max-Age", "600")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)

			return
		}

		next.ServeHTTP(w, r)
	})
}
