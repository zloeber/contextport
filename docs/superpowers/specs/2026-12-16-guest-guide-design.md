# Guest reading guide

- Status: Implemented.
- Date: 2026-12-16

## Problem

The URL an operator copies is `GET /s/{capability}/`. That response is the file browser. The file list and file body are empty until `/static/guest.js` runs. A chat that fetches the HTML and does not run that script sees “Select a file” and a note that the browser needs the script. The JSON API on the same URL already returns the filtered tree.

The file browser stays. It moves to a subpage. The copied URL becomes a reading guide that is complete in the first HTML response.

## Requirements

- `GET /s/{token}` still redirects to `GET /s/{token}/`.
- `GET /s/{token}/` renders the guide. The response contains no `guest.js` and no other script.
- `GET /s/{token}/browse` and `GET /s/{token}/browse/` render the current file browser, including `guest.js` and `data-api="/s/{token}/api"`.
- `GET /s/{token}/api/tree`, `/api/blob`, and `/api/commits` stay as they are.
- The guide and the browser use the same capability check, path filter, rate limit, and audit path as the guest API. An unknown, expired, or revoked capability is 404 and does not render the guide.
- The guide body does not include file contents.
- The dashboard keeps copying the root guest URL. No new environment variable.
- Both listeners register guest routes through `registerGuest`, so the guide and `/browse` exist on the main server and on the guest listener. The guest listener still does not serve the dashboard, login, health, or operator routes.
- Logs stay JSON `log/slog` and do not include the capability.

## Alternatives set aside

- A `/guide` page beside an unchanged root leaves the failure in place, because the dashboard copies the root URL.
- Content negotiation on `Accept` does not separate chats from browsers. Both ask for `text/html`.

## Page

The guide is one HTML document rendered with the existing `render` helper (`text/html`, `no-store`, security headers). It reuses the guest header styles. It is a single column, not the two-pane browser. It has no script tag.

The header shows the repository as `owner/name`, the branch, the words `read only`, and the expiry in the same form the browser uses (`02 Jan 2006 15:04 UTC`).

The body has these parts, in this order. Wording below is the page copy.

**What this is**

> This is a filtered, read-only view of {owner}/{name} on {branch} until {expiry}. The secret is this URL. A 404 means the link is expired, revoked, or the path was filtered. Do not ask for a GitHub token.

**How to read**

One line: `List the tree first. Open only the files the task needs.`

Then three lines. Each endpoint is an absolute URL for this request:

- `GET {origin}/s/{token}/api/tree` returns `{"entries":[{"path","type","size"}]}`. `type` is `blob` or `tree`.
- `GET {origin}/s/{token}/api/blob?path=` returns one file. Skip a response with `binary` or `too_large` set. `content` is omitted for those.
- `GET {origin}/s/{token}/api/commits` returns `{"commits":[{"sha","message","author","date"}]}`. Use it only when the question is about history.

`{origin}` is `https://` or `http://` plus `r.Host`, with no trailing slash. Use `https` when `r.TLS` is set, or the first comma-separated value of `X-Forwarded-Proto` trims to `https`, or `Cf-Visitor` is valid JSON whose `scheme` is `https`. An absent or invalid `Cf-Visitor` does not change the scheme. Otherwise use `http`.

**Where to start**

List each orientation file that exists, in the order below, as a link to `{origin}/s/{token}/api/blob?path={url-escaped path}`. The visible text is the path.

A blob is an orientation file when its path is exactly one of:

1. `README.md`
2. `AGENTS.md`
3. `CLAUDE.md`
4. `.pattern/ROUTER.md`

Then, after those four, any other blob whose path is `docs/architecture.md`, `docs/architecture/overview.md`, `.pattern/context/architecture.md`, or whose path starts with `docs/` and whose final segment is `architecture.md` or `overview.md`. List that second group in path sort order. Do not list a path twice.

When none of those paths exist, the section says: `None of the usual orientation files are in this tree.`

**Then pick a task**

> Understand the system. Read the orientation files, then the process entrypoint and the module file.

> Review or change one area. Open that directory, the tests beside it, and the file that wires it in.

> Trace a bug. Open the file named by the error, its test, then commits.

**Map**

One row per first path segment of the filtered tree. A name is a file only when its only entry is a blob whose path equals that name. Every other name is a directory. List directories first, then files, and sort each group by name. The row text is `{name} · {n} entries`. `{n}` counts every tree entry, blob or tree, whose first segment is `{name}`.

When the tree has no entries, the section says: `This tree is empty.`

When there are more than 40 segments, show the first 40 in that order and then: `The tree endpoint lists the rest.`

**File browser**

One link whose text is `File browser` and whose href is `{origin}/s/{token}/browse`.

## Failure behavior

| Condition | Response |
|-----------|----------|
| Capability missing, expired, or revoked | 404, the existing not-found body, no guide copy |
| Capability valid, tree read fails | 502 HTML. Body includes `repository could not be read` and the three endpoint URLs. No map and no orientation list |
| `POST` on `/s/{token}/` or `/s/{token}/browse` | 405, as today |
| Any other guest path | 404 |

A successful guide records one audit event with action `guide` and an empty path. A 404 or 502 records nothing new. Opening `/browse` does not add an audit event.

The guide calls `VisibleTree` once. That is the same read the tree API already performs.

## Tests

`TestDashboardAndGuestPublication` fetches the revealed root URL and expects the handbook name, `Do not ask for a GitHub token.`, the three `/api/` paths, `File browser`, and an href containing `/browse`. It expects the root body not to contain `guest.js` and not to contain `ContextPort handbook` (that sentence stays on `GET …/api/blob?path=README.md`). `GET {trimmed link}/browse` contains `guest.js` and `contextport/handbook`. The trimmed link has no trailing slash.

A pure test builds the map and orientation list from a fixture of tree entries: root `README.md`, `docs/architecture/overview.md`, nested `docs/other/overview.md`, a non-matching `docs/readme.txt`, and several files under `internal/`. The orientation list is `README.md`, then `docs/architecture/overview.md`, then `docs/other/overview.md`. The map row for `internal` counts every fixture entry under it. A 41st top-level name produces the remainder sentence and omits that name.

A guide request whose tree read returns an error is 502 and contains `repository could not be read` and `/api/tree`. A bad capability on `/browse` is 404.

`TestGuestListenerIsGuestOnly` still rejects `/`, `/healthz`, and `POST /repos`. `POST /s/token/browse` is 405.

`task check` is the gate. It does not contact Cloudflare or GitHub.

## Docs the implementation updates

- `README.md` and `site/index.md`: the copied URL is the reading guide; `/browse` is the file browser.
- `.pattern/context/architecture.md`: `GET /s/{token}/` is the guide; `GET /s/{token}/browse` is the file browser.
- `.agents/skills/use-contextport/SKILL.md`: the HTML at `{base}/` states the same three calls; `/browse` is for a person. The fetch steps stay the three API calls.
- `.agents/skills/operate-contextport/SKILL.md`: the guest URL opens the guide.
- `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`: add `GET /s/{token}/browse` to the guest listener route list.
- `.pattern/ROUTER.md`: point this work at this spec.

No dependency is added. `guest.js` stays the file browser client.
