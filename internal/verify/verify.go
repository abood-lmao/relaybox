// Package verify checks webhook HMAC signatures against a secret stored on
// an endpoint. Verification uses the raw body, before redaction, and compares
// digests in constant time.
package verify

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Presets.
const (
	PresetStripe  = "stripe"
	PresetGitHub  = "github"
	PresetShopify = "shopify"
	PresetSlack   = "slack"
	PresetHMAC    = "hmac"
)

// Outcomes stored on a captured request.
const (
	StatusVerified      = "verified"
	StatusFailed        = "failed"
	StatusNotConfigured = "not_configured"
)

// Algorithms and encodings for the generic HMAC preset.
const (
	AlgoSHA256 = "sha256"
	AlgoSHA1   = "sha1"
	AlgoSHA512 = "sha512"

	EncodingHex    = "hex"
	EncodingBase64 = "base64"
)

// Limits.
const (
	DefaultTolerance = 300
	MaxTolerance     = 86400
	MinSecretLen     = 8
	MaxSecretLen     = 1024
	MaxHeaderLen     = 128
	MaxPrefixLen     = 64
)

// Failure reasons. They name the problem and never include the secret or the
// signature bytes.
const (
	ReasonMissingHeader    = "signature header is missing"
	ReasonMalformed        = "signature header is malformed"
	ReasonTimestampMissing = "timestamp header is missing"
	ReasonTimestampBad     = "timestamp header is malformed"
	ReasonTimestampWindow  = "timestamp is outside the tolerance window"
	ReasonMismatch         = "signature does not match"
	ReasonTruncated        = "the body was truncated, so the signature cannot be checked"
	ReasonNoSecret         = "signing secret is not set"
)

// Config is an endpoint's signature verification settings. Secret is stored
// with the endpoint and must not be returned by the API.
type Config struct {
	Enabled          bool
	Preset           string
	Secret           string
	Header           string
	Algorithm        string
	Encoding         string
	Prefix           string
	ToleranceSeconds int
}

// Result is what was decided for one request.
type Result struct {
	Status string
	Reason string
}

// Presets is the list the API accepts, in display order.
func Presets() []string {
	return []string{PresetStripe, PresetGitHub, PresetShopify, PresetSlack, PresetHMAC}
}

// ValidPreset reports whether name is a known preset.
func ValidPreset(name string) bool {
	switch name {
	case PresetStripe, PresetGitHub, PresetShopify, PresetSlack, PresetHMAC:
		return true
	default:
		return false
	}
}

// UsesTimestamp reports whether the preset rejects old timestamps.
func UsesTimestamp(preset string) bool {
	return preset == PresetStripe || preset == PresetSlack
}

// Effective fills in the header, algorithm, encoding, and prefix a preset
// implies. Generic HMAC keeps the configured values. The secret is unchanged.
func (c Config) Effective() Config {
	out := c
	switch c.Preset {
	case PresetStripe:
		out.Header = "Stripe-Signature"
		out.Algorithm = AlgoSHA256
		out.Encoding = EncodingHex
		out.Prefix = ""
	case PresetGitHub:
		out.Header = "X-Hub-Signature-256"
		out.Algorithm = AlgoSHA256
		out.Encoding = EncodingHex
		out.Prefix = "sha256="
	case PresetShopify:
		out.Header = "X-Shopify-Hmac-Sha256"
		out.Algorithm = AlgoSHA256
		out.Encoding = EncodingBase64
		out.Prefix = ""
	case PresetSlack:
		out.Header = "X-Slack-Signature"
		out.Algorithm = AlgoSHA256
		out.Encoding = EncodingHex
		out.Prefix = "v0="
	}
	return out
}

// Check verifies header and body against cfg. received is the time the
// request arrived, which timestamp windows are measured from. When
// verification is off, the result is not_configured.
func Check(cfg Config, header http.Header, body []byte, truncated bool, received time.Time) Result {
	if !cfg.Enabled {
		return Result{Status: StatusNotConfigured}
	}
	if cfg.Secret == "" || !ValidPreset(cfg.Preset) {
		return failed(ReasonNoSecret)
	}
	if truncated {
		return failed(ReasonTruncated)
	}
	if received.IsZero() {
		received = time.Now()
	}
	eff := cfg.Effective()
	switch cfg.Preset {
	case PresetStripe:
		return checkStripe(eff, header, body, received)
	case PresetSlack:
		return checkSlack(eff, header, body, received)
	default:
		return checkHMAC(eff, header, body)
	}
}

func checkStripe(cfg Config, header http.Header, body []byte, received time.Time) Result {
	raw := header.Get("Stripe-Signature")
	if raw == "" {
		return failed(ReasonMissingHeader)
	}
	tsRaw, ts, sigs, ok := parseStripe(raw)
	if !ok {
		return failed(ReasonMalformed)
	}
	if !within(ts, received, cfg.ToleranceSeconds) {
		return failed(ReasonTimestampWindow)
	}
	decoded := decodeHexList(sigs)
	if len(decoded) == 0 {
		return failed(ReasonMalformed)
	}
	// Stripe signs the timestamp string from the header, then a dot, then the raw body.
	mac := digest(sha256.New, cfg.Secret, tsRaw+"."+string(body))
	if !anyEqual(mac, decoded) {
		return failed(ReasonMismatch)
	}
	return Result{Status: StatusVerified}
}

func checkSlack(cfg Config, header http.Header, body []byte, received time.Time) Result {
	tsRaw := header.Get("X-Slack-Request-Timestamp")
	if tsRaw == "" {
		return failed(ReasonTimestampMissing)
	}
	ts, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return failed(ReasonTimestampBad)
	}
	if !within(ts, received, cfg.ToleranceSeconds) {
		return failed(ReasonTimestampWindow)
	}
	raw := header.Get("X-Slack-Signature")
	if raw == "" {
		return failed(ReasonMissingHeader)
	}
	sig, ok := strings.CutPrefix(raw, "v0=")
	if !ok || sig == "" {
		return failed(ReasonMalformed)
	}
	got, ok := decodeHex(sig)
	if !ok {
		return failed(ReasonMalformed)
	}
	mac := digest(sha256.New, cfg.Secret, "v0:"+tsRaw+":"+string(body))
	if !equalMAC(mac, got) {
		return failed(ReasonMismatch)
	}
	return Result{Status: StatusVerified}
}

func checkHMAC(cfg Config, header http.Header, body []byte) Result {
	if cfg.Header == "" {
		return failed(ReasonMalformed)
	}
	values := header.Values(cfg.Header)
	if len(values) == 0 || (len(values) == 1 && values[0] == "") {
		return failed(ReasonMissingHeader)
	}
	h := hashFor(cfg.Algorithm)
	if h == nil {
		return failed(ReasonMalformed)
	}
	mac := digest(h, cfg.Secret, string(body))
	sawMalformed := false
	candidates := make([][]byte, 0, len(values))
	for _, v := range values {
		if cfg.Prefix != "" {
			rest, ok := strings.CutPrefix(v, cfg.Prefix)
			if !ok || rest == "" {
				sawMalformed = true
				continue
			}
			v = rest
		}
		decoded, ok := decodeEncoded(cfg.Encoding, v)
		if !ok {
			sawMalformed = true
			continue
		}
		candidates = append(candidates, decoded)
	}
	if len(candidates) == 0 {
		if sawMalformed {
			return failed(ReasonMalformed)
		}
		return failed(ReasonMissingHeader)
	}
	if !anyEqual(mac, candidates) {
		return failed(ReasonMismatch)
	}
	return Result{Status: StatusVerified}
}

func within(unix int64, received time.Time, tolerance int) bool {
	if tolerance <= 0 {
		return true
	}
	delta := received.Unix() - unix
	if delta < 0 {
		delta = -delta
	}
	return delta <= int64(tolerance)
}

func parseStripe(raw string) (tsRaw string, ts int64, v1 []string, ok bool) {
	var tsSet bool
	for _, part := range strings.Split(raw, ",") {
		key, val, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found || val == "" {
			continue
		}
		switch key {
		case "t":
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil {
				return "", 0, nil, false
			}
			tsRaw = val
			ts = n
			tsSet = true
		case "v1":
			v1 = append(v1, val)
		}
	}
	if !tsSet || len(v1) == 0 {
		return "", 0, nil, false
	}
	return tsRaw, ts, v1, true
}

func hashFor(algo string) func() hash.Hash {
	switch algo {
	case AlgoSHA256:
		return sha256.New
	case AlgoSHA1:
		return sha1.New
	case AlgoSHA512:
		return sha512.New
	default:
		return nil
	}
}

func digest(h func() hash.Hash, secret, data string) []byte {
	m := hmac.New(h, []byte(secret))
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}

func decodeEncoded(encoding, value string) ([]byte, bool) {
	switch encoding {
	case EncodingHex:
		return decodeHex(value)
	case EncodingBase64:
		b, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(value)
			if err != nil {
				return nil, false
			}
		}
		return b, true
	default:
		return nil, false
	}
}

func decodeHex(value string) ([]byte, bool) {
	b, err := hex.DecodeString(value)
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

func decodeHexList(values []string) [][]byte {
	out := make([][]byte, 0, len(values))
	for _, v := range values {
		if b, ok := decodeHex(v); ok {
			out = append(out, b)
		}
	}
	return out
}

// anyEqual reports whether mac equals any candidate. Every candidate is
// compared, including ones of the wrong length, so a mismatch does not return
// early.
func anyEqual(mac []byte, candidates [][]byte) bool {
	if len(candidates) == 0 {
		subtle.ConstantTimeCompare(mac, mac)
		return false
	}
	match := 0
	for _, c := range candidates {
		match |= equalBit(mac, c)
	}
	return match == 1
}

func equalMAC(a, b []byte) bool {
	return equalBit(a, b) == 1
}

func equalBit(a, b []byte) int {
	if len(a) != len(b) {
		subtle.ConstantTimeCompare(a, a)
		return 0
	}
	return subtle.ConstantTimeCompare(a, b)
}

func failed(reason string) Result {
	return Result{Status: StatusFailed, Reason: reason}
}
