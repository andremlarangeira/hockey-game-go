package support

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateAppURL(t *testing.T) {
	validProd := []string{
		"https://hockey.example.test",
		"https://hockey.example.test/",
		"http://app.naquadra.com:8080",
		"https://127.example.com",
	}
	for _, raw := range validProd {
		got, err := ValidateAppURL(raw, true)
		if err != nil {
			t.Fatalf("ValidateAppURL(%q, true) unexpected err: %v", raw, err)
		}
		if strings.HasSuffix(got, "/") {
			t.Fatalf("ValidateAppURL(%q, true) kept trailing slash: %q", raw, got)
		}
	}

	invalidAlways := []string{
		"",
		"   ",
		"://missing-scheme",
		"ftp://hockey.example.test",
		"/relative/path",
		"https://",
		"https://user:pass@hockey.example.test",
	}
	for _, raw := range invalidAlways {
		if _, err := ValidateAppURL(raw, false); !errors.Is(err, ErrInvalidAppURL) {
			t.Fatalf("ValidateAppURL(%q, false) err=%v, want ErrInvalidAppURL", raw, err)
		}
	}

	loopbacks := []string{
		"http://localhost",
		"http://localhost.",
		"http://localhost:8000",
		"http://sub.localhost",
		"http://sub.localhost.",
		"http://127.0.0.1:8000",
		"http://127.1",
		"http://127.0.1",
		"http://0",
		"http://2130706433",
		"http://0x7f000001",
		"http://0177.0.0.1",
		"http://[::1]:8000",
		"http://[::ffff:127.0.0.1]",
		"http://0.0.0.0:8000",
	}
	for _, raw := range loopbacks {
		if _, err := ValidateAppURL(raw, false); err != nil {
			t.Fatalf("ValidateAppURL(%q, false) should allow local loopback, got %v", raw, err)
		}
		if _, err := ValidateAppURL(raw, true); !errors.Is(err, ErrInvalidAppURL) {
			t.Fatalf("ValidateAppURL(%q, true) should reject loopback in production, got %v", raw, err)
		}
	}
}

func TestAnchorRouteURLFailClosedNeverFallsBackToRequestHost(t *testing.T) {
	// Branch 1: empty or invalid APP_URL must return error and never leak evil.example.
	for _, appURL := range []string{"", "   ", "://invalid"} {
		got, err := anchorRouteURL("http://evil.example/p/partidas/tok", appURL)
		if !errors.Is(err, ErrInvalidAppURL) {
			t.Fatalf("anchorRouteURL with appURL=%q err=%v, want ErrInvalidAppURL", appURL, err)
		}
		if got != "" {
			t.Fatalf("anchorRouteURL with appURL=%q returned %q, want empty", appURL, got)
		}
		if strings.Contains(strings.ToLower(err.Error()), "evil") {
			t.Fatalf("error leaked request host: %v", err)
		}
	}

	// Branch 2: unparseable route URL must return error and never fall back to raw evil.example.
	got, err := anchorRouteURL("http://evil.example:badport/p/partidas/tok", "https://hockey.example.test")
	if !errors.Is(err, ErrInvalidRouteURL) {
		t.Fatalf("anchorRouteURL with unparseable raw err=%v, want ErrInvalidRouteURL", err)
	}
	if got != "" {
		t.Fatalf("anchorRouteURL with unparseable raw returned %q, want empty", got)
	}
	if strings.Contains(strings.ToLower(err.Error()), "evil") {
		t.Fatalf("error leaked request host: %v", err)
	}

	// Valid case strips evil.example and anchors strictly to APP_URL.
	anchored, err := anchorRouteURL("http://evil.example/p/partidas/tok?a=1", "https://hockey.example.test/")
	if err != nil {
		t.Fatalf("anchorRouteURL valid unexpected err: %v", err)
	}
	if anchored != "https://hockey.example.test/p/partidas/tok?a=1" {
		t.Fatalf("anchored = %q, want https://hockey.example.test/p/partidas/tok?a=1", anchored)
	}
	if strings.Contains(strings.ToLower(anchored), "evil") {
		t.Fatalf("anchored URL leaked evil host: %q", anchored)
	}
}

func TestIfNoneMatchMatches(t *testing.T) {
	etag := `W/"0123456789abcdef0123456789abcdef"`

	cases := []struct {
		header string
		want   bool
	}{
		{"", false},
		{"   ", false},
		{"*", true},
		{etag, true},
		{`"0123456789abcdef0123456789abcdef"`, true},
		{`W/"other", ` + etag, true},
		{`W/"other", "1111"`, false},
		{`0123456789abcdef0123456789abcdef`, false},
	}

	for _, tc := range cases {
		if got := IfNoneMatchMatches(tc.header, etag); got != tc.want {
			t.Fatalf("IfNoneMatchMatches(%q, %q) = %v, want %v", tc.header, etag, got, tc.want)
		}
	}
}
