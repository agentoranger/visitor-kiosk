package kiosk

import (
	"bytes"
	"errors"
	"net/http"

	"github.com/agentoranger/visitor-kiosk/internal/media"
	"github.com/agentoranger/visitor-kiosk/internal/settings"
	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/visit"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// kioskPage is what the kiosk page is rendered with. Version, NDA and Look
// are what the page later compares with the health route, to know when to
// load itself anew.
type kioskPage struct {
	Static string
	// Styles is where the stylesheet is, under the name of the look.
	Styles string
	Look   string
	// Headline is the first page's heading: the welcome to whose lobby
	// this is. Where there is a logo it stands for these words.
	Headline string
	// Welcome is the line under it; empty when there is to be none.
	Welcome string
	// Logo is the address of the logo, and LogoDark that of the one a
	// device that is set to dark shows in its place. Background is the
	// address of the picture or, where Video is true, of the video
	// behind every screen. Each is empty when there is none. Backed is
	// true when the screens are cards: on that file, or on a colour.
	Logo, LogoDark, Background string
	Video, Backed              bool
	Version                    string
	NDA                        int64
	Text                       []string // the NDA text's paragraphs
	Site                       string
	// Hosts are the names the page suggests for who the guest is visiting.
	Hosts []string
}

// attentionPage is what the attention page is rendered with.
type attentionPage struct {
	Static string
	Styles string
	// Enroll is true on a device that is not enrolled: the page then holds
	// the field for the one-time code.
	Enroll  bool
	Message string
}

// The attention page's words for an enrollment that did not work. Whatever
// was wrong with a code, the words are the same.
var enrollMessages = map[string]string{
	"failed": "That code did not work. Ask for a new one and try again.",
	"wait":   "Too many attempts. Wait ten minutes, then try again.",
}

// render writes a whole page or, when the template fails, none of it.
func (h *Handler) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	var page bytes.Buffer
	if err := h.templates.ExecuteTemplate(&page, name, data); err != nil {
		broken(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The writer's own error is the client's connection, which is gone.
	_, _ = page.WriteTo(w)
}

// page answers GET /: the kiosk page on an enrolled tablet once an NDA text
// is published, and until then a neutral page that says the kiosk needs
// attention and shows nothing else.
func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	now := h.settings.Get()
	attention := attentionPage{Static: h.static, Styles: "/look/" + now.Look}
	d, err := h.device(r)
	switch {
	case errors.Is(err, store.ErrNotFound):
		attention.Enroll = true
		attention.Message = enrollMessages[r.URL.Query().Get("enroll")]
		h.render(w, r, "attention.html", attention)
		return
	case err != nil:
		broken(w, r, err)
		return
	}
	// Chrome keeps no cookie longer than 400 days: each load starts the 400
	// days again, whatever page the tablet then gets.
	web.SetCookie(w, cookieName, web.Cookie(r, cookieName), cookieLife, http.SameSiteStrictMode)
	nda, err := h.store.CurrentNDA(r.Context())
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.render(w, r, "attention.html", attention)
		return
	case err != nil:
		broken(w, r, err)
		return
	}
	hosts, err := h.store.Suggestions(r.Context(), d.Site)
	if err != nil {
		broken(w, r, err)
		return
	}
	var backdrop media.File
	if now.Background == settings.BackgroundMedia {
		backdrop = now.Media.Background
	}
	headline := "Welcome"
	if now.Organization != "" {
		headline += " to " + now.Organization
	}
	// One logo serves every page. Where there are two, a look that is
	// held to one mode names its own, and one that follows the device
	// leaves the choice to the device.
	logo, dark := now.Media.Logo.URL(), now.Media.LogoDark.URL()
	switch {
	case logo == "", dark != "" && now.Theme.Mode == "dark":
		logo, dark = dark, ""
	case now.Theme.Mode == "light":
		dark = ""
	}
	h.render(w, r, "kiosk.html", kioskPage{
		Static:     h.static,
		Styles:     attention.Styles,
		Look:       now.Look,
		Headline:   headline,
		Welcome:    now.Welcome,
		Logo:       logo,
		LogoDark:   dark,
		Background: backdrop.URL(),
		Video:      backdrop.Video,
		Backed:     now.Background != settings.BackgroundNone,
		Version:    h.version,
		NDA:        nda.ID,
		Text:       visit.Paragraphs(nda.Body),
		Site:       d.Site,
		Hosts:      hosts,
	})
}
