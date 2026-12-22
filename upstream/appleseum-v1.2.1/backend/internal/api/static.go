package api

import (
	"bytes"
	"io/fs"
	"mime"
	"net/http"
	stdpath "path"
	"strconv"
	"strings"

	"appleseum/backend/internal/fault"
)

const (
	baseMetaEmpty = `<meta name="appleseum-base" content=""`
)

// static serves the built interface: hashed assets forever, pages revalidated,
// and the precompressed copy the browser accepts best.
func (a *Server) static() http.Handler {
	files := http.FileServer(http.FS(a.cfg.Web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			a.fail(w, errMethod)
			return
		}
		if !a.limiter.Allow(Read, addressIdentity(r)) {
			a.fail(w, fault.RateLimited)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		missing := !fs.ValidPath(path)
		if !missing {
			info, err := fs.Stat(a.cfg.Web, path)
			missing = err != nil || info.IsDir()
		}
		if missing {
			if !a.redirectUnknownPage(w, r, path) {
				http.NotFound(w, r)
			}
			return
		}
		header := w.Header()
		if a.cfg.UrlPrefix != "" && isHtmlPage(path) {
			raw, err := fs.ReadFile(a.cfg.Web, path)
			if err != nil {
				a.fail(w, err)
				return
			}
			rewritten := rewriteHtmlBasePath(raw, a.cfg.UrlPrefix)
			header.Set("Cache-Control", "no-cache")
			header.Set("Content-Type", "text/html; charset=utf-8")
			header.Set("Content-Length", strconv.Itoa(len(rewritten)))
			if r.Method != http.MethodHead {
				_, _ = w.Write(rewritten)
			}
			return
		}
		if strings.HasPrefix(path, "assets/") {
			header.Set("Cache-Control", "public, max-age="+yearSeconds+", immutable")
		} else {
			header.Set("Cache-Control", "no-cache")
		}
		header.Set("Vary", "Accept-Encoding")
		// Route pages are files without an extension.
		contentType := "text/html; charset=utf-8"
		if extension := stdpath.Ext(path); extension != "" {
			contentType = mime.TypeByExtension(extension)
		}
		if contentType != "" {
			header.Set("Content-Type", contentType)
		}
		accepted := strings.Join(r.Header.Values("Accept-Encoding"), ",")
		var encoding, suffix string
		var best float64
		for _, choice := range []struct{ name, suffix string }{{"br", ".br"}, {"gzip", ".gz"}} {
			if quality := encodingQuality(accepted, choice.name); quality > best {
				if _, err := fs.Stat(a.cfg.Web, path+choice.suffix); err == nil {
					best, encoding, suffix = quality, choice.name, choice.suffix
				}
			}
		}
		if encoding != "" {
			header.Set("Content-Encoding", encoding)
			compressed := r.Clone(r.Context())
			compressed.URL.Path = "/" + path + suffix
			r = compressed
		}
		files.ServeHTTP(w, r)
	})
}

func isHtmlPage(path string) bool {
	ext := stdpath.Ext(path)
	return path == "index.html" || ext == "" || ext == ".html"
}

func rewriteHtmlBasePath(raw []byte, basePath string) []byte {
	if basePath == "" || len(raw) == 0 {
		return raw
	}
	if !bytes.Contains(raw, []byte(baseMetaEmpty)) &&
		!bytes.Contains(raw, []byte(`src="./`)) &&
		!bytes.Contains(raw, []byte(`href="./`)) &&
		!bytes.Contains(raw, []byte(`src="/`)) &&
		!bytes.Contains(raw, []byte(`href="/`)) {
		return raw
	}
	replacer := strings.NewReplacer(
		baseMetaEmpty, `<meta name="appleseum-base" content="`+basePath+`"`,
		`src="./`, `src="`+basePath+`/`,
		`href="./`, `href="`+basePath+`/`,
		`src="/`, `src="`+basePath+`/`,
		`href="/`, `href="`+basePath+`/`,
	)
	return []byte(replacer.Replace(string(raw)))
}

// encodingQuality is the q-value of an encoding in Accept-Encoding. A named
// encoding overrides the wildcard, including an explicit q=0.
func encodingQuality(header, name string) float64 {
	var wildcard float64
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		encoding := strings.ToLower(strings.TrimSpace(fields[0]))
		if encoding != name && encoding != "*" {
			continue
		}
		quality := 1.0
		for _, parameter := range fields[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if ok && strings.EqualFold(key, "q") {
				if parsed, err := strconv.ParseFloat(value, 64); err == nil && parsed >= 0 && parsed <= 1 {
					quality = parsed
				} else {
					quality = 0
				}
			}
		}
		if encoding == name {
			return quality
		}
		wildcard = quality
	}
	return wildcard
}

func (a *Server) redirectUnknownPage(w http.ResponseWriter, r *http.Request, path string) bool {
	trimmed := strings.TrimSuffix(path, "/")
	if trimmed == "" || !fs.ValidPath(trimmed) {
		return false
	}
	if trimmed == "assets" || strings.HasPrefix(trimmed, "assets/") || stdpath.Ext(trimmed) != "" {
		return false
	}
	for _, part := range strings.Split(trimmed, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	if info, err := fs.Stat(a.cfg.Web, "index.html"); err != nil || info.IsDir() {
		return false
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.Redirect(w, r, a.prefixed("/"), http.StatusFound)
	return true
}
