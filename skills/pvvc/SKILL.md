---
name: pvvc
description: Fetch a website's daily GA4 pageviews, Vercel hosting cost, USD/JPY rate, and cost per pageview with the pvvc CLI, as JSON or CSV. Use when asked about page views, traffic, Vercel cost or billing, cost per PV, top pages, or per-service Vercel costs for a date range, or to analyze them, chart them, or post them to Slack.
---

# pvvc

pvvc is a CLI that fetches GA4 pageviews, Vercel cost, and USD/JPY rates per day.
Use `pvvc get` for data: it calls only the APIs the requested fields need and prints JSON when stdout is not a terminal.

## Discover fields

```bash
pvvc get --schema --format json
```

Each entry has `name`, `type`, `unit`, `description`, `sources` (APIs it calls), and `default`.

| field             | type    | meaning                                                  |
| ----------------- | ------- | -------------------------------------------------------- |
| `date`            | date    | day (YYYY-MM-DD)                                         |
| `pv`              | integer | GA4 pageviews                                            |
| `cost_usd`        | number  | Vercel cost of the day in USD                            |
| `cost_jpy`        | number  | `cost_usd` converted with that day's USD/JPY             |
| `cost_per_pv_jpy` | number  | `cost_jpy / pv` (0 when pv is 0)                         |
| `usdjpy`          | number  | USD/JPY rate                                             |
| `top_pages`       | array   | `[{path, views}]`, top pages of the day (`--top-pages N`) |
| `cost_by_service` | array   | `[{service, cost_usd}]`, Vercel cost per service, descending |

`top_pages` and `cost_by_service` are not printed unless requested in `--fields`.

## Fetch data

Request only the fields you need. Fewer fields means fewer API calls and fewer required credentials.

```bash
pvvc get --fields date,pv,cost_per_pv_jpy --format json
pvvc get --from 2026-11-01 --to 2026-11-30 --fields date,cost_usd --format csv
pvvc get --from 2026-11-28 --to 2026-11-28 --fields date,cost_by_service --format json
pvvc get --fields date,top_pages --top-pages 5 --format ndjson
```

- The period defaults to the 7 days ending yesterday. `--from` and `--to` are inclusive, and may be the same day.
- Always pass `--format json` (or `ndjson` / `csv`) so the output does not depend on whether stdout is a terminal.
- Vercel billing data for the latest day may be incomplete until about 07:00 UTC.

JSON output:

```json
{
  "from": "2026-11-27",
  "to": "2026-11-28",
  "fields": ["date", "pv", "cost_per_pv_jpy"],
  "days": [
    { "date": "2026-11-27", "pv": 1287736, "cost_per_pv_jpy": 0.033461 },
    { "date": "2026-11-28", "pv": 792287, "cost_per_pv_jpy": 0.052201 }
  ]
}
```

## Analyze with AI

```bash
pvvc analyze --format json --fields date,pv,cost_usd
pvvc analyze --llm claude --format json
```

Output is `{"analysis": {"llm", "model", "body"}, "data": <same shape as pvvc get>}`.
Prefer `pvvc get` and analyzing the data yourself unless the user asks for pvvc's AI analysis.

## Send or save results

These flags work on `get`, `report`, and `analyze`. They have side effects: confirm with the user before posting to Slack.

```bash
pvvc get --fields date,pv --quiet --notify          # post to Slack
pvvc get --quiet --svg=chart.svg                   # cost x PV chart as SVG
pvvc get --quiet --html=web/index.html             # chart as an HTML page
pvvc get --quiet --sink svg=chart.svg              # generic form of any output
```

Values need `=` (`--svg=chart.svg`, not `--svg chart.svg`).
Run `pvvc get --help` to see the outputs available, including installed extensions.

## Errors

| exit code | meaning                                                                 |
| --------- | ----------------------------------------------------------------------- |
| 0         | success                                                                 |
| 1         | runtime error: missing credentials, API or network failure, failed output |
| 2         | usage error: unknown field, format, flag, or output; fix the command    |

When stderr is not a terminal, errors are one line of JSON:

```json
{"error":{"code":"usage","message":"unknown field: nope (available: date, pv, ...)"}}
```

For missing credentials, run `pvvc config status --format json` to see which keys are set and where from
(secret values are never printed). Then tell the user to run `pvvc init`, or
`pvvc config set <key>` and type the value at the prompt, or set the environment variable.
Do not ask the user to paste secrets into the conversation, and do not read
`~/.config/pvvc/config.toml` or its backups: they may contain plain-text secrets.
If `plaintext_secrets` is not empty, suggest `pvvc config migrate` (see docs/migration-v2.md).

## Other commands

- `pvvc report`: the human-readable report for a terminal. Do not parse it; use `pvvc get`.
- `pvvc extension list`: installed extensions. Extensions can add commands (`pvvc <name>`) and outputs.
  If `pvvc extension install` stops because the extension asks for secrets, show the user which
  secrets it asks for and let them decide. Add `--allow-secrets` only after the user approves.
