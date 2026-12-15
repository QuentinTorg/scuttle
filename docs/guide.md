# Scuttle user guide

## Install and share

From the repository root, build a single executable with Go 1.22 or newer.
These flags omit debug symbols to keep the distributed executable small.
For a build you can step through in a debugger, use `go build -o scuttle .`.

```sh
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w" -o scuttle .
./scuttle --version
./scuttle --demo
```

On Linux, install for your account with the following commands.

```sh
mkdir -p ~/.local/bin
install -m 0755 ./scuttle ~/.local/bin/scuttle
```

If `command -v scuttle` doesn’t find it, add `export PATH="$HOME/.local/bin:$PATH"`
to your shell profile and open a new login shell. Older `docktidy` or `dimgs`
symlinks can point to the same executable.

To share a Linux x86-64 build, bundle the executable with its third-party
notices. The recipient needs a matching OS and CPU. Go is only needed to build.

```sh
mkdir -p dist
tar -czf dist/scuttle-0.1.0-linux-amd64.tar.gz scuttle THIRD-PARTY-NOTICES.txt
```

After receiving the archive, unpack it with `tar -xzf scuttle-0.1.0-linux-amd64.tar.gz`
and run `./scuttle --demo`. For real images, the Docker CLI must have access to the target daemon.

## Remote hosts

Scuttle uses the same connection as the Docker CLI. If you already selected a
context or exported your Docker settings, run `scuttle`. To pick an existing
context for one session, run `DOCKER_CONTEXT=my-remote-context scuttle`.

For a host reachable over SSH, run this on the workstation with SSH access.
Use an account that can access Docker on the remote host. A configured
`DOCKER_CONTEXT` takes precedence over `DOCKER_HOST`.

```sh
env -u DOCKER_CONTEXT DOCKER_HOST=ssh://user@docker-host scuttle
```

Check the host in the table header and removal review. Start a new Scuttle
session when changing targets. TLS settings such as `DOCKER_TLS_VERIFY` and
`DOCKER_CERT_PATH` are inherited. [Docker CLI settings](https://docs.docker.com/reference/cli/docker/#environment-variables) · [Docker over SSH and TLS](https://docs.docker.com/engine/security/protect-access/)

## Using the table

| To | In Scuttle |
| --- | --- |
| Sort and resize | Images start newest first. **Created** and **Age** use the same timestamp. Switching between them keeps the order. Click the active header again to reverse it. Click **Name** to group images while preserving the previous order within each name. **Menu → Reset sort** restores newest first. Drag a divider to resize. **Menu → Fit columns** restores the default. |
| Find images | Use **Search** for text or **Filters** for name, tag, ID, age, date, size, or status. Remove a filter with its `x`. **Filters → Selected** shows checked tags even when other filters hide them. |
| Select a range | Click anywhere on a row to focus it and toggle selection. Drag across rows, or click the first row and Shift-click or Ctrl-click the last. If your terminal intercepts modifiers, use **Select range** and click the last row. Starting a drag on a checked row deselects the range. Protected rows are skipped. |
| Inspect one image | Double-click outside the checkbox to preserve selection and see aliases, digests, and container references. **Remove this image** reviews all its tags and preserves other table selections. |
| Protect an image | In its details, check **Protect from removal**. Protection covers every tag of this image on this daemon until you clear it. [Protection preview](protection-preview.png) |
| Remove your selection | Click **Remove selected**. Review the host and tag counts, or open **Exact references** for full IDs and tags. Confirm to proceed. **Docker output** shows command results. Enter closes the results. [Review preview](review-preview.png) |

Text filters support substring, prefix, suffix, and exact matches. Age accepts
`h`, `d`, `w`, `mo` (30 days), and `y` (365 days). Date ranges include both
local calendar dates. Size accepts decimal and binary units such as GB and GiB.
Filters on different columns combine. Multiple statuses match any selected status.

### Keyboard shortcuts

| Key | Action in the table |
| --- | --- |
| `j` / `k` or ↓ / ↑ | Move down or up |
| `k` or ↑ on the first row | Focus the active sort header. Move with `h` / `l` or ← / →, press Enter to sort or reverse, and return with `j`, ↓, or Esc. |
| `gg` / `G` | Jump to the first or last row in the current view |
| Enter or Space | Toggle the focused checkbox |
| Shift+Enter or `V` | Select from the last toggled checkbox through the focused row, skipping protected images |
| `i` | Inspect the focused image |
| `/` / `r` / `d` | Search, refresh, or review removals |
| `q` | Quit, including while images load or refresh |

For example, press Enter on the first row of a range, move to the other end,
then press Shift+Enter. Use uppercase `V` if your terminal sends the same
keystroke for Enter and Shift+Enter. In a removal review, Enter confirms
removal. Esc cancels the review. Once removal starts, wait for the results.

Scuttle asks the terminal to forward Shift-click while it runs. Some terminals
and multiplexers reserve Shift for text selection even when Shift+Enter works.
If Shift-click highlights text or does nothing, try Ctrl-click on the last
row, or click **Select range** and then the last row.
The table needs at least 70 columns and 22 rows. For limited SSH terminals,
try `--color=basic` (16 colors) or `--color=never` (monochrome).
`--color=auto` honors terminal preferences, including `NO_COLOR`.

## Removal progress and retries

Scuttle checks and removes one image at a time. Each image gets its own
five-minute timeout. If a removal fails, **Docker output** shows the full
error. After the inventory refreshes, **Review retry** opens a new confirmation
for the original references that still match and can be removed. Check the
list before confirming. Scuttle never retries automatically.

## What removal checks

- Scuttle checks the daemon ID, current tags and digests, container references
  (including stopped containers), and your saved protections before removing
  each image. A changed target or reference is skipped. Avoid retagging
  images during cleanup because Docker’s check and removal are separate operations.
- Known build intermediates are hidden by default. **Filters → Show build
  intermediates** reveals them for inspection. Scuttle checks the configured builder
  on refresh and warns about active builds or unavailable status. You can still
  remove images. A build may need a tag later, so check the selection carefully.
  Other builders and external consumers may be invisible.
- An untagged image can still be useful to a future build. Docker’s image list
  does not expose every BuildKit or `COPY --from` dependency. Scuttle removes
  reviewed references with `docker image rm --no-prune`, without force.
- Selected size counts each image ID once. Shared layers, cached layers, or
  another tag can keep all of those bytes on disk.
- Protection settings are stored on the workstation in the platform config
  directory under `scuttle/protection.json`. Existing `docktidy/protection.json`
  settings are reused. Demo mode uses sample images and simulated removals.

## Development

Run `go test ./...` and `go vet ./...` from the repository root. Tests use
simulated Docker responses and demo data.
