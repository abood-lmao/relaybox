package har

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/abood-lmao/relaybox/internal/redact"
	"github.com/abood-lmao/relaybox/internal/storage"
)

func TestBuildHARStructureAndRedaction(t *testing.T) {
	req := storage.CapturedRequest{
		EndpointPublicID: "abc123",
		EndpointName:     "Payments",
		Method:           "POST",
		Path:             "/events",
		RawQuery:         "token=live-key&n=1",
		Query:            []redact.Pair{{"token", "live-key"}, {"n", "1"}},
		Headers: map[string][]string{
			"Content-Type":  {"application/json"},
			"Authorization": {"Bearer live-key"},
		},
		Body:            []byte(`{"password":"live-key","n":1}`),
		ContentType:     "application/json",
		ResponseStatus:  200,
		ResponseHeaders: map[string][]string{"Content-Type": {"application/json"}},
		ResponseBody:    []byte(`{"received":true}`),
		Duration:        1500 * time.Microsecond,
		ReceivedAt:      time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC),
	}
	policy := redact.NewPolicy([]string{"Authorization"}, []string{"password", "token"})
	doc := Build([]storage.CapturedRequest{req}, policy, BuildOptions{
		IncludeBodies: true,
		Version:       "v0.1.0",
		PublicBaseURL: "http://127.0.0.1:8787",
	})

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "live-key") {
		t.Fatalf("HAR contains a secret:\n%s", data)
	}
	if err := validateHAR(data); err != nil {
		t.Fatal(err)
	}

	if doc.Log.Version != Version || doc.Log.Creator.Name != "relaybox" || doc.Log.Creator.Version != "v0.1.0" {
		t.Fatalf("log header: %+v", doc.Log)
	}
	if len(doc.Log.Entries) != 1 {
		t.Fatalf("entries = %d", len(doc.Log.Entries))
	}
	e := doc.Log.Entries[0]
	if e.StartedDateTime != "2026-10-10T12:00:00.000Z" || e.Time != 1.5 {
		t.Fatalf("timing: %+v", e)
	}
	if e.Request.Method != "POST" || e.Request.URL != "http://127.0.0.1:8787/hooks/abc123/events?token=%5BREDACTED%5D&n=1" {
		t.Fatalf("request: %+v", e.Request)
	}
	if e.Request.PostData == nil || !strings.Contains(e.Request.PostData.Text, redact.Placeholder) {
		t.Fatalf("body: %+v", e.Request.PostData)
	}
	if e.Response.Status != 200 || e.Response.StatusText != "OK" || e.Response.Content.Text != `{"received":true}` {
		t.Fatalf("response: %+v", e.Response)
	}
	if e.Timings.Send != -1 || e.Timings.Wait != 1.5 || e.Timings.Receive != -1 {
		t.Fatalf("timings: %+v", e.Timings)
	}
}

func TestHAROmitsBodiesAndEncodesBinary(t *testing.T) {
	req := storage.CapturedRequest{
		EndpointPublicID: "abc123",
		Method:           "PUT",
		Path:             "/",
		Headers:          map[string][]string{},
		Body:             []byte{0x00, 0xff},
		ContentType:      "application/octet-stream",
		ResponseStatus:   204,
		ResponseHeaders:  map[string][]string{},
		ResponseBody:     []byte{0xff},
		ReceivedAt:       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	policy := redact.NewPolicy(nil, nil)
	with := Build([]storage.CapturedRequest{req}, policy, BuildOptions{IncludeBodies: true, PublicBaseURL: "http://127.0.0.1:8787"})
	if with.Log.Entries[0].Request.URL != "http://127.0.0.1:8787/hooks/abc123" {
		t.Fatalf("url = %s", with.Log.Entries[0].Request.URL)
	}
	post := with.Log.Entries[0].Request.PostData
	if post == nil || post.Comment == "" || with.Log.Entries[0].Response.Content.Encoding != "base64" {
		t.Fatalf("binary encoding: request %+v response %+v", post, with.Log.Entries[0].Response.Content)
	}
	data, err := json.Marshal(with)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateHAR(data); err != nil {
		t.Fatal(err)
	}

	without := Build([]storage.CapturedRequest{req}, policy, BuildOptions{IncludeBodies: false, PublicBaseURL: "http://127.0.0.1:8787"})
	e := without.Log.Entries[0]
	if e.Request.PostData != nil || e.Request.BodySize != 0 || e.Response.Content.Text != "" || e.Response.BodySize != 0 {
		t.Fatalf("bodies were included: %+v", e)
	}
}

// validateHAR checks the HAR 1.2 fields this package promises to write.
func validateHAR(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	log, _ := raw["log"].(map[string]any)
	if log["version"] != "1.2" {
		return errf("log.version")
	}
	creator, _ := log["creator"].(map[string]any)
	if creator["name"] == "" || creator["version"] == nil {
		return errf("log.creator")
	}
	entries, _ := log["entries"].([]any)
	if entries == nil {
		return errf("log.entries")
	}
	for _, item := range entries {
		e, _ := item.(map[string]any)
		for _, key := range []string{"startedDateTime", "time", "request", "response", "cache", "timings"} {
			if _, ok := e[key]; !ok {
				return errf("entry." + key)
			}
		}
		req, _ := e["request"].(map[string]any)
		for _, key := range []string{"method", "url", "httpVersion", "cookies", "headers", "queryString", "headersSize", "bodySize"} {
			if _, ok := req[key]; !ok {
				return errf("request." + key)
			}
		}
		resp, _ := e["response"].(map[string]any)
		for _, key := range []string{"status", "statusText", "httpVersion", "cookies", "headers", "content", "redirectURL", "headersSize", "bodySize"} {
			if _, ok := resp[key]; !ok {
				return errf("response." + key)
			}
		}
		content, _ := resp["content"].(map[string]any)
		if _, ok := content["size"]; !ok {
			return errf("content.size")
		}
		if _, ok := content["mimeType"]; !ok {
			return errf("content.mimeType")
		}
		timings, _ := e["timings"].(map[string]any)
		for _, key := range []string{"send", "wait", "receive"} {
			if _, ok := timings[key]; !ok {
				return errf("timings." + key)
			}
		}
		if _, ok := e["cache"].(map[string]any); !ok {
			return errf("cache")
		}
	}
	return nil
}

type harError string

func (e harError) Error() string { return string(e) }

func errf(field string) error { return harError("missing or invalid " + field) }
