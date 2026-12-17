package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"douyin/internal/dy"
)

var (
	curlCookieHeaderRe = regexp.MustCompile(`(?i)(?:-H|--header)\s+['"]cookie:\s*([^'"]+)['"]`)
	curlCookieFlagRe   = regexp.MustCompile(`(?i)(?:-b|--cookie)\s+['"]([^'"]+)['"]`)
)

// parseImportedCookies parses the formats users paste from a browser:
// Cookie-Editor JSON arrays, Netscape cookies.txt, DevTools "Copy as cURL"
// commands, or raw Cookie headers. domain is the site the cookies belong to.
func parseImportedCookies(raw, domain string) ([]dy.Cookie, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("请先粘贴 Cookie 或 Copy as cURL 内容")
	}
	domain = strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))

	var cs []dy.Cookie
	switch {
	case strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{"):
		parsed, err := parseCookieJSON(s)
		if err != nil {
			return nil, fmt.Errorf("JSON Cookie 格式无效：%w", err)
		}
		cs = parsed
	case looksLikeCurl(s):
		header := extractCurlCookie(s)
		if header == "" {
			return nil, errors.New("未在 cURL 命令中找到 cookie")
		}
		cs = parseCookieHeader(header, "."+domain)
	case looksLikeNetscape(s):
		cs = parseNetscapeCookies(s, domain)
	default:
		cs = parseCookieHeader(s, "."+domain)
	}

	cs = normalizeImportedCookies(cs, domain)
	if len(cs) == 0 {
		return nil, errors.New("未解析到有效的 Cookie")
	}
	return cs, nil
}

func cookieDomainAllowed(host, domain string) bool {
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	if host == "" || domain == "" {
		return true
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func looksLikeCurl(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ")
}

func extractCurlCookie(s string) string {
	flat := strings.ReplaceAll(s, "\\\r\n", " ")
	flat = strings.ReplaceAll(flat, "\\\n", " ")
	flat = strings.ReplaceAll(flat, "^\r\n", " ")
	flat = strings.ReplaceAll(flat, "^\n", " ")
	if m := curlCookieFlagRe.FindStringSubmatch(flat); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	if m := curlCookieHeaderRe.FindStringSubmatch(flat); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	for _, line := range strings.Split(s, "\n") {
		l := strings.TrimSpace(line)
		low := strings.ToLower(l)
		if idx := strings.Index(low, "cookie:"); idx >= 0 {
			val := strings.TrimSpace(l[idx+len("cookie:"):])
			val = strings.TrimRight(val, `\"'^ `)
			val = strings.TrimLeft(val, `"' `)
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func looksLikeNetscape(s string) bool {
	if strings.Contains(s, "# Netscape HTTP Cookie File") || strings.Contains(s, "# HTTP Cookie File") {
		return true
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return strings.Count(line, "\t") >= 6
	}
	return false
}

func parseNetscapeCookies(s, domain string) []dy.Cookie {
	var out []dy.Cookie
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		httpOnly := false
		if strings.HasPrefix(line, "#HttpOnly_") {
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		} else if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		host := strings.TrimSpace(parts[0])
		if !cookieDomainAllowed(host, domain) {
			continue
		}
		exp, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		out = append(out, dy.Cookie{
			Name:     strings.TrimSpace(parts[5]),
			Value:    strings.TrimSpace(parts[6]),
			Domain:   host,
			Path:     strings.TrimSpace(parts[2]),
			Expires:  exp,
			Secure:   strings.EqualFold(strings.TrimSpace(parts[3]), "true"),
			HTTPOnly: httpOnly,
		})
	}
	return out
}

type rawJSONCookie struct {
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Domain         string  `json:"domain"`
	Path           string  `json:"path"`
	Expires        float64 `json:"expires"`
	ExpirationDate float64 `json:"expirationDate"`
	Secure         bool    `json:"secure"`
	HTTPOnly       bool    `json:"httpOnly"`
}

func parseCookieJSON(s string) ([]dy.Cookie, error) {
	if strings.HasPrefix(s, "[") {
		var raw []rawJSONCookie
		if err := json.Unmarshal([]byte(s), &raw); err != nil {
			return nil, err
		}
		return jsonCookiesToDY(raw), nil
	}
	var obj struct {
		Cookies []rawJSONCookie    `json:"cookies"`
		Cookie  string             `json:"cookie"`
	}
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		return nil, err
	}
	if len(obj.Cookies) > 0 {
		return jsonCookiesToDY(obj.Cookies), nil
	}
	if strings.TrimSpace(obj.Cookie) != "" {
		return parseCookieHeader(obj.Cookie, ""), nil
	}
	var flat map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &flat); err != nil {
		return nil, err
	}
	out := make([]dy.Cookie, 0, len(flat))
	for k, v := range flat {
		var val string
		if json.Unmarshal(v, &val) == nil && strings.TrimSpace(val) != "" {
			out = append(out, dy.Cookie{Name: strings.TrimSpace(k), Value: strings.TrimSpace(val), Path: "/"})
		}
	}
	return out, nil
}

func jsonCookiesToDY(raw []rawJSONCookie) []dy.Cookie {
	out := make([]dy.Cookie, 0, len(raw))
	for _, r := range raw {
		exp := r.Expires
		if exp == 0 {
			exp = r.ExpirationDate
		}
		out = append(out, dy.Cookie{
			Name:     strings.TrimSpace(r.Name),
			Value:    strings.TrimSpace(r.Value),
			Domain:   strings.TrimSpace(r.Domain),
			Path:     strings.TrimSpace(r.Path),
			Expires:  int64(math.Trunc(exp)),
			Secure:   r.Secure,
			HTTPOnly: r.HTTPOnly,
		})
	}
	return out
}

func parseCookieHeader(s, defaultDomain string) []dy.Cookie {
	s = strings.TrimSpace(s)
	if low := strings.ToLower(s); strings.HasPrefix(low, "cookie:") {
		s = strings.TrimSpace(s[len("cookie:"):])
	}
	s = strings.Trim(s, `"'`)
	parts := strings.Split(s, ";")
	out := make([]dy.Cookie, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		name := strings.TrimSpace(part[:eq])
		val := strings.TrimSpace(part[eq+1:])
		if name == "" || strings.ContainsAny(name, " \t\r\n") {
			continue
		}
		out = append(out, dy.Cookie{Name: name, Value: val, Domain: defaultDomain, Path: "/", Secure: true})
	}
	return out
}

func normalizeImportedCookies(in []dy.Cookie, domain string) []dy.Cookie {
	defaultExp := time.Now().Add(90 * 24 * time.Hour).Unix()
	seen := make(map[string]int, len(in))
	out := make([]dy.Cookie, 0, len(in))
	for _, ck := range in {
		ck.Name = strings.TrimSpace(ck.Name)
		ck.Value = strings.TrimSpace(ck.Value)
		if ck.Name == "" || ck.Value == "" || !cookieDomainAllowed(ck.Domain, domain) {
			continue
		}
		if strings.TrimSpace(ck.Domain) == "" {
			ck.Domain = "." + domain
		}
		if ck.Path == "" {
			ck.Path = "/"
		}
		if ck.Expires <= 0 {
			ck.Expires = defaultExp
		}
		if idx, exists := seen[ck.Name]; exists {
			out[idx] = ck
		} else {
			seen[ck.Name] = len(out)
			out = append(out, ck)
		}
	}
	return out
}
