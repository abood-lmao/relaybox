# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-01

First release.

### Added

- Capture endpoints at `/hooks/{id}` for GET, HEAD, POST, PUT, PATCH, DELETE, and OPTIONS, including any sub-path and query string.
- Configurable mock responses per endpoint: status, content type, headers, body, and delay, with a preview. Reserved headers such as `Set-Cookie` and `Content-Security-Policy` cannot be set.
- Per-endpoint body size limits. Larger bodies are stored truncated and the sender gets `413`.
- Redaction of sensitive headers, query parameters, and JSON and form fields before storage, with lists that can be edited in the dashboard.
- Optional per-endpoint signature verification for Stripe, GitHub, Shopify, Slack, and a generic HMAC. The check runs on the raw body before redaction. Each request records verified, failed (with a reason), or not configured. The signing secret is stored for the endpoint and is not returned by the API.
- Request list with server-side pagination, filters for endpoint, method, status, source, signature result, and date, sorting, and full-text search over paths, headers, and bodies.
- Request detail view with headers, query, body (JSON tree, formatted, raw, form fields, multipart parts, hex dump), the response that was sent, the signature result, and metadata.
- Replay to an endpoint or to a URL, with editable method, headers, and body, a confirmation step, SSRF protection, and replay history.
- Comparison of two requests or two responses, with JSON differences by path and line differences for text.
- Fixture export and import (JSON), from the dashboard, the API, and `relaybox export`.
- HAR 1.2 export for one request, a selection, or an endpoint, from the dashboard, the API, and `relaybox export --format har`. Redacted values stay redacted.
- Live updates through Server-Sent Events.
- Overview page with counts, a 24-hour chart, status distribution, and most active endpoints.
- Runtime settings for retention, stored request limit, default body limit, and redaction lists, plus automatic cleanup.
- Optional remote dashboard mode with token sign-in, CSRF protection, and replay restrictions.
- Command-line tools: `serve`, `cleanup`, `export`, `doctor`, and `version`.
- REST API described by an OpenAPI 3.1 document at `/api/v1/openapi.yaml`.
- Single binary with the dashboard embedded, a Dockerfile, and a Compose file.
- Release builds for Linux, macOS, and Windows (`amd64` and `arm64`), with checksums and SBOMs, and a multi-arch image at `ghcr.io/abood-lmao/relaybox`.
- Documentation for configuration, the API, the architecture, the security model, and development, plus sample request scripts and fixture files in `examples/`.

[Unreleased]: https://github.com/abood-lmao/relaybox/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/abood-lmao/relaybox/releases/tag/v0.1.0
