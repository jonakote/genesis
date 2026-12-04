package server

import (
	"embed"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

//go:embed web/index.html web/app.js web/app.css web/taskgraph-history.js
var webFiles embed.FS

type Config struct {
	EngineURL string
}

func NewHandler(config Config) (http.Handler, error) {
	target, err := url.Parse(strings.TrimSpace(config.EngineURL))
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") || target.User != nil || target.Path != "" || target.RawQuery != "" || target.Fragment != "" {
		return nil, errors.New("engine URL must be an absolute HTTP(S) origin without userinfo, path, query, or fragment")
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			originalHost := request.In.Host
			request.SetURL(target)
			// Keep the browser-visible authority so the engine's same-origin
			// and CSRF checks validate the original UI origin.
			request.Out.Host = originalHost
			request.Out.Header.Set("X-Forwarded-Host", originalHost)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "engine unavailable", http.StatusBadGateway)
		},
	}

	mux := http.NewServeMux()
	mux.Handle("/api", proxy)
	mux.Handle("/api/", proxy)
	mux.Handle("/auth/oidc/", proxy)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /app.js", serveAsset("app.js", "text/javascript; charset=utf-8", "no-cache"))
	mux.HandleFunc("GET /taskgraph-history.js", serveAsset("taskgraph-history.js", "text/javascript; charset=utf-8", "no-cache"))
	mux.HandleFunc("GET /app.css", serveAsset("app.css", "text/css; charset=utf-8", "no-cache"))
	mux.HandleFunc("/", servePage())
	return securityHeaders(mux), nil
}

func servePage() http.HandlerFunc {
	content, err := webFiles.ReadFile("web/index.html")
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err != nil {
			http.Error(w, "web application unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(content)
	}
}

func serveAsset(name, contentType, cache string) http.HandlerFunc {
	content, err := webFiles.ReadFile("web/" + name)
	return func(w http.ResponseWriter, r *http.Request) {
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", cache)
		_, _ = w.Write(content)
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
