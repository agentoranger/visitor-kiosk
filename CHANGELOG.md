# Changelog

What each release changed, for whoever runs a kiosk. The newest release is first. A kiosk moves to a release by itself on its next update run, or at once with Update now on the Updates page.

## Unreleased

### Added

- **License:** Apache License 2.0 with the Commons Clause. Free to use, change and share; not to sell.

## v0.11.0 (2026-12-11)

### Added

- **Updates:** Check for updates, which looks for newer packages and a newer release without installing anything.
- **Updates:** the output of an update run or a check is shown on the page while it runs, and afterwards.
- **Home:** an Administrator can dismiss the setup checklist.
- **Visits:** a US Person column.

### Changed

- **Updates:** Update now starts within seconds. Root's minute run stays for its minute and acts when the page asks, where it used to wait for the next minute.
- **Updates:** the web server holds a request for up to 15 seconds while the service restarts, so a release is a pause for a tablet or a staff page and not an error.
- **Backups:** a restore keeps the kiosks of the installation as they are. A tablet enrolled here stays enrolled and a revoked one stays revoked, so no kiosk is registered again after a restore.
- **Users:** one Save for the whole table. Sites are a list with check marks, and every row has the same buttons, disabled where one does not apply.
- **Visits:** the columns are Name, Company, US Person, Site, Host, Check in, Check out and State, and the name opens the record.
- **Staff pages:** they use the width of the window. The cards of Sign-in, Settings and Web server flow into two columns.
- **Wording:** the setup checklist and the headings of the Updates and Database pages use conventional terms, such as Deployment Status, Last Update, Update Schedule, Maintenance and Integrity Check.

### Fixed

- **NDA text:** the staff page shows the text as the tablet shows it, line for line.

## v0.10.1 (2026-12-11)

The first public release.
