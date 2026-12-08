package verify

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGitHubDocumentedVector(t *testing.T) {
	// GitHub, "Validating webhook deliveries":
	// https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries
	// secret "It's a Secret to Everybody", payload "Hello, World!".
	h := http.Header{}
	h.Set("X-Hub-Signature-256", "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17")
	got := Check(githubCfg(), h, []byte("Hello, World!"), false, time.Now())
	if got.Status != StatusVerified {
		t.Fatalf("status = %s (%s)", got.Status, got.Reason)
	}
}

func TestGitHubRejectsAWrongSecret(t *testing.T) {
	h := http.Header{}
	h.Set("X-Hub-Signature-256", "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17")
	cfg := githubCfg()
	cfg.Secret = "a-different-secret"
	got := Check(cfg, h, []byte("Hello, World!"), false, time.Now())
	if got.Status != StatusFailed || got.Reason != ReasonMismatch || strings.Contains(got.Reason, cfg.Secret) {
		t.Fatalf("result = %+v", got)
	}
}

func TestStripeScheme(t *testing.T) {
	// Stripe signs "{timestamp}.{raw body}" with HMAC-SHA256 and puts the hex
	// digest in the v1 field. See https://docs.stripe.com/webhooks/signatures
	// The body is the pretty-printed event used in Stripe's own examples.
	body := []byte("{\n  \"id\": \"evt_test_webhook\",\n  \"object\": \"event\"\n}")
	h := http.Header{}
	h.Set("Stripe-Signature", "t=1492774577,v1=c2f890decbc5ede7c5060bb9a6d31e0626a4342bacb9aeae2adb1bcea72f9812,v0=ignored")
	when := time.Unix(1492774577, 0)
	cfg := Config{Enabled: true, Preset: PresetStripe, Secret: "whsec_test_secret", ToleranceSeconds: 300}
	if got := Check(cfg, h, body, false, when); got.Status != StatusVerified {
		t.Fatalf("fresh signature: %+v", got)
	}
	// A second v1 value, sent while a secret is being rotated, is enough.
	h.Set("Stripe-Signature", "t=1492774577,v1=0000000000000000000000000000000000000000000000000000000000000000,v1=c2f890decbc5ede7c5060bb9a6d31e0626a4342bacb9aeae2adb1bcea72f9812")
	if got := Check(cfg, h, body, false, when); got.Status != StatusVerified {
		t.Fatalf("rotated secret: %+v", got)
	}
	if got := Check(cfg, h, body, false, when.Add(301*time.Second)); got.Status != StatusFailed || got.Reason != ReasonTimestampWindow {
		t.Fatalf("old timestamp: %+v", got)
	}
	cfg.ToleranceSeconds = 0
	if got := Check(cfg, h, body, false, when.Add(24*time.Hour)); got.Status != StatusVerified {
		t.Fatalf("tolerance 0 should skip the window: %+v", got)
	}
}

func TestShopifyBase64(t *testing.T) {
	// Shopify, "Verify the webhook": base64 HMAC-SHA256 of the raw body.
	// https://shopify.dev/docs/apps/build/webhooks/subscribe/https
	body := []byte(`{"id":1}`)
	h := http.Header{}
	h.Set("X-Shopify-Hmac-Sha256", "GnHscbVjtjtA02SzM+6yb+4vvhJTO/18EJqccqOuIw0=")
	cfg := Config{Enabled: true, Preset: PresetShopify, Secret: "shopify-secret"}
	if got := Check(cfg, h, body, false, time.Now()); got.Status != StatusVerified {
		t.Fatalf("status = %+v", got)
	}
	h.Set("X-Shopify-Hmac-Sha256", "not-base64")
	if got := Check(cfg, h, body, false, time.Now()); got.Status != StatusFailed || got.Reason != ReasonMalformed {
		t.Fatalf("malformed: %+v", got)
	}
}

func TestSlackDocumentedVector(t *testing.T) {
	// Slack, "Verifying requests from Slack":
	// https://api.slack.com/authentication/verifying-requests-from-slack
	body := []byte("token=xyzz0WbapA4vBCDEFasx0q6G&team_id=T1DC2JH3J&team_domain=testteamnow&channel_id=G8PSS9T3V&channel_name=foobar&user_id=U2CERLKJA&user_name=roadrunner&command=%2Fwebhook-collect&text=&response_url=https%3A%2F%2Fhooks.slack.com%2Fcommands%2FT1DC2JH3J%2F397700885554%2F96rGlfmibIGlgcZRskXaIFfN&trigger_id=398738663015.47445629121.803a0bc887a14d10d2c447fce8b6703c")
	h := http.Header{}
	h.Set("X-Slack-Request-Timestamp", "1531420618")
	h.Set("X-Slack-Signature", "v0=a2114d57b48eac39b9ad189dd8316235a7b4a8d21a10bd27519666489c69b503")
	when := time.Unix(1531420618, 0)
	cfg := Config{Enabled: true, Preset: PresetSlack, Secret: "8f742231b10e8888abcd99yyyzzz85a5", ToleranceSeconds: 300}
	if got := Check(cfg, h, body, false, when); got.Status != StatusVerified {
		t.Fatalf("status = %+v", got)
	}
	h.Del("X-Slack-Request-Timestamp")
	if got := Check(cfg, h, body, false, when); got.Status != StatusFailed || got.Reason != ReasonTimestampMissing {
		t.Fatalf("missing timestamp: %+v", got)
	}
}

func TestGenericHMAC(t *testing.T) {
	body := []byte("payload")
	secret := "generic-secret"
	when := time.Now()

	hexCfg := Config{
		Enabled: true, Preset: PresetHMAC, Secret: secret,
		Header: "X-Signature", Algorithm: AlgoSHA1, Encoding: EncodingHex, Prefix: "sha1=",
	}
	h := http.Header{}
	h.Set("X-Signature", "sha1=a1c949353a2ace5b177480f482d0dfaf886cb12c")
	if got := Check(hexCfg, h, body, false, when); got.Status != StatusVerified {
		t.Fatalf("sha1: %+v", got)
	}
	h.Set("X-Signature", "md5=a1c949353a2ace5b177480f482d0dfaf886cb12c")
	if got := Check(hexCfg, h, body, false, when); got.Status != StatusFailed || got.Reason != ReasonMalformed {
		t.Fatalf("wrong prefix: %+v", got)
	}

	b64 := Config{
		Enabled: true, Preset: PresetHMAC, Secret: secret,
		Header: "X-Signature-512", Algorithm: AlgoSHA512, Encoding: EncodingBase64,
	}
	h = http.Header{}
	h.Set("X-Signature-512", "CC7sSMXqWHWC+NpHcdS/lBw1d4oEJRLTVNc3PGUOQ6Eg6C1JMrwgkA9B3+tAgb9wgQ1pqdDqAXrGOrBfJe59Cg==")
	if got := Check(b64, h, body, false, when); got.Status != StatusVerified {
		t.Fatalf("sha512: %+v", got)
	}
}

func TestNotConfiguredTruncatedAndMissing(t *testing.T) {
	body := []byte("Hello, World!")
	h := http.Header{}
	if got := Check(Config{}, h, body, false, time.Now()); got.Status != StatusNotConfigured || got.Reason != "" {
		t.Fatalf("off: %+v", got)
	}
	cfg := githubCfg()
	if got := Check(cfg, h, body, true, time.Now()); got.Status != StatusFailed || got.Reason != ReasonTruncated {
		t.Fatalf("truncated: %+v", got)
	}
	if got := Check(cfg, h, body, false, time.Now()); got.Status != StatusFailed || got.Reason != ReasonMissingHeader {
		t.Fatalf("missing: %+v", got)
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(Config{}).Err(); err != nil {
		t.Fatal(err)
	}
	cfg := Normalize(Config{Enabled: true, Preset: "GitHub", Secret: "whsec_test_secret"})
	if cfg.Header != "X-Hub-Signature-256" || cfg.Prefix != "sha256=" {
		t.Fatalf("normalize: %+v", cfg)
	}
	if err := Validate(cfg).Err(); err != nil {
		t.Fatal(err)
	}
	short := cfg
	short.Secret = "short"
	if Validate(short)["signature.secret"] == "" {
		t.Fatal("expected a secret length error")
	}
	hmacCfg := Config{Enabled: true, Preset: PresetHMAC, Secret: "generic-secret", Header: "Not A Header", Algorithm: "md5", Encoding: "raw"}
	errs := Validate(Normalize(hmacCfg))
	if errs["signature.header"] == "" || errs["signature.algorithm"] == "" || errs["signature.encoding"] == "" {
		t.Fatalf("hmac errors = %+v", errs)
	}
}

func githubCfg() Config {
	return Config{Enabled: true, Preset: PresetGitHub, Secret: "It's a Secret to Everybody"}
}
