package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/visit"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// aheadDays is how far ahead a guest can be expected.
const aheadDays = 90

// expectedForm is the form as it was sent: a refused one is shown again.
type expectedForm struct {
	Site    string
	Day     string
	Name    string
	Company string
	Host    string
	Purpose string
}

type expectedPage struct {
	Sites []Site
	Rows  []store.Expected
	Form  expectedForm
	// First and Last are the days the form takes, on the calendar of the
	// first of the user's sites.
	First   string
	Last    string
	Problem string
}

// today is the day it is at a site.
func today(site Site, now time.Time) time.Time {
	local := now.In(site.Zone)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, site.Zone)
}

// expectedData reads the page: the expected guests of the user's sites, and
// a form that names the user as the host, which is the usual case.
func (h *Handler) expectedData(r *http.Request, user store.User) (expectedPage, error) {
	page := expectedPage{Sites: h.sitesOf(user), Form: expectedForm{Host: user.Name}}
	if len(page.Sites) == 0 {
		return page, nil
	}
	first := today(page.Sites[0], h.now())
	page.First, page.Last = first.Format(dateLayout), first.AddDate(0, 0, aheadDays).Format(dateLayout)
	page.Form.Day = page.First
	var sites []string
	if !user.Administrator() {
		sites = append([]string{}, user.Sites...)
	}
	var err error
	page.Rows, err = h.store.ExpectedGuests(r.Context(), sites)
	return page, err
}

func (h *Handler) expected(w http.ResponseWriter, r *http.Request, user store.User) {
	page, err := h.expectedData(r, user)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, "expected", "Expected guests", user, page)
}

// The form's fields in the words that start a reason for refusing one.
var expectedFields = map[string]string{
	"name":    "The guest's name",
	"company": "The company",
	"host":    "The host's name",
	"purpose": "The purpose",
}

// expect enters a guest ahead of the visit, for one of the user's own sites
// and a day from today to 90 days ahead on that site's calendar.
func (h *Handler) expect(w http.ResponseWriter, r *http.Request, user store.User) {
	form := expectedForm{
		Site: r.PostFormValue("site"), Day: r.PostFormValue("day"),
		Name: r.PostFormValue("name"), Company: r.PostFormValue("company"),
		Host: r.PostFormValue("host"), Purpose: r.PostFormValue("purpose"),
	}
	problem := ""
	site, known := h.site(form.Site)
	detail, err := visit.Form{Name: form.Name, Company: form.Company, Host: form.Host, Purpose: form.Purpose}.Ahead()
	var field *visit.FieldError
	switch {
	case !known || !user.Allows(form.Site):
		problem = "Choose one of your sites."
	case errors.As(err, &field):
		problem = expectedFields[field.Field] + " " + field.Problem + "."
	case err != nil:
		problem = "The form is not valid."
	default:
		day, err := time.ParseInLocation(dateLayout, form.Day, site.Zone)
		first := today(site, h.now())
		if err != nil || day.Before(first) || day.After(first.AddDate(0, 0, aheadDays)) {
			problem = "The day has to be from today to 90 days ahead."
		}
	}
	if problem != "" {
		page, err := h.expectedData(r, user)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		page.Form, page.Problem = form, problem
		h.render(w, r, http.StatusBadRequest, "expected", "Expected guests", user, page)
		return
	}
	entered, err := h.store.Expect(r.Context(), store.Expected{
		Site: site.Code, Day: form.Day, Name: detail.Name, Company: detail.Company,
		Host: detail.Host, Purpose: detail.Purpose, EnteredBy: user.Name,
	}, h.now())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	web.Note(r.Context(), slog.String("expected", entered.ID), slog.String("site", entered.Site))
	http.Redirect(w, r, "/admin/expected", http.StatusSeeOther)
}

// removeExpected takes back an expected guest that was not used. One of a
// site that is not the Host's is, to the Host, not there.
func (h *Handler) removeExpected(w http.ResponseWriter, r *http.Request, user store.User) {
	id := r.PathValue("id")
	guest, err := store.Expected{}, store.ErrNotFound
	if store.ValidExpectedID(id) {
		web.Note(r.Context(), slog.String("expected", id))
		guest, err = h.store.ExpectedGuest(r.Context(), id)
	}
	if err == nil && !user.Allows(guest.Site) {
		err = store.ErrNotFound
	}
	if err == nil {
		err = h.store.RemoveExpected(r.Context(), id)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.say(w, r, http.StatusNotFound, user, "No such guest", message{Text: "No guest with that id is expected. A guest who checked in is no longer on the list.", Link: "/admin/expected", LinkText: "Back to the expected guests"})
	case err != nil:
		h.fail(w, r, err)
	default:
		http.Redirect(w, r, "/admin/expected", http.StatusSeeOther)
	}
}
