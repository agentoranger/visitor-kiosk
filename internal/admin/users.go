package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/agentoranger/visitor-kiosk/internal/auth"
	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// A local account's sign-in name: lower-case letters, digits, dot, hyphen
// and underscore.
var signInName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// The words for a source and a role.
var (
	sourceWords = map[string]string{
		store.SourceLocal: "Local account", store.SourceOIDC: "Entra ID", store.SourceLDAP: "Active Directory",
	}
	roleWords = map[string]string{store.RoleAdministrator: "Administrator", store.RoleHost: "Host"}
)

// siteBox is one site in a Host's list of sites.
type siteBox struct {
	Code string
	On   bool
}

// userRow is one user on the users page.
type userRow struct {
	ID       int64
	Name     string
	SignIn   string // a local account's sign-in name
	Source   string
	Role     string
	Local    bool
	Host     bool
	Disabled bool
	Given    bool // the password is one the account was given
	Factor   bool
	Seen     string
	Sites    []siteBox
	Self     bool
}

type usersPage struct {
	Rows    []userRow
	Problem string
	Done    string
	MinPass int
	// The create form, brought back after a refusal.
	SignIn, Name, Role string
}

func (h *Handler) usersData(r *http.Request, self store.User) (usersPage, error) {
	page := usersPage{MinPass: auth.MinPassword, Role: store.RoleHost}
	list, err := h.store.Users(r.Context())
	if err != nil {
		return page, err
	}
	for _, u := range list {
		row := userRow{
			ID: u.ID, Name: u.Name, Source: sourceWords[u.Source], Role: roleWords[u.Role],
			Local: u.Source == store.SourceLocal, Host: !u.Administrator(), Disabled: u.Disabled,
			Given: u.MustChange, Factor: len(u.TOTPKey) != 0, Seen: h.when("", u.SeenAt), Self: u.ID == self.ID,
		}
		if row.Local {
			row.SignIn = u.Subject
		}
		for _, site := range h.settings.Get().Sites {
			row.Sites = append(row.Sites, siteBox{Code: site.Code, On: slices.Contains(u.Sites, site.Code)})
		}
		page.Rows = append(page.Rows, row)
	}
	return page, nil
}

func (h *Handler) users(w http.ResponseWriter, r *http.Request, user store.User) {
	page, err := h.usersData(r, user)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, "users", "Users", user, page)
}

// usersAnswer shows the users page after a change, with what was done or
// what was wrong.
func (h *Handler) usersAnswer(w http.ResponseWriter, r *http.Request, user store.User, problem, done string, edit func(*usersPage)) {
	page, err := h.usersData(r, user)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page.Problem, page.Done = problem, done
	code := http.StatusOK
	if problem != "" {
		web.Note(r.Context(), slog.String("refused", problem))
		code = http.StatusBadRequest
		if edit != nil {
			edit(&page)
		}
	}
	h.raiseDefaultPassword(r)
	h.render(w, r, code, "users", "Users", user, page)
}

// givenPassword checks and hashes a password an Administrator gives an
// account, which the account changes at its next sign-in.
func (h *Handler) givenPassword(password string) (stored, problem string, err error) {
	if problem = auth.Acceptable(password); problem != "" {
		return "", problem, nil
	}
	stored, err = h.passwords.Hash(password)
	return stored, "", err
}

// createUser makes a local account.
func (h *Handler) createUser(w http.ResponseWriter, r *http.Request, user store.User) {
	signIn := strings.ToLower(strings.TrimSpace(r.PostFormValue("signin")))
	name := strings.TrimSpace(r.PostFormValue("name"))
	role := r.PostFormValue("role")
	back := func(p *usersPage) { p.SignIn, p.Name, p.Role = signIn, name, role }
	problem := ""
	switch {
	case !signInName.MatchString(signIn):
		problem = "The sign-in name takes lower-case letters, digits, dot, hyphen and underscore, 64 at most."
	case name == "" || utf8.RuneCountInString(name) > 100 || !utf8.ValidString(name):
		problem = "The name needs 1 to 100 characters."
	case roleWords[role] == "":
		problem = "Choose a role."
	}
	if problem != "" {
		h.usersAnswer(w, r, user, problem, "", back)
		return
	}
	stored, problem, err := h.givenPassword(r.PostFormValue("password"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if problem != "" {
		h.usersAnswer(w, r, user, problem, "", back)
		return
	}
	made, err := h.store.CreateLocalUser(r.Context(), signIn, name, role, stored, h.now())
	switch {
	case errors.Is(err, store.ErrTaken):
		h.usersAnswer(w, r, user, "There is a local account with that sign-in name already.", "", back)
	case err != nil:
		h.fail(w, r, err)
	default:
		web.Note(r.Context(), slog.Int64("made_user", made.ID), slog.String("role", role))
		h.usersAnswer(w, r, user, "", "The account "+signIn+" is made. Its first sign-in has to choose a new password.", nil)
	}
}

// changeUser is every form of a user's row: the sites, the role, a new
// password, the second factor cleared, disabled and enabled.
func (h *Handler) changeUser(w http.ResponseWriter, r *http.Request, user store.User) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	target, found := store.User{}, store.ErrNotFound
	if err == nil {
		target, found = h.store.User(ctx, id)
	}
	if errors.Is(found, store.ErrNotFound) {
		h.say(w, r, http.StatusNotFound, user, "No such user", message{Text: "There is no user with that number.", Link: "/admin/users", LinkText: "Back to the users"})
		return
	}
	if found != nil {
		h.fail(w, r, found)
		return
	}
	action := r.PostFormValue("action")
	web.Note(ctx, slog.Int64("changed_user", id), slog.String("change", action))
	problem, done := "", ""
	switch action {
	case "sites":
		var sites []string
		for _, code := range r.PostForm["site"] {
			if _, ok := h.site(code); ok {
				sites = append(sites, code)
			}
		}
		err = h.store.SetUserSites(ctx, id, sites)
		done = "The sites of " + target.Name + " are saved."
	case "role":
		role := r.PostFormValue("role")
		switch {
		case target.Source != store.SourceLocal:
			problem = "The role of that account is given where it signs in, not here."
		case roleWords[role] == "":
			problem = "Choose a role."
		default:
			err = h.store.SetUserRole(ctx, id, role)
			done = target.Name + " is now " + article(roleWords[role]) + "."
		}
	case "password":
		var stored string
		if target.Source != store.SourceLocal {
			problem = "The password of that account is kept where it signs in, not here."
		} else if stored, problem, err = h.givenPassword(r.PostFormValue("password")); err == nil && problem == "" {
			// The Administrator's own session stays; every other of the
			// account ends.
			err = h.store.SetUserPassword(ctx, id, stored, true, web.Cookie(r, sessionCookie))
			done = "The password of " + target.Name + " is set. The next sign-in has to choose a new one."
		}
	case "factor-off":
		err = h.store.SetUserTOTP(ctx, id, nil, 0)
		done = "The second factor of " + target.Name + " is off."
	case "disable", "enable":
		if action == "disable" && id == user.ID {
			problem = "That is your own account."
		} else {
			err = h.store.SetUserDisabled(ctx, id, action == "disable")
			done = target.Name + " is " + action + "d."
		}
	default:
		problem = "That cannot be done."
	}
	if errors.Is(err, store.ErrLastAdministrator) {
		problem, err = "Nothing was changed: that is the last local Administrator, which is the way in when every other sign-in fails.", nil
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if problem != "" {
		done = ""
	}
	h.usersAnswer(w, r, user, problem, done, nil)
}

// article puts "a" or "an" before a role.
func article(role string) string {
	if strings.HasPrefix(role, "A") {
		return "an " + role
	}
	return "a " + role
}
