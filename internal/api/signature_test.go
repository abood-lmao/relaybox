package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/abood-lmao/relaybox/internal/verify"
)

func TestSignatureVerification(t *testing.T) {
	h := newHarness(t)
	secret := "It's a Secret to Everybody"
	ep := h.createEndpoint("github", map[string]any{
		"signature": map[string]any{
			"enabled": true,
			"preset":  "github",
			"secret":  secret,
		},
	})
	if strings.Contains(mustJSON(ep), secret) {
		t.Fatalf("create response includes the secret: %s", mustJSON(ep))
	}
	if !ep.Signature.SecretSet || ep.Signature.Preset != "github" || ep.Signature.Header != "X-Hub-Signature-256" || !ep.Signature.Enabled {
		t.Fatalf("signature view = %+v", ep.Signature)
	}
	got := decode[EndpointView](t, h.do("GET", "/api/v1/endpoints/"+itoa(ep.ID), nil))
	if strings.Contains(mustJSON(got), secret) || !got.Signature.SecretSet {
		t.Fatalf("get leaked the secret or dropped it: %s", mustJSON(got))
	}

	body := `{"event":"push","password":"hunter2"}`
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	h.hook(ep, "POST", "/push", body, "Content-Type", "application/json", "X-Hub-Signature-256", sig)
	id := h.latestRequestID(ep)

	w := h.do("GET", "/api/v1/requests/"+itoa(id), nil)
	expectStatus(t, w, 200)
	detail := decode[RequestDetailView](t, w)
	if detail.Verification.Status != verify.StatusVerified {
		t.Fatalf("verification = %+v", detail.Verification)
	}
	if strings.Contains(detail.Body.Data, "hunter2") || strings.Contains(w.Body.String(), secret) {
		t.Fatalf("stored request kept a secret:\n%s", w.Body.String())
	}

	h.hook(ep, "POST", "/push", body, "Content-Type", "application/json", "X-Hub-Signature-256", "sha256=deadbeef")
	bad := decode[RequestDetailView](t, h.do("GET", "/api/v1/requests/"+itoa(h.latestRequestID(ep)), nil))
	if bad.Verification.Status != verify.StatusFailed || bad.Verification.Reason != verify.ReasonMismatch {
		t.Fatalf("bad signature = %+v", bad.Verification)
	}
	failedPage := decode[struct {
		Items []RequestSummaryView `json:"items"`
		Total int64                `json:"total"`
	}](t, h.do("GET", "/api/v1/requests?verification=failed&endpoint_id="+itoa(ep.ID), nil))
	if failedPage.Total != 1 || failedPage.Items[0].Verification.Reason != verify.ReasonMismatch {
		t.Fatalf("failed filter = %+v", failedPage)
	}

	page := decode[struct {
		Items []RequestSummaryView `json:"items"`
		Total int64                `json:"total"`
	}](t, h.do("GET", "/api/v1/requests?verification=verified&endpoint_id="+itoa(ep.ID), nil))
	if page.Total != 1 || page.Items[0].Verification.Status != verify.StatusVerified {
		t.Fatalf("verified filter = %+v", page)
	}

	// Omitting the secret on update keeps the stored one.
	w = h.do("PATCH", "/api/v1/endpoints/"+itoa(ep.ID), map[string]any{
		"signature": map[string]any{"tolerance_seconds": 120},
	})
	expectStatus(t, w, 200)
	updated := decode[EndpointView](t, w)
	if !updated.Signature.SecretSet || updated.Signature.ToleranceSeconds != 120 || strings.Contains(w.Body.String(), secret) {
		t.Fatalf("update = %s", w.Body.String())
	}
	h.hook(ep, "POST", "/again", body, "Content-Type", "application/json", "X-Hub-Signature-256", sig)
	again := decode[RequestDetailView](t, h.do("GET", "/api/v1/requests/"+itoa(h.latestRequestID(ep)), nil))
	if again.Verification.Status != verify.StatusVerified {
		t.Fatalf("secret was not kept: %+v", again.Verification)
	}

	expectError(t, h.do("PATCH", "/api/v1/endpoints/"+itoa(ep.ID), map[string]any{
		"signature": map[string]any{"secret": "short"},
	}), 422, "validation_failed")
	expectError(t, h.do("GET", "/api/v1/requests?verification=maybe", nil), 400, "invalid_filter")
}

func TestSigningSecretIsScrubbedFromTheBody(t *testing.T) {
	h := newHarness(t)
	secret := "endpoint-signing-secret"
	ep := h.createEndpoint("signed", map[string]any{
		"signature": map[string]any{"enabled": true, "preset": "shopify", "secret": secret},
	})
	body := `{"note":"` + secret + `"}`
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	h.hook(ep, "POST", "", body, "Content-Type", "application/json", "X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	w := h.do("GET", "/api/v1/requests/"+itoa(h.latestRequestID(ep)), nil)
	detail := decode[RequestDetailView](t, w)
	if detail.Verification.Status != verify.StatusVerified {
		t.Fatalf("verification = %+v", detail.Verification)
	}
	if strings.Contains(detail.Body.Data, secret) {
		t.Fatalf("signing secret was stored:\n%s", detail.Body.Data)
	}
}

func TestUnsignedEndpointIsNotConfigured(t *testing.T) {
	h := newHarness(t)
	ep := h.createEndpoint("plain", nil)
	if ep.Signature.Enabled || ep.Signature.SecretSet || ep.Signature.Preset != "" {
		t.Fatalf("default signature = %+v", ep.Signature)
	}
	h.hook(ep, "POST", "", `{"ok":true}`, "Content-Type", "application/json")
	detail := decode[RequestDetailView](t, h.do("GET", "/api/v1/requests/"+itoa(h.latestRequestID(ep)), nil))
	if detail.Verification.Status != verify.StatusNotConfigured || detail.Verification.Reason != "" {
		t.Fatalf("verification = %+v", detail.Verification)
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(b)
}
