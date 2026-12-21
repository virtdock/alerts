# Alerts for virtdock

A [virtdock](https://github.com/virtdock/virtdock) plugin that tells you
when something goes wrong in your cluster: on your phone, by email or in
your chat.

- **Ready to use.** Eleven rules are on from the start, with limits that
  suit most clusters. Change a limit, the time a problem must last, the
  nodes a rule covers, or names to leave alone (`test-*`).
- **Where you want it.** ntfy, email, Slack, Discord, Telegram or any
  webhook. Each channel has a **Send a test** button, and can get all
  alerts or only critical ones.
- **Not noisy.**
  - A problem must last a while before it alerts, so short spikes are ignored.
  - Alerts found in the same check arrive as one message.
  - Nodes being updated by the [maintenance plugin](https://github.com/virtdock/maintenance)
    are muted automatically.
  - A node that's down is one alert, not one per VM.
  - A storage pool several nodes share (your NAS) alerts once.
- **Easy to act on.** Press **I'm on it** so others know (and reminders
  stop), **Snooze** an alert, or **Mute** a node while you work on it.
  Every alert says what's wrong and what to look at.

It adds an **Alerts** page (open alerts, history, rules, notifications),
an **Alerts** tab on each node and an **Alerts** widget on the dashboard.

## What it watches

| Rule | Alerts when | Default |
| --- | --- | --- |
| Node unreachable | virtdock can't connect to a node | critical after 3 min |
| High CPU use | a node's CPU stays busy | warning at 90 % for 15 min |
| High memory use | a node runs out of memory (cache not counted) | warning at 90 %, critical at 97 %, for 5 min |
| Memory overcommitted | running VMs were given more memory than the node has | warning at 100 % |
| Host disk filling up | a local filesystem of a node (`/`, `/var`, …) | warning at 85 %, critical at 95 % |
| Storage pool filling up | a libvirt pool; full pools pause VMs | warning at 85 %, critical at 95 % |
| Storage pool inactive | a pool set to autostart isn't active (NAS not mounted) | critical after 2 min |
| VM stuck paused | a VM is paused (not by a migration), e.g. its disk is full | warning after 10 min |
| Autostart VM not running | a VM set to autostart is shut off and not running on another node | warning after 3 min |
| Task failed | a migration, download or other virtdock task failed | warning, until dismissed |
| virtdock notifications | virtdock's bell shows a problem: a VM or pool that didn't start at boot, a crashed VM, … | errors critical, warnings warning; until dismissed |

The cluster is checked every 30 seconds; pools every 2 minutes and host
disks every 5. An alert is resolved once its problem has been gone for a
minute.

**virtdock notifications** are the problems virtdock itself shows in its
bell (needs virtdock 0.0.17 or later). Failed tasks and unreachable nodes
are left to their own rules, so they aren't sent twice. Dismissing such an
alert here dismisses it in virtdock's bell too, for everyone, and
dismissing it in the bell closes the alert. If the problem happens again,
it alerts again. Only problems that appear after the plugin started are
sent. This rule replaces the old "VM crashed" rule, which missed crashes
that left the VM shut off; its settings carry over. Host disks are checked with `df` over virtdock's SSH connection
(no sudo needed), so demo nodes are skipped.

## Install

In virtdock, open **Settings → Plugins → Add plugin** and pick *Alerts*.
Then open **Alerts → Notifications** and add a channel.

Who can do what:

- **Viewers** see alerts, history and rules.
- **Operators** can also acknowledge, snooze and mute.
- **Admins** can also change rules and channels.

### Channels

| Channel | You need |
| --- | --- |
| ntfy | A topic (and the ntfy app subscribed to it). On ntfy.sh anyone who knows the topic can read it: pick a long random one, or use your own server with a token. |
| Email | An SMTP server: STARTTLS on 587 or TLS on 465. Gmail and most providers want an app password. |
| Slack | An incoming webhook URL (api.slack.com/apps → Incoming Webhooks). |
| Discord | A channel webhook URL (channel settings → Integrations → Webhooks). |
| Telegram | A bot token from @BotFather and your chat ID. |
| Webhook | Any URL that takes a JSON POST; optionally an `Authorization` header. |

Secrets (passwords, tokens, webhook URLs) are kept with the plugin's other
data (see below). They're never sent back to the browser.

Set **Link to virtdock** under Notifications so messages link to the
alerts page, and **Remind me** to repeat open alerts nobody has taken on.

### Where the data is kept

The rules, channels, silences and alerts are kept in virtdock's database,
through its storage API for plugins, so they're the same whichever virtdock
instance runs the plugin (with several instances, only the leader does, and
the leader can change). The first start on such a virtdock imports
`config.json` and `state.json` from the plugin's data directory
(`VIRTDOCK_PLUGIN_DATA`) and renames them to `*.imported`.

With an older virtdock, which has no storage API, they stay in those files,
readable only by virtdock's user.

### Webhook format

```json
{
  "version": 1,
  "source": "virtdock",
  "title": "virtdock: 1 new alert, 1 resolved",
  "text": "…the same as plain text…",
  "url": "https://virtdock.example.com/plugins/alerts",
  "alerts": [
    {
      "status": "firing",
      "severity": "critical",
      "rule": "node-offline",
      "node": "node-2",
      "nodeName": "node-2",
      "subject": "node-2",
      "title": "node-2 is unreachable",
      "detail": "virtdock can't connect to the node: dial tcp: i/o timeout",
      "startedAt": "2026-12-11T14:02:00Z"
    }
  ]
}
```

`status` is `firing`, `reminder`, `resolved` (with `resolvedAt`) or
`test`. An alert that got worse has `"escalated": true`.

## Develop

You need Go and Node.js.

```sh
make dev         # builds bin/alerts_<os>_<arch> and ui/dist/index.js
make test        # go vet, go test -race, svelte-check
make package     # dist/alerts_<version>_linux_{amd64,arm64}.tar.gz + checksums.txt
make precheck    # every check before you push: format, lint, tests, packaging, security scans
make update-deps # update Go modules and npm packages (MAJOR=1 for npm majors), then test
make help        # all targets
```

Point virtdock at your checkout in its config, and it loads the plugin
straight from there (restart virtdock after changing `plugin.json`, press
**Restart** on the plugin after rebuilding the backend, reload the page
after rebuilding the UI):

```yaml
plugins:
  dev:
    - /path/to/alerts
```

virtdock's `mock://` demo nodes are handy for trying rules: lower a limit
(memory at 5 %), or force off one of their autostart VMs.

Layout:

| Path | What |
| --- | --- |
| `plugin.json` | Manifest: id, version, backend command, UI entry points |
| `cmd/alerts` | Backend entry point, started by virtdock |
| `internal/vd` | Client for virtdock's API |
| `internal/rules` | The built-in rules and their settings |
| `internal/engine` | Checks, alert lifecycle, silences |
| `internal/kv` | Where settings and state are kept: virtdock's storage API, or files |
| `internal/notify` | Channels and message formatting |
| `internal/server` | HTTP API that virtdock proxies under `/api/plugins/alerts/` |
| `ui/` | Svelte 5 UI, built into one ES module |

## Release

Push a tag (`v0.2.0`) or create a release with that tag in GitHub's UI. The
tag is the version: the release workflow writes it into `plugin.json`, builds
the packages, attaches them to the release and then bumps `plugin.json` on
`main` to match, so there's no need to edit it by hand first. virtdock offers
the update on its plugin page. If a run fails, fix the cause and start the
release workflow by hand (Actions → release → Run workflow) with the tag.

## License

Apache 2.0, see [LICENSE](LICENSE).
