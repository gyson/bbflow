# bbflow CLI plugins

A CLI plugin tells bbflow how to start an agent command-line interface (CLI) and how to
use its options. This file describes the problem that plugins solve, what a plugin can
declare, the manifest format, and the commands that bbflow builds and runs from a
manifest.

Other documents cover the rest of the plugin system:

- [CLI plugins](SPEC.md#cli-plugins) in SPEC.md has the server rules: the built-in
  manifests, the storage, and the effects of an install, an update, and a removal.
- [Add a CLI plugin](GUIDE.md#add-a-cli-plugin) has the steps in the web UI.
- [Manage plugins](COMMANDS.md#manage-plugins) has the `bbflow plugin` command.

## The problem

bbflow runs each agent through its ordinary interactive CLI in a terminal. It does not
use a software development kit (SDK), an app server, or a structured output mode. A
[chat session](#chat-sessions) is the one exception. It runs the print mode of the CLI
with structured output. See [Agents and launches](../AGENTS.md#agents-and-launches).

Each CLI spells the same choices in its own way. For example, Codex takes a thinking
effort as `-c model_reasoning_effort=EFFORT`, Claude Code as `--effort EFFORT`, and
Antigravity as a part of the model ID. The permission modes, the first message, the
headless prompt of a title, the model list, and the usage check differ too. Some CLIs
also need a value for each start, such as the issue key of a ticket. Without a plugin,
each CLI needs code in bbflow.

A plugin solves this with data. Its manifest declares the options of the CLI. bbflow
builds each command from the manifest and the choices of the user. The built-in tools
use the same format, so a new CLI needs no change to bbflow.

A plugin is also the only way to add a tool or a title tool. A variant of a CLI with
other options, such as `codex --search`, is a plugin with `session.presetArgs`. Another
title command is a title-only plugin with `program` and `title.argsPrefix`. A command
that needs shell syntax, such as a pipe, needs a wrapper script as `program`. To run a
command one time, type it in a Shell session.

## Principles

- A manifest is data. bbflow formats each argument, so that a choice of the user never
  becomes shell syntax.
- bbflow adds to a command only what the user chose: a model, an effort, a permission
  mode, the values of the launch inputs, and the first message. A chat turn also gets
  the chat options of the plugin.
- A plugin runs no code in the server. Its model list and usage commands run as
  separate processes, with a time limit and an output limit. Its CLI can be a wrapper
  script.
- The plugin system stays small. It covers launch options, launch inputs, chat
  sessions, automatic titles, model lists, and usage checks. See
  [Code and durable data](../AGENTS.md#code-and-durable-data).
- Built-in and external plugins have the same capabilities, with one exception. Only
  the built-in `agy` plugin gets the folder trust option of a managed worktree. A
  manifest cannot declare a trust option.

## What a plugin can declare

A plugin has sessions, automatic titles, or both.

| Capability | Manifest field | Effect in bbflow |
| --- | --- | --- |
| Sessions | `session` | A plugin tool in **Tools**, with a CLI path. |
| Model and thinking effort | `models` | The **Model** and **Thinking effort** menus, and the model of the title tool. |
| Permission modes | `session.permissions` | The **Permissions** menu. |
| First message | `session.firstMessage` | The start passes the message of the draft in the startup command. |
| Launch inputs | `session.inputs` | A required field in the draft and in the bar of a new terminal. |
| Chat sessions | `session.chat` | The tool is a choice of the **Chat** mode of a draft. |
| Automatic titles | `title` | A choice in **Automatic titles**. |
| Usage check | `usage` | The tool in the **Usage** dialog. |

A profile holds a choice of the model, the effort, and the permission mode. See
[Profiles](SPEC.md#profiles).

## Manifest reference

An external manifest is one JSON object of at most 128 KiB, with no unknown fields. It
must declare `session`, `title`, or both:

| Field | Rule |
| --- | --- |
| `apiVersion` | Must be `1`. |
| `id` | `<namespace>/<name>`. The namespace has 1 to 32 characters and the name 1 to 60, of `a` to `z`, `0` to `9`, and `-`. Each starts with a letter or a digit. So `plugin-<id>` fits the 100-byte tool ID limit. The namespaces `bbflow` and `builtin` are reserved. |
| `name` | A display name of 1 to 200 characters, without control characters, and without a space at the start or the end. The other names of a manifest have the same rule. |
| `program` | The default program: a name on the PATH, or a path that starts with `/` or `~/`. It follows the [CLI path](SPEC.md#tool-program) rules. |
| `session` | Optional `{ presetArgs, permissions, firstMessage, inputs, chat }`. It gives the plugin sessions and a plugin tool in `settings.tools`. `presetArgs` is an argument list. `permissions` is a list of `{ value, label, args }`. `value` is a lowercase ASCII slug of 1 to 50 bytes, `label` follows the rules of `name`, and `args` is an argument list. `firstMessage` is `{ style, flag }`. Its `style` is `positional-after-dash`, without `flag`, or `flag-equals`, with a `flag` such as `--prompt-interactive`. `inputs` is a list of at most 8 [launch inputs](#launch-inputs), `{ id, label, flag }`. `id` has the rules of a permission `value` and is unique in the list, `label` follows the rules of `name`, and `flag` is an argument list with `{value}` once. `chat` gives the plugin [chat sessions](#chat-sessions). |
| `title` | Optional `{ name, argsPrefix, argsSuffix, prompt, defaultModel, defaultEffort }`. It gives the plugin automatic titles. `argsPrefix` and `argsSuffix` are argument lists. `prompt` has the form and the styles of `firstMessage`. Use it for a CLI that reads a headless prompt only from an argument. `defaultModel` and `defaultEffort` need `models`. See [Title command](#title-command). |
| `models` | Optional `{ source, command, format, flag, items, effort }`, for sessions and automatic titles. `source` is `static` or `command`. A `static` list needs `items`, a list of `{ id, name, efforts, default }` with the fields of the [model list format](#output-formats). Unlike a list command, each item needs a `name`, and a second item with the same `id` is an error. A repeated effort in an item or in `defaultChoices` is an error too. A `command` list needs `command`, and it can name the output `format` of the command. `flag` is an argument list with `{model}` once. `effort` is `{ style, flag, defaultChoices }`. Its `style` is `separate`, with a `flag` that has `{effort}` once, or `model-suffix`, without `flag`, which adds `-<effort>` to the model ID. |
| `usage` | Optional `{ command, format }`, with `session` only. `command` prints the usage report, and `format` can name its output format. |

- An argument list is a list of tokens. A token is valid UTF-8 without control
  characters, single quotes (`'`), or backslashes (`\`).
- `models.command`, `usage.command`, the startup command, and the title command are each
  one line of at most 1,000 bytes. The limit also applies after bbflow adds the CLI
  path, the model, and the effort. A title tool with a model that makes its command
  longer fails in the preview, in the test, and in each run.
- A model name has at most 200 letters, digits, and the characters `. _ : / @ + -`, and
  it starts with a letter or a digit. An effort name is one lowercase word.

The built-in manifests are examples of the format:
[codex.json](../internal/plugin/builtin/codex.json),
[claude.json](../internal/plugin/builtin/claude.json),
[agy.json](../internal/plugin/builtin/agy.json),
[pi.json](../internal/plugin/builtin/pi.json), and
[apple.json](../internal/plugin/builtin/apple.json).

## Commands that bbflow builds

bbflow replaces `{model}`, `{effort}`, and `{value}` in the tokens of the manifest. It
puts single quotes around a token with whitespace, a shell metacharacter, `~`, or a
leading `=`. Tokens cannot have `'` or `\`. Thus sh, bash, zsh, and fish read the same
arguments. An empty choice adds no option.

### Startup command

The startup command of a session has these parts, in this order:

1. The program: the CLI path of the tool, or `program`.
2. `session.presetArgs`.
3. The options of the chosen model and effort: `models.flag`, then `models.effort.flag`.
   With the `model-suffix` style, the effort is a part of the model ID instead.
4. The `args` of the chosen permission mode.
5. The `flag` of each [launch input](#launch-inputs), in the order of the manifest.
6. Only for the built-in `agy` plugin in a managed worktree: the trust option. See
   [Tool types and models](SPEC.md#tool-types-and-models).
7. Only with a first message: `FLAG="$(cat FILE)"` or `-- "$(cat FILE)"`. FILE is a
   private file with the message. See [Message at the
   start](SPEC.md#message-at-the-start).

bbflow types this command into the shell of the session. The command preview of a
draft shows parts 1 to 5 before the start. The start event records the whole command.
A [chat turn](#chat-sessions) adds other parts.

### Title command

The title command has these parts, in this order:

1. The program: the CLI path of the tool for a plugin with sessions, or `program` for
   a title-only plugin.
2. `title.argsPrefix`.
3. The options of the model and the effort of the title tool.
4. `title.argsSuffix`.
5. Only with `title.prompt`: `FLAG="$(cat)"` or `-- "$(cat)"`, so that the CLI gets the
   request as an argument.

bbflow sends the request on standard input. It reads the title from a line of standard
output that starts with `bbflow-title:`. See [Session titles](SPEC.md#session-titles)
for the request and the time limit.

## Commands that bbflow runs

bbflow runs `models.command` and `usage.command` with `/bin/sh -c`, also when `$SHELL`
is another shell. Thus a manifest uses the syntax of `/bin/sh` for each user. The
commands run in the server environment, in an empty temporary folder. They get these
variables:

| Variable | Value |
| --- | --- |
| `BBFLOW_PLUGIN_API` | `1`. |
| `BBFLOW_PLUGIN_ID` | The ID of the plugin. |
| `BBFLOW_PROGRAM` | The [program](SPEC.md#tool-program) of the plugin, with a leading `~/` expanded. |
| `BBFLOW_NOW` | For `usage.command` only: the time of the check, in UTC RFC 3339 format. |

A model list command has 30 seconds and 4 MiB of output. A usage command has 20 seconds
and 1 MiB. A command that ends with an error fails, also after it printed a valid
output. `bbflow plugin validate --test-commands` runs both commands of a manifest file.

### Output formats

Without `format`, `models.command` prints a model list as JSON, `{ models, efforts }`:

- `models` is a list of at least one `{ id, name, efforts, default }`. `id` is a model
  name. `name` is the display name, and it defaults to `id`. `efforts` lists the efforts
  of the model. `default` is the effort of the CLI without an effort option, and it is
  one of `efforts`. A second model with the same `id` is ignored.
- `efforts` lists the efforts of any model. Without it, the server uses
  `models.effort.defaultChoices`.

Without `format`, `usage.command` prints a usage report as JSON,
`{ plan, groups: [{ name, windows: [{ label, model, used, resets }] }] }`. `used` is a
required finite percentage from 0 to 100, and bbflow rounds it to one decimal. A missing
`used`, `null`, or a value outside that range is an error. `resets` is an optional time
in RFC 3339 format.

A `format` names the output of a built-in CLI, and the server reads it. The built-in
manifests use these formats, and an external manifest can use them too:

| `format` | Field | Output |
| --- | --- | --- |
| `codex-models` | `models` | `codex debug models`. See [Model lists](SPEC.md#model-lists). |
| `agy-models` | `models` | `agy models`. See [Model lists](SPEC.md#model-lists). |
| `pi-models` | `models` | `pi --list-models`. See [Model lists](SPEC.md#model-lists). |
| `codex-usage` | `usage` | A JSON-RPC session with `codex app-server`. See [Checks of each CLI](SPEC.md#checks-of-each-cli). |
| `claude-usage` | `usage` | `claude -p /usage --no-session-persistence`. See [Checks of each CLI](SPEC.md#checks-of-each-cli). |
| `agy-usage` | `usage` | `agy -p /usage --output-format json`. See [Checks of each CLI](SPEC.md#checks-of-each-cli). |

## Launch inputs

A plugin can declare launch inputs in `session.inputs`, such as the issue that its CLI
works on. A launch input is a text value that each start of the plugin tool needs. The
draft and the bar of a new terminal show a field for each input of the selected
tool. See [Manifest reference](#manifest-reference) for the manifest rules.

- Each input is required. **Start session** and **Start new terminal** stay off until
  each field has a value. The server checks this again at `session-start` and
  `session-continue`, so a client cannot skip it. A draft saves without a value.
- A value has the rules of a model name, so the shell reads it without quotes. The view
  removes the spaces at the ends of a value. An empty value is the same as no value.
- The [startup command](#startup-command) has the `flag` of each input with `{value}`
  replaced. The command preview shows the command with the values that the form has.
- A draft saves its values in its preparation. While the plugin is missing, a save of
  another field keeps the values, and a later install shows them again.
- A plugin update can remove an input. The draft keeps the value until its next save,
  and a start before that save fails.
- The start event records the values in `inputs`. The bar of a new terminal fills
  them in. See [Continue in a new terminal](SPEC.md#continue-in-a-new-terminal). A new
  draft, a sub-session, and a fork start with empty fields.
- Shell has no inputs. A profile holds no input values. The title,
  model list, and usage commands get no input values.

### Limits of launch inputs

- A plugin has at most 8 inputs. A manifest cannot declare an optional input.
- bbflow checks only the form of a value. The CLI checks whether the value exists, and
  it shows its error in the terminal.
- A value cannot have a space, a quote, or another shell character. A CLI that needs
  such a value needs a wrapper.
- A value is in the startup command, in the recording, and in the start event, as the
  other options are. An input is not for a secret.

## Chat sessions

A plugin with `session.chat` has [chat sessions](SPEC.md#chat-sessions). Each message
of a chat runs the CLI once, in its print mode, and the CLI prints its steps and its
result as events. bbflow reads these events and shows them as a chat.
`session.chat` has these fields:

| Field | Rule |
| --- | --- |
| `args` | A required argument list that makes the CLI print its events as JSON lines, in one of the formats of the built-in plugins below. The server reads only these formats. |
| `resume` | An argument list with `{id}` once. It continues the native session of the earlier turns, and `{id}` is the native session ID that they printed. |
| `handoff` | Optional. An argument list with the token `{folder}` once, as a whole token. It gives a turn without `resume` read access to the handoff folder. bbflow puts the path of the folder in place of the token as one quoted shell word. |
| `message` | Optional. It has the form and the styles of `firstMessage`, and it replaces `firstMessage` in a chat turn. Use it for a CLI that takes the prompt of its print mode in another way. |

Each token of `args`, `resume`, and `handoff` follows the rules of the other argument
lists. A chat needs `session.firstMessage`, because each turn passes its message in the
startup command. The startup command of a turn has these parts, in this order:

1. Parts 1 to 5 of the [startup command](#startup-command).
2. `args`.
3. `resume` for a turn that continues the native session. Otherwise, `handoff` when the
   turn has a handoff folder.
4. Only for the built-in `agy` plugin in a managed worktree: the trust option.
5. The message, with the style of `message`, or else of `firstMessage`.
6. `; exit`, so that the run ends when the CLI ends.

The built-in plugins have these values:

| Plugin | Output | `args` | `resume` | `handoff` | `message` |
| --- | --- | --- | --- | --- | --- |
| `claude` | The events of `--output-format stream-json` | `-p --output-format stream-json --verbose` | `--resume {id}` | `--add-dir {folder}` | None |
| `codex` | The events of `codex exec --json` | `exec --json` | `resume {id}` | None | None |
| `pi` | The events of `--mode json` | `-p --mode json` | `--session {id}` | None | None |
| `agy` | The events of `--output-format stream-json` | `--output-format stream-json` | `--conversation {id}` | `--add-dir {folder}` | `flag-equals` with `--print` |

The options of Codex stay before its `exec` command, so a turn that resumes is
`codex OPTIONS exec --json resume ID -- "$(cat FILE)"; exit`. Antigravity gets the message as
`--print="$(cat FILE)"` in place of `--prompt-interactive=`.

## Example

This manifest describes a sample CLI, `ticket-agent`. It has two models with their
efforts, two permission modes, the first message, and a required **Issue** field:

```json
{
  "apiVersion": 1,
  "id": "acme/ticket",
  "name": "Ticket Agent",
  "program": "ticket-agent",
  "session": {
    "permissions": [
      {"value": "ask", "label": "Ask first", "args": ["--approval", "ask"]},
      {"value": "auto", "label": "Auto", "args": ["--approval", "auto"]}
    ],
    "firstMessage": {"style": "positional-after-dash"},
    "inputs": [{"id": "issue", "label": "Issue", "flag": ["--issue", "{value}"]}]
  },
  "models": {
    "source": "static",
    "flag": ["--model", "{model}"],
    "items": [
      {"id": "ticket-fast", "name": "Fast", "efforts": ["low", "medium"], "default": "low"},
      {"id": "ticket-deep", "name": "Deep", "efforts": ["low", "medium", "high"], "default": "medium"}
    ],
    "effort": {"style": "separate", "flag": ["--effort", "{effort}"], "defaultChoices": ["low", "medium", "high"]}
  }
}
```

A profile with **Deep**, **Medium**, and **Auto**, the issue `XYZABCD-123`, and a
message give this startup command:

```sh
ticket-agent --model ticket-deep --effort medium --approval auto --issue XYZABCD-123 -- "$(cat FILE)"
```

`ticket-agent` and `XYZABCD-123` are sample names. To try a manifest, run
`bbflow plugin validate FILE`, then `bbflow plugin add FILE`.

## Limits

- A plugin runs its commands as the user, with the environment of the server and full
  access to the computer. bbflow does not sandbox them. Install a plugin only from a
  source that you trust. Check a manifest with `bbflow plugin validate`, or in the
  manifest editor of Settings.
- bbflow cannot check that the title command of a plugin turns off the tools of its CLI
  or its file access.
- `usage` needs `session`, because bbflow checks the usage only of a plugin tool that is
  on.
- A manifest declares no environment variables and no settings of its own. A CLI that
  needs them needs a wrapper.
- The first message and `title.prompt` need a shell that accepts `"$(command)"`. See
  [Limits of the message at the start](SPEC.md#limits-of-the-message-at-the-start).
