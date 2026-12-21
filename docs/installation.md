# Installation & setup guide

This guide covers three things:

1. [Installing the `bitbucket-cli` binary](#1-install-the-cli)
2. [Enabling shell completion](#2-enable-shell-completion)
3. [Installing & updating the companion `bitbucket` Skill](#3-install-the-companion-skill)

---

## 1. Install the CLI

**npm is the recommended way to install** — it downloads the prebuilt binary
for your platform, verifies its checksum, and keeps upgrades a single
`npm update -g` away. The *Other methods* below are alternatives.

### npm (recommended)

```bash
npm install -g @angelmsger/bitbucket-cli
```

Installing downloads the prebuilt binary for your platform from the matching
GitHub Release and verifies its SHA-256 checksum. If your npm setup disables
install scripts (`--ignore-scripts`, some pnpm setups), the binary is fetched
on first run instead.

### Other methods

Prefer not to use npm? Any of these also work.

#### go install

```bash
go install github.com/angelmsger/bitbucket-cli/cmd/bitbucket-cli@latest
```

Installs into `go env GOBIN` (or `$GOPATH/bin`). Requires Go 1.24+.

#### Prebuilt binary

Download the binary for your platform from the
[Releases page](https://github.com/AngelMsger/bitbucket-cli/releases), verify
it against `checksums.txt`, then put it on your `PATH`.

On macOS/Linux:

```bash
chmod +x bitbucket-cli-* && mv bitbucket-cli-* /usr/local/bin/bitbucket-cli
```

On Windows PowerShell, download `bitbucket-cli-windows-amd64.exe` (or
`windows-arm64.exe`) together with `checksums.txt`, then:

```powershell
$asset = "bitbucket-cli-windows-amd64.exe"
$checksumLine = Get-Content .\checksums.txt | Where-Object { $_ -match "\s+$([regex]::Escape($asset))$" } | Select-Object -First 1
if (-not $checksumLine) { throw "No checksum found for $asset" }
$expected = ($checksumLine -split '\s+')[0].ToLowerInvariant()
$actual = (Get-FileHash ".\$asset" -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actual -ne $expected) { throw "SHA-256 mismatch for $asset" }
$binDir = Join-Path $HOME "bin"
New-Item -ItemType Directory -Force $binDir | Out-Null
Move-Item ".\$asset" (Join-Path $binDir "bitbucket-cli.exe")
[Environment]::SetEnvironmentVariable("Path", ([Environment]::GetEnvironmentVariable("Path", "User") + ";$binDir"), "User")
```

Open a new PowerShell window after changing `PATH`.

#### From source

```bash
git clone https://github.com/AngelMsger/bitbucket-cli.git && cd bitbucket-cli
make install        # builds and installs into `go env GOBIN` or $GOPATH/bin
```

`make install` prints the install path. Make sure that directory is on your
`PATH`:

```bash
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc   # or ~/.bashrc
```

Other build targets: `make build` (to `./bin/`), `make cross` (every platform
into `./dist/`).

### First-time configuration

```bash
bitbucket-cli config init --pretty   # interactive TUI: server URL, flavor, credentials
bitbucket-cli doctor                 # verify configuration and connectivity
bitbucket-cli workspace list         # discover the workspaces / projects you can see
```

For headless setup in PowerShell, environment variables use `$env:` syntax:

```powershell
$env:BITBUCKET_SERVER = "https://api.bitbucket.org"
$env:BITBUCKET_USERNAME = "alice@example.com"
$env:BITBUCKET_API_TOKEN = "<api-token>"
bitbucket-cli doctor
```

The `--pretty` flag opts into a `huh`-based TUI with arrow-key selection,
masked password input, and Shift-Tab back-navigation. Without it,
`config init` runs as a plain line-by-line wizard — keep that form for
scripted setup, dotfiles bootstrap, and non-TTY environments where a TUI
cannot render.

When the server URL points at Bitbucket Cloud (`api.bitbucket.org`,
`bitbucket.org`, or any `*.bitbucket.org` subdomain), the wizard defaults the
auth scheme to **basic** and asks for your Atlassian email plus an API token
from
[id.atlassian.com](https://id.atlassian.com/manage-profile/security/api-tokens).
Atlassian API tokens (and App Passwords) authenticate over HTTP Basic; if you
have a Workspace / Repository / Project Access Token instead, pick **pat**
(Bearer) at the scheme prompt. Data Center / Server defaults to **pat** for
HTTP Access Tokens.

By default, `pr create` adds the target repository's effective default
reviewers when `--reviewer` is omitted, as the Bitbucket web UI does. To create
PRs without them unless reviewers are passed explicitly, add this to
`config.yaml`:

```yaml
defaults:
  skip_default_reviewers: true
```

The environment equivalent is `BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true`. For
one invocation, `--default-reviewers=false` skips the lookup and
`--default-reviewers=true` adds them despite either persistent setting.

---

## 2. Enable shell completion

`bitbucket-cli` completes subcommands and enum flag values (`--format`,
`--flavor`, `--state`, `--role`, `--scope`, `--strategy`, …).

The CLI ships the completion *logic*, but every shell needs the completion
*script* loaded once. Pick your shell below.

### bash

```bash
# try it in the current shell
source <(bitbucket-cli completion bash)

# make it permanent (Linux)
bitbucket-cli completion bash | sudo tee /etc/bash_completion.d/bitbucket-cli >/dev/null

# make it permanent (macOS, Homebrew bash-completion)
bitbucket-cli completion bash > "$(brew --prefix)/etc/bash_completion.d/bitbucket-cli"
```

bash needs the `bash-completion` package installed and sourced from your
`~/.bashrc`.

### zsh

```bash
# ensure compinit runs — add this to ~/.zshrc if it is not there already:
#   autoload -Uz compinit && compinit

# install the completion into a directory on $fpath
bitbucket-cli completion zsh > "${fpath[1]}/_bitbucket-cli"
```

Open a new shell afterwards. If completions still do not appear, run
`rm -f ~/.zcompdump*` and start a new shell.

### fish

```bash
bitbucket-cli completion fish > ~/.config/fish/completions/bitbucket-cli.fish
```

### PowerShell

```powershell
# current session
bitbucket-cli completion powershell | Out-String | Invoke-Expression

# persistent — append to your profile
bitbucket-cli completion powershell >> $PROFILE
```

Run `bitbucket-cli completion --help` for the authoritative per-shell notes.

### Verifying

After loading the script, type `bitbucket-cli pr get x --scope ` and press
`<TAB>` — you should see `summary full diff commits activity`.

---

## 3. Install the companion Skill

The `bitbucket` Skill teaches a coding agent — **Claude Code**, **Codex**, **Cursor**, **Agents** (shared), **Gemini CLI**, **GitHub Copilot**, **OpenCode**, **Continue**, **Windsurf**, **Grok Build**, **Pi**, **Kilo Code**, and **Roo Code** —
how to drive this CLI. It is **embedded in the `bitbucket-cli` binary**, so
whichever way you installed the CLI — npm, `go install`, a prebuilt binary —
you already have a version-matched copy of the Skill.

### Recommended: `bitbucket-cli skill install`

With no flags, `skill install` **probes for installed agents** and installs
the Skill into every one it finds:

```bash
bitbucket-cli skill install              # auto-detect; install for each agent found
bitbucket-cli skill install --agent codex          # only Codex
bitbucket-cli skill install --agent cursor,agents,gemini
bitbucket-cli skill install --project    # project dirs instead of $HOME
bitbucket-cli skill install --dir <path> # explicit base -> <path>/bitbucket

bitbucket-cli skill path                 # show every agent's location + status
bitbucket-cli skill show                 # print SKILL.md to stdout
```

Install locations per agent:

| Agent | Global (default) | Project (`--project`) |
|-------|------------------|-----------------------|
| Claude Code | `~/.claude/skills/bitbucket` | `./.claude/skills/bitbucket` |
| Codex | `~/.codex/skills/bitbucket` | `./.agents/skills/bitbucket` |
| Cursor | `~/.cursor/skills/bitbucket` | `./.cursor/skills/bitbucket` |
| Agents (shared) | `~/.agents/skills/bitbucket` | `./.agents/skills/bitbucket` |
| Gemini CLI | `~/.gemini/skills/bitbucket` | `./.gemini/skills/bitbucket` |
| GitHub Copilot | `~/.copilot/skills/bitbucket` | `./.agents/skills/bitbucket` |
| OpenCode | `~/.config/opencode/skills/bitbucket` | `./.opencode/skills/bitbucket` |
| Continue | `~/.continue/skills/bitbucket` | `./.continue/skills/bitbucket` |
| Windsurf | `~/.codeium/windsurf/skills/bitbucket` | `./.windsurf/skills/bitbucket` |
| Grok Build | `~/.grok/skills/bitbucket` | `./.grok/skills/bitbucket` |
| Pi | `~/.pi/agent/skills/bitbucket` | `./.pi/skills/bitbucket` |
| Kilo Code | `~/.kilocode/skills/bitbucket` | `./.kilocode/skills/bitbucket` |
| Roo Code | `~/.roo/skills/bitbucket` | `./.roo/skills/bitbucket` |

Auto-detection looks for each agent's home or project marker (`~/.claude`, `~/.codex`, `~/.cursor`, `~/.agents`, `~/.gemini`, `~/.copilot`, `~/.config/opencode`, `~/.continue`, `~/.codeium/windsurf`, `~/.grok`, `~/.pi`, `~/.kilocode`, `~/.roo`, and the matching project dirs). If nothing is detected, pass `--agent` or `--dir` explicitly.

The matching Skill ships inside the binary, but a deployed copy is not replaced
by the package manager. After every CLI upgrade, run `bitbucket-cli skill
install`, then reload the agent context. `bitbucket-cli skill status` compares
the loaded, installed, and embedded versions and reports the next steps when
they differ.

### Alternative: the `skills` CLI

If you manage agent skills with the [`skills` tool](https://github.com/vercel-labs/skills)
(`npx skills`), you can install the Skill straight from the repository:

```bash
npx skills add AngelMsger/bitbucket-cli --skill bitbucket          # this project
npx skills add AngelMsger/bitbucket-cli --skill bitbucket -g       # all projects
npx skills add ./skills/bitbucket                                  # local checkout
npx skills update bitbucket                                        # refresh later
```

Useful flags: `-a claude-code` targets a specific agent, `-y` runs
non-interactively, `--list` previews a repo's skills.

> **Maintainers:** bump `version:` in `skills/bitbucket/SKILL.md` on every
> change to the Skill or its `references/`, so both `bitbucket-cli skill show`
> and `npx skills update` report the new version.

### Combining project and tool guidance

This Skill supplies the generic Bitbucket review and publication workflow.
Repository or team Skills supply their architecture, coding, and release rules;
read both when applicable. Installing either Skill does not execute or load the
other. Keep local standards in their owning repository instead of copying them
into this companion Skill.

### Removing the Skill

```bash
bitbucket-cli skill uninstall          # auto-detect; remove from each agent found
bitbucket-cli skill uninstall --agent codex
bitbucket-cli skill uninstall --dir <path>
npx skills remove bitbucket            # if installed via the skills CLI
```

`skill uninstall` takes the same `--agent` / `--project` / `--dir` flags as
`skill install`; removing a Skill that is not installed is a no-op.

## Team distribution and personal login

Distribute service settings separately from each member's credentials. An installer
can write a named context without a network connection or access to the keychain:

```bash
bitbucket-cli config set-context team \
  --base-url https://service.example.com/deploy --flavor datacenter \
  --auth-scheme pat --activate

# The member completes personal authentication in a terminal.
bitbucket-cli --use-context team auth guide
bitbucket-cli --use-context team auth login
```

`config set-context <name>` resolves **flags > environment > `.env` > the named
target context > defaults**. It ignores personal environment fields and secrets,
including secret-based scheme inference. It never verifies connectivity, reads or
writes the keychain, or changes another context's values or shared defaults.
Existing usernames remain unchanged. The first context becomes current;
subsequent calls change the current context only with `--activate`.

Identical presets do not rewrite the file. Conflicting non-empty service fields
return `CONFIG_CONTEXT_CONFLICT` with a `details` object containing each field's
`before` and `after` values. Inspect those differences, then use `--overwrite`
to update the supplied service fields, or use another context name. Unspecified
fields are retained. `--dry-run` uses the same merge and conflict checks and
returns the proposed changes without writing anything; use `--overwrite
--dry-run` to preview a deliberate conflicting update.

A launcher or CI environment can instead inject service settings on every run:

```bash
export BITBUCKET_SERVER=https://service.example.com/deploy
export BITBUCKET_FLAVOR=datacenter
export BITBUCKET_AUTH_SCHEME=pat
# Optional: a verified page for the team's version or an internal setup guide.
export BITBUCKET_CREDENTIAL_URL=https://help.example.com/bitbucket/credentials
bitbucket-cli auth guide
bitbucket-cli auth login
```

Exports must be sourced into the member's shell or injected by a launcher/CI;
an executed child script cannot export values back into its parent shell.
`--auth-scheme` and `--credential-url` override these variables. The optional
page is persisted as `auth.credential_url` by `config set-context` and is
**display-only**: the CLI never sends an API request or credential to it.
Service paths such as `/deploy` are retained when deriving page links.

`auth guide` works offline and emits `server`, `flavor` where applicable,
`scheme`, `credential_url`, `source`, `instructions`, `documentation_url`, and
`next_steps`. Sources are `flag`, `env`, `dotenv`, `file`, `builtin`, or `fallback`.
There is no server-version probe; navigation instructions accompany version-
dependent links.

Data Center guidance uses the common `/plugins/servlet/access-tokens/manage` page, with
avatar → Manage account → HTTP access tokens as the version-independent navigation
fallback. Cloud personal login uses basic auth with an Atlassian account email and an
API token with Bitbucket scopes; resource access tokens use `pat`. The guide does not
verify token scopes or server capabilities.

For Data Center PR writes, distinguish the account's repository rights from the
PAT's permission scope. A successful authentication check or PR read does not
prove that the token can approve or decline. Follow the companion Skill's
[PR permission recovery](../skills/bitbucket/references/pr-permissions.md) for
the permission model and use of an existing browser session for an authorized
action.

`auth login` reuses the resolved service, shows the same guide on stderr, asks
only for the missing username and the secret, and verifies authentication before
saving. It saves the username/scheme in the config and the secret in the existing
secure store; an environment-only service becomes a default context if none
exists. A later process can resolve that identity without another username
prompt. A different full service URL (including deployment path) in the selected
context fails with `CONTEXT_BASE_URL_MISMATCH` before storing a credential.

When sharing a config directory with a headless session, manage existing
keychain credentials in the desktop session that owns them. A file-only
session cannot verify removal of a keychain credential saved by an older
client. Retry failed login or logout there with the keychain unlocked.

`CREDENTIAL_SAVE_FAILED` means validation succeeded but storage failed.
`LOGIN_CONFIG_WRITE_FAILED` means the credential was stored but its config
identity could not be recorded; its details preserve the server/context/scheme
and `credential_stored: true`. Fix file access and run `auth login` again.
Configuration files are replaced atomically. Normal credential environment
variables remain transient and are never copied by `config set-context`.
Non-interactive users supply credentials through the documented environment
variables rather than piping secrets into `auth login`. `config init` retains its
edit/add/replace flow and now uses target-specific presets and the same guide.

## Reuse an existing login

After preparing a team context, point it at a login this machine already has for
the same service, under either scheme, without creating another token or
changing the active context:

```sh
bitbucket-cli --use-context team auth reuse --dry-run
bitbucket-cli --use-context team auth reuse
bitbucket-cli --use-context team whoami
```

Reuse matches the complete normalized service URL and deployment flavor (an
`auto` context counts as the flavor it detected) before any credential access;
the scheme decides precedence, not whether two contexts share a service. It looks
at contexts under the destination's scheme first, then at a login under any scheme
(`pat` or `basic`), including a secret stored for the service that no context
points at: a stored `basic` secret is paired with each username recorded on the
service, and stored secrets are used only when every context on that credential
key is this same service. A username recorded under `pat` is only a label; a
destination with a label adopts a password only for that username. A destination
with a `basic` username, and any login that still works, is kept. Credentials stay
in their native store; no secrets or environment credentials are copied. Both
source and unrelated contexts remain unchanged. Configuration or credential
changes during verification stop the write.

Checks the command did not make before (of a labelled destination, of stored
secrets, of the other scheme) run within ten seconds of the start, or the
`--timeout` when shorter, and only adopt on reliable evidence that the destination
has no working login: the keychain itself answered during this run, or a `basic`
context records no username. Otherwise the earlier answer stands, with its
`reason`. A scheme supplied by `--auth-scheme`, `BITBUCKET_AUTH_SCHEME`, `.env` or
a credential variable keeps reuse within that scheme.

Verification calls the same current-user endpoint as `whoami` and reports the
account the login acts as: `account` is the Cloud account UUID (the Atlassian
account ID without one) or the Data Center username, and `account_name` is for
display. Comments, approvals and merges made through the context belong to that
account. Two credentials of one account count as one login; the destination's
scheme is preferred.

The JSON result reports `context`, `state`, `changed`, `verified`, `dry_run`,
`next_steps` and, when a source was selected, `scheme`, `username` (for basic),
`account`, `account_name` and `source_context` (when the source is a context).
States are `available` (verified preview), `reused`, `unchanged`, or
`unavailable`. The last two do not establish successful authentication: run the
check `next_steps` names (`whoami`). No reusable login is a normal no-change
result. Network, permission and credential-store failures retain their structured
errors instead of suggesting a fresh login.

Several different verified logins return `AUTH_REUSE_AMBIGUOUS` with
`details.candidates`; discover context names with `config get-contexts`, then
repeat with `--from-context <name>`, `--from-scheme <scheme>`, or both (the stored
secret of that scheme paired with that context's username). As with native `auth
login`, updating this CLI's own settings remains available in remote read-only
mode; `--dry-run` never changes settings or credentials.

`config set-context`, `auth guide`, missing-credential errors, `doctor` and HTTP
401 errors list `auth reuse` before any sign-in step when the configuration file
shows that a stored login could apply.

Equivalent service URL overrides preserve the persisted native credential lookup
key without redirecting requests or copying secrets. Logout removes that same
entry. A different complete deployment URL cannot use the retained lookup key.


## Git authentication

An existing API login can also authenticate Git; no SSH key is required when the
server permits HTTPS Git and the token has repository read permission. Push still
requires repository write permission. Verify that your installed companion
provides `bitbucket-cli git --help`.

```sh
bitbucket-cli git -- ls-remote ssh://git@git.example.com/TEAM/repo.git
bitbucket-cli git -- clone --origin upstream ssh://git@git.example.com/TEAM/repo.git
bitbucket-cli git -- -C repo fetch upstream
```

The first command verifies actual Git reading. The original remote URL remains
in the checkout: each companion invocation resolves the repository's advertised
HTTPS clone URL and applies a temporary rewrite. Ordinary `git fetch` does not
use this bridge; use the companion or an fx version that integrates it.

Data Center PATs use Bearer authentication, including tokens without a username;
configured Basic credentials also work. Cloud API tokens use the static
`x-bitbucket-api-token-auth` Git username, while access tokens use `x-token-auth`.
The REST API identity is unchanged. Tokens remain in the companion's native
store or existing credential environment, and enter only the Git child process.
There are no token-bearing URLs, argv, helper scripts or persisted Git headers.
Tracing and interactive credential fallback are disabled on this authenticated
path. HTTPS redirects and cross-service advertised clone URLs are refused.

`--use-context` pins the account. Without an explicit selector, the current
matching service is preferred; otherwise a unique matching stored identity can
be used, without borrowing another service's environment token. Resolve an
ambiguity with `config get-contexts` and `--use-context`.

`--dry-run` resolves a public plan without running Git. For matched Bitbucket
services, read-only posture blocks
clone, fetch and push, including their local side effects; `ls-remote` remains a
read. Git arguments follow `--`; one explicit remote is required, and recursive
submodules and multi-remote operations are unsupported. Git `-c` accepts only
`core.quotepath` and `protocol.version`. `--fallback` permits
ordinary Git for an unmatched URL or missing credential, but never after a
rejected token or permission denial. Setup errors use the CLI error envelope;
once Git starts, its streams and exit status are preserved.

Protocol references: [Data Center HTTP access tokens](https://confluence.atlassian.com/bitbucketserver101/http-access-tokens-1721010667.html)
and [Cloud API tokens](https://support.atlassian.com/bitbucket-cloud/docs/using-api-tokens/).
