package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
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
	h.render(w, r, http.StatusOK, "nda", user, page)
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
		h.render(w, r, http.StatusBadRequest, "nda", user, page)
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
