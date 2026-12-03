package openapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed" // for the page's script
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/web"
)

// initName is the name the page's own script is served under, beside the
// UI's files. It is always there, whatever [Options.UIAssets] holds.
const initName = "init.js"

// initScript starts the UI on the page: see init.js.
//
//go:embed init.js
var initScript []byte

// A bundle names the files of one UI that its page loads. Style is empty
// for a UI whose script brings its own.
type bundle struct {
	// name is what the UI is called in an error.
	name string
	// pkg is the package of this module that embeds the files.
	pkg string
	// cdn is where jsDelivr serves the files, without the version.
	cdn string
	// script and style are the files' names in [Options.UIAssets], where
	// each may be stored gzipped with .gz added. cdnScript and cdnStyle are
	// what follows the version in their jsDelivr URLs.
	script, style       string
	cdnScript, cdnStyle string
}

var bundles = map[UI]bundle{
	Scalar: {
		name:   "Scalar",
		pkg:    "scalarui",
		cdn:    "https://cdn.jsdelivr.net/npm/@scalar/api-reference@",
		script: "standalone.js",
	},
	SwaggerUI: {
		name:      "Swagger UI",
		pkg:       "swaggerui",
		cdn:       "https://cdn.jsdelivr.net/npm/swagger-ui-dist@",
		script:    "swagger-ui-bundle.js",
		style:     "swagger-ui.css",
		cdnScript: "/swagger-ui-bundle.js",
		cdnStyle:  "/swagger-ui.css",
	},
}

// links returns the URLs that the UI's page loads: its own script, and the
// UI's script and stylesheet, from jsDelivr at the package's version of
// the UI or, when [Options.UIAssets] is set, from the assets route. A URL
// of the assets route carries the file's hash as ?v=, so a browser can
// keep the file for good and still fetch a changed one.
//
// It returns an error when UIAssets lacks a file the UI needs or the file
// can't be read.
func (o Options) links() (script, style, init string, err error) {
	ui := bundles[o.UI]
	local := func(name string, content []byte) string {
		return o.assetsPath() + "/" + name + "?v=" + hash(content)
	}
	init = local(initName, initScript)

	if o.UIAssets == nil {
		script = ui.cdn + versions[o.UI] + ui.cdnScript
		if ui.style != "" {
			style = ui.cdn + versions[o.UI] + ui.cdnStyle
		}

		return script, style, init, nil
	}

	for _, file := range []struct {
		name string
		url  *string
	}{{ui.script, &script}, {ui.style, &style}} {
		if file.name == "" {
			continue
		}
		content, _, err := readAsset(o.UIAssets, file.name)
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", "", fmt.Errorf(
				"openapi: Options.UIAssets has no %[1]s or %[1]s.gz, which %[2]s loads: set it to %[3]s.Files, from github.com/webville-dev/laravel-go-openapi/%[3]s, or leave it nil to load %[2]s from jsDelivr",
				file.name, ui.name, ui.pkg)
		}
		if err != nil {
			return "", "", "", fmt.Errorf("openapi: reading %s from Options.UIAssets: %w", file.name, err)
		}
		*file.url = local(file.name, content)
	}

	return script, style, init, nil
}

// assetsPath is the path the UI's files are served under: assets, below
// [Options.Path].
func (o Options) assetsPath() string {
	return strings.TrimSuffix(o.Path, "/") + "/assets"
}

// showAsset serves one file of the UI: the page's own script, or a file in
// the root of [Options.UIAssets]. A file stored gzipped, as name.gz, is
// sent as it is to a client that accepts gzip and unzipped to one that
// doesn't. Anything else is a 404: a name with a slash in it, a
// directory, a file that isn't there.
//
// The response's ETag is the hash of the file, which is also what the
// page puts in ?v=. A request whose ?v= is the hash is told to keep the
// file for a year without asking again, since that URL can never name
// other bytes. Any other request has to revalidate, and gets a 304 while
// the file is the same.
func (p *Package) showAsset(r *web.Request) *web.Response {
	settings := p.settings.Load()
	name := r.PathValue("file")

	content, zipped, err := readAsset(settings.UIAssets, name)
	if errors.Is(err, fs.ErrNotExist) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(&unreadable{what: "the UI's " + name, cause: err})
	}

	sum := hash(content)
	etag := `"` + sum + `"`
	encoding := ""
	if zipped && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		// The two encodings are different bytes, so a cache must not take
		// one for the other.
		encoding, etag = "gzip", `"`+sum+`-gzip"`
	}

	res := web.NoContent().WithStatus(http.StatusNotModified)
	if !matches(r.Header.Get("If-None-Match"), etag) {
		if zipped && encoding == "" {
			if content, err = unzip(content); err != nil {
				return web.Fail(&unreadable{what: "the UI's " + name, cause: err})
			}
		}
		res = web.Text("").WithHeader("Content-Type", contentType(name)).
			// The type is the one stated, whatever the bytes look like.
			WithHeader("X-Content-Type-Options", "nosniff")
		res.Body = content
		if encoding != "" {
			res.Header.Set("Content-Encoding", encoding)
		}
	}

	res.Header.Set("ETag", etag)
	res.Header.Set("Cache-Control", "no-cache")
	if r.URL.Query().Get("v") == sum {
		res.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if zipped {
		res.Header.Set("Vary", "Accept-Encoding")
	}

	return res
}

// readAsset returns the file called name: the page's own script, or else
// the regular file name.gz or name in the root of files, in that order.
// zipped says the content is gzipped. The error is [fs.ErrNotExist] for a
// name that isn't a plain file name, so that no name reaches outside the
// root, and when files is nil or has neither file.
func readAsset(files fs.FS, name string) (content []byte, zipped bool, err error) {
	if name == initName {
		return initScript, false, nil
	}
	if files == nil || name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, `/\`) {
		return nil, false, fs.ErrNotExist
	}

	for _, stored := range []string{name + ".gz", name} {
		info, err := fs.Stat(files, stored)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		content, err := fs.ReadFile(files, stored)

		return content, stored != name, err
	}

	return nil, false, fs.ErrNotExist
}

// hash returns the start of content's SHA-256, in hex: enough to tell one
// version of a file from the next.
func hash(content []byte) string {
	sum := sha256.Sum256(content)

	return hex.EncodeToString(sum[:8])
}

func unzip(content []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}

	return io.ReadAll(reader)
}

// acceptsGzip reports whether an Accept-Encoding header takes gzip: it
// lists gzip, or *, without a q of zero.
func acceptsGzip(header string) bool {
	for coding := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(coding, ";")
		if name = strings.ToLower(strings.TrimSpace(name)); name != "gzip" && name != "x-gzip" && name != "*" {
			continue
		}
		if weight, found := strings.CutPrefix(strings.ToLower(strings.TrimSpace(params)), "q="); found {
			if q, err := strconv.ParseFloat(weight, 64); err == nil && q == 0 {
				continue
			}
		}

		return true
	}

	return false
}

// matches reports whether an If-None-Match header lists etag. The
// comparison is the weak one, as If-None-Match asks for.
func matches(header, etag string) bool {
	for candidate := range strings.SplitSeq(header, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			return true
		}
	}

	return false
}

// contentType returns the Content-Type of a file by its name's extension.
// It doesn't ask the system's table of types, which differs from one
// machine to the next. A name without an extension, such as LICENSE, is
// plain text, and an extension that isn't listed is bytes to download.
func contentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json"
	case ".txt", ".md", "":
		return "text/plain; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	}

	return "application/octet-stream"
}
