package verify

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/abood-lmao/relaybox/internal/validate"
)

// Normalize trims fields and fills in the values a preset implies. The secret
// is kept exactly as given.
func Normalize(c Config) Config {
	c.Preset = strings.ToLower(strings.TrimSpace(c.Preset))
	c.Algorithm = strings.ToLower(strings.TrimSpace(c.Algorithm))
	c.Encoding = strings.ToLower(strings.TrimSpace(c.Encoding))
	c.Header = strings.TrimSpace(c.Header)
	if c.Preset != "" && c.Preset != PresetHMAC {
		eff := c.Effective()
		c.Header = eff.Header
		c.Algorithm = eff.Algorithm
		c.Encoding = eff.Encoding
		c.Prefix = eff.Prefix
	}
	return c
}

// Validate checks a signature configuration. Disabled endpoints with no
// preset and no secret are valid. A configured preset is checked even when
// verification is off, so turning it back on cannot store an unusable setup.
func Validate(c Config) validate.Errors {
	errs := validate.Errors{}
	if !c.Enabled && c.Preset == "" && c.Secret == "" {
		return errs
	}
	if c.Preset == "" {
		errs.Add("signature.preset", "Choose stripe, github, shopify, slack, or hmac.")
	} else if !ValidPreset(c.Preset) {
		errs.Add("signature.preset", "Use stripe, github, shopify, slack, or hmac.")
	}
	if c.Secret != "" && !validSecret(c.Secret) {
		errs.Add("signature.secret", fmt.Sprintf("Use %d to %d characters, with no control characters.", MinSecretLen, MaxSecretLen))
	}
	if c.Enabled && c.Secret == "" {
		errs.Add("signature.secret", "Enter the signing secret.")
	}
	if c.ToleranceSeconds < 0 || c.ToleranceSeconds > MaxTolerance {
		errs.Add("signature.tolerance_seconds", fmt.Sprintf("Must be between 0 and %d seconds. 0 skips the timestamp check.", MaxTolerance))
	}
	if c.Preset == PresetHMAC {
		switch {
		case c.Header == "":
			errs.Add("signature.header", "Enter the header that carries the signature.")
		case len(c.Header) > MaxHeaderLen || !validate.IsToken(c.Header):
			errs.Add("signature.header", "Use an HTTP header name.")
		}
		switch c.Algorithm {
		case AlgoSHA256, AlgoSHA1, AlgoSHA512:
		default:
			errs.Add("signature.algorithm", "Use sha256, sha1, or sha512.")
		}
		switch c.Encoding {
		case EncodingHex, EncodingBase64:
		default:
			errs.Add("signature.encoding", "Use hex or base64.")
		}
		if len(c.Prefix) > MaxPrefixLen || !validate.IsHeaderValue(c.Prefix) {
			errs.Add("signature.prefix", fmt.Sprintf("Use at most %d characters, with no control characters.", MaxPrefixLen))
		}
	}
	return errs
}

func validSecret(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < MinSecretLen || n > MaxSecretLen || !utf8.ValidString(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}
