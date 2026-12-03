# Security Policy

## Supported versions

Only the [latest release](https://github.com/sakajunquality/gcloud-ctx/releases/latest)
receives security fixes. Please upgrade before reporting.

## Reporting a vulnerability

Please do **not** open a public issue. Report privately through GitHub's
private vulnerability reporting:
[Security → Report a vulnerability](https://github.com/sakajunquality/gcloud-ctx/security/advisories/new).

Include the gcloud-ctx version, OS, and steps to reproduce. Do not include
real credentials, tokens, or ADC file contents; redact them.

## Scope

gcloud-ctx reads and writes credentials locally, so the areas of most interest
are:

- Handling of Application Default Credentials files: the live
  `application_default_credentials.json` and per-context snapshots under
  `gcloud-ctx/adc/` (file permissions, atomic writes, leaking contents to
  output or logs, path traversal through context names).
- Writes to gcloud's config directory: `configurations/config_<name>`,
  `active_config`, and the `auth/impersonate_service_account` property.
- Release artifact integrity.

Out of scope: vulnerabilities in the `gcloud` CLI or Google Cloud services
themselves; report those to Google.

## Verifying release artifacts

Release archives and `checksums.txt` carry GitHub build provenance
attestations. Verify a download with:

```
gh attestation verify <file> --repo sakajunquality/gcloud-ctx
```
