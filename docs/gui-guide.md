# Using Gitbox

> For everyday users: what each part of the window does, how Gitbox keeps clones in sync, and what to do when a row needs attention.

This guide picks up after [Getting started](getting-started.md). Preferences, terminals, workspaces and updates live in [Customizing Gitbox](customizing.md).

## The main window

The window stacks the logo bar, the session tabs, a content card with the sidebar and view, and the status bar.

The logo bar holds the **GitBox** logo, which folds the sidebar; the [update pill](customizing.md#updates-and-rollback) when a new version is out; **Pull all** and **Fetch all**; **Delete mode** (trash icon); the theme button, which cycles through System, Light and Dark; and **Preferences** (gear icon).

The tabs show **This computer** and each remote host the window has open, and the next launch reopens those hosts. [Remote mode](remote-mode.md) covers hosts, tabs, the session pill and the host colour; everything in this guide works the same in a host's tab. A 4 px band tops the content card: grey on this computer, the host's colour on a remote host.

The status bar keeps two lines. The first shows the most urgent message: a blocked session, then errors, the selected pull request, warnings, progress and information. The second shows live clone counts and makes room for a second urgent message. **+N notices** lists the rest.

On macOS the window has no title row: the window controls sit in the logo bar, and dragging the logo bar or the space around the tabs moves the window, and a double click there follows the system's title bar setting. Windows and Linux keep the system frame. The window opens 1040 px wide, shrinks to 640 × 480, and remembers its size and position; a position left off-screen, for example after unplugging a monitor, recentres on the main display.

**Esc** or a click on the dimmed window closes a dialog, unless it is busy or waits for a choice. Rows, account names and badges answer **Enter** and **Space** when reached with **Tab**. Links open in the browser: `https` at once, `http` after a dialog that shows the full address; other links are refused.

### The sidebar

![The sidebar and the Needs attention view: a Credentials group with a failing account and Fix credential, then clones grouped under Needs attention, Local work and Behind · ready to pull](../assets/screenshot-attention.png)

- **Needs attention** lists the accounts whose credential needs a fix under **Credentials**, then the clones that need action under **Needs attention**, **Local work**, **Behind · ready to pull** and **Not cloned**, with a header per account. A clone nested in another account's container shows an "in *parent*" tag. A row leaves the view as soon as it turns fine.
- **All repos** lists every clone by account.
- **Accounts** lists each account with its logo, health and attention count. Select one to open its view.
- **More** holds **Add account** and, when there are clones Gitbox could not place, **Found on disk**.

The logo, **⌘B** on macOS or **Ctrl+B** elsewhere folds the sidebar to a rail of provider logos with their health mark; hover one for details, click it to switch. Below 780 px of width the sidebar is always a rail. The shortcut does nothing while typing, during first-run setup or on the config recovery screen. Gitbox remembers the view and the fold across restarts, per session.

### The account card

An account's view starts with a card:

1. The health mark and the name, which opens **Edit account**, plus the provider and the ⋯ menu.
2. The health: **Credential works**, **Works, with a warning**, **Offline · can't reach the server**, **Credential failed** or **No credential set up**. The button beside it fixes the problem: **Retry**, **Fix credential** or **Set up credential**.
3. The counts, then **Find** to add the provider's repositories, **New** to create one, and **Pull** for this account's clones. **Find** and **New** need a credential that reaches the provider API, so an SSH account needs a companion token ([Credentials](credentials.md)). Hover a disabled button for the reason.

When a GitHub or GitLab token expires within 14 days, the health reads **Token expires in N days** in orange and **Replace token** appears. Gitea, Forgejo and Bitbucket do not report expiry. A broken credential tints the card red, a warning orange.

### Collapse and expand

Click an account's header in **All repos** or **Needs attention** to fold its clones. The header keeps showing the clone and attention counts, so a fold never hides a problem. A clone with clones below it shows a ▾ chevron in place of its status dot; click it to fold its children. Folds persist in `global.collapsed` ([Configuration reference](config-reference.md)).

## Row statuses

![Clone rows in the common statuses (behind, up to date, not cloned, local changes, local branch, ahead and diverged), with a callout on a branch badge](../assets/annotated-statuses.png)

- **Up to date** (green): matches its upstream.
- **N behind** (magenta): new commits to pull.
- **N local changes · protected** (orange): uncommitted work that Gitbox never touches.
- **N ahead** (blue): commits not pushed yet.
- **Diverged**, **Conflict**, **Upstream gone**, **Error** (red): click the name for details.
- **Not cloned** (grey): **Clone** downloads it.
- **Root offline** (grey): the clone root is missing, for example an unplugged drive.
- **Local branch** (green): a feature branch without upstream, which is normal. A clone with no `origin/HEAD` and no `main` or `master` has no default branch Gitbox can name, so its branches show here too.
- **No upstream** (grey): the default branch has no upstream and needs attention.
- **Detached HEAD** (grey): the clone is on a commit, not a branch, so it has nothing to compare with its upstream; it shows under **Local work**.

A branch badge marks a clone off its default branch, and a red `detached` badge a detached HEAD. When some rows need action, the others fade slightly.

## Keeping clones in sync

### Pull all

**Pull all** runs `git pull --ff-only --no-autostash --prune` on every clean clone that is behind, then clones the projects whose folder is missing. **Pull** on an account card does the same for one account, and a row's **Pull** (marked **FF only**) for one clone.

Just before each pull, Gitbox checks the working tree again and skips a clone with local changes, conflicts or an operation in progress. It never stashes: if an editor writes during the pull and Git refuses, the row reports the new local work. Hover the status to see why a clone was skipped. While a pull runs, the other pull buttons are disabled.

With **Show plan before Pull all** on (off by default), **Pull all** first lists each project and its planned action, warning when the last check may be out of date. **Cancel** closes the plan; **Go** rechecks each update and runs it. The result counts projects skipped since the plan opened.

### Fetch all

**Fetch all** looks for new commits without pulling. Gitbox asks each server what changed (GitHub and GitLab token accounts in batches, others with one `ls-remote` per clone), then fetches the clones that changed, those it cannot verify, and those not fetched for a day, pruning deleted branches. A row's **Fetch** always fetches.

The status bar shows progress, then the result: clones fetched, pulled or cloned, now behind, skipped or failed, and whether local changes stayed untouched. Errors stay until dismissed or fixed.

### Automatic checks

Three settings per session, under **Preferences → This computer → Updates**, keep clones fresh:

- **Quick check** (Off, 1, 5, 15 or 30 minutes; 5 by default) fetches only the clones whose default branch or checked-out upstream changed. It rechecks credentials and pull requests at most every 5 minutes.
- **Maximum fetch age** (1, 6, 12 or 24 hours; 24 by default) gives an older clone a full fetch with prune.
- **Idle sweep** fetches every clone in full, one at a time, while Gitbox is hidden, minimized, unfocused or untouched for 5 minutes. It skips clones fetched in the last hour (30 minutes with a 1-hour maximum age) and clones with a Git lock file, and stops starting fetches when the user returns.

**Off** turns off every automatic network check; **Fetch all** still works. Older builds saved Off as an empty value that now reads as 5 minutes, so choose Off again if needed.

A GitHub or GitLab account without a token, and a clone with a custom fetch refspec, fetch on every check. A fetch from a terminal also resets the maximum-age clock. If Gitbox cannot restore a clone's identity, origin or credential isolation, it warns and skips that clone's fetch.

### When the network is down

Before network work, one short connection per server tells whether it answers; work for a silent server waits. During work Gitbox tests each server every 3 seconds and stops work against one that drops. The status bar names the servers and offers **Retry**, and Gitbox retries quietly about every 30 seconds. Other servers keep working.

### Opening Gitbox again

Reopened within the quick check interval (at least 5 minutes, 15 with the check off) and with an unchanged config, Gitbox shows the last status at once and updates it as checks report. It keeps that status in `status-snapshot.json`, readable only by its owner and free of error text, URLs and tokens.

### Lock files and interrupted work

Background checks never take Git's index lock and keep working while an `index.lock` exists. Gitbox never deletes a lock file and leaves an interrupted pull or clone as Git left it. A clone stopped before it finished shows as incomplete: delete its folder and clone it again.

## The clone page

Click a clone's row, or press Enter on it, to open its page. The page takes the place of the clone list, as Preferences does. Its header shows **Back to the list**, the clone's name, account and status, and every action of the row: the launch buttons, the PR badges, **Pull**, **Fetch**, the ⋯ menu ([Clone actions](#clone-actions)) and **Retry repair**. **Back to the list** or **Esc** returns to the list at the same scroll position, with the focus on the clone's row. A pull or a clone in progress keeps the page open and shows its progress in the header.

In a host's tab the page shows that host's clone. A page stays in the tab that opened it when you switch tabs.

The page has three tabs.

**Changes** shows the branch with its ahead and behind counts, incoming commits, changed files and untracked files, as of the last check. Opening it never fetches or pulls. While the folder has changes, the files show in **Save version**, described below.

**History** shows the clone's history as a graph, newest first. Each row is a saved version (commit) with its message, author, date and short hash. Lines on the left join each version to the one it came from, and branch names show as labels, remote ones with a dashed border.

- **You are here** marks the version the folder shows (HEAD), in cyan.
- While the folder has changes, a dashed **Unsaved changes** node sits above it.
- Versions not published yet have a hollow blue ring, the published copy's branch carries a cloud, and incoming versions a pull would bring in are dashed. The colours match the clone list.

The first 200 versions load at once, and **Load older history** reads 200 more. When the whole history is loaded, the list ends with **The history starts here**. In a narrow window the panel moves under the graph and takes at most 40% of the height. The panel on the right names the clone's state and its next step, or **All up to date**. **Git terms**, on by default, shows the Git term and the hash beside each label; turn it off to hide them. Gitbox keeps that choice on this computer. Reading the history never changes the clone and downloads nothing, in a partial clone and on a remote host alike. With reduced motion turned on in the system, the transitions are short fades.

Click or right-click a branch label to open its menu; right-click a version to open the version's menu, which has no actions yet. **Switch to** moves the folder to that branch (`git switch`). Gitbox checks first, and while the switch is not possible the entry shows a lock and the reason:

- The folder has unsaved changes: save them first. The entry says how many files changed.
- The folder has conflicts, or an operation such as a merge or a rebase is in progress.
- The clone is already on that branch.
- Another folder of the clone, a linked worktree, has that branch open. The entry names the folder.
- A remote branch whose name a local branch already has: switch to the local branch.

A remote branch without a local branch becomes a local branch that tracks it. Gitbox checks again right before it switches, so a change made after the menu opened still stops it. After a switch, a message says how many files in the folder changed and offers **Go back**, which switches back to the previous branch with the same checks, and **You are here** moves to the new branch. In a host's tab the switch runs on the host. A read-only host locks it, with the read-only reason.

The panel on the right also offers the next step. With unsaved changes it shows **Save version** (`git commit`), and the **Changes** tab shows the same panel:

- **Saved as** names the account's name and email. The version carries them as author and committer, whatever the clone or the shell sets.
- Each changed file has a tick. New files start unticked, so a file Git has never seen joins a version only when it is ticked.
- A description field, and the checks Gitbox runs before it saves, each in green once it passes: on a branch, no conflicts and no operation in progress, no file staged in part, no signing that asks for input, and the identity verified.

**Save version** or Cmd+Enter (Ctrl+Enter on Windows and Linux) saves the ticked files, and the new version joins the line. The clone's hooks run, and a hook that refuses the version leaves no new version. While a check fails, the button shows a lock and one sentence with the reason. A clone that signs its commits (`commit.gpgsign`) saves from the terminal: signing can ask for a passphrase or a touch, and Gitbox never turns it off and never waits for a prompt.

With saved versions to publish, the panel shows **Publish** (`git push`). Hovering it shows where the published copy will reach. Gitbox fetches first and publishes only when the branch is ahead and not behind, so publishing only adds and never overwrites. A branch with no published copy asks first, then publishes to origin under its own name and follows it from then on. With incoming versions, **Bring in updates** runs the same fast-forward pull as **Pull**. A protected branch, a token without write permission ([Credentials](credentials.md#token-scopes-by-capability)), a hook on the server and a branch that moved meanwhile each get their own message.

Gitbox never forces a push, never skips hooks and never stages part of a file. Amending, merging, rebasing and resolving conflicts stay in the terminal or editor. In a host's tab, saving and publishing run on the host with the host's credentials; a read-only host locks them.

**Git configuration** shows **Explained contents of .git/config**: each value Git uses for the commit author, the fetch URL, the credential helpers and the sign-in username, with its source. A value that differs from the account is highlighted with the reason, such as a `user.email` in the repository config. **Repair** applies Gitbox's clone maintenance, **Fix credential** opens the credential screen (also offered when the last check failed or the token expires within 14 days), **Open .git/config** opens the file, and **Check again** rereads it.

### Temporary layout switch

While the layout of the page is being chosen, **Preferences → General → Appearance → Clone layout (temporary)** decides how an open clone shows:

- **Full page** (default): in place of the clone list.
- **Split**: beside the list, which stays usable; clicking another row opens that clone.
- **Inline**: the tabs below the clone's row, with **Open as page** to open the full page.

Gitbox keeps the choice on this computer. Only one layout will remain, and this setting goes away then.

### Pull request badges

With **PR / reviews** on, rows show 📝 with the open pull requests the account authored and 👀 with those awaiting its review. Click a badge to step through them in the status bar with **Next PR**, a link to each, a link to all pull requests on the provider, and **Dismiss**. "This list may be incomplete." means the provider returned a partial list.

## What the messages mean

| Message | What to do |
| --- | --- |
| Can’t reach the server, The Git operation timed out, The server took too long to answer | Check the connection and click **Retry**. |
| Sign-in needed | Click **Fix credential**. |
| The token lacks permission | Click **Open token page** and create a token with the listed permissions. |
| Access denied, The server couldn’t find the resource, The online repository can’t be found | Check that the item exists and the account can access it. |
| Server busy, try later, The server reported an error | Wait, then **Retry**. |
| Changes in the clone | **Open in editor**: Gitbox updates only clean clones. |
| The branches need a merge, Conflicts need attention, No upstream branch | **Open terminal** and fix it with a Git tool. |
| The repository is busy | Another Git process holds it. Wait, then **Retry**. |
| The Git operation was cancelled | Start it again. |
| Git repository unavailable | Check that the configured folder holds the clone. |
| The online copy can’t be found | Check access. **Re-add online repository…** creates an empty online repository, and the clone's history is published separately with a Git tool. **Stop showing this project** keeps the folder. |
| Drive not connected | Reconnect the drive or mount the folder. |
| Gitbox paused this clone for safety | The clone's own config sets `core.hooksPath` outside the clone, `core.fsmonitor` to a program, or a `url.*.insteadOf` rule that sends the origin elsewhere. Open **How to fix it**, run the first command to find the setting, remove it if nobody added it on purpose, and fetch again. Global and system Git config never pause a clone. |
| Something went wrong | **Show details** when available. |

## Clones found on disk

Gitbox scans the clone roots at startup, on window focus, after **Fetch all** and when the roots change. A clone it recognises joins its account in place, a moved clone keeps its entry, a deleted one shows **Not cloned**, and one under a missing root shows **Root offline**. Gitbox never moves a clone.

A clone is recognised when one account on its server scores above every other and above a bare server match: the URL owner equals the username (+3), the clone sits in the account's folder (+5), the HTTPS URL embeds the username (+10), or `credential.<url>.username` names it (+10). Adopted clones get credential isolation, the account's identity and a matching remote URL.

![The Unmatched clones dialog: a skipped-folder notice with Show folders, then three clones with their reasons (no remote, no account on this server, several accounts match), an Account picker with Adopt, Add account, folder and terminal buttons, and Ignore](../assets/screenshot-found-on-disk.png)

The rest waits in **Unmatched clones**, opened from **Found on disk**, with a reason:

- **matches the server only** or **several accounts match**: pick the account.
- **no account on this server**: **Add account**, then **Adopt**.
- **no remote**: run `git remote add origin <url>` in a terminal.
- **already tracked at another path**: ignore the extra copy.
- **a git worktree of another clone**: adopt the main clone instead.
- **This clone changed while scanning.**: click **Scan again**.

**Adopt** places the clone in the chosen account. **Ignore** hides it; **Show ignored** lists ignored clones with **Stop ignoring**. Each row has folder and terminal buttons to inspect the clone first.

The list also groups the folders the scan skipped. Roots are scanned eight levels deep and containers to their nested scan depth; **Scan N levels deep** raises that depth by one. **Show folders** lists them. Unreadable folders need their permissions checked.

If Gitbox cannot repair an adopted clone's settings, **Needs attention** says why; fix the cause and click **Retry repair**.

## Clone actions

A cloned row has three launch buttons: the first AI harness, the first editor and the default terminal profile. Its ⋯ menu holds:

1. **Open**: **Navigate to repo**, and **Reveal in Finder** (**Reveal in Explorer** on Windows, **Reveal in files** on Linux).
2. **Open with**: every harness and editor, the default terminal profile and the Preferred ones. The row button's tool carries a **default** tag. On a row not cloned yet, these entries say to clone first.
3. **Maintenance**: **Sweep branches**, **Mark as multi-repo container** or **Unmark as multi-repo container**, **Choose workspace…** and **Re-scan for nested clones** ([Customizing Gitbox](customizing.md#vs-code-workspaces-and-multi-repo-containers)).
4. **Stop showing this project** and **Delete clone folder…**.

![A clone's ⋯ menu with the Open, Open with and Maintenance sections, Stop showing this project and Delete clone folder…](../assets/screenshot-menu.png)

**Sweep branches** previews stale branches as **Upstream gone**, **Merged** and **Squashed**, and deletes only merged ones, after checking each tip again. Branches checked out in another worktree, in a rebase or bisect, or set as the default stay. Review the other groups with **Open in a terminal**.

### Linked worktrees

In **All repos** and an account's view, each linked worktree of a clone shows on its own row below the clone, sorted by folder name. The row shows the folder name and path, the branch or **detached HEAD**, a **locked** tag when `git worktree lock` protects it, and **local changes** with the modified, untracked and conflicted counts, or **no local changes**. **changes not checked** means Gitbox ran out of time reading it; the next check fills it in.

The row has the clone's three launch buttons and a ⋯ menu with **Reveal in Finder** (or Explorer, or files) and **Open with**. They open the worktree's folder, as the clone's account, with the same GitHub CLI warning as the clone. A worktree whose folder is gone reads **folder missing** and shows only its path; Git keeps its record until it is pruned in a terminal. Past 32 worktrees, a line reads **and N more linked worktrees**.

Gitbox only lists worktrees: creating, removing and pruning them stays in Git. A worktree folder found under a clone root never joins an account as a clone.

## Account actions

The account's ⋯ menu, on its card and its **All repos** header, works on the account folder: **Navigate to account**, **Reveal in Finder** (or Explorer, or files), **Open with**, **Find projects**, **Create repo**, **Edit account…**, **Change credential…** and **Delete account**. The folder exists once a clone is in it.

### Creating repositories

**New** or **Create repo** asks for the **Owner**, a **Name** (letters, digits, `.`, `_`, `-`; spaces become hyphens), a **Description**, **Private** (on by default) and **Clone after creating** (on, which makes the button **Create & Clone**). With several roots, **Clone root** picks the destination.

### Editing an account

**Edit account…** changes the **Account key** (letters, numbers and hyphens; a rename keeps folders and moves credentials, with **Retry** if a step fails), the provider, URL, username, name, email and default branch, and **Fetches at once**. **Default (2)** keeps a slow server from holding up the rest; accounts on one server share its slots and the lowest value wins, with 8 fetches at most overall. **AI harness folders** gives a harness its own folder for this account ([Customizing Gitbox](customizing.md#per-account-harness-folders)); a missing or invalid one flags the account card.

**Change credential…** verifies and saves a new credential before updating the clones and cleaning up the old one. **Delete current {type} credential** removes the secret. See [Credentials](credentials.md).

### Moving a repository to another account

Gitbox does not transfer repositories; use the provider's transfer. To copy one to another provider, run `git clone --bare <source-url>`, then `git push --all <destination-url>` and `git push --tags <destination-url>` into an empty destination. Then add it with **Find**.

## Removing projects and accounts

**Stop showing this project** drops the entry and keeps the folder. **Show ignored** in **Unmatched clones** brings it back.

**Delete clone folder…** deletes the folder and the entry after **Yes, delete permanently**. When the upstream is gone the clone may be the only copy left, and unpushed commits and local changes are lost for good. A clone holding another repository or linked worktrees needs separate handling. If the folder cannot be removed, the entry stays.

**Delete account** asks for the account name, then removes the account, its token, and its SSH key with its `Host` entry. Clone folders stay unless **Also delete the tracked clone folders on disk** is selected; if one cannot be removed, the account stays for a retry.

The trash icon turns on delete mode: every row gets a ✕ that asks before removing, and the status bar offers **Exit**. In a host's tab, all of this acts on the host.

## Editing gitbox.json by hand

Gitbox reloads `gitbox.json` when its window regains focus. When an outside edit and a Gitbox save touch the same setting, Gitbox keeps the outside edit and offers **Retry**. See [Configuration reference](config-reference.md).
