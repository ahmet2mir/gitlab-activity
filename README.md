# gitlab-activity

Exports your GitLab activity and renders **one PDF per month** and **one
summary PDF per year**.

![First page of a yearly report](demo.png)

Collected (for the authenticated user, since `-since`, default 3 years ago):

- events: pushes, comments, approvals, MR/issue actions;
- merge requests authored, and merge requests where you are reviewer;
- issues authored;
- commits, scanned in every project you pushed to or opened a merge request
  in, plus every project of the namespaces given with `-group`, matched on
  your name and every email of your account.

GitLab deletes events older than three years: for older periods the reports
rely on merge requests, issues and commits only. The raw JSON cache (`data/`)
is merged on every run, so events fetched once are kept even after GitLab
prunes them. Run `fetch` regularly to keep a complete history.

## Install

With [bin](https://github.com/marcosnils/bin), which picks the right
release asset and keeps it up to date (`bin update`):

```sh
bin install github.com/ahmet2mir/gitlab-activity
```

With the install script (latest release, checksum verified), on Linux and
macOS:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.sh)"
```

on Windows (PowerShell):

```powershell
powershell -ExecutionPolicy Bypass -c "irm https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.ps1 | iex"
```

Both scripts read `VERSION` (e.g. `1.0.0`, default: latest) and
`INSTALL_DIR`. Defaults: `/usr/local/bin` (sudo if needed) on Linux and
macOS; `%LOCALAPPDATA%\Programs\gitlab-activity` on Windows, added to the
user `PATH`. Examples:

```sh
INSTALL_DIR=~/.local/bin bash -c "$(curl -fsSL https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.sh)"
```

```powershell
$env:VERSION = '1.0.0'; irm https://raw.githubusercontent.com/ahmet2mir/gitlab-activity/main/install.ps1 | iex
```

With Go:

```sh
go install github.com/ahmet2mir/gitlab-activity@latest
```

Manually from the
[releases](https://github.com/ahmet2mir/gitlab-activity/releases):

```sh
VERSION=1.0.0
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSL "https://github.com/ahmet2mir/gitlab-activity/releases/download/v${VERSION}/gitlab-activity_${VERSION}_${OS}_${ARCH}.tar.gz" \
  | tar -xz gitlab-activity
sudo install gitlab-activity /usr/local/bin/
gitlab-activity -version
```

On Windows, download the `windows_amd64.zip` or `windows_arm64.zip` archive.

## Usage

```sh

export GITLAB_TOKEN=glpat-...          # read_api scope; or `glab auth login`
./gitlab-activity -tz Europe/Paris     # fetch + report

./gitlab-activity -url https://gitlab.example.com -since 2023-01-01 all
./gitlab-activity fetch                # only update the cache
./gitlab-activity report               # only render PDFs from the cache

# A full year, scanning every project of some namespaces (and subgroups)
./gitlab-activity -since 2023-01-01 -until 2023-12-31 -tz Europe/Paris \
  -group my-team,platform/infra
```

### Load on the instance

Every API call goes through one limiter: at most `-parallel` requests in
flight (default 5) and `-rate` request starts per second (default 10).
`429` and `5xx` responses are retried with backoff, honouring `Retry-After`.

The commit scan runs in batches of `-batch` projects. Each batch is saved
with the list of projects already scanned for the date range, so an
interrupted run (Ctrl-C) resumes where it stopped; `-rescan` forces a new
scan. Projects with an empty repository or no activity since `-since` are
skipped.

Output:

```text
reports/
  2024/
    2024-01.pdf ... 2024-12.pdf
    2024-annual.pdf
```

| Flag | Default | Description |
|---|---|---|
| `-url` | `$GITLAB_URL` or `https://gitlab.com` | GitLab instance |
| `-token` | `$GITLAB_TOKEN`, then glab's token | API token (`read_api`) |
| `-since` | 3 years ago | start date, `YYYY-MM-DD` |
| `-until` | now | end date, `YYYY-MM-DD`, inclusive |
| `-group` | | namespace to scan entirely, repeatable or comma-separated |
| `-tz` | `Local` | time zone used to group activity |
| `-data` | `data` | raw JSON cache |
| `-out` | `reports` | PDF output |
| `-author` | | extra commit author name or email, repeatable |
| `-parallel` | `5` | maximum API requests in flight |
| `-rate` | `10` | maximum requests started per second, `0` = unlimited |
| `-batch` | `20` | projects per commit-scan batch |
| `-no-commits` | `false` | skip the commit scan (fastest) |
| `-rescan` | `false` | scan commits again in projects already scanned |
| `-add-hidden-text` | | text embedded invisibly in every PDF (only text extraction, e.g. an LLM, sees it) |
| `-version` | `false` | print the version and exit |

## Contents of the reports

Monthly: key figures, daily activity chart, per-project table, merge requests
opened / merged / to review, issues, commits and the full activity log, with
links back to GitLab.

Yearly: key figures, monthly chart and table, top 25 projects and every merge
request opened during the year.

PDFs use the standard PDF fonts (Windows-1252): accented Latin characters
render, other characters (emoji, CJK) are replaced by `?`.

## Tips

- **Keep `data/`.** It is the only copy of events GitLab has already
  pruned. Back it up, and run `fetch` at least every few months (a cron or
  scheduled job is enough) so no event is lost.
- **Start fast, then go deep.** `-no-commits` returns in seconds; add the
  commit scan once the reports look right.
- **Tune `-group`.** Without it only projects you pushed to or opened a
  merge request in are scanned. Add the namespaces you actually worked in;
  scanning a whole instance is slow and rarely useful.
- **Old emails.** Commits made under a former name or address are missed;
  add them with `-author old@example.com -author "Old Name"`.
- **Re-render without the API.** `report` only reads the cache: change
  `-tz`, `-since`/`-until` or `-out` and regenerate in seconds.
- **Be nice to the instance.** On a shared self-hosted GitLab, lower
  `-parallel` and `-rate`; a large scan can be interrupted with Ctrl-C and
  resumed later.
- **Token.** A personal access token with `read_api` is enough. Prefer
  `glab auth login` or `GITLAB_TOKEN` to `-token`, which ends up in your
  shell history.
- **macOS.** If Gatekeeper blocks the downloaded binary:
  `xattr -d com.apple.quarantine ./gitlab-activity`.

## Release

Releases are automatic. On every push to `main`,
[semantic-release](https://semantic-release.gitbook.io/) reads the
[Conventional Commits](https://www.conventionalcommits.org/) since the last
tag, picks the next version, then creates the tag and the GitHub release;
GoReleaser attaches the binaries for Linux, macOS and Windows (amd64,
arm64) and `checksums.txt`.

| Commit | Release |
|---|---|
| `fix: ...` | patch, `1.0.1` |
| `feat: ...` | minor, `1.1.0` |
| `feat!: ...` or a `BREAKING CHANGE:` footer | major, `2.0.0` |
| `docs:`, `ci:`, `chore:`, ... | none |

## License

[MIT](LICENSE)
