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
	"github.com/agentoranger/visitor-kiosk/internal/visit"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// ndaRow is one published NDA text in the list of all of them.
type ndaRow struct {
	ID        int64
	Published string
	By        string
	SHA256    string
}

type ndaPage struct {
	// Current is nil until a text is published: the kiosks then show the
	// attention page.
	Current *ndaRow
	Text    []string
	History []ndaRow
	// Draft and Problem bring a refused text back to the form.
	Draft   string
	Problem string
}

func (h *Handler) ndaData(r *http.Request) (ndaPage, error) {
	var page ndaPage
	list, err := h.store.NDAs(r.Context())
	if err != nil {
		return page, err
	}
	for i, n := range list {
		// The NDA has no site: its times are shown in the first site's zone.
		row := ndaRow{ID: n.ID, Published: h.when("", n.PublishedAt), By: n.PublishedBy, SHA256: n.SHA256}
		if i == 0 {
			page.Current, page.Text = &row, visit.Paragraphs(n.Body)
		}
		page.History = append(page.History, row)
	}
	return page, nil
}

func (h *Handler) nda(w http.ResponseWriter, r *http.Request, user store.User) {
	page, err := h.ndaData(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, "nda", "NDA text", user, page)
}

// publishNDA makes a new text the current one. Earlier visits keep pointing
// at the text they agreed to, and every idle kiosk loads the new one within
// a minute.
func (h *Handler) publishNDA(w http.ResponseWriter, r *http.Request, user store.User) {
	text := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))
	problem := ""
	current, err := h.store.CurrentNDA(r.Context())
	switch {
	case err != nil && !errors.Is(err, store.ErrNotFound):
		h.fail(w, r, err)
		return
	case text == "":
		problem = "The text is empty."
	case !utf8.ValidString(text):
		problem = "The text is not valid text."
	case err == nil && current.Body == text:
		problem = "That is the text already in use."
	}
	if problem != "" {
		page, err := h.ndaData(r)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		page.Draft, page.Problem = text, problem
		h.render(w, r, http.StatusBadRequest, "nda", "NDA text", user, page)
		return
	}
	published, err := h.store.PublishNDA(r.Context(), text, user.Name, h.now())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	web.Note(r.Context(), slog.Int64("nda", published.ID))
	http.Redirect(w, r, "/admin/nda", http.StatusSeeOther)
}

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
	Problem   string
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
	h.render(w, r, http.StatusOK, "kiosks", "Kiosks", user, page)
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
	h.render(w, r, status, "kiosks", "Kiosks", user, page)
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

type verifyPage struct {
	Head store.Head
	// Ran is true on the answer to a Verify: Report then holds what it found.
	Ran    bool
	Report store.Report
	// Recorded is the head the admin entered to compare with, if any.
	Recorded *store.Head
	Problem  string
	Seq      string
	Hash     string
}

func (h *Handler) verifyPage(w http.ResponseWriter, r *http.Request, user store.User) {
	head, err := h.store.Head(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, "verify", "Verify", user, verifyPage{Head: head})
}

// verify checks the whole record, and against a head recorded earlier when
// the admin enters one: a chain that was rewritten or cut short after that
// head was recorded no longer contains it. What it finds raises or clears
// the alert.
func (h *Handler) verify(w http.ResponseWriter, r *http.Request, user store.User) {
	page := verifyPage{
		Seq:  strings.TrimSpace(r.PostFormValue("seq")),
		Hash: strings.ToLower(strings.TrimSpace(r.PostFormValue("hash"))),
	}
	if page.Seq != "" || page.Hash != "" {
		seq, err := strconv.ParseInt(page.Seq, 10, 64)
		if err != nil || seq < 1 || len(page.Hash) != 64 || strings.Trim(page.Hash, "0123456789abcdef") != "" {
			head, err := h.store.Head(r.Context())
			if err != nil {
				h.fail(w, r, err)
				return
			}
			page.Head = head
			page.Problem = "A recorded head is an event number and the 64 characters of its hash."
			h.render(w, r, http.StatusBadRequest, "verify", "Verify", user, page)
			return
		}
		page.Recorded = &store.Head{Seq: seq, Hash: page.Hash}
	}
	report, err := h.store.Verify(r.Context(), page.Recorded)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.alerts.Set(web.ChainBroken, !report.OK())
	web.Note(r.Context(), slog.Int64("events", report.Events), slog.Int("problems", report.Total))
	page.Ran, page.Report, page.Head = true, report, report.Head
	h.render(w, r, http.StatusOK, "verify", "Verify", user, page)
}
