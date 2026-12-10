# bbflow development

This guide gives the procedures to build, check, and release bbflow, and to write a
pull request. See [AGENTS.md](../AGENTS.md) for the contributor rules. See
[SPEC.md](SPEC.md#architecture-and-build) for the architecture and
[COMMANDS.md](COMMANDS.md) for the `bbflow` commands.

## Build and run

Builds require Go 1.27.3+, Node.js 22+, and npm. The binary includes the web UI. It
does not need Go or Node.js to run.

```sh
npm --prefix web ci --ignore-scripts
make build
./bin/bbflow server start
./bin/bbflow ui
```

Run the `npm` command after you clone the repository and after each lockfile change.

| Command | Result |
| --- | --- |
| `make build` | The development binary `bin/bbflow`. It uses `~/.bbflow-dev`. It also builds the [demo tool](#demo-instance) `bin/bbflow-demo`. |
| `make release` | The production binary `bin/release/bbflow`. It uses `~/.bbflow`. |
| `make web-build` | The frontend only, in `internal/webui/dist/`. |
| `npm --prefix web run typecheck` | A TypeScript check that generates no files. |

`make build` and `make release` build the frontend before Go. Plain `go build` and
`go run` also use `~/.bbflow-dev`. In a fresh checkout, run `make web-build` before
direct `go build`, `go run`, `go test`, or `go vet` commands.

Follow these rules for the build:

- Prefer simple, standard tools. When you add a toolchain, document its setup,
  development, and validation commands in this guide.
- Commit the npm lockfile. Never commit generated files or copied vendor assets.
- Keep deployment builds compatible with `CGO_ENABLED=0`. Keep the menu code in
  macOS-specific Go files.

A running server keeps its code and embedded UI. After a change, do these steps:

1. Run `make build`.
2. Run `./bin/bbflow server restart`. Restart ends active sessions.
3. Wait for the open page to reload. The server keeps its port. If another program
   holds that port, use the newly printed URL or `bbflow ui`.

Use global `--dir` with a temporary directory for checks that must not touch your data.
See [instance directory](COMMANDS.md#instance-directory).

## Demo instance

A demo instance is an instance with simulated projects, tools, and sessions. Use it to
try a code change in the web UI without your own data. It keeps all its files in
`.bbflow-demo/` in the checkout, which Git ignores.

```sh
make build
./bin/bbflow-demo start
./bin/bbflow-demo seed
./bin/bbflow-demo clean
```

`start` and `restart` run the regular `server` commands without the variables of an
agent session. `seed` adds the data one time and prints the URL. `clean` stops the server and removes the folder. The
[demo-instance skill](../.agents/skills/demo-instance/SKILL.md) gives the full
procedure, the simulated data, and the limits. Agents load it as a project skill.
`bbflow-demo` is a developer tool in `cmd/bbflow-demo`. Releases do not include it.

## Checks

```sh
make test
make check
make race
make web-check
make skill-check
```

| Command | Check |
| --- | --- |
| `make test` | Go tests with `CGO_ENABLED=0`. `TestDemo` builds both executables, then seeds and cleans real servers. `go test -short` skips it. |
| `make check` | `go vet`, the [lint tools](#lint-tools), the goroutine rule, and a syntax check of the shell scripts. |
| `make race` | Go tests with the race detector. |
| `make web-check` | Frontend fixtures. It compiles modules into the ignored `web/dist/`. |
| `make skill-check` | Fixture checks of the project skill scripts. It needs `jq` and no network access. |

- `make test`, `make check`, and `make race` build the frontend first.
- The Checks workflow runs for each pull request and each push to `main`. Its `make`
  job runs `make -k test race check web-check skill-check` on one macOS runner. With
  `-k`, a failed target does not stop the other targets. See
  `.github/workflows/checks.yml`.
- The `checks` job of the workflow passes only when the `make` job passes. The "Protect
  main" ruleset of the GitHub repository requires the `checks` job to pass before a pull
  request can merge. It does not require the branch to be up to date with `main`. The
  run for the push to `main` checks the merged commit instead.
- A new push to a pull request cancels the run for its earlier commit.
- The race detector needs CGO for tests. Deployment builds do not need CGO.
- `make race` does not instrument `github.com/ncruces/go-sqlite3-wasm`, the Go
  translation of SQLite. The race detector does not see the memory accesses inside that
  package. The package has no goroutines and no locks. This exception cuts the CPU time
  of the race tests by about a third.
- The `cmd/bbflow` tests run the server and the CLI in subprocesses. With the race
  detector, each subprocess writes its race reports to a file. A report fails the
  package.
- The `cmd/bbflow` tests set `GORACE` for these reports. The value also removes the
  one-second sleep at the exit of each subprocess. A `GORACE` value that you set
  replaces both options.
- A `cmd/bbflow` test that starts a server runs in parallel, unless it changes the
  process environment or a package variable. Each test has its own server in a
  temporary instance directory. The test helpers find that server by the name of the
  test.
- In a new `cmd/bbflow` test that starts a server, call `t.Parallel()` first. If the
  test changes the process environment or a package variable, do not call
  `t.Parallel()`. Go does not permit `t.Setenv` in a parallel test.
- The `cmd/bbflow` tests set `BBFLOW_DIR` to a path that cannot hold an instance. Thus
  a CLI command without `--dir` cannot reach an instance of the computer. If a test
  runs a CLI command without `--dir`, set `BBFLOW_DIR` in that test with `t.Setenv`.
- A test server of `cmd/bbflow` stops after its test process is gone, as after an
  interrupt or a test timeout. Its temporary folder stays.
- A test server of `cmd/bbflow` shows `idle` after 3 seconds without application
  output. The fixtures of `internal/server` check the real delay with a simulated
  clock.
- Pseudo-terminal (PTY) tests launch interactive shells and synthetic commands. They
  need permission to create local processes and terminal devices.
- Runtime tests turn off the native macOS menu with the link-time variable
  `main.menuBar=off`, or in `TestMain`. A separate helper uses a pipe to test the
  lifecycle of the menu companion.
- Tests use temporary data directories. Stop each temporary server and agent process
  that you start for a check.
- See [validation](SPEC.md#validation) for the record of fixtures and manual checks.

### Lint tools

`make check` runs three lint tools after `go vet`. Their versions are fixed in
`tools/go.mod`, a module of its own, so that `go.mod` has only the modules of bbflow.
The first run downloads and builds the tools. It needs network access.

| Tool | Check |
| --- | --- |
| staticcheck | Bugs, unused code, and deprecated calls. `staticcheck.conf` turns off the check of the first letter of an error text. |
| exhaustive | A `switch` on a type with named constants has a case for each constant, or a `default` case. |
| nilaway | A value that can be nil is not used before a nil check. It checks the packages of bbflow without the test files. |

- Give each new ID and each new state a named type with constants, as in
  `internal/history/types.go`. Convert to `string` only at a boundary, such as a file
  path or SQL text.
- In a `switch` on a state of bbflow, list each value. Then a new value fails the check
  until each such `switch` handles it. Use `default` only when the other values need
  no action.
- When nilaway reports a use that an earlier check makes safe, first try a clear nil
  check. Otherwise add `//nolint:nilaway` with the reason, on the line or on the line
  before it.
- To change the version of a tool, run `go get -tool <package>@<version>` in `tools/`.

The goroutine rule rejects a `go` statement in `internal/server` and
`internal/runtime`. Start a goroutine there with `guard.Go`. See
[Panics](SPEC.md#panics).

## Logo

The logo source is `web/src/bbflow.svg`. It draws a lowercase "b" beside a prompt chevron
on a 32-unit viewBox, with light and dark colors. The frontend build renders the 44-pixel
menu bar PNG and the 180-pixel home screen PNG from this source.

GitHub selects README images from its own theme, so the README uses fixed-color light
and dark copies in `docs/images/`. `web/logo.test.mjs` checks that the copies keep the
shape and colors of the source.

- Keep `viewBox="0 0 32 32"`. `web/build.mjs` requires this viewBox and adds a 4-unit
  margin around it for the menu bar and home screen PNGs. `internal/webui/webui_test.go`
  samples fixed pixels that assume this viewBox.
- When you change the shape or the colors, update the copies in `docs/images/` too.
- Commit the SVG source, not the generated PNG images.

## Screenshots

The README and `GUIDE.md` show screenshots of the web UI from `docs/images/`. The
screenshots use only the dark appearance. They are the only committed PNG files. When a
change makes a screenshot incorrect, capture it again.

| File | View | Viewport |
| --- | --- | --- |
| `session.png` | An agent session in the demo project **Orbit API** | 1200 x 836 |
| `draft.png` | The demo draft **Plan release notes**, with the tool **Claude Code** | 1200 x 1000 |

To capture the screenshots again, do these steps:

1. Start a [demo instance](#demo-instance) in `/Users/Shared/bbflow-demo`, then add the
   demo data. Use a shell that is not inside an agent session.

   ```sh
   make build
   ./bin/bbflow-demo --dir /Users/Shared/bbflow-demo start
   ./bin/bbflow-demo --dir /Users/Shared/bbflow-demo seed
   ```

   The UI shows the instance path, so the path must not contain a user name. Each
   session inherits the environment of the server.
2. Open the UI in the browser view that captures the pages, with the viewport of
   `session.png`, the dark color scheme, and a device scale factor of 2. Do steps 3 to
   7 in this view, and keep these settings until step 7 ends. A second view with a
   different terminal width makes the agent draw its output again. A change of the
   scale factor can also change the terminal width. An earlier copy of the message then
   stays in the terminal.
3. In **Orbit API**, create a draft with an agent tool (such as **Antigravity**) and
   without **Use worktree**. Name it **Explain the period formula**. Start the session.
4. If the agent asks whether you trust the folder, accept.
5. Send one short question about `internal/orbit/period.go` from the message editor.
   Ask for no file changes. Wait for the answer and the status **Idle**.
6. Write a second message in the message editor. Do not send it.
7. If the terminal does not show the question, click **Earlier message** above the
   terminal. The question is then at the top of the terminal. Wait two seconds, until
   the highlight of the row is gone.
8. Open the draft **Plan release notes**. Select the tool **Claude Code**. The seed selects
   **Demo agent** for this draft.
9. Capture each view with the viewport of the table. Use the dark color scheme and a
   device scale factor of 2. Hide the scroll bars, because headless Chrome draws them
   in each scroll area. In the DevTools protocol, use `Emulation.setScrollbarsHidden`.
10. Remove the demo instance.

   ```sh
   ./bin/bbflow-demo --dir /Users/Shared/bbflow-demo clean
   ```

Before you commit a screenshot, make sure that it shows no account name, no home
folder, and no real session. The agent session uses the account of the person who
captures it, and it calls the model one time.

## Database migrations

When you change the schema or a durable data format, including stored JSON, do these
steps:

1. Add the next numbered SQL file under `internal/history/migrations/`, for example
   `009.sql`. Do not change a released migration file.
2. Increase `schemaVersion`.
3. Add a frozen schema for the previous format under `internal/history/testdata/`. Keep
   frozen schemas independent of migration code.
4. Test record preservation, skipped versions, rollback, repeated opens, and concurrent
   upgrades.
5. Update the format numbers in [SPEC.md](SPEC.md#database-upgrades). Update
   `cmd/bbflow/skill.md` when the tables change.

Scripts run inside the transaction of the migration runner. Do not include transaction
control, `VACUUM`, or version PRAGMAs. Fresh databases run the same chain from the
format 3 baseline.

The saved settings hold durable data of the CLI plugins. Follow these rules for them:

- When you make a manifest rule stricter, or add a manifest `apiVersion`, migrate the
  manifests in `settings.plugins`. One saved manifest that fails the rules stops the
  plugin features of the instance.
- When you add a built-in plugin with sessions, add a migration that adds its tool to
  `settings.tools`. The server adds no tool at a start.
- When you change the stored JSON of the settings, also update `cmd/bbflow/skill.md`.
- When you add a manifest field, add a migration, even one that changes no data. An
  earlier bbflow that opens the database drops an unknown field when it saves the
  settings. The new format makes it reject the database.
- One exception has no migration: `session.inputs` in the saved manifests and `inputs`
  in the preparations, for [launch inputs](PLUGIN.md#launch-inputs). The maintainer
  decided this while the plugin system is new and has one user. See
  [Formats](SPEC.md#formats) for the effect on an earlier bbflow.

## Pull requests

Write the title and description of a pull request (PR) for reviewers and future
maintainers who have not read the chat.

- Before you write, inspect the complete diff against the target branch. Read the
  related issues and documentation.
- Describe the final change across the whole branch, including later fixes.
- Give the PR a concrete title that names its purpose or resulting behavior.
- Use the format below. Adjust the structure and detail to the change. A small change
  can combine the first four sections into one short paragraph.
- Keep the agent additions in their own section, even in a short description. See
  [Implementation and validation](../AGENTS.md#implementation-and-validation).
- Omit raw conversation transcripts, private data, routine tool chatter, and resolved
  environment or authentication failures. Document an environment limitation only when
  it leaves validation incomplete or affects reproducibility.
- After a commit, an amendment, a rebase, or a scope change, review the full diff again.
  Update the title and body of the existing PR. Preserve accurate additions from human
  authors.
- Before you report completion, verify the published description. Confirm that the PR
  points to the expected pushed commit.

```markdown
<One or two sentences that describe the concrete change and its result.>

## Why
<The problem, its impact, and why this change is needed. Use a concrete failure or a
before/after example when it helps.>

## What changed
<The resulting behavior and scope for users or contributors. A list of edited files
alone is insufficient.>

## How
<The approach and the reasons for important choices: constraints, tradeoffs, and
decisions for future work.>

## Validation
<The checks and their results, with useful commands. Distinguish automated tests from
manual checks. Identify gaps and unverified behavior.>

## Agent additions
<Each addition that the user did not explicitly ask for, and its reason. Or "None".>
```

## Publish a release

A release has three parts: build and check the archive, publish it for a tag, and
check the installer. Publish with the Release workflow. Publish manually only when
hosted Actions is unavailable.

### Build and check the archive

Install the locked frontend dependencies. Then run the checks and create the archive.
Replace `X.Y.Z` with the release version:

```sh
npm --prefix web ci --ignore-scripts
make test
make check
make web-check
make skill-check
make release VERSION=X.Y.Z
sh scripts/smoke-release.sh "$PWD/bin/release/bbflow" X.Y.Z
make release-assets VERSION=X.Y.Z
```

- `make release` without `VERSION` reports `dev`.
- `make release-assets` requires a full version and builds macOS `arm64` with
  `CGO_ENABLED=0`.
- It writes one archive, `install.sh`, and SHA-256 `checksums.txt` to
  `bin/releases/vX.Y.Z/`. The output directory must not already exist. Git ignores it.
- The archive includes the executable, `LICENSE`, and `THIRD_PARTY_NOTICES.txt`.
- Use the patched Go version that `go.mod` requires.

The smoke check uses a temporary instance. Its server adds a menu bar icon until the
check stops it. It verifies the embedded UI and a read-only query. It stops the server
before it removes temporary files.

### Publish with the Release workflow

To publish with the Release workflow, do these steps:

1. Write the release notes in `docs/releases/X.Y.Z.md`. Link to a document of the
   repository at the tag of the release, for example
   `https://github.com/gyson/bbflow/blob/vX.Y.Z/docs/SPEC.md#release-check`. Such a
   link shows the document of that release, also after later changes.
2. Commit the source.
3. Push an annotated `vX.Y.Z` tag at that commit.

The workflow runs the checks and a native smoke check on a `macos-latest` runner. Only
after they pass does it package and publish the release with those notes.
The workflow uses the GitHub token of the repository. It does not change repository
visibility.

### Publish manually

If hosted Actions is unavailable, publish manually:

1. Run the same checks locally.
2. Verify the intended remote tag.
3. Create a release for that tag in GitHub with the release notes of the version.
4. Attach the four generated files from `bin/releases/vX.Y.Z/`.

Use either the workflow or manual publishing for a tag, not both. Never replace
published release assets or retag a published version. Publish a new version for fixes.

### Check the installer

The installer uses curl and built-in macOS tools, with optional GitHub API
authentication. Never require GitHub CLI. Keep initial installation and `bbflow update`
on the same embedded installer under `internal/install`.

Installer fixtures run under `make test` with synthetic binaries and GitHub API
responses. For a live installation check, use the installer `--dir` option with a
temporary directory. Then run the smoke check against that installed executable. Do not
test against production history.
