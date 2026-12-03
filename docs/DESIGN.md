# gcloud-ctx Design

`gcloud-ctx` is a fast context switcher for the `gcloud` CLI, modeled after
[kubectx](https://github.com/ahmetb/kubectx). A **context** is:

1. a gcloud **named configuration** (`~/.config/gcloud/configurations/config_<name>`:
   account, project, region/zone, `auth/impersonate_service_account`, …), plus
2. an optional per-context **Application Default Credentials (ADC)** file managed by
   gcloud-ctx and installed to `application_default_credentials.json` on switch.

The differentiator over plain `gcloud config configurations activate`: switching a
context also switches **ADC** (what Terraform / client libraries / anything using
google-auth sees) and keeps **service account impersonation** consistent across both
the gcloud CLI (`auth/impersonate_service_account` property) and ADC
(`impersonated_service_account` credential JSON). These are two independent
mechanisms in gcloud; leaving them out of sync is a classic footgun.

## Non-goals

- Never read or write `credentials.db` / `access_tokens.db` (gcloud's own OAuth token
  stores, keyed by account email, shared across configurations).
- No OAuth/browser flows implemented in-process. Obtaining the base user ADC
  stays `gcloud auth application-default login`'s job — `gcloud-ctx refresh`
  orchestrates that command (shells out to the real `gcloud`) and then repairs
  the snapshots derived from the fresh credential; it never speaks OAuth
  itself.
- No network calls at switch time. Switching is pure local file manipulation, exactly
  like `gcloud config configurations activate`.

## Command surface (kubectx grammar)

```
gcloud-ctx                          List contexts (interactive fuzzy picker on a TTY)
gcloud-ctx <NAME>                   Switch to context NAME
gcloud-ctx -                        Switch to the previous context
gcloud-ctx -c, --current            Print current context name
gcloud-ctx -l, --long               List as a table: NAME, ACTIVE, ACCOUNT, PROJECT, IMPERSONATION, ADC
gcloud-ctx [-l] -o, --output json   List as a JSON array (same objects with or without -l)
gcloud-ctx <NEW>=<OLD>              Rename OLD to NEW ('.' = current)
gcloud-ctx -d, --delete <NAME>...   Delete context(s) (refuses the active one, like gcloud)
gcloud-ctx -u, --unset              Activate gcloud's virtual NONE configuration

gcloud-ctx create <NAME> [--project P] [--account A] [--impersonate SA] [--no-activate]
gcloud-ctx show [NAME] [-o json]    Show context details incl. impersonation and ADC status
gcloud-ctx impersonate <SA> [--delegates d1,d2] [--quota-project P] [--context NAME]
gcloud-ctx impersonate --clear [--context NAME]
gcloud-ctx adc save [NAME]          Snapshot the live ADC file into the store for NAME (default: current)
gcloud-ctx env [NAME] | --unset     Print POSIX exports pinning NAME for one shell only
gcloud-ctx refresh [NAME]           Re-run ADC login and rebuild same-account snapshots
gcloud-ctx completion bash|zsh|fish|powershell
gcloud-ctx --version
```

`env` exists because switches are machine-global (`active_config` + live ADC are
single files): concurrent shells/agents that each need a different context use
`eval "$(gcloud-ctx env NAME)"` instead, which emits
`CLOUDSDK_ACTIVE_CONFIG_NAME` (gcloud's own per-process override) and
`GOOGLE_APPLICATION_CREDENTIALS` pointing at the context's stored ADC snapshot.
No global file is written; when the context has no snapshot the ADC variable is
explicitly unset (never left stale) with a stderr hint; output is eval-safe
POSIX (single-quoted, `'\''`-escaped).

### `GCLOUD_CTX_NO_GLOBAL_SWITCH`

Until this guard existed, the only thing stopping an agent from switching the
whole machine's identity (every other shell and agent reads the same
`active_config` and live ADC file) was prose in `skills/gcloud-ctx/SKILL.md`.
When `GCLOUD_CTX_NO_GLOBAL_SWITCH` is set to any non-empty value, gcloud-ctx
refuses every operation that changes that machine-global identity, and points at
`env` as the per-shell alternative:

| Operation | Under the guard |
| --- | --- |
| `<NAME>`, `-`, `-u` (switch) | refused |
| `create NAME` (activates by default) | refused — before the config file is written |
| `impersonate SA` / `impersonate --clear` on the **raw-active** context (the only case in which they rewrite the live ADC) | refused |
| `impersonate` / `--clear` on a non-active context whose stored snapshot is the same file as the live ADC (the live path is a symlink or hard link to it) | refused — writing that snapshot is writing the live ADC |
| `impersonate` / `--clear` on any other context, including one that is only effectively active via `CLOUDSDK_ACTIVE_CONFIG_NAME` | allowed (touches only that context's INI and snapshot) |
| `create --no-activate`, rename (`NEW=OLD`, even of the active context — same identity, new name), `-d` of a non-active context, `adc save`, `show`, list, `-c`, `env` | allowed |
| `refresh` | not covered by this guard: it re-authenticates rather than switches, and already refuses to run without an interactive terminal (below) |

Ordering: argument validation and the target's existence check (read-only)
come first — so a typo still exits 3 and the suggested `env` command always
names a real context — and the guard refuses before the first write of any
kind (`previous`, a staged ADC, `active_config`, a config INI, a snapshot).
A refusal prints nothing but the error and exits 4.

Without the guard, `impersonate` / `--clear` decide whether to write the live
ADC from a fresh read of `active_config` at the moment of the write, so a
switch another shell completed since the command started is honored in either
direction. With the guard set they never write the live ADC: a raw-active
NAME was refused up front, and a later read must not widen "not active" into
a write of the shared file. If NAME became raw-active meanwhile, the live ADC
stays as the other shell installed it and stderr says
`warning: "NAME" became the active context during this command; GCLOUD_CTX_NO_GLOBAL_SWITCH is set, so the live ADC was left untouched (run 'gcloud-ctx NAME' without it to install the updated ADC)`.

Concurrency limits (no cross-process lock, by design — gcloud itself takes
none on these files): every check-then-write here is best effort against
another process acting in between, exactly as with two concurrent `gcloud`
commands. The guard covers what this process decides to write; it does not
make a live ADC that the user has symlinked to a snapshot safe against
`-d`/rename of that context, which act on the snapshot file as usual.
Exact messages:

- switch (`<NAME>`, `-`, `-u`; `-u` names `NONE`):
  `GCLOUD_CTX_NO_GLOBAL_SWITCH is set: refusing to switch the machine-global context to "NAME" (active_config and the live ADC are shared by every shell); use eval "$(gcloud-ctx env NAME)" to use it in this shell only`
- `create NAME` without `--no-activate`:
  `GCLOUD_CTX_NO_GLOBAL_SWITCH is set: refusing to create and activate "NAME" (active_config and the live ADC are shared by every shell); pass --no-activate, then use eval "$(gcloud-ctx env NAME)" to use it in this shell only`
- `impersonate` / `impersonate --clear` on the raw-active context:
  `GCLOUD_CTX_NO_GLOBAL_SWITCH is set: refusing to change impersonation of the active context "NAME" (it rewrites the live ADC shared by every shell); target a non-active context with --context NAME, then use eval "$(gcloud-ctx env NAME)" to use it in this shell only`
- `impersonate` / `impersonate --clear` on a context whose snapshot the live
  ADC path links to:
  `GCLOUD_CTX_NO_GLOBAL_SWITCH is set: refusing to change impersonation of "NAME" (the live ADC file is a link to its stored snapshot, so the change would reach every shell)`

`refresh` exists because ADC snapshots are file copies of refresh tokens: when
the underlying token dies (Workspace re-auth policy, revocation, password
change), every snapshot copied from it dies at once. `refresh [NAME]` shells
out to `gcloud auth application-default login`, updates NAME's snapshot
(swapping only `source_credentials` when the snapshot is impersonated, so the
target/delegates/quota project survive), rebuilds every other context's
snapshot derived from the same account, and reinstalls the active context's
snapshot as the live ADC (login leaves a plain user credential there, which is
wrong when the active context impersonates). The gcloud CLI's own token store
(`credentials.db`) is separate and shared per account; `gcloud auth login`
remains the fix for that side.

The login is interactive (browser hand-off, prompts, or a pasted code with
`--no-launch-browser`/`--no-browser`), so `refresh` refuses to run when stdin is
not a terminal — otherwise an agent or script running it just hangs. The check
comes right after NAME is resolved (read-only; a missing context still exits 3)
and before gcloud is started or any file is touched; nothing at all is printed
except the error, and the exit code is 4:
`refresh needs an interactive terminal (stdin is not a TTY): it runs 'gcloud auth application-default login', which waits for a browser login; ask the user to run 'gcloud-ctx refresh NAME [FLAGS]' in their own terminal`
(NAME resolved, the forwarded login flags appended).

Subcommand names (`create`, `show`, `impersonate`, `adc`, `env`, `refresh`, `completion`, and cobra's
own auto-generated `help`) shadow context names at the root level (a config literally
named `show` must be switched to via `gcloud-ctx show`… it can't; document this as a
known limitation — such names are unlikely given gcloud's name charset).

### Output conventions

- stdout is reserved for machine-consumable data: the list, `-c` output, `show` body.
- All status lines, hints, warnings, errors go to **stderr**. Errors are prefixed
  `error: `; the exit code says what kind of failure it was (below).
- Every string that came from a file — INI property values, `active_config`,
  and anything read out of ADC JSON (credential type, impersonation target,
  account) — is passed through `sanitize` before display, which strips C0
  controls (U+0000–U+001F), DEL (U+007F) and C1 controls (U+0080–U+009F,
  including the single-rune CSI U+009B) and turns invalid UTF-8 into U+FFFD.
  Strings embedded with Go's `%q` are already escaped. Property writes reject
  the same runes, and invalid UTF-8, up front (`invalid property value ...:
  contains control character U+XXXX` / `...: not valid UTF-8`); both checks
  operate on runes, so legitimate non-ASCII text is untouched.
- Colors (active context: yellow + bold) only when stdout is a TTY; suppressed by
  `NO_COLOR` (any non-empty value, per no-color.org — color only, keep bold);
  `FORCE_COLOR` re-enables.
- Interactive picker: bare invocation + stdin/stdout both TTYs +
  `GCLOUD_CTX_IGNORE_FZF` unset + no `-o json` → `github.com/ktr0731/go-fuzzyfinder`
  picker with a preview pane (account/project/impersonation). Cancel → silent
  exit, code 130. Non-TTY or env set → plain sorted list, one name per line.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success |
| 1 | any other failure (usage errors, invalid names, refusing to delete the active context, I/O errors, a multi-name `-d` in which any name failed, …) |
| 3 | the named context/configuration does not exist (`configuration "NAME" does not exist`) — switch, `-` to a stale previous, `show`, `env`, `adc save`, `impersonate --context`, `refresh`, rename's OLD, single-name `-d` |
| 4 | refused by a safety guard before anything was written: `GCLOUD_CTX_NO_GLOBAL_SWITCH`, or `refresh` without an interactive terminal |
| 130 | interactive picker cancelled |

Codes are derived from typed errors (`gcloud.ErrNotExist` via
`gcloud.NotExistError`, the CLI's refusal error), never by matching message
text. An invalid name (`Foo_Bar`) is a usage error (1), not "does not
exist". A multi-name `-d` stays 1 whenever any name fails, since the names
may have failed for different reasons; a single-name `-d` keeps its cause's
code.

### JSON output (`-o json`)

`-o`/`--output` takes `text` (the default; output is byte-for-byte what it
was before the flag existed) or `json`; anything else — an explicitly empty
value included (`--output=`, or `--output "$UNSET"` in a script), which does
not fall back to text — is
`unsupported output format "X" (supported: text, json)` (exit 1). JSON is
supported by `show` and by listing; on the root command any other form
(`NAME`, `-`, `-c`, `-d`, `-u`, `NEW=OLD`) is refused with
`--output json is only supported when listing ('gcloud-ctx [-l] -o json') and by 'gcloud-ctx show -o json'`
rather than silently ignoring the flag while performing a mutation. JSON is
2-space indented with a trailing newline, on stdout; warnings still go to
stderr. Conventions shared by both schemas: keys are always present (stable
schema); an unset value is `null`, never the text form's `-`; arrays are
`[]` when empty; string values are sanitized exactly like the text form;
credential material is never included.

The list form (`gcloud-ctx -o json` and `gcloud-ctx -l -o json` are
identical — JSON is already the "long" form, and it never launches the
picker) is an array, `[]` when there are no contexts, of the `-l` columns:

```json
[
  {
    "name": "work",
    "active": true,
    "account": "a@example.com",
    "project": "proj-a",
    "impersonation_target": "sa@proj.iam.gserviceaccount.com",
    "has_stored_adc": true,
    "parse_error": false
  }
]
```

`active` is the effective (env-var aware) active context, as in `-l`.
`parse_error: true` replaces the `<parse error>` marker; `account`, `project`
and `impersonation_target` are then `null`.

`show -o json` is one object carrying everything the text form shows, plus
`active`:

```json
{
  "name": "work",
  "active": true,
  "account": "a@example.com",
  "project": "proj-a",
  "region": "asia-northeast1",
  "zone": null,
  "impersonation_target": "sa@proj.iam.gserviceaccount.com",
  "delegates": ["d1@proj.iam.gserviceaccount.com"],
  "stored_adc": {
    "state": "present",
    "type": "impersonated_service_account",
    "impersonation_target": "sa@proj.iam.gserviceaccount.com"
  },
  "live_adc": "matches_stored"
}
```

- `stored_adc.state`: `none` | `unparseable` | `present`. `type` is the
  snapshot's credential type when present (else `null`);
  `impersonation_target` is the SA parsed from an impersonated snapshot's URL
  (else `null`).
- `live_adc`: `not_present` | `matches_stored` | `differs_from_stored` (byte
  compare), or `null` when there is no parseable stored snapshot to compare
  against (the text form prints no `Live ADC:` line then either).
- `NONE`: `name` `"NONE"`, every property `null`, `delegates` `[]`,
  `stored_adc.state` `none`, `live_adc` `null`.
- A missing context prints nothing on stdout and exits 3.

## gcloud interop (facts verified against Cloud SDK 575 source)

- **Config dir resolution** (match `config.py:_GetGlobalConfigDir` exactly):
  `$CLOUDSDK_CONFIG` if set; else Windows: `%APPDATA%\gcloud` (fallback
  `%SystemDrive%\gcloud`); else `$HOME/.config/gcloud` via `os.UserHomeDir()`.
  **Do not honor `XDG_CONFIG_HOME`** — real gcloud ignores it.
- **Config name rules**: `^[a-z][-a-z0-9]*$`. The only reserved name is the literal
  `NONE` — a virtual, file-less, read-only configuration. Switching **to** `NONE` is
  legal (that's `--unset`); creating/renaming to it is not, and property writes while
  it's active must be refused.
- **Active config**: `active_config` file contains the bare name, **no trailing
  newline**. Effective active resolution order: `CLOUDSDK_ACTIVE_CONFIG_NAME` env var
  > `active_config` file (we have no `--configuration` flag). The env var may name a
  config with no backing file — treat as valid, not corruption.
- **Switch = write `active_config` + touch `config_sentinel`** (empty write; its
  mtime tells IDE plugins/credential helpers to re-read config). No locking needed —
  gcloud itself does a plain overwrite.
- **Delete/rename guard**: refuse when the target is the active config, checked
  against **both** the raw `active_config` file **and** the effective (env-var)
  active name — same double check as gcloud.
- **Config INI files**: parse/write with `gopkg.in/ini.v1`, always
  load-whole-file → mutate key → save-whole-file, so unknown sections/keys written by
  gcloud or other tools survive round trips (golden-file test required). An empty
  (0-byte) file is a valid, brand-new configuration. Relevant keys:
  `core.account`, `core.project`, `compute.region`, `compute.zone`,
  `auth.impersonate_service_account`. Every parse in the package goes through one
  shared `ini.LoadOptions` (`IgnoreInlineComment: true`,
  `AllowPythonMultilineValues: true`): a `#`/`;` inside a value must survive a
  round trip rather than being truncated there, and a configparser-style indented
  continuation line (written by gcloud or another tool) must parse instead of
  erroring out. Known non-goal: `ini.v1` unconditionally strips a value's
  surrounding double quotes on parse with no cheap way to tell `key = "v"` apart
  from `key = v` afterward, so that quoting is not preserved on round trip.
- **Never shell out to `gcloud config set`** — it refuses to write unrelated
  properties when the active account lacks cached credentials. Write INI directly.

## ADC management

Paths: live ADC = `<configdir>/application_default_credentials.json`. gcloud-ctx's
own state lives in `<configdir>/gcloud-ctx/`:

```
<configdir>/gcloud-ctx/previous          # previous context name (for `gcloud-ctx -`)
<configdir>/gcloud-ctx/adc/<name>.json   # stored ADC per context
```

Keeping state inside the gcloud config dir means `CLOUDSDK_CONFIG` sandboxing
(tests!) isolates everything, and state is naturally scoped per config dir.

### Switch semantics (explicit, no magic)

On `gcloud-ctx <NAME>`, ADC handling is staged and committed around
`active_config` rather than interleaved with it, so a late failure can be reported
precisely instead of leaving ADC and `active_config` in an unreported
inconsistent state:

1. Validate name; require `configurations/config_<NAME>` to exist (except `NONE`,
   which is always a legal target and never has a stored ADC — see below — so it
   naturally skips ADC handling entirely and never prints the no-stored-ADC hint).
   A missing configuration is `configuration "NAME" does not exist` (exit 3).
   Then, if `GCLOUD_CTX_NO_GLOBAL_SWITCH` is set, refuse (exit 4) — everything
   so far was read-only, so a refused switch has written nothing.
2. Read the raw `active_config` value as OLD; if OLD ≠ NAME write OLD to `previous`.
3. If `gcloud-ctx/adc/<NAME>.json` exists, load and parse it. If it parses as one of
   the known ADC credential types, **stage** it: write a temp file in the same
   directory as the live ADC, mode 0600, without installing it yet. A staging
   failure (disk full, permissions) surfaces here, before `active_config` has been
   touched at all, so the switch itself is refused rather than half-completed.
4. Activate NAME: write `active_config` = NAME (exact bytes), touch
   `config_sentinel`. If this fails, remove the staged file (if any) and return the
   error — nothing was committed.
5. Commit, based on what step 3 found:
   - A staged file → immediately before the rename (read-only), note whether
     the current live ADC file exists and is byte-identical to **no** stored
     snapshot (any `gcloud-ctx/adc/<name>.json`, the target's included) — i.e.
     whether its contents exist nowhere else. A snapshot that is the same
     file as the live ADC (the live path links to it) doesn't count: it is the
     file about to be replaced, not a surviving copy. Only regular files are
     read, so a FIFO or other special file can't block the switch here. The check sits right at the
     rename, not back in step 3, so it describes the file actually being
     replaced (a login that finished in another shell earlier in this switch
     is still caught). Best effort: if the live file or the snapshot directory
     can't be read it's treated as "not at risk" rather than failing the
     switch, and with no lock a write landing between this read and the rename
     goes undetected. Then rename the staged file into place (resolving a
     live-ADC symlink target the same way `adc.Install` does). If this rename
     fails, `active_config` has
     already moved: report it explicitly as `switched to "NAME" but live ADC still
     belongs to the previous context: ...` rather than a generic error. If the
     rename succeeded and the check above found the replaced live ADC matched no
     snapshot, warn (stderr, before the confirmation line; the switch still
     succeeds): `warning: the previous live ADC matched no stored snapshot and
     was overwritten by "NAME"'s; it was not saved anywhere (run 'gcloud-ctx
     adc save' before switching to keep it)`. Nothing is saved on the user's
     behalf — the no-automatic-snapshotting rule below still holds. The
     warning never fires when no snapshot is installed (unparseable or no
     stored ADC, `NONE`), since the live file is left alone then.
   - A stored ADC that didn't parse as a known type → the switch still completes;
     print a warning instead of an error (`stored ADC for "NAME" is unparseable;
     live ADC unchanged (re-create it with gcloud-ctx adc save)`) and leave the live
     ADC file untouched.
   - No stored ADC at all (and NAME isn't `NONE`) → print the hint
     (`ADC unchanged (no stored ADC for "NAME"; run 'gcloud-ctx adc save')`).
6. Warnings (stderr): `CLOUDSDK_ACTIVE_CONFIG_NAME` set → the switch is shadowed for
   this shell; `GOOGLE_APPLICATION_CREDENTIALS` set → live ADC file is ignored by
   libraries.
7. `Switched to context "NAME".` to stderr.

There is **no automatic ADC snapshotting** — `gcloud-ctx adc save` is the explicit
way to bind the current live ADC to a context. Predictability over magic.

ADC files are credentials: always mode 0600, atomic rename-into-place, never log
contents. `adc save` refuses if the live ADC file doesn't exist, doesn't parse as
JSON, or parses to a credential type gcloud-ctx doesn't recognize (i.e. not one of
the types gcloud itself writes) — a stored snapshot is guaranteed to later be
installable and, if wrapped, unwrappable.

### Impersonation

`gcloud-ctx impersonate SA@… [--delegates d1,d2] [--quota-project P] [--context NAME]`
(target context defaults to current; `NONE` refused; the target SA and every
delegate are validated against a strict service-account-email regex:
`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.gserviceaccount\.com$` — tight enough to reject
`/`, `:`, `?`, `#`, spaces, and newlines from ever reaching the INI file or an
impersonation URL; with `GCLOUD_CTX_NO_GLOBAL_SWITCH` set, both `impersonate`
and `--clear` are refused, after that validation and before any read of base
credentials or any write, when NAME is the raw `active_config` value — the
case in which they rewrite the live ADC):

1. Determine **base credentials**: the context's stored ADC if present, else the
   live ADC (with a stderr notice — `using current live ADC (account ...) as base
   credentials for context "NAME"` — since falling back to the live ADC means
   borrowing whatever is currently active, which may not be NAME itself, most
   notably with `impersonate --context OTHER`). If it's `impersonated_service_account`,
   unwrap `source_credentials`. Accepted base types: `authorized_user`,
   `service_account`, `external_account_authorized_user`. Anything else (or no ADC
   at all) → error telling the user to run `gcloud auth application-default login`
   first.
2. Synthesize the impersonated ADC JSON — exactly what gcloud writes:

```json
{
  "delegates": [],
  "service_account_impersonation_url": "https://iamcredentials.{universe_domain}/v1/projects/-/serviceAccounts/{SA}:generateAccessToken",
  "source_credentials": { …base credential object… },
  "type": "impersonated_service_account"
}
```

   `universe_domain` from the base credential (default `googleapis.com`); delegates
   from `--delegates` (order = chain toward target); `quota_project_id` top-level if
   `--quota-project` given. Serialize with sorted keys, 2-space indent (match
   gcloud's `json.dumps(sort_keys=True, indent=2)`).
3. **ADC moves first**: save to `gcloud-ctx/adc/<name>.json`, then — if the context
   is the raw-active one — install it live too (atomic, 0600). Only once both of
   those succeed is `auth.impersonate_service_account` written, as a single
   gcloud-native comma chain with delegates first and the target last
   (`d1,d2,SA`, matching gcloud's own `ParseImpersonationAccounts` encoding — a
   property with no delegates is just the bare target SA). Writing the property
   last means a failure there is reported as `ADC updated for "NAME" but the
   gcloud property was not set: ...` — the caller learns ADC already moved even
   though the gcloud-native switch didn't. `show` and the `-l` table split the raw
   property back into target + delegates for display (inverse of the join).
4. `--clear`: if the stored ADC is `impersonated_service_account`, unwrap it back to
   `source_credentials`, save it, and install live if the context is raw-active.
   Independently of that stored-snapshot path, if NAME *is* the raw-active context,
   the live ADC file is read directly and unwrapped too if it's
   `impersonated_service_account` — this covers the live ADC actually impersonating
   even when there's no stored snapshot reflecting that (or gcloud-ctx's own store
   doesn't know about it); failures on this best-effort path are a warning, not a
   hard error, since the INI property still needs to be cleared regardless of what
   the live ADC file contains. Only after ADC handling completes is
   `auth.impersonate_service_account` deleted (drop the `[auth]` section if it
   becomes empty) — again ADC-then-property ordering, with a matching `ADC updated
   for "NAME" but the gcloud property was not cleared: ...` error if that last step
   fails.

Note: `roles/iam.serviceAccountTokenCreator` on the target SA is required at token
time; gcloud-ctx does not preflight (no network at switch time) — `show` displays the
target so failures are diagnosable.

### Other commands

- `create`: validate name, refuse existing/`NONE`; write INI directly with the given
  properties; activate by default (mirrors `gcloud config configurations create`),
  `--no-activate` to skip. Does not touch ADC (hint at `impersonate`/`adc save`).
  With `GCLOUD_CTX_NO_GLOBAL_SWITCH` set, an activating create is refused after
  every read-only precondition (valid name, valid property values, no existing
  context of that name — those errors keep exit 1 rather than being masked by
  the refusal's exit 4) and before the config file is written (so a refusal never
  leaves a created-but-not-activated context behind); `--no-activate` is allowed.
- `rename NEW=OLD` (`.` for OLD means the current effective context): refuse if NEW
  exists/invalid, or OLD doesn't exist/is `NONE`. Unlike gcloud's own
  `configurations rename`, renaming the *active* configuration is allowed rather
  than refused: `os.Rename` the config file first, then — if OLD was the raw
  `active_config` value — rewrite `active_config` to NEW and touch
  `config_sentinel`, so the active configuration stays coherent throughout; the
  confirmation message says so explicitly (`... renamed to ... (active).`). If
  `CLOUDSDK_ACTIVE_CONFIG_NAME` still names OLD, warn that this shell's active
  context won't follow the rename until the env var is updated (rename has no way
  to fix up the calling shell's environment). Also move `adc/<old>.json` if
  present, and rewrite `previous` if it pointed at OLD.
- `delete`: refuse active (both checks) and `NONE`; remove config file and
  `adc/<name>.json`; clear `previous` if it pointed at the deleted name. No
  confirmation prompt (kubectx behavior); message per deleted name to stderr.
- `show [NAME]`: account, project, region, zone, impersonation target and delegates
  (split from the INI property's comma chain), stored-ADC type + impersonation
  target parsed from the URL, whether live ADC == stored ADC (byte compare), plus
  the env-var warnings from switch. `-o json` emits the same as one object (see
  "JSON output"), plus whether the context is active.

## Code layout

```
main.go                 # thin: version vars (ldflags), cli.Execute()
internal/cli/           # cobra commands; root implements the kubectx grammar
internal/gcloud/        # config dir resolution, named-config store (list/active/
                        # activate/create/rename/delete), INI property access
internal/adc/           # ADC file model: read/type-sniff/synthesize impersonated/
                        # unwrap/atomic 0600 install
internal/store/         # gcloud-ctx state: previous file, per-context ADC store
internal/ui/            # color handling (NO_COLOR/FORCE_COLOR/TTY), fuzzy picker
```

Fixture INI/ADC files and golden outputs live next to the package that owns them
(`internal/gcloud/testdata/`, `internal/adc/testdata/`), not in a shared root
`testdata/` — there is no root `testdata/` directory.

Module `github.com/sakajunquality/gcloud-ctx`, `go 1.27` (no `toolchain` directive).
Dependencies: `spf13/cobra`, `gopkg.in/ini.v1`, `ktr0731/go-fuzzyfinder` (pinned
tags). No Viper, no mocking frameworks, no bubbletea.

Shell completion: cobra-generated; root `ValidArgsFunction` completes context names
by reading the config dir (shared code path with `list`).

## Testing

- Table-driven unit tests: name validation, config-dir resolution (env permutations),
  ADC type sniffing/synthesis/unwrap (golden JSON), impersonation URL build/parse.
- Filesystem tests: `t.TempDir()` as `CLOUDSDK_CONFIG` with fixture trees; full
  switch/rename/delete/impersonate/adc-save flows through the cobra root command;
  assert file contents, 0600 modes (skip perm asserts on Windows), sentinel mtime
  bump, `previous` bookkeeping.
- Golden-file round trip: INI with unknown sections/comments survives a property
  write.
- Guard refusals assert that no file under the config dir was added, removed or
  rewritten (content + mtime); exit codes are asserted through `exitCode` on the
  error the cobra root returns; text output of `show`/`-l` is pinned byte for
  byte. `refresh` tests stub both `adcLoginRun` and `stdinIsTerminal` (test
  stdin is a buffer, never a terminal).
- CI runs `go test -race ./...` on ubuntu/macos/windows.

## Release & OSS

- Apache-2.0 (gcloud-ecosystem convention, patent grant; same as kubectx).
- GoReleaser: darwin/linux/windows × amd64/arm64, `CGO_ENABLED=0`,
  `-s -w -X main.version={{.Version}} …`, tar.gz (zip on Windows), checksums.
  Homebrew distribution is deliberately deferred: when it lands, use a
  `homebrew_casks` entry (not the deprecated `brews`) pushed to a
  `sakajunquality/homebrew-tap` repo with a PAT secret.
- SBOMs: GoReleaser's `sboms` step runs syft over each archive and attaches an
  SPDX JSON SBOM (`<archive>.sbom.json`, also listed in `checksums.txt`) to the
  release. syft is installed in `release.yml` at a pinned version.
- GitHub Actions: every action is pinned to a full commit SHA with a trailing
  `# vX.Y.Z` comment. `ci.yml` (test matrix, golangci-lint with a version
  pinned to match `golangci-lint-action`'s major, `govulncheck ./...` via
  `go run golang.org/x/vuln/cmd/govulncheck@<pinned>` on the `go.mod` Go
  version, and a `goreleaser check` job), `release.yml` (goreleaser on `v*`
  tags, goreleaser version pinned to a `~> vX.Y` constraint rather than
  `latest`; job permissions `contents: write`, `id-token: write`,
  `attestations: write`, workflow default `contents: read`).
- Provenance: after GoReleaser publishes, `actions/attest-build-provenance`
  creates a Sigstore-signed SLSA build provenance attestation covering every
  release archive and `checksums.txt`. Users verify with
  `gh attestation verify <file> --repo sakajunquality/gcloud-ctx` (documented
  in README's Install section).
- `SECURITY.md`: supported versions (latest release only), private reporting via
  GitHub private vulnerability reporting, scope (ADC credential files, gcloud
  config writes), and how to verify release artifacts.
- The README's Agent Skill install snippet fetches `SKILL.md` from a pinned
  release tag (`VERSION=vX.Y.Z`), not `main`: the skill instructs an agent that
  handles credentials, so it must match the installed binary.
- README: pitch → install (`go install`, GitHub Releases binaries) → usage
  block → "how it works"
  (local file ops only; what gets touched and what never does) → impersonation
  walkthrough → env vars (`CLOUDSDK_CONFIG`, `CLOUDSDK_ACTIVE_CONFIG_NAME`,
  `GOOGLE_APPLICATION_CREDENTIALS`, `GCLOUD_CTX_IGNORE_FZF`, `NO_COLOR`,
  `FORCE_COLOR`) → comparison with prior art (verified against each repo, not
  assumed) → license. Suggest `alias gctx=gcloud-ctx`.
