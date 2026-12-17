# Design decisions

Each entry records what was decided, why, and which alternatives were
rejected. Changing a decision means updating this file first.

## D1. The server is a Git remote

Members add garret as a Git remote and `git push` their branches over HTTP
(smart HTTP). Fixes after review are pushed the same way.

- **Why**: several people must be able to upload changes, and every upload
  must be recorded. A remote that accepts pushes does both.
- **Rejected**: reading a local repository path on the host (only the host
  owner could update code); uploading patch files or bundles (manual and hard
  to track per branch).

## D2. Invitation-based accounts and personal tokens

The first start creates an administrator. The administrator issues single-use
invitation links. An invited person chooses a username and password. Git
pushes authenticate with a personal access token.

- **Why**: garret holds undisclosed vulnerability fixes, so being on the
  subnet is not enough to prove identity. Invitations avoid the administrator
  handling other people's passwords.
- **Rejected**: name-only identity (anyone on the network can impersonate
  anyone); administrator-created accounts (works, but the administrator must
  hand out passwords).

## D3. Subnet detection with explicit override

By default garret derives the allowed network from the host's interface
address (for example `192.168.0.12/24` allows `192.168.0.0/24`). An explicit
`--allow <CIDR>` takes precedence. If more than one candidate interface
exists, garret refuses to start and asks for `--allow`, unless one of them
is the network chosen at the first start (D19). Only the TCP peer
address is trusted; forwarding headers are ignored. Public address ranges are
refused at startup.

- **Why**: zero configuration in the common case, but a wrong boundary leaks
  undisclosed fixes, so ambiguity stops the server instead of guessing.
- **Rejected**: detection only (silently picks the wrong interface);
  explicit configuration only (setup friction).

## D4. Branch-based reviews with revisions and per-commit reading

One branch is one review. Every push that moves the branch head creates a new
revision. Earlier revisions are preserved under hidden refs even after a force
push. Reviewers can read and comment on each commit, a range of commits, or
the whole revision. A verdict (approve or request changes) applies to the
review as a whole.

- **Why**: the team splits a fix into reviewable commits and reviews them one
  by one, while keeping the familiar branch workflow. Preserving revisions
  keeps the history of the fix and the context of old comments.
- **Rejected**: Gerrit-style one-commit-per-change (requires `Change-Id` hooks
  and an amend-based workflow); branch reviews without revisions (force pushes
  erase history); per-commit verdicts (commit identity across rebases needs
  `git patch-id` matching; can be added later).

## D5. First-release collaboration features

Included: line comments with threaded replies and resolution, review-level
comments, verdicts and review states, revision-to-revision diffs, comment
porting to new revisions, live updates, an in-app inbox with mentions, file
attachments, standalone discussion posts, and simultaneous multi-author
editing.

Deferred: suggested code changes, server-side merge, search.
Excluded: real-time chat (threads plus live updates cover it, and chat
scatters the record).

## D6. Collaborative editing scope

Discussion posts and review descriptions are edited collaboratively in real
time. Comments have a single author.

- **Why**: a comment is an opinion that must stay attributable. Plans and
  analysis notes are where several people write at once.
- **Rejected**: collaborative editing everywhere (blurs who said what);
  no collaborative editing (last-writer conflicts only).

## D7. Yjs in the browser, ygo on the server

The browser uses [Yjs](https://github.com/yjs/yjs). The server holds the same
documents with [ygo](https://github.com/reearth/ygo), a pure-Go,
Yjs-compatible implementation. The server relays updates, stores every
received update together with its author, and extracts the current text for
history, export and mention detection.

- **Why**: a proven CRDT on the client, and a server that can read documents
  itself instead of trusting client-provided text snapshots.
- **Rejected**: a custom RGA implementation on the server (high verification
  cost for a secondary feature); client-sent text snapshots (the server could
  not verify them); running `ywasm` under a Go WebAssembly runtime (no
  evidence it works, and slower).

## D8. Edit history, soft delete and immutable verdicts

Edits keep previous versions. Deletion hides content but keeps it. Verdicts
and state changes are append-only; changing a verdict means recording a new
one. Administrators can permanently erase a single item (the fact of the
erasure is kept) and can export and erase a whole project.

- **Why**: the record must be traceable but correctable, and sensitive data
  must be removable once the fix is public.
- **Rejected**: fully immutable records (no way to remove a leaked secret);
  free editing and hard deletes (no trail).

## D9. Embedded SQLite

Data lives in SQLite through the pure-Go driver `modernc.org/sqlite` in WAL
mode. Storage access sits behind repository interfaces.

- **Why**: nothing to install, enough for a handful of concurrent writers,
  and cross-compilation without cgo. The interfaces keep a path to PostgreSQL.
- **Rejected**: PostgreSQL (separate server to run); embedded key-value stores
  (history queries would be hand-written).

## D10. React frontend embedded in the binary

The web UI uses React, TypeScript and Vite. The build output is embedded with
`go:embed`, so garret ships as one executable.

- **Why**: the widest choice of diff, editor (CodeMirror 6) and Yjs
  integrations, and the most familiar stack for contributors.
- **Rejected**: Svelte (smaller, but fewer ready components); server-rendered
  templates with htmx (collaborative editing and rich diffs need a client
  application anyway).

Libraries and build (decided at the start of stage 6):

| Concern | Choice | Rejected |
|---|---|---|
| Routing | react-router | TanStack Router (ten packages), wouter (single maintainer), a hand-written router |
| Server data and cache | TanStack Query | SWR, hand-written hooks |
| Interface strings (English and Korean) | A small module of our own: one JSON catalog per language and the browser's `Intl` APIs; keys are checked by TypeScript and a test fails on any missing translation | i18next, react-intl, Lingui |
| Markdown | marked with raw HTML off, then DOMPurify with an allow-list; one function does both and is the only place that writes HTML | react-markdown (unified ecosystem), markdown-it, a hand-written renderer |
| Interactive components (menus, tabs, combo boxes, tooltips) | React Aria Components; native `<dialog>` where it is enough | Base UI, Radix, hand-written ARIA patterns |
| Embedding | A placeholder page is committed and embedded by default; `make build` and release builds run Vite and embed the real build with the `webui` build tag | committing the build output (unreviewable, grows the repository), requiring Node for every Go build |

- **Why**: preventing incidents comes before dependency count where a
  mistake is an incident: script injection through comments, and screens
  that cannot be used with a keyboard or a screen reader. There garret
  uses proven libraries. Everywhere else it keeps dependencies minimal.
- A binary built without the web interface says so at startup and in
  `garret version`, release builds refuse the placeholder, and CI tests the
  real build.

## D11. HTTPS by default, device certificates on by default

garret runs a private certificate authority. The server certificate is valid
for 7 days and rotates automatically; members trust the CA once, through the
fingerprint embedded in their invitation link. Every device also needs a
client certificate (mutual TLS), valid for 7 days:

- a device gets its first certificate only through an invitation link;
- a device renews only by presenting its current, valid certificate;
- a background job on the device renews automatically;
- renewal follows one line per device: the server renews only once less
  than half of the validity remains, only the newest certificate of the
  line, and revoking any certificate revokes the whole line.

`--client-cert=off` disables mutual TLS for access points the team fully
controls, with a warning at every start. Supported browsers are the latest
Chrome and Safari. Plain HTTP requires an explicit `--insecure-http`. Details
are in [security.md](security.md#transport-security-and-device-certificates).

- **Why**: the main deployment is a shared office access point where people
  outside the fix are connected. With login alone they could still reach the
  login page and learn that a private review server exists. With mutual TLS
  their handshake fails. Short-lived certificates limit the damage of a
  leaked key, and the CA keeps rotation invisible to members.
- **Rejected**: server certificate and login only (exposes the login surface
  on shared access points); mutual TLS that cannot be turned off (forces the
  enrollment cost on teams with a private access point); a self-signed server
  certificate re-trusted every 7 days (every member reconfigures weekly);
  mutual TLS for Git only (the web UI shows the same code and comments).
- **Why one line per device**: renewal needs no password, because the
  background job has none. Without these limits a stolen device key could
  renew without end, and revoking one certificate would leave the
  certificates renewed from it valid. With them, the thief and the owner
  cannot both keep renewing (the second renewal from the same certificate
  fails, which the owner sees), and one revocation ends the device.
- **Rejected**: revoking the previous certificate at renewal (a renewal job
  that crashes after the response and before saving locks the device out);
  no limits, relying on disabling the user (a single device could not be
  revoked).

Data at rest is not encrypted by garret in the first release. Files are
created with owner-only permissions, garret warns at startup when disk
encryption appears to be off, and finished projects are erased with the purge
feature.

- **Why**: anyone who knows a shared Wi-Fi password can observe other
  members' traffic. Repository files must stay readable by `git`, so
  application-level encryption of only the database would protect half the
  data.
  HTTP only was rejected for the same reason.

## D12. sqlc for data access, goose for migrations

Schema and queries are written in SQL. [sqlc](https://github.com/sqlc-dev/sqlc)
generates typed Go code from them at build time; the generated code uses only
`database/sql` and is committed. Schema changes are numbered SQL files applied
by [goose](https://github.com/pressly/goose), embedded in the binary and run
at startup. The ERD and table documentation are generated from the real
schema in CI, so they cannot drift from it.

- **Why**: the record must be exact. Hard deletes, soft deletes, append-only
  tables and project purge all depend on precise SQL, and the concurrency
  model needs explicit transaction boundaries. sqlc keeps every statement
  visible and checks it against the schema before the code compiles. It adds
  no runtime module to the binary.
- **Supply chain**: measured by the modules compiled into the binary. The
  SQLite driver alone pulls 10 modules; goose adds 5. Every link is maintained
  by an organization with active releases.
- **Rejected**: GORM (implicit soft-delete scoping makes an incomplete purge
  easy to miss, zero-value updates are silently skipped, hooks hide side
  effects, and the pure-Go SQLite driver goes through single-maintainer forks
  that pin an old SQLite engine); ent (heavier generated code, less control
  over transactions, extra work to use the pure-Go driver); squirrel for
  dynamic queries (no release since 2023); a hand-written migration runner
  (fewer modules, but new code to verify).

## D13. Definition of done

The first release is done when an end-to-end scenario with three users passes
as an automated test, together with the quality gates. See
[testing.md](testing.md).

Supported server platforms: macOS (required) and Linux (verified in CI, not
release-blocking). Windows is not a target.

## D14. How members join is chosen when the server first starts

`garret serve` asks once, on its first start with a new data directory, how
members will join, and keeps the answer in the data directory:

1. **garret enroll on each laptop** (client certificates on, the default and
   the recommendation): D11 unchanged.
2. **A browser and a password only** (client certificates off): the
   administrator creates accounts under Administration and passes on a
   temporary password; members change it under Account. No program runs on
   members' machines.

Later starts use the kept answer. `--client-cert=on|off` still wins for one
run without changing it; a start without a terminal and without a kept
answer uses client certificates on and keeps that.

`garret admin join-mode enroll|browser`, run on the host, changes the kept
answer from the next start, and records `server.join_mode_changed` in the
audit log. It changes nothing else: issued certificates and open
invitations stay, so a team can switch back without enrolling again.
Switching to enroll lists the enabled accounts without an active
certificate, since they cannot sign in until they have one. The startup
banner names the active mode in both modes.

- **Why a command**: a flag that also stored the mode would sit next to
  `--client-cert`, which applies to one run only, and a forgotten flag is
  what left a team in the wrong mode. A separate command on the host, like
  `garret admin setup`, is a deliberate step.
- **Rejected for the change**: a storing `serve` flag (above); refusing to
  switch to enroll while accounts lack certificates (the one-run flag
  already allows it, and the list makes the consequence visible); revoking
  certificates or invitations when switching to browser (makes switching
  back cost every member a new enrollment).

- **Why**: some teams cannot ask members to install and run a program, and
  the server already supports both modes. Asking at the first start makes
  the choice deliberate and visible instead of a flag a team has to know
  about, while the product keeps device certificates as its default promise.
- **Rejected**: client certificates off by default (gives up the promise of
  D11 for every team); keeping enrollment as the only documented way (shuts
  out teams that cannot run a program); certificate files downloaded in the
  browser (members would re-import a new file every 7 days, and the server
  would generate their private keys).

## D15. Projects can start from a repository on the server's machine

An administrator can create a project from a Git repository that already
exists on the machine running garret, by typing its path. garret checks that
the path is a Git repository, shows its branches, and copies them into the
project. A "Sync from source" button on the project copies new commits and
branches again, recorded as a push by whoever pressed it. Members on other
laptops still bring their branches with `git push`.

- **Why**: the person who runs the server usually has the fix in a local
  repository, and expected to register that repository instead of pushing
  it into an empty one. A button keeps every revision attributable to a
  person, as pushes are (PRODUCT.md, principle 2).
- **Which branches**: the source's local branches, and its remote-tracking
  branches as `<remote>/<branch>` (for example `origin/master`), because a
  clone often has its base branch only as a remote-tracking branch. A local
  branch with the same name wins; `<remote>/HEAD` is skipped.
- **Sync rules**: new branches and fast-forwards are copied; a branch the
  source rewrote is listed and copied only when the person confirms an
  overwrite, because a member may have pushed to the same branch name;
  branches deleted in the source are kept.
- **Rejected**: push only, with instructions (still needs a terminal for the
  most common case); syncing automatically every few seconds (every
  work-in-progress commit would become a revision, and nobody pressed it);
  importing once and pushing afterwards (half of the convenience); a folder
  browser or a scan of the home folder in the web interface (exposes the
  server's file system; a browser's folder picker cannot give a path).

## D16. Reviewers take a revision home as a patch file

The Files tab has a "Download patch" button for the view on screen: a whole
revision, one commit, or a run of commits. The server answers with the
commits as `git format-patch` output (one mbox file, binary changes
included), and a reviewer applies it to their own clone with `git am`.

- **Why**: reviewers want to build and run the fix on their own laptop.
  With members joining by browser (D14) their machines trust neither
  garret's certificate authority nor hold a token, so fetching with Git
  would mean setup work for every reviewer. A file needs only the browser,
  and it is exactly the revision under review: earlier revisions are pinned
  under hidden refs that Git does not serve.
- **Limits**: a comparison of two revisions has no patch (the revisions may
  have different bases); the base commit must exist in the reviewer's clone,
  which holds for a fix to a public project; output over the 64 MiB command
  output limit is refused.
- **Rejected**: commands to fetch the branch with Git (a token and the
  certificate authority on every reviewer's machine, and only the latest
  revision); serving the hidden revision refs (the same setup, and a change
  to what Git advertises); a bundle per revision (needs Git setup to read
  and is larger).


## D17. The server's own addresses count as its origin

A state-changing request or a WebSocket upgrade must name the server in its
`Origin` header. The server accepts its host name (`--host`, the address in
the banner and in clone URLs) and also the other addresses its certificate
already covers: `localhost`, loopback, and each local-network address it
listens on, all on the main port.

- **Why**: members who join by browser (D14) type whatever address works on
  their machine. The default host name ends in `.local` and depends on
  multicast name lookup, which some networks block; members then use the IP
  address, and with a single accepted origin they could load every page but
  not sign in. The address may also change when the lease runs out; the
  listen addresses, the certificate and the accepted origins follow it at
  the next start, without a new certificate authority.
- **Safety**: every accepted origin is this server on its main port, so a
  page that can send it is a page garret served. A cross-site page still
  cannot name any of them. The CSRF token and the `SameSite=Strict` session
  cookie are unchanged, and each origin keeps its own cookie and token.
- **Rejected**: a host name that is an IP address (the certificate authority
  would have to be replaced, and every member would have to trust the new
  one, whenever the address changed); accepting any origin whose host
  matches the request's `Host` header (the header is the client's to set);
  dropping the `Origin` check (the CSRF token would be the only defence).

## D18. Removing a user keeps their record

An administrator can remove a disabled user. The user leaves the user list
in Administration, their username can be given to a new account, and their
password hash, access tokens and device certificates are deleted. Reviews,
verdicts, comments, pushes and the audit log keep pointing at them and keep
showing their display name.

- **Why**: teams want people who left out of the list and their usernames
  free again. Their contributions are part of the review record (D8): who
  approved a change and who asked for it must stay readable.
- **How**: the row stays, so the foreign keys stay valid. `removed_at` is
  set and the username becomes `~` followed by the user ID, which no real
  username can match and no `@mention` can name. Only a disabled user can
  be removed, which keeps the last-administrator rule of `DisableUser`.
  Removal cannot be undone.
- **Rejected**: deleting the row with everything the user wrote (breaks
  D8); deleting only users who left no records (does not cover the people
  the request is about); also replacing the display name in past records
  (the record would no longer say who wrote what; content that must go is
  erased item by item instead, D8).

## D19. The network chosen at the first start settles later ambiguity

When `--allow` is not given and several private networks are on the
machine, garret uses those that lie inside the networks of its certificate
authority. The authority was made at the first start for the allowed
network of that start, either detected or given with `--allow`, and is
never changed afterwards. When none of the candidates is inside it, or
there is no authority yet, garret still refuses to start (D3). It then
prints, on the terminal and not only in the log, each candidate with the
interface it is on and the `--allow` flag that would choose it.

- **Why**: virtual machines, containers and Internet Sharing add private
  networks of their own (on macOS a `bridge` interface) at any time. With
  D3 alone, a server that started yesterday without flags would refuse to
  start today, though nothing about the team's network had changed.
- **Safety**: garret only reuses a boundary that was already set, which is
  what D3 asks for; it never picks a network it has not used before. The
  authority would refuse any other network anyway (the CA cannot vouch
  for it), so nothing new needs to be stored. The remaining risk is the
  one D3 already has with a single network: another place that uses the
  same private range, such as a second `192.168.1.0/24`, is taken for the
  team's. The banner names the allowed network at every start.
- **Rejected**: the interface of the default route (a VPN can take it over,
  and its network would then be opened); skipping interfaces by name (the
  names differ between systems and tools, and Internet Sharing uses the same
  kind of interface as the team's own bridge); keeping D3 as it was (the
  flag would be needed whenever a virtual machine runs).
