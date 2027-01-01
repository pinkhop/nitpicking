# Blocking `nitpicking` in Coding Agents

This guide shows how to configure Claude Code, Codex, and Antigravity so that an agent's attempt to run `nitpicking` is denied while `nit` keeps working.

These hooks are strictly opt-in. Nitpicking does not install, update, or manage them: your agent configuration belongs to you, and neither CLI reads or writes it.

A hook inspects the text of a shell command before the agent runs it. That makes it a guardrail against accidental use, not a sandbox; see [Limitations](#limitations) and [Enforce the Restriction](#enforce-the-restriction).


## Save the Hook Script

All three agents can share one script. It is written for macOS and Linux, and requires `sh`, `grep`, and [`jq`](https://jqlang.org/). Save it in one of these locations:

- **For all your projects:** `~/.agents/hooks/block-nitpicking.sh`
- **For one project:** `.agents/hooks/block-nitpicking.sh` in the repository root. Commit it with the project-level configuration so that it is also present in clones and linked worktrees.

```sh
#!/bin/sh
# Denies agent shell commands that run nitpicking. Allows everything else.
# Usage: block-nitpicking.sh [antigravity]

response_format=${1:-default}

deny() {
  if [ "$response_format" = antigravity ]; then
    printf '{"decision":"deny","reason":"%s"}\n' "$1"
  else
    printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"%s"}}\n' "$1"
  fi
  exit 0
}

allow() {
  if [ "$response_format" = antigravity ]; then
    printf '{"decision":"allow"}\n'
  fi
  exit 0
}

if [ "${ALLOW_NITPICKING:-}" = 1 ]; then
  allow
fi

# Claude Code and Codex send tool_input.command; Antigravity sends toolCall.args.CommandLine.
shell_command=$(jq -er '.tool_input.command // .toolCall.args.CommandLine // ""' 2>/dev/null) ||
  deny 'Blocked: the nitpicking hook could not read its input. Check that jq is installed.'

# Match nitpicking only where the shell expects a command name, so that
# arguments such as "cd nitpicking" and "grep nitpicking" are still allowed.
# Ignore case because macOS file systems usually do.
command_start='(^|[;&|({`])[[:space:]]*'
assignment='[A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*'
leading_word='sudo|env|command|exec|nohup|time|xargs|if|then|elif|else|while|until|do|!'
leading_words="(($assignment|$leading_word)[[:space:]]+)*"
directory='([^[:space:]=]*/)?'
command_end='([[:space:];&|)<>`]|$)'

if printf '%s\n' "$shell_command" |
  grep -Eiq "${command_start}${leading_words}${directory}nitpicking${command_end}"; then
  deny 'Blocked: nitpicking is reserved for human use in this environment. Use nit instead. If this command only mentions nitpicking in its text, put that text in a file.'
fi

allow
```

The script always exits `0` and reports its decision as JSON. Do not change it to signal a denial with exit code `2`: Claude Code and Codex would still block the command, but Antigravity ignores hooks that exit with a non-zero code and would run it.


## Configure Your Agent

Each example below is a user-level configuration that applies to all your projects. If the file already exists, merge the new entry into it. To configure a single project instead, use the project-level file and command listed after the example.

### Claude Code

Add the hook to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "sh \"$HOME/.agents/hooks/block-nitpicking.sh\"",
            "timeout": 10,
            "onFailure": "block"
          }
        ]
      }
    ]
  }
}
```

- **Project-level file:** `.claude/settings.json`
- **Project-level command:** `"sh \"$CLAUDE_PROJECT_DIR/.agents/hooks/block-nitpicking.sh\""`

`"onFailure": "block"` denies the command if the script is missing or times out. It requires Claude Code `2.1.295` or later.

**With `.claude/settings.json`, start Claude Code in the repository root.** Claude Code does not look for that file in parent directories, so a session started in a subdirectory runs without the hook.

To use the hook in one project without sharing it, put the user-level example above in `.claude/settings.local.json` and keep the script in `~/.agents/hooks/`.

See the [Claude Code hooks reference](https://code.claude.com/docs/en/hooks).

### Codex

Add the hook to `~/.codex/hooks.json`, or to `$CODEX_HOME/hooks.json` if you set `CODEX_HOME`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "^Bash$",
        "hooks": [
          {
            "type": "command",
            "command": "sh \"$HOME/.agents/hooks/block-nitpicking.sh\"",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
```

- **Project-level file:** `.codex/hooks.json`. Codex loads it only in projects you have trusted.
- **Project-level command:** `"sh \"$(git rev-parse --show-toplevel)/.agents/hooks/block-nitpicking.sh\""`

**Codex skips a new or changed hook until you trust it.** Start Codex, enter `/hooks`, and approve the entry.

See the [Codex hooks documentation](https://learn.chatgpt.com/docs/hooks).

### Antigravity

Add the hook to `~/.gemini/config/hooks.json`, which the Antigravity app, IDE, and CLI all read. Note the `antigravity` argument at the end of the command; it selects the response format that Antigravity expects:

```json
{
  "block-nitpicking": {
    "PreToolUse": [
      {
        "matcher": "run_command",
        "hooks": [
          {
            "type": "command",
            "command": "sh \"$HOME/.agents/hooks/block-nitpicking.sh\" antigravity",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
```

- **Project-level file:** `.agents/hooks.json`. Antigravity blocks it in Restricted Mode until you trust the project's folders.
- **Project-level command:** `"sh \"$(git rev-parse --show-toplevel)/.agents/hooks/block-nitpicking.sh\" antigravity"`

See the [Antigravity hooks documentation](https://antigravity.google/docs/hooks/).


## Check That It Works

In a new agent session, ask the agent to run `nitpicking version` and then `nit version`. The first command should be denied with the script's message, and the second should succeed.

Repeat this check whenever you move the script or change the configuration. If the script is missing, Antigravity runs every command unchecked, and Codex either does the same or blocks every command, depending on your system's `sh`.


## Upgrade an Older Workspace Yourself

A workspace created by an older version of Nitpicking must be upgraded before most commands can use it, and only `nitpicking` can do that. Until then, almost every `nit` command that opens the workspace exits `1` with this error, which `nit` writes on a single line:

```json
{
  "category": "storage_error",
  "reason": "workspace_upgrade_required",
  "title": "Workspace schema upgrade required",
  "detail": "workspace schema version 1 requires upgrade to version 2",
  "exit_code": 1,
  "retryable": false,
  "hint": "Ask the person who initialized or administers this workspace to upgrade its storage schema."
}
```

The exception is `nit workspace doctor`, which exits `0` and reports the same condition as a `workspace_integrity` finding.

The agent should report this to you rather than try to fix it. Run `nitpicking workspace upgrade` yourself in an interactive terminal, and then let the agent continue. The upgrade breaks every active claim, so agents that held one must claim their tickets again.


## Allow `nitpicking` for One Session

If you work on Nitpicking itself, you may want an agent to run a `nitpicking` binary that you just built. Set `ALLOW_NITPICKING=1` when you start the agent:

```shell
ALLOW_NITPICKING=1 claude
```

The same prefix works for `codex` and `agy`. The hook reads the variable from the agent's own environment, so an agent cannot lift the restriction by adding `ALLOW_NITPICKING=1` to a command.

While the variable is set, the agent can run every `nitpicking` command, including permanent deletion and workspace reset. Point it at a disposable workspace rather than your real backlog.


## Limitations

- **Some invocations are missed.** The script recognizes `nitpicking` at the start of a command, after common prefixes such as `sudo` or `env`, and inside command substitutions. It does not see through nested shells (`bash -c "nitpicking ready"`), prefixes that take arguments (`timeout 10 nitpicking ready`), quoted command names, aliases, scripts that call `nitpicking` themselves, or running it from source (`go run ./cmd/nitpicking ready`).
- **Some harmless commands are denied.** The script does not parse shell quoting, so quoted text can look like an invocation when `nitpicking` starts a line or follows a backtick, an opening parenthesis, or a `|`. This can affect commit messages, search patterns, and ticket text passed to `nit`. The agent can avoid it by writing the text to a file first, as in `nit comment add <ticket_id> < comment.json`.
- **Only shell commands are checked.** The agent can still reach `nitpicking` through another tool, such as an MCP server that runs commands.


## Enforce the Restriction

If you need enforcement rather than a guardrail, run the agent itself inside an environment that cannot execute `nitpicking`:

- **Container:** Build an image that includes `nit` but not `nitpicking`, and run the agent in it.
- **VM Sandbox:** Use a tool such as [Docker Sandboxes](https://docs.docker.com/sandboxes/) (`sbx`), which runs each agent in its own lightweight virtual machine. Install only `nit` there.
- **OS-Level Enforcement:** On macOS, start the agent under `sandbox-exec` with a profile that denies execution of the `nitpicking` binary. On Linux, start it under [Bubblewrap](https://github.com/containers/bubblewrap) (`bwrap`) with a file system that leaves the binary out.

Keep these points in mind:

- A `sandbox-exec` rule for one path does not cover a copy of the binary or a new build from source. Apple also marks `sandbox-exec` as deprecated, and an agent that uses it for its own sandbox cannot start that sandbox inside yours.
- If the agent runs in a VM that shares your project directory (containers in Docker Desktop do too), do not use the same `.np/` workspace from inside and outside at the same time. Its SQLite database uses [write-ahead logging](https://www.sqlite.org/wal.html), which requires every process to run on the same host.
