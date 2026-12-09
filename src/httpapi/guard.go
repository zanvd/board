package httpapi

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// maxBody is the largest request body accepted (1MiB).
const maxBody = 1 << 20

// guard is the safety middleware and the CORS. It runs before routing and checks every request. The API has
// no authentication, so these checks are what keep web pages in the user's browser from driving it.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// First, so that refusals carry it too.
		w.Header().Set("X-Content-Type-Options", "nosniff")

		// Stops DNS rebinding.
		if !loopbackHost(r.Host) {
			writeError(w, fmt.Errorf("host %q is not a loopback name: %w", r.Host, errForbiddenHost))
			return
		}
		origins, sent := r.Header["Origin"]
		if sent {
			if len(origins) != 1 || !loopbackOrigin(origins[0]) {
				writeError(
					w,
					fmt.Errorf(
						"origin %q is not a loopback origin: %w",
						strings.Join(origins, ", "),
						errForbiddenOrigin,
					),
				)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origins[0])
			h.Set("Access-Control-Expose-Headers", "Location")
			h.Add("Vary", "Origin")
			if r.Method == http.MethodOptions {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE")
				h.Set("Access-Control-Allow-Headers", "Content-Type")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		// ContentLength is -1 when the length is unknown, such as a chunked body, and 0 only when there is none.
		if r.ContentLength != 0 {
			// A browser can't send application/json to another origin without a preflight, so a plain form or
			// a text/plain fetch from a page can't change data.
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				writeError(
					w,
					fmt.Errorf(
						"request body has Content-Type %q, want application/json: %w", r.Header.Get("Content-Type"),
						errUnsupportedMedia,
					),
				)
				return
			}
			if r.ContentLength > maxBody {
				writeError(w, fmt.Errorf("request body is over %d bytes: %w", maxBody, errTooLarge))
				return
			}
			// A body of unknown length is cut off at the limit while it is read. decode turns that into errTooLarge.
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackHost reports whether hostport, a Host header or the host of an origin, is localhost, 127.0.0.1 or
// [::1], with or without a port. Anything else, such as a longer name that starts with one of them, is refused.
func loopbackHost(hostport string) bool {
	host := hostport
	// An IPv6 literal ends in "]" when it has no port, and its colons are inside the brackets.
	if i := strings.LastIndexByte(hostport, ':'); i >= 0 && !strings.HasSuffix(hostport, "]") {
		port := hostport[i+1:]
		if port == "" || strings.Trim(port, "0123456789") != "" {
			return false
		}
		host = hostport[:i]
	}
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "[::1]":
		return true
	}
	return false
}

// loopbackOrigin reports whether origin is HTTP or HTTPS on a loopback host, with any port.
// "null" and origins with anything after the port are refused.
func loopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Opaque != "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	return loopbackHost(u.Host)
}
