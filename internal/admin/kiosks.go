package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// kioskRow is one tablet in the list.
type kioskRow struct {
	ID    int64
	Site  string
	Label string
	State string
	// Active is true while the tablet can still be revoked.
	Active bool
}

type kiosksPage struct {
	Sites []Site
	Rows  []kioskRow
	// Code is the one-time code of the tablet just registered. It is shown
	// on this one answer and never again: only its hash is stored.
	Code      string
	CodeSite  string
	CodeLabel string
	// Waiting is a tablet that has yet to enter its code: the list then
	// renews itself, and shows the tablet as enrolled when it is.
	Waiting bool
	Problem string
}

func (h *Handler) kiosksData(r *http.Request) (kiosksPage, error) {
	page := kiosksPage{Sites: h.settings.Get().Sites}
	list, err := h.store.Kiosks(r.Context())
	if err != nil {
		return page, err
	}
	now := h.now()
	for _, k := range list {
		row := kioskRow{ID: k.ID, Site: k.Site, Label: k.Label, Active: true}
		switch {
		case !k.RevokedAt.IsZero():
			row.State, row.Active = "Revoked "+h.when(k.Site, k.RevokedAt), false
		case !k.EnrolledAt.IsZero():
			row.State = "Enrolled " + h.when(k.Site, k.EnrolledAt)
		case k.CodeExpiresAt.After(now):
			row.State = "Waiting for its code until " + h.when(k.Site, k.CodeExpiresAt)
			page.Waiting = true
		default:
			row.State = "Its code expired unused"
		}
		page.Rows = append(page.Rows, row)
	}
	return page, nil
}

func (h *Handler) kiosks(w http.ResponseWriter, r *http.Request, user store.User) {
	page, err := h.kiosksData(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, "kiosks", user, page)
}

// maxLabel is the longest label a tablet can have.
const maxLabel = 50

// label checks the name an admin gives a tablet.
func label(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || utf8.RuneCountInString(s) > maxLabel {
		return "", false
	}
	for _, r := range s {
		if r != ' ' && !unicode.IsPrint(r) {
			return "", false
		}
	}
	return s, true
}

// createKiosk registers a tablet and shows its one-time code, once, on the
// answer itself: a redirect would put the code in a URL.
func (h *Handler) createKiosk(w http.ResponseWriter, r *http.Request, user store.User) {
	site, known := h.site(r.PostFormValue("site"))
	name, ok := label(r.PostFormValue("label"))
	problem := ""
	switch {
	case !known:
		problem = "Choose one of the kiosk's sites."
	case !ok:
		problem = "The label has to be 1 to 50 characters."
	}
	code := ""
	if problem == "" {
		k, c, err := h.store.CreateKiosk(r.Context(), site.Code, name, h.now())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		web.Note(r.Context(), slog.Int64("kiosk", k.ID))
		code = c
	}
	page, err := h.kiosksData(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if problem != "" {
		status = http.StatusBadRequest
	}
	page.Code, page.CodeSite, page.CodeLabel, page.Problem = code, site.Code, name, problem
	h.render(w, r, status, "kiosks", user, page)
}

// revokeKiosk ends a tablet's access at once.
func (h *Handler) revokeKiosk(w http.ResponseWriter, r *http.Request, user store.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		web.Note(r.Context(), slog.Int64("kiosk", id))
		err = h.store.RevokeKiosk(r.Context(), id, h.now())
	}
	switch {
	case errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange):
		h.say(w, r, http.StatusNotFound, user, "No such kiosk", message{Text: "There is no kiosk with that number that can be revoked.", Link: "/admin/kiosks", LinkText: "Back to the kiosks"})
	case err != nil:
		h.fail(w, r, err)
	default:
		http.Redirect(w, r, "/admin/kiosks", http.StatusSeeOther)
	}
}
