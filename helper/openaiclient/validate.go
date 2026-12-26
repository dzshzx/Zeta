package openaiclient

import (
	"net"
	"net/url"
	"strings"
	"unicode"
)

// MaxModelLength is the maximum permitted byte length of a model identifier.
const MaxModelLength = 200

func isSpaceOrControl(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r)
}

// ValidateBaseURL checks that raw is a valid http or https URL with a non-empty host
// and no embedded userinfo, query parameters, or fragment.
func ValidateBaseURL(raw string) error {
	_, err := parseValidBaseURL(raw)
	return err
}

func parseValidBaseURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsFunc(trimmed, isSpaceOrControl) {
		return nil, ErrInvalidBaseURL
	}
	if strings.ContainsAny(trimmed, "?#") {
		return nil, ErrInvalidBaseURL
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, ErrInvalidBaseURL
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return nil, ErrInvalidBaseURL
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return nil, ErrInvalidBaseURL
	}
	return u, nil
}

// ValidateModel checks that model is non-empty, at most MaxModelLength bytes,
// and contains no whitespace or control characters.
func ValidateModel(model string) error {
	if model == "" || len(model) > MaxModelLength || strings.ContainsFunc(model, isSpaceOrControl) {
		return ErrInvalidModel
	}
	return nil
}

// ValidateAPIKey allows an empty API key (for local or unauthenticated endpoints).
// When non-empty after TrimSpace, it rejects whitespace and control characters.
func ValidateAPIKey(raw string) error {
	key := strings.TrimSpace(raw)
	if key == "" {
		return nil
	}
	if strings.ContainsFunc(key, isSpaceOrControl) {
		return ErrInvalidAPIKey
	}
	return nil
}

// NormalizeOrigin returns the canonical "scheme://host[:port]" origin of raw,
// normalizing scheme and host case and stripping default ports (:80 for http, :443 for https).
func NormalizeOrigin(raw string) (string, error) {
	u, err := parseValidBaseURL(raw)
	if err != nil {
		return "", err
	}
	return normalizeParsedOrigin(u)
}

func normalizeParsedOrigin(u *url.URL) (string, error) {
	if u == nil {
		return "", ErrInvalidBaseURL
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return "", ErrInvalidBaseURL
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	var hostPort string
	if port != "" {
		hostPort = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		hostPort = "[" + host + "]"
	} else {
		hostPort = host
	}
	return scheme + "://" + hostPort, nil
}

// SameOrigin reports whether rawA and rawB are valid http(s) URLs sharing the same
// normalized origin (scheme, host, and effective port).
func SameOrigin(rawA, rawB string) bool {
	oa, errA := NormalizeOrigin(rawA)
	if errA != nil {
		return false
	}
	ob, errB := NormalizeOrigin(rawB)
	if errB != nil {
		return false
	}
	return oa == ob
}

// RedactSecret replaces every occurrence of non-empty secret in s with "[REDACTED]".
func RedactSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[REDACTED]")
}
