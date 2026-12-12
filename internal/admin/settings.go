package admin

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/agentoranger/visitor-kiosk/internal/settings"
	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// sections is each page's place in the navigation.
var sections = map[string]string{
	"home": "home", "visits": "visits", "record": "visits", "expected": "expected",
	"nda": "nda", "kiosks": "kiosks", "verify": "verify", "backup": "backup",
	"users": "users", "sources": "sources", "sites": "sites", "settings": "settings",
	"appearance": "appearance", "account": "account",
	"web": "web", "certificate": "certificate", "updates": "updates", "database": "database",
}

// todo is one thing that is still to be done, with the page it is done on.
type todo struct {
	Text     string
	Link     string
	LinkText string
	Done     bool
}

// undecided is what every Administrator's page says until it is set: the
// two settings without which the installation does less than it seems to.
func undecided(now *settings.Current) []todo {
	var list []todo
	if len(now.Sites) == 0 {
		list = append(list, todo{Text: "There is no site yet, so no tablet can be registered and nobody can check in.", Link: "/admin/sites", LinkText: "Add a site"})
	}
	if now.Retention == 0 {
		list = append(list, todo{Text: "No retention period is set, so no visitor's details are ever purged.", Link: "/admin/settings", LinkText: "Decide it"})
	}
	return list
}

// hostName is the name a restore and a reset ask the Administrator to
// type: the public address's, and until that is set the one this request
// was sent to.
func (h *Handler) hostName(r *http.Request) string {
	if address := h.settings.Get().Address; address != nil {
		return address.Hostname()
	}
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host
	}
	return r.Host
}

// microsoft reports whether the sign-in page offers Entra ID: the source is
// on, and there is a public address for Entra ID to send the browser back to.
func (h *Handler) microsoft() bool {
	return h.sources.Settings().OIDC.On && h.sources.RedirectURL() != ""
}

// changed puts a change of the settings on the request's log line.
func changed(r *http.Request, what string) {
	web.Note(r.Context(), slog.String("changed", what))
}

// problemOf returns the words of a change that was not stored, and whether
// the error was one: anything else is the database's.
func problemOf(err error) (string, bool) {
	var problem settings.Problem
	if errors.As(err, &problem) {
		return string(problem), true
	}
	return "", false
}

// The home page.

type siteToday struct {
	Site     Site
	Here     int // checked in today and still on site
	Today    int // checked in today
	Expected int // expected today and not yet arrived
}

type homePage struct {
	Sites []siteToday
	// The three numbers over every site of the user.
	Here, Today, Expected int
	Recent                []visitRow
	// Steps is the way from a new installation to a working lobby, for an
	// Administrator, until every step is complete or one of them dismisses it.
	Steps     []todo
	StepsDone int
	NoSites   bool
	// Day is today, on the installation's clock.
	Day string
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request, user store.User) {
	ctx, now := r.Context(), h.now()
	sites := h.sitesOf(user)
	page := homePage{NoSites: len(sites) == 0, Day: now.In(h.settings.Get().Zone()).Format("Monday, January 2")}
	codes := make([]string, 0, len(sites))
	for _, site := range sites {
		codes = append(codes, site.Code)
	}
	expected, err := h.store.ExpectedGuests(ctx, codes)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	for _, site := range sites {
		row := siteToday{Site: site}
		// Every visit of the day, and not only as many as a page shows: the
		// two numbers are counts.
		visits, err := h.store.Visits(ctx, store.Filter{Site: site.Code, From: site.Midnight(now)})
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, v := range visits {
			row.Today++
			if v.State == store.StateOpen {
				row.Here++
			}
		}
		day := site.Midnight(now).Format(dateLayout)
		for _, guest := range expected {
			if guest.Site == site.Code && guest.Day == day {
				row.Expected++
			}
		}
		page.Sites = append(page.Sites, row)
		page.Here, page.Today, page.Expected = page.Here+row.Here, page.Today+row.Today, page.Expected+row.Expected
	}
	if len(codes) > 0 {
		recent, err := h.store.Visits(ctx, store.Filter{Sites: codes, Limit: 8})
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, v := range recent {
			page.Recent = append(page.Recent, visitRow{
				ID: v.ID, When: h.when(v.Site, v.CheckedIn), Site: v.Site,
				Name: v.Detail.Name, Company: v.Detail.Company, Host: v.Detail.Host,
				State: stateWords(v), Purged: v.Purged,
			})
		}
	}
	if user.Administrator() && !h.settings.Get().SetupDismissed {
		steps, err := h.steps(r, user)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, step := range steps {
			if step.Done {
				page.StepsDone++
			}
		}
		if page.StepsDone < len(steps) {
			page.Steps = steps
		}
	}
	h.render(w, r, http.StatusOK, "home", "Home", user, page)
}

// dismissSetup takes the setup checklist off the home page for good, for
// an installation that leaves a step of it out on purpose.
func (h *Handler) dismissSetup(w http.ResponseWriter, r *http.Request, _ store.User) {
	if err := h.settings.DismissSetup(r.Context()); err != nil {
		h.fail(w, r, err)
		return
	}
	changed(r, "setup checklist dismissed")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// steps is what a new installation needs before its lobby works and its
// record is safe, in the order it is done in.
func (h *Handler) steps(r *http.Request, user store.User) ([]todo, error) {
	now := h.settings.Get()
	_, err := h.store.CurrentNDA(r.Context())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	published := err == nil
	tablets, err := h.store.Kiosks(r.Context())
	if err != nil {
		return nil, err
	}
	enrolled := slices.ContainsFunc(tablets, func(k store.Kiosk) bool { return !k.EnrolledAt.IsZero() && k.RevokedAt.IsZero() })
	steps := []todo{
		{Text: "Configure your organization name", Link: "/admin/settings", LinkText: "Settings", Done: now.Organization != ""},
		{Text: "Configure a site and its time zone", Link: "/admin/sites", LinkText: "Sites", Done: len(now.Sites) > 0},
		{Text: "Publish the visitor agreement", Link: "/admin/nda", LinkText: "NDA text", Done: published},
		{Text: "Register and enroll a kiosk device", Link: "/admin/kiosks", LinkText: "Kiosks", Done: enrolled},
		{Text: "Configure the visitor data retention policy", Link: "/admin/settings", LinkText: "Settings", Done: now.Retention > 0},
		{Text: "Configure external backups", Link: "/admin/backup", LinkText: "Backups", Done: h.backup.Notice() == ""},
	}
	if user.SignsInWithAPassword() {
		steps = append(steps, todo{Text: "Enable two-factor authentication for your account", Link: "/admin/account", LinkText: "Your account", Done: len(user.TOTPKey) > 0})
	}
	return steps, nil
}

// The Sites page.

type siteRow struct {
	Site
	ZoneName string
	Clock    string // the time there now
	Tablets  int
	First    bool
}

type sitesPage struct {
	Rows    []siteRow
	Zones   []string
	Problem string
	Done    string
	// The form to add a site, as it was sent when it was refused.
	Code, Name, Zone string
}

// zones are the time zones the page offers by name. Any other zone of the
// time zone database can be typed.
var zones = []string{
	"America/New_York", "America/Chicago", "America/Denver", "America/Phoenix", "America/Los_Angeles", "America/Anchorage",
	"Pacific/Honolulu", "America/Toronto", "America/Vancouver", "America/Mexico_City", "America/Sao_Paulo", "America/Bogota",
	"Europe/London", "Europe/Dublin", "Europe/Lisbon", "Europe/Paris", "Europe/Berlin", "Europe/Madrid", "Europe/Rome",
	"Europe/Amsterdam", "Europe/Zurich", "Europe/Stockholm", "Europe/Warsaw", "Europe/Athens", "Europe/Helsinki", "Europe/Istanbul",
	"Africa/Cairo", "Africa/Johannesburg", "Africa/Lagos", "Africa/Nairobi", "Asia/Dubai", "Asia/Riyadh", "Asia/Jerusalem",
	"Asia/Karachi", "Asia/Kolkata", "Asia/Dhaka", "Asia/Bangkok", "Asia/Singapore", "Asia/Hong_Kong", "Asia/Shanghai",
	"Asia/Manila", "Asia/Seoul", "Asia/Tokyo", "Australia/Perth", "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney",
	"Pacific/Auckland", "UTC",
}

func (h *Handler) sitesData(r *http.Request) (sitesPage, error) {
	page := sitesPage{Zones: zones}
	tablets, err := h.store.Kiosks(r.Context())
	if err != nil {
		return page, err
	}
	for i, site := range h.settings.Get().Sites {
		row := siteRow{Site: site, ZoneName: site.Zone.String(), Clock: h.now().In(site.Zone).Format("Mon 3:04 PM MST"), First: i == 0}
		for _, k := range tablets {
			if k.Site == site.Code && k.RevokedAt.IsZero() {
				row.Tablets++
			}
		}
		page.Rows = append(page.Rows, row)
	}
	return page, nil
}

func (h *Handler) showSites(w http.ResponseWriter, r *http.Request, user store.User, code int, fill func(*sitesPage)) {
	page, err := h.sitesData(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if fill != nil {
		fill(&page)
	}
	h.render(w, r, code, "sites", "Sites", user, page)
}

func (h *Handler) sitesPage(w http.ResponseWriter, r *http.Request, user store.User) {
	h.showSites(w, r, user, http.StatusOK, nil)
}

// saveSite adds a site, or renames one and sets its zone: the form of a
// site that exists carries its code.
func (h *Handler) saveSite(w http.ResponseWriter, r *http.Request, user store.User) {
	code, name, zone := strings.ToUpper(strings.TrimSpace(r.PostFormValue("code"))), r.PostFormValue("name"), r.PostFormValue("zone")
	_, known := h.site(code)
	err := h.settings.SaveSite(r.Context(), code, name, zone)
	if problem, ok := problemOf(err); ok {
		h.showSites(w, r, user, http.StatusBadRequest, func(p *sitesPage) {
			p.Problem = problem
			if !known {
				p.Code, p.Name, p.Zone = code, name, zone
			}
		})
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changed(r, "site "+code)
	h.showSites(w, r, user, http.StatusOK, func(p *sitesPage) {
		if known {
			p.Done = code + " was saved."
		} else {
			p.Done = code + " was added. A tablet can now be registered there, and a Host assigned to it."
		}
	})
}

func (h *Handler) removeSite(w http.ResponseWriter, r *http.Request, user store.User) {
	code := r.PathValue("code")
	err := h.settings.RemoveSite(r.Context(), code)
	switch problem, ok := problemOf(err); {
	case ok:
		h.showSites(w, r, user, http.StatusConflict, func(p *sitesPage) { p.Problem = problem })
	case errors.Is(err, store.ErrNotFound):
		h.say(w, r, http.StatusNotFound, user, "No such site", message{Text: "That site is not there any more.", Link: "/admin/sites", LinkText: "Back to the sites"})
	case err != nil:
		h.fail(w, r, err)
	default:
		changed(r, "site "+code+" removed")
		h.showSites(w, r, user, http.StatusOK, func(p *sitesPage) {
			p.Done = code + " was removed. Its visits stay in the record."
		})
	}
}

// The Settings page.

type settingsPage struct {
	Organization string
	Address      string
	Retention    string
	// Here is the address this request came to, which the page offers while
	// none is set.
	Here     string
	Callback string
	Problem  string
	Done     string
}

func (h *Handler) settingsData(r *http.Request) settingsPage {
	now := h.settings.Get()
	page := settingsPage{Organization: now.Organization, Here: "https://" + r.Host, Callback: now.Callback()}
	if now.Address != nil {
		page.Address = now.Address.String()
	}
	if now.Retention > 0 {
		page.Retention = strconv.Itoa(now.RetentionDays())
	}
	return page
}

func (h *Handler) settingsPage(w http.ResponseWriter, r *http.Request, user store.User) {
	h.render(w, r, http.StatusOK, "settings", "Settings", user, h.settingsData(r))
}

func (h *Handler) saveSettings(w http.ResponseWriter, r *http.Request, user store.User) {
	organization, address, retention := r.PostFormValue("organization"), r.PostFormValue("address"), r.PostFormValue("retention")
	err := h.settings.SaveGeneral(r.Context(), organization, address, retention)
	if problem, ok := problemOf(err); ok {
		page := h.settingsData(r)
		page.Organization, page.Address, page.Retention, page.Problem = organization, address, retention, problem
		h.render(w, r, http.StatusBadRequest, "settings", "Settings", user, page)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changed(r, "settings")
	page := h.settingsData(r)
	page.Done = "The settings were saved."
	h.render(w, r, http.StatusOK, "settings", "Settings", user, page)
}

// The Appearance page.

type appearancePage struct {
	Theme   web.Theme
	Presets []presetChoice
	// Icons are a few of the library's, drawn in each palette.
	Icons []string
	// Welcome is the line under the logo on the tablet's first page.
	Welcome string
	// Background is what lies behind the tablet's screens, and Backdrop
	// the colour of one that is a colour.
	Background, Backdrop string
	// Media are the places a file can be uploaded to.
	Media   []mediaPlace
	Problem string
	Done    string
}

type presetChoice struct {
	Name string
	web.Theme
	On bool
}

// The icons the page shows a look with: some of a lobby, some of an office.
var sampleIcons = []string{"sign-in", "visitor", "badge", "expected", "kiosk", "agreement", "verified", "backup", "location", "branding"}

func (h *Handler) appearanceData(theme web.Theme) appearancePage {
	now := h.settings.Get()
	page := appearancePage{Theme: theme, Icons: sampleIcons, Welcome: now.Welcome, Media: mediaPlaces(now.Media), Background: now.Background, Backdrop: now.Backdrop}
	for _, preset := range web.Presets {
		page.Presets = append(page.Presets, presetChoice{Name: preset.Name, Theme: preset.Theme, On: preset.Theme == theme})
	}
	return page
}

func (h *Handler) appearancePage(w http.ResponseWriter, r *http.Request, user store.User) {
	h.render(w, r, http.StatusOK, "appearance", "Appearance", user, h.appearanceData(h.settings.Get().Theme))
}

// saveAppearance takes a preset as it is, or the form's own choices.
func (h *Handler) saveAppearance(w http.ResponseWriter, r *http.Request, user store.User) {
	palette := func(mode string) web.Palette {
		return web.Palette{Ink: r.PostFormValue(mode + "_ink"), Accent: r.PostFormValue(mode + "_accent"), Surface: r.PostFormValue(mode + "_surface")}
	}
	tint, err := strconv.Atoi(r.PostFormValue("tint"))
	if err != nil {
		tint = -1
	}
	theme := web.Theme{
		Mode: r.PostFormValue("mode"), Light: palette("light"), Dark: palette("dark"),
		Tint: tint, Corners: r.PostFormValue("corners"), Icons: r.PostFormValue("icons"),
	}
	if name := r.PostFormValue("preset"); name != "" {
		i := slices.IndexFunc(web.Presets, func(p web.Preset) bool { return p.Name == name })
		if i < 0 {
			h.say(w, r, http.StatusBadRequest, user, "No such look", message{Text: "That look is not one of the ready-made ones.", Link: "/admin/appearance", LinkText: "Back to Appearance"})
			return
		}
		theme = web.Presets[i].Theme
	}
	err = h.settings.SaveTheme(r.Context(), theme)
	if problem, ok := problemOf(err); ok {
		page := h.appearanceData(theme)
		page.Problem = problem
		h.render(w, r, http.StatusBadRequest, "appearance", "Appearance", user, page)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	changed(r, "appearance")
	// The page that answers is already drawn in the new look.
	page := h.appearanceData(h.settings.Get().Theme)
	page.Done = "The look was saved. Every staff page has it from now on, and each tablet within a minute."
	h.render(w, r, http.StatusOK, "appearance", "Appearance", user, page)
}
