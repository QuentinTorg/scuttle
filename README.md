# scuttle

A small mouse-first Docker image cleanup TUI. It ships as one executable; Docker
CLI access and a terminal with mouse reporting are the runtime requirements.
No web server or browser is involved.

Check the boxes beside the image tags you want to remove, then click **Remove selected** in the lower-right corner.
The next screen shows the exact references and Docker target before you confirm.

![Demo terminal preview](docs/ui-preview.png)

[Optional protection preview](docs/protection-preview.png)

## Build and run

Build from the repository root with Go 1.22 or newer. To try the interface with
sample data, run the demo after building.

```sh
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o scuttle .
./scuttle --version
./scuttle --demo
```

To share version 0.1.0 with another Linux x86-64 machine, package the Linux
x86-64 executable with the notices for that build:

```sh
mkdir -p dist
tar -czf dist/scuttle-0.1.0-linux-amd64.tar.gz scuttle THIRD-PARTY-NOTICES.txt
```

Send the archive. The recipient can extract it with
`tar -xzf scuttle-0.1.0-linux-amd64.tar.gz` and run
`./scuttle --demo` immediately. Managing real images also requires a Docker
CLI with access to the target daemon.

On Linux, install the built or extracted executable for your account:

```sh
mkdir -p ~/.local/bin
install -m 0755 ./scuttle ~/.local/bin/scuttle
~/.local/bin/scuttle --version
```

Run `scuttle` from any directory if `~/.local/bin` is on your `PATH`. Otherwise
add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile and open a new
login shell. On machines that already use `docktidy` or `dimgs`, those names
can be symlinks to `scuttle`. The install command above creates only `scuttle`.

The interface uses a dark color theme, bordered table, alternating rows, and
filled mouse controls. The background covers the entire terminal viewport,
including gaps and unused space, without changing the terminal default colors.
Passive hover updates are coalesced to at most 60 per second and reuse the frame
while the pointer remains over the same control; clicks and drags are immediate.
Teal marks selections, amber marks protected images, and
the removal button turns coral when a selection is ready for review. Colors are enabled by default even if the shell
sets `NO_COLOR`. SSH sessions with fewer colors use a dedicated indexed palette.
Use `scuttle --color=basic` for 16 colors, `scuttle --color=auto` to honor terminal color preferences or
`scuttle --color=never` for a monochrome display. A 70-column by 22-row terminal is
the minimum. Columns fit the available width by default; wider terminals reveal
more text.

## Remote Docker hosts

Scuttle invokes the installed Docker CLI and inherits its environment for every
query and removal, including `DOCKER_HOST`, `DOCKER_CONTEXT`, `DOCKER_TLS_VERIFY`,
and `DOCKER_CERT_PATH`. `DOCKER_HOST` is singular. Docker chooses the connection;
Scuttle does not SSH into a machine to install itself or silently fall back to a
local daemon if that connection fails.

If a truck is reachable from a management workstation, log in to that workstation
and run the command below there. Use the SSH account and hostname you normally
use **from the workstation** to reach the truck. That account needs access to
Docker on the truck. Check the target in Scuttle's header before selecting images.

```sh
env -u DOCKER_CONTEXT DOCKER_HOST=ssh://user@docker-host scuttle
```

Or use an existing Docker context:

```sh
DOCKER_CONTEXT=my-remote-context scuttle
```

`DOCKER_CONTEXT` takes precedence over `DOCKER_HOST`. If you already exported the
connection variables in your shell, simply run `scuttle`. TLS connections inherit
the same certificate settings as `docker`; no extra Scuttle configuration is
needed. Start a new process when changing environment variables. The header and
removal review identify the target context/host and daemon. Protection is scoped
to that daemon's ID and stored on the machine running Scuttle. Before removal,
the daemon ID is rechecked; a changed target is skipped. Docker context selection
can change in another terminal, so avoid changing it during an active cleanup.

Docker documentation: [CLI environment variables](https://docs.docker.com/reference/cli/docker/#environment-variables),
[SSH and TLS connections](https://docs.docker.com/engine/security/protect-access/).

## Mouse controls

- Drag the `┆` dividers in the header left or right to resize columns.
  Columns fit the terminal by default; **Menu → Fit columns** restores that layout.
  Manual widths last for the current session, including refreshes; use the
  horizontal column controls when wider columns extend beyond the screen.
- Open **Filters** and pick a column. Applied filters appear above the table.
  Name, tag and ID support contains/starts with/ends with/equals (case-insensitive).
  Age supports older/newer/between with `h`, `d`, `w`, `mo` (30 days), or `y`
  (365 days). Created supports before/after/range using local `YYYY-MM-DD` dates;
  before/after exclude the named day, and a range includes both endpoint days.
  Size supports greater/less/between with decimal or binary units, such as GB
  and GiB. Status choices combine with OR; filters on different columns combine
  with AND, alongside the quick search and current view.
- Filters, details and removal reviews appear as centered popups over the dimmed
  table. Click outside a popup to cancel/close it; the click does not reach the
  table underneath. Clicking inside its blank areas leaves it open.
- Click a popup's inputs to type values, then **Apply**; **Cancel** or clicking
  outside leaves the current query unchanged. **Erase** empties an input. Click a chip's `x` to remove
  its filter, or **Clear** to clear column filters and quick search. Chips shorten
  to column names when space is tight; open a column editor for its full values.
  Filters remain in memory for the session and survive Docker refreshes.
- Click column headers to sort, and click the primary header again to change
  direction. Each sort is stable: Date followed by Name retains date ordering
  among rows with equal names. Arrows in the column headings show direction; numbers mark secondary priorities.
- Click a row's checkbox to select or deselect its tag/image. Start a drag on
  a checkbox to select a range; starting on a selected checkbox instead deselects
  the dragged range. Shift-click or Ctrl-click another checkbox to extend from the last
  checkbox anchor. For the same range with plain clicks, check the first box,
  click **Select range** in the footer, then click the last box. The endpoints
  can be on different pages. **Cancel range** or Esc cancels the pending gesture.
  Clicking the row body focuses it without changing selection.
  Protected rows are skipped. Range selection follows the current sort/filter;
  dragging above or below the table scrolls through longer lists.
- Double-click a row body (or press Enter on the focused row) to inspect all
  aliases, digests, dates, container references and build-reuse uncertainties.
  The row hint explains this interaction; there is no separate Details button.
  Details also work for protected images, without selecting them for removal.
  **Remove this image** opens a separate review for all tags of that image.
  For an untagged image the target is its ID, and the review shows linked
  digests. Other selections stay in the table. The usual container and build
  protections apply. Closing the review preserves your selections. After
  removal, the refresh retains selections that still exist and are selectable.
- Ordinary untagged images remain visible. Known Docker image intermediates are
  hidden by default; **Filters → Show build intermediates** reveals them for inspection, with
  selection/removal blocked and a **BUILD** status. **Untagged** filters by missing
  tags, not by safety or build independence.
- Details show Docker's tagged/top-level/dangling/intermediate classification.
  `COPY --from` consumers and BuildKit stage dependencies are not fully exposed
  by the image listing: even a dangling image may be a useful cached build input.
  Such build reuse is labeled unknown rather than guessed. The tool never lists
  or prunes raw BuildKit cache records; cached-stage image removal can still affect
  future rebuild work, so its review includes that distinction.
- Click **Search** to type a substring. Open **Filters** for the **All images**, **No containers**, **Untagged**
  and **Selected** buttons for quick views. Filtering retains selected hidden rows;
  their count is always shown and they appear in the removal review. **Selected**
  clears quick search and pauses column filters so every selected row is reachable;
  the chip strip says **PAUSED**. Other views resume the same column filters.
- Use the wheel or click the scrollbar to move through rows. Horizontal controls
  appear when columns extend beyond the screen. **Menu** has refresh, fit, reset sort
  and quit. The checkbox in the header selects all eligible visible rows.
- Checkboxes choose removal targets; unchecked images require no action. Status
  reports automatic container/intermediate protections and is not an action.
  For occasional persistent protection, open **Details** and check **Protect
  from removal**. It saves immediately for this daemon and image ID, covers
  every alias, and disables those removal checkboxes. Rows show a small amber
  `[protected]` badge (`[P]` in narrow columns); there is no main-screen action.
  Uncheck the same option in Details to allow selection again. Other selections
  are preserved; protected aliases themselves are deselected.
  New protections live in the platform config directory at `scuttle/protection.json`.
  An existing `docktidy/protection.json` is reused across both command names, so
  protections survive the rename without copying files. Legacy Keep settings are
  not imported. Demo mode never reads or writes real
  protection settings. Refresh reloads protection changes from other instances;
  removal rechecks protection before each image and skips if it cannot read it.
- Click **Remove selected**, review the target grid and scope, then confirm.
  The review groups tags by image and shows how many of its tags are selected.
  **Exact references** shows full IDs, selected tags and linked digests for untagged
  images. Click a tab or press Tab to switch. The target host and confirmation
  stay visible while the grid scrolls. Results include a **Docker output** tab
  for command messages. Enter closes the results.
  Removing one alias may free nothing. Selecting all tags may delete image contents.
  [Preview the removal review](docs/review-preview.png).

Keyboard shortcuts are conveniences: arrows or j/k navigate; Space selects;
Enter opens details; `/` edits the filter; r refreshes; d reviews removals; q quits.
Esc closes a panel or finishes editing. A terminal multiplexer must forward mouse
events; some terminals require Shift to select terminal text while mouse reporting
is active. Shift-click range selection requires the terminal to forward the Shift
modifier to the app; terminals that reserve Shift for text selection may need a
terminal preference changed. Ctrl-click uses the same range gesture. When the
terminal intercepts modifiers, **Select range** and checkbox dragging use plain clicks.

## Removal behavior

The UI starts with no selected rows and no automatic deletion recommendations.
Nothing is removed until the exact selection is reviewed and confirmed.

- Container references include running, stopped and created containers.
- The daemon identity, all current tags/digests and container references are
  rechecked before each image. Changed identities or references are skipped.
- Active builds reported by the existing configured buildx builder block removal.
  If buildx history is unavailable, the review explicitly reports that build
  safety is unknown. Other builders and external consumers cannot be discovered
  reliably from this check; the user still decides whether an image is needed.
- Removals use exact references and `docker image rm --no-prune`, with no force.
  No container, volume, builder-cache or system pruning is performed.
- Nominal selected sizes are deduplicated by image ID and are **not** a physical
  reclaimed-space estimate. Shared layers and BuildKit can retain the data.
- Docker has no atomic conditional removal operation. A concurrent retag/build
  can race the fresh checks; avoid simultaneous image/tag mutation during cleanup.

The tool reads selected image metadata only; image environment variables,
credentials and registry configuration are not inventoried. It inherits Docker
CLI context/environment settings and honors the user's normal Docker access.

## Validation

```sh
go test ./...
go vet ./...
```

Tests use fake Docker responses and demo data. They never delete real Docker
images. Bubble Tea and its Go dependencies are compiled into the executable.
