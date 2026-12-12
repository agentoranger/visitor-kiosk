# Decisions

Why the kiosk is the way it is. [DESIGN.md](DESIGN.md) says what it is; this page says what was chosen over what, what was accepted with each choice, what was left out, and what an organization still has to settle before production.

A change to a **must** of the design, to its routes, settings or limits, or to the dependency budget gets an entry here, in the section it belongs to, with its reason. The page states what stands today. It is not a history: an entry that no longer holds is rewritten or removed.

## What leads

Simplicity, elegance and performance lead. The design is safe, modern and secure, and never a large project: where a requirement can be met with what exists, nothing is added.

## Trade-offs accepted

Each of these was chosen with its price in view.

| Decision | What was accepted with it |
| --- | --- |
| Releases are not signed. | The repository is the one trust root. Whoever can push to it ships code to every kiosk, so the GitHub account's sign-in and the rules on `main` and the tags are what guard production. |
| A kiosk fetches its repository over HTTPS with no credential. | The source is public, and so is the fact that an organization runs it. A setup needs no key, which is what makes it three commands. A private copy takes a deploy key instead. |
| The container builds each release itself, with no CI. | A compiler and git on a production host. The build runs as its own user, offline (`GOPROXY=off`, `GOTOOLCHAIN=local`), with cgo off, so it runs no code of the modules it compiles. |
| No alert is pushed to anyone. | A failed update, an expiring certificate or a broken chain is seen when an Administrator next signs in, and a container that is down when a guest cannot check in. A monitor can be pointed at `/healthz` at any time. |
| The container is not backed up, only the database. | A rebuild from a snapshot loses the visits since that snapshot. A broken system package has no automatic way back: the lobby is on paper until a person acts. |
| The container follows Alpine `latest-stable`. | A new Alpine release arrives untested against the kiosk. |
| Backups are an Administrator's choice, off on a new installation. | A new installation has no backup at all, and says so on every page. |
| A restore and a reset exist, against an append-only record. | An Administrator can replace the record, and can upload a database whose chain was rebuilt from the start. It cannot be done unseen: the upload is checked in full, the new chain's first event names the head it replaced, the log names who did it, and the replaced database stays on the container for seven days. A root-owned switch that must be set first would be the stronger guard and would bring back the shell access the page spares. |
| The check-out list is on the tablet. | Anyone in the lobby sees first names and last initials of today's open visits and can check one out. After the 15 seconds of Undo a wrong check-out stays in the record. |
| Expected guests are on the tablet. | Whoever stands at it can tap a first name and read the name, company, host and purpose that guest's host entered. |
| The tablet suggests the names of a directory group. | The page carries up to 1,000 display names of staff into a lobby. Only the Hosts of the site would be the smaller exposure. |
| The first account is `admin` with the password `password`. | The password is known to everyone until the first sign-in. Against it: the account reaches one page until it has a password of its own, and `/healthz` and every Administrator's page carry `default_password` until then. A one-time setup code printed by provisioning was the alternative. |
| A second factor is offered, not required, unless an Administrator turns the switch on. | An account without one is a password alone, held to five tries in ten minutes. |
| The sign-in limit counts names as well as addresses. | Someone who can reach the sign-in page can keep a name locked out. The count is in memory, another source still signs in, and root has the way back in. |
| Plain LDAP can be chosen. | Names and passwords then cross the network unencrypted. LDAPS is the default, the page warns for as long as the choice stands, and no setting keeps LDAPS and skips the certificate check. |
| A Host's sites are assigned in the app, person by person. | Two places to manage a Host: the source for the role, the app for the sites. |
| The users are in the database. | A snapshot carries password hashes and second-factor keys to wherever backups go, beside the visitors' details it already carries. A rebuilt kiosk gets its users back with the restore. |
| The certificate's key is readable by Caddy's group. | Caddy does not run as root. |
| `doas` and `unix_chkpwd` stay in the container. | They come with the template and with a dependency of the SMB client. Removing them would be undone or broken by the next upgrade, and no account can use them. |
| Root can do anything. | Including rewriting the log and the database. The anchors that survive it are outside the container: a head an Administrator wrote down, a printed visit record, a snapshot at the backup destination. |

Never to be done: the database in a Git repository. History would keep every purged visitor for good, and the data would leave the organization's boundary.

## Why it is built this way

### The record

- **The tablet makes the visit id and sends `PUT /api/visits/{id}`.** The primary key gives idempotency; a header, a column and a lookup are not needed.
- **A visit is its events; no state is stored.** The state is read from the visit's newest event that is not a purge.
- **The detail row has a salt, and Verify recomputes its digest.** Without the salt, the digest left in the chain after a purge would confirm a guess at who visited.
- **The head of the chain is logged daily, and Verify takes a recorded head.** Someone who can write the file can recompute every hash, so a head recorded elsewhere is what a rewritten chain cannot contain.
- **Verify reports and never stops the service.** A broken record is a report in an Administrator's words and an alert. The lobby keeps working.
- **A purge empties the write-ahead log.** `secure_delete` overwrites the row in its page, and the page as it was before stays in the log until a checkpoint.
- **A staff check-out is its own event type, without a kiosk.** Who did it is in the log, which the service cannot alter. The host stays text, and an expected guest stays outside the record: no visit depends on a directory entry or a form that may be gone tomorrow.
- **An expected guest's id is random text, and an entry is never edited.** A row number is handed out again, and a tablet that still showed yesterday's list would use up somebody else's entry. Removing and entering again is one form less to keep right.
- **Migrations only add.** Any older binary runs against any newer schema, so a rollback across several releases is safe with no rule in the binary.
- **Prepared statements are not kept.** A check-in is answered in under half a millisecond at the 99th percentile without them; keeping them would be a struct of statements and their closing for no gain.
- **What the scheduler asks every minute is asked of the read pool.** The close at midnight and the purge take the one write connection only when they have found something to write, so a check-in never waits behind a look that finds nothing. The close remembers, in memory, how far it looked through a site for a midnight and then looks only at the visits an event was written for since; the purge starts from the details that are still there. Neither grows with the length of the record, and a test holds each to its query plan.
- **A page of the newest visits is read from the end of the record.** With a site named, SQLite would take the index of that site's check-ins by time and sort every visit of the site to show eight: measured at 13 ms against a record of 5,000 visits, where reading from the end takes a seventh of a millisecond. The home page counts its day in the database and loads no visit to count it.

### The tablet

- **One document, four screens, no request between them,** and the script is held to about 400 lines. The page learns its version and NDA text from the document itself.
- **The suggested names are a `datalist` in the page.** The browser filters it: no route, no script, no request. The price is that the page holds the whole list.
- **A check-out that cannot be done never says why.** Another site's visit, another day's, a closed one and one that does not exist all answer alike, so the tablet learns nothing.
- **A page load is four requests:** the document, one stylesheet, one module and the icon. Without the icon's link a browser asks for `/favicon.ico` anyway.
- **A page that is an hour old loads itself anew when idle,** counted from its load and not from the last touch: a lobby that is never idle for an hour would keep yesterday's names.
- **The Agreement screen allows five minutes of idle.** A guest who reads carefully touches nothing.
- **A logo is shown through an image element, never drawn into the page.** Nothing in an SVG runs there and nothing of the page's style reaches into it. Two logos, because the look has two palettes.
- **A background makes each screen a card.** Text straight on a photograph cannot be held to the contrast the look was checked for.
- **A background video plays on every device,** also one that asks for fewer animations: hiding it there left a bare page with no word of why.
- **Uploaded media are files beside the database, not rows in it.** A 64 MB video in the database would be in every snapshot and every restore upload.

### Staff, roles and sign-in

- **OpenID Connect for Entra ID, LDAP for Active Directory, local accounts. No SAML:** it does against Entra ID what OIDC already does, and brings an XML signature library.
- **Local accounts are always on and looked up first.** The Sign-in page can be wrong and the directory can be down, and neither may lock out the people who fix it.
- **The role is read from the source at each sign-in.** A session names a user, not a role, so what an Administrator changes applies to the next request.
- **A sign-in is one form:** name, password, and a code that an account without a second factor leaves empty. A second page would need a half-signed-in state.
- **The second factor's key is shown as a QR code and as text,** so that it goes into an app with a camera and into a password manager alike.
- **The way back in is a file and a restart, by root.** Startup is the only code that touches the database, and a command of the binary would run as the wrong user.
- **The sources' two secrets are files, not rows,** like the backup credentials: no snapshot carries the password of the place it is copied to, and a restore or a reset leaves them alone.
- **The log of staff actions is the request log.** It names the route's pattern and never the URL, since a search can hold a visitor's name.
- **The session cookie is `SameSite=Lax`.** A Strict cookie does not survive the redirect back from Microsoft's sign-in.
- **One Save for the users table.** Roles and sites are a table's worth of small choices, and a button per cell made an afternoon of clicks out of one change of duty. The table is one form with one Save; a promotion is applied before a demotion, so that trading the last local Administrator in one save works. What acts on one account and cannot wait for the rest stays a button on its row: a password, the second factor, disable and enable. A row keeps every button, disabled where it does not apply, so that rows line up.
- **One script for the staff pages, and it only adds.** The pages had none until four things were wanted that a form cannot do: follow a run as it writes, ask before a revoke, copy a key, and not lose a table of edits to a stray click. One module of at most 150 lines does those, each asked for by an attribute in the HTML, and a page without script is the same page. It sends no form and renders no page: every answer here is a whole page that can change the navigation, the notices and the look, some answers exist once (a kiosk's code, a second factor's key) and some precede a restart, so a script that saved in the background would be a second way of rendering all of that.
- **A live element is the page asked for again.** The script fetches the address it is on and takes the elements it follows from the answer, as the tablet's script takes the NDA text. No route serves a part of a page, so there is one way a page is made and one test of what it holds. It costs a whole page each second while an update runs: one Administrator, a few minutes, compressed. When nothing is live any more the page is loaded once, whole, and the alerts and whatever else lies around the live elements are the server's again.
- **A page that watches keeps no session alive.** Home renews its numbers every half minute, and a session renews with every request, so a screen nobody is at would have stayed signed in for its eight hours. The browser marks a script's own request (`Sec-Fetch-Dest: empty`), and such a look is answered without counting as use. After 30 minutes the next look is sent to the sign-in, and the page goes there.

### Settings and the look

- **Settings live on the staff pages, in the database, and nothing is required to start.** The service cannot refuse to start without settings that are set on its own pages. Every value is validated where it is entered, and the pages say what is undecided. The settings file remains as provisioning's seed, read once.
- **The retention period has no default.** While it is not set nothing is purged, which is the safe side of an undecided question.
- **A reset keeps the sites, the settings and the look.** How the installation is set up is not test data.
- **The theme is data, never a rule.** A colour is seven characters that parse as hex, and every other choice is one of a fixed few words, so the Appearance page is no way to write CSS into every page. A palette nobody could read is refused.
- **Fixed paths.** The socket and the data directory are not settings: nothing ever sets them to anything else.
- **The setup checklist can be dismissed.** It goes away by itself once every step is complete, and an installation may leave one out on purpose: no backups in a trial, no retention period where the record is kept for good. Any Administrator dismisses it, for every Administrator, and it does not come back; the notice of backups that are off and the two undecided settings stay on the pages whatever the checklist shows.
- **The staff pages are one table.** A page's template, title and place in the navigation are a row of `pages` in `internal/admin`, and the navigation is made from it, so a new page is a row, a template and its routes. What a page says about a change, the problem or that it was made, is one embedded type. The helpers that show a page again stay each page's own: each builds its page from different things, and one generic helper would only move that difference into its arguments.

### The container and root's run

- **The service asks, and root decides.** The service cannot write the web server's configuration, the certificate or the schedule. It writes choices into one folder, and root's run, this binary as `visitor system`, checks every one again. A shell script with `case` patterns and `openssl` was the alternative: the same checks in Go are the ones the page ran, and are covered by the unit tests.
- **No free text reaches the web server.** "An Administrator can change anything" and "safely" pull apart exactly at a box that takes configuration text, so there is none. Caddy's admin endpoint stays off for the same reason.
- **Root reads what the service hands over as PEM alone, without waiting, and gives up in the end.** A PKCS #12 file names its own count of rounds, and a pipe never ends: either would let a taken-over service hold the update lock for good. A run gets four minutes, a failed change another to put back what there was, and the process ends itself half a minute past the latest moment that can take: one limit made of the others, so that it never falls on a run that is putting things back.
- **A change that fails is put back.** Caddy validates it as its own user, is started again, and has to answer the service's health through it.
- **Root's run watches its minute.** Cron cannot start anything more often than each minute, and an Administrator who presses Update now should not wait for one. The run that cron starts stays for 57 seconds, looks at the service's folder each second, and runs again when the request or an offered certificate changed. A daemon of root's own was the alternative: this keeps cron as the only thing that starts root's code, and a run that dies is replaced within the minute. A lock keeps it to one watcher.
- **Caddy holds a request through a restart of the service.** `lb_try_duration 15s` on the one upstream: a release restarts the service, and without it every request of those seconds is a 502, the Updates page's own among them. It is no retry of a request that reached the service.
- **Every name is answered until an Administrator says otherwise,** and a restriction is taken only from a browser that came in under one of the names.
- **The service is started through `su`, with a root logger at the other end of a pipe.** `supervise-daemon` opens a service's log after it has changed user, and the service must not be able to alter its log.
- **The supervisor never gives up,** and a restore or a reset ends the service with exit code 0 on purpose: the supervisor starts it again with the new database.
- **No time-sync service and no SSH server.** A container shares its host's clock, and an operator enters it from the host.
- **`internal/backup` and `internal/apply` are the only packages that start a program,** each with fixed paths, fixed arguments and no shell. Written in Go, the SSH and SMB transports would cost two modules.

### Updates and releases

- **A release is a folder, and one link switches it.** The binary, the Caddyfile, the service script and the update script are updated, and rolled back, together.
- **Provisioning builds nothing itself.** It ends by running the update script, so the first release is built exactly as every later one.
- **Setup is a clone and one script, with nothing brought.** The container makes its own certificate, follows the repository it was cloned from, and everything else is set on the staff pages. A seed folder remains for an installation that is to be complete before anyone signs in.
- **The fetch never forces.** A `main` that moved backwards or a tag that moved stops the run and raises the alert, whatever GitHub's rules were set to.
- **The Go version is part of a release's name.** A rebuild after a Go update is then a release like any other, with the one before it kept.
- **Only a release that was switched in and did not answer healthy is recorded as failed,** and it is never tried again. It would otherwise be built, switched in and rolled back on every run.
- **The health check asks Caddy on the loopback address and does not verify the certificate.** The request never leaves the container, and the certificate has a check of its own.
- **`scripts/release.sh` is the only way a tag is made.** The tag means "this commit passed", which is what a signature would stand in for. There is no Git hook: the workstation has no Go.
- **2 cores and 1 GB.** The build compiles the SQLite module and peaks near 850 MB, most of it file cache. The service itself holds about 20 MB.
- **The code for an installation from before the minute run stays for now.** Only pre-release kiosks ever needed it; it goes in a later release.
- **The update run's output is the service's to read.** The run writes to a file in its own folder, which root owns and the service reads, and the Updates page shows it as a console: the staff pages' script asks for the page again each second and adds what is new, and a browser without script gets the page again every other second. No socket, no stream, and no route for the output alone. The fetch's output passes a filter that takes a credential out of an address. The file holds one run, and a run that was asked for shows nothing of the one before it. Keeping the end of the earlier runs above it, to scroll back to, was built and taken out again: the output was too long to read, and the log in `/var/log` keeps every run.
- **A look is the update run with nothing acted on, not a second program and not a second path.** `--check` goes through the same steps as a run, so what it names is what Update now builds, and a run that finds nothing newer costs what a look costs. The script asks which of the two it is where it would act: the minute run's line in root's crontab, the upgrade (`--simulate`), the build, and the status file, so a look can neither raise nor clear an alert. A look checks the certificate and the service as a run does, and ends with the word a run would end with.
- **Whether an upgrade replaced Caddy is told by its program file, not by reading it.** The run compares the file's inode, size and time before and after the upgrade. It used to compare a checksum, and reading 60 MB twice was 0.66 of the 1.5 seconds of a run with nothing to do, which is why Update now took longer than Check for updates.

### Backups

- **A schedule is a state to reach, not a time to hit.** A backup is due whenever the newest scheduled time has passed without one that worked. The scheduler has no timetable at all: every job runs at startup and each minute, and finds out with one query whether there is anything to do.
- **Seven files named for the weekday,** each replacing the one of a week before, with no clean-up code.
- **A restore and a reset are one mechanism,** staged and applied at startup. No handler swaps a database under running requests.
- **The database a restore or a reset replaces is kept as the closed file itself.** A copy made through SQLite needs every page to read, and a restore is the remedy for a database that no longer reads to its end. The copy before a migration stays a snapshot, because the database is open then. A start that is told to stop while it applies one leaves what is staged for the next start: it was cut short, not refused.
- **An upload is opened as a file nobody else writes,** and its schema is compared statement by statement with what this binary's migrations make, so a file whose triggers were removed is refused.
- **A restore keeps this installation's tablets.** A tablet's enrollment is a fact about the lobby of today, not about the record of the day the snapshot was taken. The restored database gets the current kiosk rows over the snapshot's: an enrolled tablet stays enrolled, and a revoked one stays revoked, which matters more, since a restore must not be a way to bring a revoked tablet back. A reset still ends every enrollment.

### The dependency budget

Six direct modules. Each was weighed against writing the thing by hand:

- `modernc.org/sqlite`: SQLite without cgo, so the binary stays static. It is large, and `vendor/` with it.
- `github.com/coreos/go-oidc/v3` and `golang.org/x/oauth2`: token validation is not to be hand-rolled.
- `github.com/go-ldap/ldap/v3`: writing LDAP's wire format by hand is the worse risk.
- `rsc.io/qr`: draws the second factor's key, and depends on nothing.
- `software.sslmate.com/src/go-pkcs12`: the standard library reads no PKCS #12, and Go's frozen `x/crypto/pkcs12` reads only the old ciphers, where Windows and OpenSSL now write AES.

### The lab

- **Everything is built and tested in the lab.** The workstation has no Go.
- **Two containers are kept between runs:** the builder, so that a check takes a few minutes and not a quarter of an hour, and one kiosk that `show` brings to each new build by its own update run, so that every change can be looked at in a browser with its data kept.
- **The fence is the harness's own:** the allowed host, the pinned certificate, the VMID range and the tag. The lab has no resource pools.
- **One MAC address per VMID.** A container made again takes the lease of the one before it; with random addresses every run took new leases until the DHCP pool was empty.
- **The stand-ins speak the real protocols:** OIDC over HTTPS and LDAP over TLS with nested groups, each in a package that is never in the binary.

## Left out

- **Offline queuing, badge printing, photo capture, emailed invitations, SAML, native Android code.** Outside version 1.
- **Signed releases and a CI system.** See the trade-offs.
- **Certificates from ACME.** The kiosk lives on an internal network with an internal authority. The signing request the page makes is the internal equivalent.
- **HSTS, the other security headers and an access log as choices.** The headers are the service's and tested with it, and an access log would hold search addresses with visitors' names in them.
- **A choice among TLS 1.3's cipher suites, or of the order of key exchange groups.** Go offers none of the first, and the second has one right answer.
- **The container's clock from the staff pages.** Provisioning sets it from the settings file's first site.
- **A live preview of a palette.** The look is mixed from three colours on the server, and a preview would be a second mixer, in script.
- **Saving a form in the background, and a search that filters as it is typed.** The first is a second way of rendering every answer; the second is a request per key for what Enter does.
- **WebP and AVIF, a logo on the staff pages, cropping or dimming a background, the media files in a backup.**
- **Microsoft Graph for the suggested names.** It needs an application permission in the tenant and one more egress rule.
- **A count of rounds checked in an Administrator's own PKCS #12 upload.** Only an Administrator can upload one, and root no longer reads such a file.

## For a later round

- Move the update script out of root's daily jobs, where its link has been since before the minute run and where the script therefore still has to tell a start by the daily job from a start by root's run. Every installed kiosk has the link there, so the move needs root's run to make the new link first.
- "Nightly" in comments where the schedule is now an Administrator's.
- Muted and danger text against each ready-made look, measured in a browser.

## What the lab cannot show

- **A person on the real tablet.** The 60 seconds are a guest's, with the production NDA text on the device the lobby will have.
- **GitHub itself.** The lab's repository stands in for it, over SSH with a key and over HTTP without one. The first kiosk set up from GitHub is the proof of that fetch.
- **Entra ID itself.** The stand-in speaks the same protocol and gets every check wrong in turn in the tests.
- **Active Directory itself.** What only a domain controller shows: the rule for nested membership (`1.2.840.113556.1.4.1941`), the bit test on `userAccountControl`, the limit of 1,000 entries a search, and the controller's certificate against the pasted authority.
- **A list of a thousand names on the tablet's own browser,** and a background video on it.
- **Not held by a test:** the update run's wait for its lock, Caddy's start after its package changed, the service's stop and the log's rotation, which are read from the scripts; four small behaviours of the tablet's script that the browser test passes over; and of the staff pages' script, Copy against a real clipboard and the browser's own question when a changed form is left, which it shows only to a person.

## Before production

The code waits for none of these. Each is the organization's to settle.

| Item | Why it matters |
| --- | --- |
| GitHub rules | `main` rejects force pushes and deletion, and `v*` tags cannot be moved or deleted. Multi-factor sign-in on the account. |
| NDA wording and acceptance | Whether a tap on I agree beside the guest's displayed name, recorded with time, version and hash, meets counsel's bar, and whether the guest is to get a copy. |
| The US person question | Its exact wording, and what a host does when the answer is no. The wording in the page is a placeholder. |
| Retention period | It has no default. Its basis has to count the snapshots and the backup destination. |
| Tablet management | A dedicated kiosk device, or a standalone kiosk browser, that keeps cookies across a restart. |
| Tablet network | The tablet reaches the kiosk on TCP 443 and its own update services, and nothing else internal. |
| Certificate | Its lifetime and template at the organization's authority. |
| `latest-stable` | Whether unattended moves to a new Alpine release meet the organization's change control. |
| Backup destination | A place inside the organization's boundary, an account that can write only one folder there, and the firewall rule to it. |
| Sign-in sources | For Entra ID the app registration with its two app roles. For Active Directory a read-only account, the two groups, a group per site, the authority certificate and the firewall rule. The first sign-in against the real one is the test of it. |
