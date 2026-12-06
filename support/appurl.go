package support

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

var (
	// ErrInvalidAppURL is returned when APP_URL is empty, malformed, or lacks an http(s) host.
	ErrInvalidAppURL = errors.New("support: APP_URL must be a valid absolute http(s) URL")
	// ErrInvalidRouteURL is returned when urls.Route yields an unparseable URL.
	ErrInvalidRouteURL = errors.New("support: route URL could not be parsed")
)

// ValidateAppURL verifies that raw is an absolute http(s) URL with a non-empty host
// (and without embedded credentials). When requireNonLoopback is true, localhost and
// loopback/unspecified IPs are also rejected.
func ValidateAppURL(raw string, requireNonLoopback bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidAppURL
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.User != nil {
		return "", ErrInvalidAppURL
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrInvalidAppURL
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", ErrInvalidAppURL
	}

	if requireNonLoopback {
		normalizedHost := strings.TrimRight(host, ".")
		if normalizedHost == "" || normalizedHost == "localhost" || strings.HasSuffix(normalizedHost, ".localhost") {
			return "", ErrInvalidAppURL
		}
		if ip := net.ParseIP(normalizedHost); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
			return "", ErrInvalidAppURL
		}
		if ip := parseLegacyIPv4(normalizedHost); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
			return "", ErrInvalidAppURL
		}
	}

	return strings.TrimRight(trimmed, "/"), nil
}

// parseLegacyIPv4 parses shorthand/non-canonical IPv4 host literals accepted by POSIX inet_aton
// (e.g., 127.1, 127.0.1, 2130706433, 0x7f000001, 0177.0.0.1) so loopback checks cannot be bypassed.
func parseLegacyIPv4(host string) net.IP {
	parts := strings.Split(host, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return nil
	}
	vals := make([]uint64, len(parts))
	for i, part := range parts {
		if part == "" || strings.ContainsAny(part, "+-_") {
			return nil
		}
		base := 10
		digits := part
		if strings.HasPrefix(part, "0x") || strings.HasPrefix(part, "0X") {
			if len(part) <= 2 {
				return nil
			}
			base = 16
			digits = part[2:]
		} else if len(part) > 1 && part[0] == '0' {
			base = 8
			digits = part[1:]
		}
		v, err := strconv.ParseUint(digits, base, 64)
		if err != nil {
			return nil
		}
		vals[i] = v
	}

	for i := 0; i < len(vals)-1; i++ {
		if vals[i] > 255 {
			return nil
		}
	}
	lastShift := 8 * (5 - len(vals))
	if vals[len(vals)-1] >= (1 << lastShift) {
		return nil
	}

	var addr uint32
	for i := 0; i < len(vals)-1; i++ {
		addr |= uint32(vals[i]) << (8 * (3 - i))
	}
	addr |= uint32(vals[len(vals)-1])
	return net.IPv4(byte(addr>>24), byte(addr>>16), byte(addr>>8), byte(addr))
}

// anchorRouteURL fails closed whenever appURL or raw cannot be parsed,
// never falling back to the incoming request Host header.
func anchorRouteURL(raw, appURL string) (string, error) {
	base, err := ValidateAppURL(appURL, false)
	if err != nil {
		return "", err
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", ErrInvalidRouteURL
	}

	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}

	return base + path, nil
}

// AppRouteURL builds an absolute URL for a named route anchored strictly to config.App.URL,
// failing closed if APP_URL or the generated route URL is invalid so r.Host is never leaked.
func AppRouteURL(r *web.Request, name string, params ...any) (string, error) {
	raw, err := urls.Route(r, name, params...)
	if err != nil {
		return "", err
	}

	return anchorRouteURL(raw, config.From(r).App.URL)
}

func weakETag(raw string, pngBytes []byte) string {
	if raw != "" {
		return raw
	}
	sum := sha256.Sum256(pngBytes)
	return `W/"` + hex.EncodeToString(sum[:16]) + `"`
}

// IfNoneMatchMatches reports whether an HTTP If-None-Match header matches currentETag
// using weak ETag comparison (RFC 9110).
func IfNoneMatchMatches(headerVal, currentETag string) bool {
	trimmed := strings.TrimSpace(headerVal)
	if trimmed == "" || currentETag == "" {
		return false
	}
	want := strings.TrimPrefix(strings.TrimSpace(currentETag), "W/")

	for part := range strings.SplitSeq(trimmed, ",") {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}
		if tag == "*" {
			return true
		}
		candidate := strings.TrimPrefix(tag, "W/")
		if candidate == want {
			return true
		}
	}
	return false
}

// PNGImageResponse builds a 200 OK PNG response with public share cache,
// nosniff, privacy headers, and the supplied (or content-derived) weak ETag.
func PNGImageResponse(pngBytes []byte, etag string) *web.Response {
	res := &web.Response{
		Status: http.StatusOK,
		Header: http.Header{},
		Body:   pngBytes,
	}

	return res.
		WithHeader("Content-Type", "image/png").
		WithHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer").
		WithHeader("ETag", weakETag(etag, pngBytes))
}

// NotModifiedImageResponse builds a 304 Not Modified response without body or cookies.
func NotModifiedImageResponse(etag string) *web.Response {
	res := &web.Response{
		Status: http.StatusNotModified,
		Header: http.Header{},
	}

	return res.
		WithHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer").
		WithHeader("ETag", etag)
}

// ImageServiceUnavailableResponse returns 503 with Retry-After: 1 and no public cache.
func ImageServiceUnavailableResponse() *web.Response {
	return web.Abort(http.StatusServiceUnavailable).
		WithHeader("Retry-After", "1").
		WithHeader("Cache-Control", "no-store")
}
