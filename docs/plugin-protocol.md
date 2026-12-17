# Quota plugin protocol v1

This contract covers the [companion pilot](plugin-rfc.md#first-release-experiment).
It defines validation only. Installation, execution and permission enforcement
belong to the manager.

## Package

Ship `emerald.json` alongside a fixed executable named `provider`.

```json
{
  "id": "emerald/codex",
  "version": "0.1.0",
  "protocol": 1,
  "kind": "quota",
  "runtime": "companion",
  "permissions": ["cli:codex"]
}
```

- IDs contain exactly two lowercase ASCII slugs separated by one slash.
  Use letters and digits with single internal hyphens, at most 127 bytes total.
  Custom entry points, absolute paths and traversal segments are invalid.
  The installer must still check real package paths, symlinks and integrity.
- Package versions use three decimal components without leading zeros.
  Prerelease and build suffixes are outside this pilot. Protocol versions
  evolve independently. Board and hybrid runtimes are reserved for later.
- Permissions default to none. Each CLI request (`cli:codex`, `cli:claude`,
  `cli:agy`) may appear once. Validation never grants access.

## One refresh

The host closes stdin without sending a request. The provider writes one
[usage snapshot](architecture.md#reading-providers-safely) to stdout, closes
it and exits successfully. Keep diagnostics off stdout and secrets out of
both streams. The caller must enforce the 15-second deadline and cancel the
process on failure. Reading to EOF alone cannot enforce a timeout.

| Input | Maximum including whitespace | JSON Schema | Fixtures |
| --- | ---: | --- | --- |
| Manifest | 16 KiB | [v1](../companion/internal/plugin/v1/manifest.schema.json) | [Packages](../companion/internal/plugin/v1/manifest/) |
| Stdout | 64 KiB | [v1](../companion/internal/plugin/v1/snapshot.schema.json) | [Snapshots](../companion/internal/plugin/v1/snapshot/) |

Use one UTF-8 JSON object, exact field names and integer literals for integer
fields. The Go reader also checks byte limits, duplicate keys and trailing
data before returning a value. A missing window is null. A present window
requires a percentage (including real zero), duration and reset fields.
Unknown durations and Unix reset times are null.

## Try it locally

From the repo root, pipe the [Go fixture](../companion/examples/provider/main.go)
into the same reader used by the tests. No provider login is needed.

```sh
cd companion
go run ./examples/provider | go run ./examples/provider -check
go test ./internal/plugin
```

The checker exits silently on success. Invalid input returns a nonzero exit
code and a generic message without echoing the payload.
