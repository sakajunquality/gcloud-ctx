---
name: gcloud-ctx
description: >-
  Switch Google Cloud contexts with the gcloud-ctx CLI: gcloud named
  configurations, Application Default Credentials (ADC), and service account
  impersonation, all kept in sync in one switch. Use when the user asks to
  switch GCP projects/accounts/contexts, set up or clear service account
  impersonation, bind ADC to a context, or diagnose "gcloud and Terraform are
  using different identities" problems.
license: Apache-2.0
---

# Operating gcloud-ctx

`gcloud-ctx` switches between gcloud **contexts**. A context is a gcloud named
configuration (account, project, region/zone, impersonation property) plus an
optional stored ADC snapshot. Switching a context updates what `gcloud` uses
AND what ADC consumers (Terraform, client libraries) use — the two are
independent mechanisms in gcloud and this tool exists to keep them in sync.

Requires the `gcloud-ctx` binary on PATH. Verify with `gcloud-ctx --version`.

## Agent essentials

- **Non-interactive by design**: when stdout is not a TTY (your shell), bare
  `gcloud-ctx` prints a plain sorted list — no picker, no colors. If you ever
  need to force that in a TTY-like environment, set `GCLOUD_CTX_IGNORE_FZF=1`.
- **Guard the machine first.** At the start of a session, run
  `export GCLOUD_CTX_NO_GLOBAL_SWITCH=1` in your shell and use
  `eval "$(gcloud-ctx env NAME)"` (below) to work in a context. With the
  variable set, gcloud-ctx itself refuses — exit code 4, nothing written —
  anything that would change the identity every other shell and agent on the
  machine sees: switching (`<NAME>`, `-`, `-u`), `create` without
  `--no-activate`, and `impersonate` / `impersonate --clear` on the active
  context. Only unset it (`unset GCLOUD_CTX_NO_GLOBAL_SWITCH`) when the user
  explicitly asked for a machine-wide switch.
- **stdout = data, stderr = messages.** Parse stdout only, and prefer
  `-o json` over parsing text: `gcloud-ctx -o json` (context list) and
  `gcloud-ctx show [NAME] -o json` (one context's full state). Unset values
  are `null`; credentials are never included.
- **Exit codes**: 0 success · 1 other error · 3 the named context does not
  exist · 4 refused by a guard (`GCLOUD_CTX_NO_GLOBAL_SWITCH`, or `refresh`
  without a terminal) — nothing changed · 130 picker cancelled. Branch on the
  code rather than on error text.
- **Credentials hygiene**: `application_default_credentials.json` and the
  snapshots under `<configdir>/gcloud-ctx/adc/` contain live refresh tokens.
  Never print their contents, never commit them, never hand-edit them. Use
  `gcloud-ctx show` to inspect state instead of reading the files.
- **If the user asked for a machine-wide switch**, capture the current
  context (`gcloud-ctx -c`) first so you can restore it with `gcloud-ctx -`
  (previous) or an explicit name when your task is done. Restore the user's
  original context unless they asked to stay. If the switch prints
  `warning: the previous live ADC matched no stored snapshot ...`, tell the
  user: credentials that existed only in the live ADC file were replaced.
  To avoid that, check `live_adc` in `gcloud-ctx show -o json` and suggest
  `gcloud-ctx adc save` before switching.
- **Shadowing env vars**: if `CLOUDSDK_ACTIVE_CONFIG_NAME` is set, switches
  don't affect the current shell; if `GOOGLE_APPLICATION_CREDENTIALS` is set,
  the ADC file is ignored by libraries. gcloud-ctx warns on stderr in both
  cases — surface those warnings to the user instead of ignoring them.

## Commands

```
gcloud-ctx                          List context names (plain when piped)
gcloud-ctx -l                       Table: NAME ACTIVE ACCOUNT PROJECT IMPERSONATION ADC
gcloud-ctx -o json                  The same as a JSON array (preferred for parsing)
gcloud-ctx -c                       Print current context name
gcloud-ctx <NAME>                   Switch (gcloud config + stored ADC if any)
gcloud-ctx -                        Switch to previous context
gcloud-ctx <NEW>=<OLD>              Rename ('.' = current; renaming the active context works)
gcloud-ctx -d <NAME>...             Delete (refuses the active context)
gcloud-ctx -u                       Activate gcloud's virtual NONE configuration
gcloud-ctx create <NAME> [--project P] [--account A] [--impersonate SA] [--no-activate]
gcloud-ctx show [NAME] [-o json]    Details: props, impersonation target/delegates, ADC status
gcloud-ctx impersonate <SA> [--delegates d1,d2] [--quota-project P] [--context NAME]
gcloud-ctx impersonate --clear [--context NAME]
gcloud-ctx adc save [NAME]          Bind the current live ADC file to a context
gcloud-ctx env [NAME]               Print POSIX exports pinning NAME for one shell only
gcloud-ctx env --unset              Print the matching unset lines
gcloud-ctx refresh [NAME]           Re-run ADC login, rebuild same-account snapshots (needs a terminal)
```

Useful JSON fields (`show -o json`): `name`, `active`, `account`, `project`,
`region`, `zone`, `impersonation_target`, `delegates` (array),
`stored_adc.state` (`none` | `unparseable` | `present`), `stored_adc.type`,
`stored_adc.impersonation_target`, `live_adc` (`not_present` |
`matches_stored` | `differs_from_stored` | `null`). List entries:
`name`, `active`, `account`, `project`, `impersonation_target`,
`has_stored_adc`, `parse_error`.

## Recipes

**Create a context and bind the current credentials to it:**

```sh
gcloud-ctx create staging --project my-staging-proj --account user@example.com --no-activate
gcloud-ctx adc save staging   # binds the current live ADC file to "staging"
```

`--no-activate` keeps the machine-wide context where it is (without it,
`create` also switches to the new context, which `GCLOUD_CTX_NO_GLOBAL_SWITCH`
refuses). Without `adc save`, switching changes only the gcloud configuration
and prints `ADC unchanged (...)` on stderr — that is expected, not an error.

**Set up service account impersonation (both mechanisms at once):**

```sh
gcloud-ctx impersonate deployer@proj.iam.gserviceaccount.com --context staging
```

Without `--context` it targets the current context (the one pinned with
`env`, if any). On the machine-wide active context it also rewrites the live
ADC, so `GCLOUD_CTX_NO_GLOBAL_SWITCH` refuses it there (exit 4); other
contexts are fine.

This writes the gcloud property (`auth/impersonate_service_account`, encoded
`delegate1,delegate2,TARGET` when delegates are used) and synthesizes the
`impersonated_service_account` ADC JSON locally from the existing user ADC —
no browser flow. The caller needs `roles/iam.serviceAccountTokenCreator` on
the target SA; gcloud-ctx does not preflight that, so a later 403 from an API
means the grant is missing, not that the switch failed.

Note: `create --impersonate SA` sets only the gcloud property. Run
`gcloud-ctx impersonate SA` afterwards to make ADC match.

**Use a context in THIS shell only (multi-agent / parallel sessions):**

`gcloud-ctx <NAME>` switches machine-global state and would affect every other
shell and agent on the machine. When you are one of several concurrent
sessions, or you must not disturb the user's global context, pin per-shell
instead:

```sh
eval "$(gcloud-ctx env prod)"     # this shell + children only; no global file touched
# ... do the work ...
eval "$(gcloud-ctx env --unset)"  # back to global behavior
```

This sets `CLOUDSDK_ACTIVE_CONFIG_NAME` (gcloud CLI side) and
`GOOGLE_APPLICATION_CREDENTIALS` (ADC-consumer side, pointing at the context's
stored snapshot). It requires the context to have a stored ADC snapshot for
the ADC half — without one, only the gcloud side is pinned and a stderr hint
says so. Prefer this over global switching whenever the user didn't explicitly
ask to change the machine-wide context. Note that while these variables are
set, global `gcloud-ctx <NAME>` switches have no effect in this shell.

**Recover from expired/revoked credentials (`invalid_grant`, "Token has been
expired or revoked", Workspace re-auth policies):**

```sh
gcloud-ctx refresh    # interactive: opens a browser via gcloud — the USER runs this
```

This re-runs ADC login and rebuilds every snapshot derived from the same
account (impersonation targets are preserved). It is interactive, so it
refuses to run when stdin is not a terminal — which includes your shell:
you'll get exit code 4 and an error naming the exact command, with nothing
started or changed. Don't try to work around that; hand the command to the
user and tell them it will open a browser. On a host without a browser (SSH,
containers), suggest `refresh --no-launch-browser` (user opens the printed
URL) or `refresh --no-browser` (gcloud's remote-bootstrap flow). If plain `gcloud`
commands also fail with `Reauthentication required`, additionally run
`gcloud auth login` (once per account). A 403 during impersonation is a
permissions problem (`roles/iam.serviceAccountTokenCreator`), not expiry —
don't refresh for that.

**Diagnose identity mismatches:**

```sh
gcloud-ctx show -o json  # impersonation_target (gcloud side) vs stored_adc/live_adc (library side)
```

`"live_adc": "differs_from_stored"`, or an `impersonation_target` with
`"stored_adc": {"state": "none", ...}`, are the classic desync signatures
(text form: `Live ADC: differs from stored`, `Stored ADC: none`).

**Verify a switch took effect for gcloud itself:**

```sh
gcloud config configurations list   # is_active should match gcloud-ctx -c
```

## Safety rules

- Prefer `gcloud-ctx` over editing anything in `~/.config/gcloud` directly,
  and over `gcloud config configurations activate` (which does not switch ADC).
- Deleting a context also deletes its stored ADC snapshot. Confirm with the
  user before `-d` unless they named the context explicitly.
- For experiments or tests, sandbox everything with
  `CLOUDSDK_CONFIG=$(mktemp -d)` — gcloud, gcloud-ctx, and all state
  (including snapshots) follow it, and the user's real config is untouched.
