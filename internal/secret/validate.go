package secret

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidateValue memeriksa nilai rahasia: 1-1024 byte, disimpan apa adanya
// tanpa pemangkasan spasi, karakter kontrol ditolak.
func ValidateValue(value string) error {
	if len(value) == 0 {
		return errors.New("secret value is required")
	}
	if len(value) > 1024 {
		return errors.New("secret value exceeds 1024 bytes")
	}
	if !utf8.ValidString(value) {
		return errors.New("secret value must be valid UTF-8")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return errors.New("secret value must not contain control characters")
		}
	}
	return nil
}

// NormalizeHostPort menormalisasi host router/OLT dan port-nya menjadi
// bound_address "host:port" (IPv6 dalam kurung siku) plus host
// ternormalisasi untuk disimpan di tabel perangkat (huruf kecil, tanpa
// titik akhir, IPv6 tanpa kurung siku). Host berskema, bergaris miring,
// berspasi, beruserinfo, atau berkarakter kontrol ditolak; port 1-65535.
func NormalizeHostPort(host string, port int) (bound, normalizedHost string, err error) {
	if port < 1 || port > 65535 {
		return "", "", fmt.Errorf("port must be between 1 and 65535, got %d", port)
	}
	h := strings.TrimSpace(host)
	if h == "" {
		return "", "", errors.New("host is required")
	}
	for _, r := range h {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", "", errors.New("host must not contain spaces or control characters")
		}
	}
	if strings.ContainsAny(h, "/\\@?#") || strings.Contains(h, "://") {
		return "", "", errors.New("host must be a bare hostname or IP address without scheme or path")
	}
	// IPv6 dalam kurung siku.
	if strings.HasPrefix(h, "[") || strings.HasSuffix(h, "]") {
		if !(strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]")) {
			return "", "", errors.New("host has unbalanced brackets")
		}
		ip := net.ParseIP(h[1 : len(h)-1])
		if ip == nil || !strings.Contains(h, ":") {
			return "", "", errors.New("bracketed host must be an IPv6 address")
		}
		normalizedHost = ip.String()
		return "[" + normalizedHost + "]:" + strconv.Itoa(port), normalizedHost, nil
	}
	// IPv6 tanpa kurung.
	if strings.Contains(h, ":") {
		ip := net.ParseIP(h)
		if ip == nil {
			return "", "", errors.New("host is not a valid IPv6 address")
		}
		normalizedHost = ip.String()
		return "[" + normalizedHost + "]:" + strconv.Itoa(port), normalizedHost, nil
	}
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if h == "" {
		return "", "", errors.New("host is required")
	}
	if ip := net.ParseIP(h); ip != nil {
		normalizedHost = ip.String()
		return normalizedHost + ":" + strconv.Itoa(port), normalizedHost, nil
	}
	// Terlihat seperti IPv4 tetapi tidak sah, mis. 999.1.1.1.
	if strings.IndexFunc(h, func(r rune) bool { return !(r >= '0' && r <= '9' || r == '.') }) == -1 {
		return "", "", errors.New("host is not a valid IPv4 address")
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", "", errors.New("host is not a valid hostname")
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return "", "", errors.New("host is not a valid hostname")
			}
		}
	}
	if len(h) > 253 {
		return "", "", errors.New("host is not a valid hostname")
	}
	return h + ":" + strconv.Itoa(port), h, nil
}

// NormalizeBaseURL menormalisasi base_url ACS menjadi bound_address:
// skema dan host huruf kecil, port bawaan skema dibuang, garis miring
// akhir dibuang. Hanya http/https berhost, tanpa userinfo/query/fragment.
func NormalizeBaseURL(raw string) (string, error) {
	u, err := parseBaseURL(raw)
	if err != nil {
		return "", err
	}
	if u.User != nil {
		return "", errors.New("base_url must not contain userinfo; fill the secret instead")
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("base_url must not contain a query")
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return "", errors.New("base_url must not contain a fragment")
	}
	return formatBaseURL(u), nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("base_url is required")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return nil, errors.New("base_url must not contain spaces or control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("base_url is not a valid URL")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("base_url scheme must be http or https")
	}
	if u.Opaque != "" || u.Host == "" {
		return nil, errors.New("base_url must contain a host")
	}
	hostname := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if hostname == "" {
		return nil, errors.New("base_url must contain a host")
	}
	if ip := net.ParseIP(hostname); ip != nil {
		hostname = ip.String()
	} else if strings.Contains(hostname, ":") {
		return nil, errors.New("base_url host is not a valid IPv6 address")
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("base_url port must be between 1 and 65535")
		}
		if (u.Scheme == "http" && n == 80) || (u.Scheme == "https" && n == 443) {
			port = ""
		} else {
			port = strconv.Itoa(n)
		}
	}
	if strings.Contains(hostname, ":") {
		u.Host = "[" + hostname + "]"
	} else {
		u.Host = hostname
	}
	if port != "" {
		u.Host += ":" + port
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

func formatBaseURL(u *url.URL) string {
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// MaskBaseURL menampilkan base_url lama dengan aman: userinfo, query, dan
// fragment dibuang, sisanya dinormalisasi. Masukan yang tidak bisa dibaca
// sebagai URL http/https berhost menjadi string kosong, tidak pernah
// dikembalikan apa adanya.
func MaskBaseURL(raw string) string {
	u, err := parseBaseURL(raw)
	if err != nil {
		return ""
	}
	return formatBaseURL(u)
}

// Redact membersihkan msg dari setiap nilai rahasia dalam bentuk polos,
// base64 (std/raw/url), dan URL-encoded (query/path, tidak peka huruf
// besar-kecil pada %XX), menggantinya dengan [REDACTED].
func Redact(msg string, values ...string) string {
	var variants []string
	seen := map[string]bool{}
	add := func(v string) {
		if v != "" && !seen[v] {
			seen[v] = true
			variants = append(variants, v)
		}
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		add(value)
		add(base64.StdEncoding.EncodeToString([]byte(value)))
		add(base64.RawStdEncoding.EncodeToString([]byte(value)))
		add(base64.URLEncoding.EncodeToString([]byte(value)))
		add(base64.RawURLEncoding.EncodeToString([]byte(value)))
		add(url.QueryEscape(value))
		add(url.PathEscape(value))
	}
	// Terpanjang dulu supaya bentuk turunan tidak tertutup potongan polos.
	sort.Slice(variants, func(i, j int) bool { return len(variants[i]) > len(variants[j]) })
	for _, v := range variants {
		if strings.Contains(v, "%") {
			// %XX dari perangkat bisa huruf kecil; cocokkan tak peka kasus.
			re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(v))
			msg = re.ReplaceAllString(msg, "[REDACTED]")
			continue
		}
		msg = strings.ReplaceAll(msg, v, "[REDACTED]")
	}
	return msg
}
