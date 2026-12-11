//go:build browser

package kiosk

// The kiosk page in a real browser: a headless Chromium loads the page from
// the handlers and a guest's taps are played to it. Nothing else runs the
// page's script, so this test is what proves the guest flow. It is behind a
// build tag because it needs the browser, which the lab's builder has:
//
//	go test -tags browser -run InABrowser ./internal/kiosk
//
// The browser is driven over the DevTools protocol through a pipe, which
// needs nothing but the standard library.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentoranger/visitor-kiosk/internal/store"
	"github.com/agentoranger/visitor-kiosk/internal/web"
)

// faster divides every timer of the page by ten, so that the idle reset of
// a minute is tested in six seconds. It is loaded before the page's script.
const faster = `{
	const timeout = window.setTimeout, interval = window.setInterval;
	window.setTimeout = (fn, ms, ...rest) => timeout(fn, ms / 10, ...rest);
	window.setInterval = (fn, ms, ...rest) => interval(fn, ms / 10, ...rest);
}`

type browser struct {
	t       *testing.T
	to      *os.File
	from    *bufio.Reader
	next    int
	session string
}

func startBrowser(t *testing.T) *browser {
	t.Helper()
	path := os.Getenv("CHROMIUM")
	if path == "" {
		path = "chromium-headless-shell"
	}
	// The profile is not the test's own temporary folder: the browser's
	// helpers still write to it for a moment after the browser is ended,
	// and a folder that cannot be removed at once is no failure of the page.
	profile, err := os.MkdirTemp("", "kiosk-browser")
	if err != nil {
		t.Fatal(err)
	}
	// The browser reads commands on its descriptor 3 and answers on 4.
	commandsOut, commandsIn, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	answersOut, answersIn, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "--headless", "--no-sandbox", "--disable-gpu", "--remote-debugging-pipe",
		"--ignore-certificate-errors", "--window-size=1280,800", "--user-data-dir="+profile, "about:blank")
	cmd.ExtraFiles = []*os.File{commandsOut, answersIn}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", path, err)
	}
	commandsOut.Close()
	answersIn.Close()
	// A browser that hangs is ended, which ends the read the test waits in.
	watchdog := time.AfterFunc(3*time.Minute, func() { cmd.Process.Kill() })
	t.Cleanup(func() {
		watchdog.Stop()
		cmd.Process.Kill()
		cmd.Wait()
		commandsIn.Close()
		answersOut.Close()
		for range 20 {
			if os.RemoveAll(profile) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})

	b := &browser{t: t, to: commandsIn, from: bufio.NewReaderSize(answersOut, 1<<20)}
	var target struct{ TargetID string }
	b.call("Target.createTarget", map[string]any{"url": "about:blank"}, &target)
	var attached struct{ SessionID string }
	b.call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached)
	b.session = attached.SessionID
	b.call("Page.enable", nil, nil)
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": faster}, nil)
	return b
}

// call sends one command and waits for its answer, passing over the events
// the browser sends in between.
func (b *browser) call(method string, params, result any) error {
	b.t.Helper()
	b.next++
	message := map[string]any{"id": b.next, "method": method}
	if params != nil {
		message["params"] = params
	}
	if b.session != "" {
		message["sessionId"] = b.session
	}
	data, err := json.Marshal(message)
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.to.Write(append(data, 0)); err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	for {
		raw, err := b.from.ReadBytes(0)
		if err != nil {
			b.t.Fatalf("%s: the browser went away: %v", method, err)
		}
		var answer struct {
			ID     int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(raw[:len(raw)-1], &answer); err != nil {
			b.t.Fatalf("%s: %v in %s", method, err, raw)
		}
		if answer.ID != b.next {
			continue
		}
		if answer.Error != nil {
			return fmt.Errorf("%s: %s", method, answer.Error.Message)
		}
		if result != nil {
			if err := json.Unmarshal(answer.Result, result); err != nil {
				b.t.Fatalf("%s: %v", method, err)
			}
		}
		return nil
	}
}

// eval runs an expression in the page and returns its value. A promise is
// waited for.
func (b *browser) eval(expression string) (any, error) {
	b.t.Helper()
	var out struct {
		Result           struct{ Value any }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	err := b.call("Runtime.evaluate", map[string]any{
		"expression": expression, "awaitPromise": true, "returnByValue": true,
	}, &out)
	if err != nil {
		return nil, err
	}
	if out.ExceptionDetails != nil {
		return nil, fmt.Errorf("%s: %s %s", expression, out.ExceptionDetails.Text, out.ExceptionDetails.Exception.Description)
	}
	return out.Result.Value, nil
}

// do runs an expression that has to work.
func (b *browser) do(expression string) any {
	b.t.Helper()
	value, err := b.eval(expression)
	if err != nil {
		b.t.Fatal(err)
	}
	return value
}

// wait waits until an expression is true, and fails the test with what the
// page shows when it does not become so.
func (b *browser) wait(what, expression string, patience time.Duration) {
	b.t.Helper()
	deadline := time.Now().Add(patience)
	for {
		// An error here is a page between two documents: look again.
		if value, err := b.eval(expression); err == nil && value == true {
			return
		}
		if time.Now().After(deadline) {
			shown, _ := b.eval(`document.querySelector('main > section:not([hidden])')?.id + ': ' + document.body.innerText`)
			b.t.Fatalf("waited %s for %s; the page shows %v", patience, what, shown)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// screen waits for one screen to be the one shown.
func (b *browser) screen(name string) {
	b.t.Helper()
	b.wait("the "+name+" screen",
		`document.readyState === 'complete' && document.querySelectorAll('main > section:not([hidden])').length === 1 && !document.querySelector('#`+name+`').hidden && !document.querySelector('#`+name+`').inert`,
		5*time.Second)
}

func (b *browser) click(selector string) {
	b.t.Helper()
	b.do(`document.querySelector('` + selector + `').click()`)
}

func (b *browser) text(selector string) string {
	b.t.Helper()
	text, _ := b.do(`document.querySelector('` + selector + `').textContent`).(string)
	return strings.TrimSpace(text)
}

// fill types into the About you form as a guest would, and continues.
func (b *browser) fill(name, company, host, purpose string) {
	b.t.Helper()
	fields := map[string]string{"name": name, "company": company, "host": host, "purpose": purpose}
	for field, value := range fields {
		data, _ := json.Marshal(value)
		b.do(`(() => { const f = document.querySelector('#about form').elements['` + field + `']; f.value = ` + string(data) + `; f.dispatchEvent(new Event('input', { bubbles: true })); })()`)
	}
	b.click(`#about input[name=us_person][value=yes]`)
	b.do(`document.querySelector('#about form').requestSubmit()`)
}

func TestInABrowser(t *testing.T) {
	f := setup(t)
	f.now = time.Now() // the page's requests are spread over real seconds
	// asked counts what the page asks of the server once it is loaded: every
	// request but its files and its look at the status route.
	var asked atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/static/") {
			asked.Add(1)
		}
		f.handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	b := startBrowser(t)
	if err := b.call("Network.setCookie", map[string]any{
		"name": "__Host-kiosk", "value": f.token, "url": server.URL + "/",
		"secure": true, "httpOnly": true, "sameSite": "Strict",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.call("Page.navigate", map[string]any{"url": server.URL + "/"}, nil); err != nil {
		t.Fatal(err)
	}
	b.screen("welcome")
	// The icons are drawn in the look: the fill inside one has the strength
	// the theme gives it, which the library's own style attribute would have
	// set had the content security policy let it, and the theme's colours
	// are the page's.
	if tint := b.do(`getComputedStyle(document.querySelector('#welcome .icon [opacity]')).opacity`); tint != "0.15" {
		t.Errorf("the fill inside an icon has the strength %v, want the theme's 0.15", tint)
	}
	if accent := b.do(`getComputedStyle(document.documentElement).getPropertyValue('--accent').trim()`); accent != "#265DFA" {
		t.Errorf("the page's accent is %v", accent)
	}
	loaded := asked.Load()

	// Check in: Welcome, About you, the agreement, Done.
	b.click(`[data-go=about]`)
	b.screen("about")
	if focused := b.do(`document.activeElement.name`); focused != "name" {
		t.Errorf("the About you screen puts the cursor in %v", focused)
	}
	// A form with nothing in it does not continue.
	b.do(`document.querySelector('#about form').requestSubmit()`)
	time.Sleep(200 * time.Millisecond)
	b.screen("about")
	b.fill("Jane Doe", "Acme", "Sam Host", "Meeting")
	b.screen("agreement")
	if who := b.text("#who"); who != "Jane Doe, Acme" {
		t.Errorf("agreeing as %q", who)
	}
	b.wait("I agree to work: the text fits the screen", `!document.querySelector('#agree').disabled`, 3*time.Second)
	// The budget for a change of screen: no request. The guest is at the
	// third screen, and the server has heard nothing since the page.
	if n := asked.Load() - loaded; n != 0 {
		t.Errorf("the page asked the server %d times between Welcome and the agreement", n)
	}
	b.click("#agree")
	b.screen("done")
	if title, text := b.text("#done-title"), b.text("#done-text"); title != "Thank you, Jane." || text != "You are checked in to see Sam Host." {
		t.Errorf("done: %q %q", title, text)
	}
	visits, err := f.store.Visits(t.Context(), store.Filter{})
	if err != nil || len(visits) != 1 || visits[0].Detail.Name != "Jane Doe" || visits[0].Detail.Company != "Acme" || !visits[0].Detail.USPerson {
		t.Fatalf("stored: %+v, %v", visits, err)
	}

	// Done goes back to Welcome by itself (10 seconds, here 1), and nothing
	// of the last guest is left in the form.
	b.screen("welcome")
	if left := b.do(`[...document.querySelector('#about form').elements].map((e) => e.type === 'radio' ? (e.checked ? 'x' : '') : e.value).join('') + document.querySelector('#who').textContent`); left != "" {
		t.Errorf("left in the form: %q", left)
	}

	// Check out: two taps, then Undo.
	b.click(`[data-go=checkout]`)
	b.screen("checkout")
	b.wait("the list of names", `document.querySelectorAll('#checkout .names button').length === 1`, 3*time.Second)
	if label := b.text("#checkout .names button"); label != "Jane D." {
		t.Errorf("the list shows %q", label)
	}
	if b.do(`document.querySelector('#checkout input').hidden`) != true {
		t.Error("the search box shows for a list of one")
	}
	b.click("#checkout .names button")
	b.screen("done")
	if title := b.text("#done-title"); title != "Goodbye, Jane." {
		t.Errorf("done: %q", title)
	}
	b.click("#undo")
	b.wait("the undo", `document.querySelector('#done-title').textContent === 'Undone.'`, 3*time.Second)
	b.screen("welcome")
	if visits, _ = f.store.Visits(t.Context(), store.Filter{}); visits[0].State != store.StateOpen {
		t.Errorf("after the undo the visit is %s", visits[0].State)
	}

	// A screen with a guest's data on it starts over when nobody touches it
	// (60 seconds, here 6).
	b.click(`[data-go=about]`)
	b.screen("about")
	b.do(`document.querySelector('#about form').elements.name.value = 'Left Behind'`)
	time.Sleep(3 * time.Second)
	b.screen("about")
	b.wait("the idle reset", `!document.querySelector('#welcome').hidden`, 5*time.Second)
	if left := b.do(`document.querySelector('#about form').elements.name.value`); left != "" {
		t.Errorf("the idle reset left %q in the form", left)
	}

	// A new NDA text: the idle kiosk loads itself anew (the look is every 30
	// seconds, here 3). The text is long, so I agree waits for its end.
	long := strings.Repeat("Everything you see here is confidential.\n\n", 80)
	if _, err := f.store.PublishNDA(t.Context(), long, "admin@example.com", f.now); err != nil {
		t.Fatal(err)
	}
	b.wait("the page to load the new NDA text", `document.body.dataset.nda === '2'`, 10*time.Second)
	b.screen("welcome")
	b.click(`[data-go=about]`)
	b.screen("about")
	b.fill("Raj van der Berg", "", "Sam Host", "Delivery")
	b.screen("agreement")
	if who := b.text("#who"); who != "Raj van der Berg" {
		t.Errorf("agreeing as %q", who)
	}
	time.Sleep(300 * time.Millisecond)
	if b.do(`document.querySelector('#agree').disabled`) != true {
		t.Fatal("I agree works before the end of the text was on screen")
	}
	b.do(`document.querySelector('#nda').scrollTo(0, 1e6)`)
	b.wait("I agree to work after the scroll", `!document.querySelector('#agree').disabled`, 3*time.Second)

	// The text is replaced while the guest reads: the check-in is refused,
	// and the new text comes into the page with the guest still at the
	// agreement and nothing typed lost.
	if _, err := f.store.PublishNDA(t.Context(), "A third text.", "admin@example.com", f.now); err != nil {
		t.Fatal(err)
	}
	b.click("#agree")
	b.wait("the third text to come into the page", `document.body.dataset.nda === '3' && document.querySelector('#nda').textContent.includes('A third text.')`, 5*time.Second)
	if visits, _ = f.store.Visits(t.Context(), store.Filter{}); len(visits) != 1 {
		t.Errorf("%d visits after a refused check-in", len(visits))
	}
	b.screen("agreement")
	if who, notice := b.text("#who"), b.text("#notice"); who != "Raj van der Berg" || notice != "This agreement was just updated. Please read it again." {
		t.Errorf("after the new text: agreeing as %q, told %q", who, notice)
	}
	b.wait("I agree to work for the new text", `!document.querySelector('#agree').disabled`, 3*time.Second)
	b.click("#agree")
	b.screen("done")
	if visits, _ = f.store.Visits(t.Context(), store.Filter{}); len(visits) != 2 || visits[0].NDAVersion != 3 && visits[1].NDAVersion != 3 {
		t.Errorf("the check-in under the third text: %+v", visits)
	}
	b.screen("welcome")

	// The text is replaced while a guest types: the page's own look brings
	// it in (every 30 seconds, here 3), and the form keeps what it holds.
	b.click(`[data-go=about]`)
	b.screen("about")
	b.do(`document.querySelector('#about form').elements.name.value = 'Half Typed'`)
	if _, err := f.store.PublishNDA(t.Context(), "A fourth text.", "admin@example.com", f.now); err != nil {
		t.Fatal(err)
	}
	b.wait("the fourth text to come into the page", `document.body.dataset.nda === '4' && document.querySelector('#nda').textContent.includes('A fourth text.')`, 10*time.Second)
	if typed := b.do(`document.querySelector('#about form').elements.name.value`); typed != "Half Typed" || b.do(`document.querySelector('#about').hidden`) != false {
		t.Errorf("the form after the new text holds %v", typed)
	}
	b.click(`#about [data-reset]`)

	// A guest a host entered ahead of the visit: I am expected, a tap on the
	// name, and the form is filled in. The guest answers the one question
	// left and agrees, and the entry is used up.
	f.expect("NYC", 0, "Ada Lovelace")
	b.screen("welcome")
	b.click(`[data-go=about]`)
	b.screen("about")
	b.click(`[data-go=expected]`)
	b.screen("expected")
	b.wait("the list of expected guests", `document.querySelectorAll('#expected .names button').length === 1`, 3*time.Second)
	if label := b.text("#expected .names button"); label != "Ada L." {
		t.Errorf("the expected list shows %q", label)
	}
	b.click("#expected .names button")
	b.screen("about")
	if filled := b.do(`['name', 'company', 'host', 'purpose'].map((n) => document.querySelector('#about form').elements[n].value).join('|')`); filled != "Ada Lovelace|Analytical Engines|Sam Host|A demonstration" {
		t.Errorf("the form was filled in with %v", filled)
	}
	if focused := b.do(`document.activeElement.tagName`); focused != "H1" {
		t.Errorf("a form that was filled in puts the cursor in %v", focused)
	}
	b.click(`#about input[name=us_person][value=no]`)
	b.do(`document.querySelector('#about form').requestSubmit()`)
	b.screen("agreement")
	if who := b.text("#who"); who != "Ada Lovelace, Analytical Engines" {
		t.Errorf("agreeing as %q", who)
	}
	b.wait("I agree to work for the expected guest", `!document.querySelector('#agree').disabled`, 3*time.Second)
	b.click("#agree")
	b.screen("done")
	if title, text := b.text("#done-title"), b.text("#done-text"); title != "Thank you, Ada." || text != "You are checked in to see Sam Host." {
		t.Errorf("done: %q %q", title, text)
	}
	if visits, _ = f.store.Visits(t.Context(), store.Filter{Query: "Lovelace"}); len(visits) != 1 || visits[0].Detail.Purpose != "A demonstration" || visits[0].Detail.USPerson {
		t.Errorf("the expected guest's visit: %+v", visits)
	}
	if left, err := f.store.ExpectedGuests(t.Context(), nil); err != nil || len(left) != 0 {
		t.Errorf("still expected after the check-in: %+v, %v", left, err)
	}
	// With nobody expected, the list says so and the way back is the form.
	b.screen("welcome")
	b.click(`[data-go=about]`)
	b.screen("about")
	b.click(`[data-go=expected]`)
	b.screen("expected")
	b.wait("the words for an empty list", `!document.querySelector('#expected .lead').hidden`, 3*time.Second)
	b.click(`#expected [data-go=about]`)
	b.screen("about")
	b.click(`#about [data-reset]`)

	// The names the page suggests came with the page. One that is an hour
	// old loads itself anew while it is idle on Welcome, and has the names
	// of the directory's last read: here the page's clock is put ahead.
	if n := b.do(`document.querySelectorAll('#hosts option').length`); n != float64(0) {
		t.Errorf("the page suggests %v names before any is known", n)
	}
	if err := f.store.SetDirectoryPeople(t.Context(), "NYC", []string{"Grace Hopper"}); err != nil {
		t.Fatal(err)
	}
	b.screen("welcome")
	b.do(`(() => { const now = Date.now; Date.now = () => now() + 3_700_000; window.old = true; })()`)
	b.wait("the hour-old page to load itself anew", `window.old === undefined && document.readyState === 'complete' && document.querySelectorAll('#hosts option').length === 1`, 10*time.Second)
	if name, list := b.do(`document.querySelector('#hosts option').value`), b.do(`document.querySelector('#about form').elements.host.list.id`); name != "Grace Hopper" || list != "hosts" {
		t.Errorf("the field suggests %v from the list %v", name, list)
	}

	// An Administrator names the organization and chooses another look: the
	// idle kiosk loads itself anew, and has both (every 30 seconds, here 3).
	if err := f.settings.SaveGeneral(t.Context(), "Example Aerospace", "", ""); err != nil {
		t.Fatal(err)
	}
	teal := web.Presets[1].Theme
	teal.Mode, teal.Tint = "light", 30
	if err := f.settings.SaveTheme(t.Context(), teal); err != nil {
		t.Fatal(err)
	}
	b.wait("the page to load the new look", `document.readyState === 'complete' && document.querySelector('#welcome-title')?.textContent === 'Welcome to Example Aerospace'`, 10*time.Second)
	if accent, tint := b.do(`getComputedStyle(document.documentElement).getPropertyValue('--accent').trim()`), b.do(`getComputedStyle(document.querySelector('#welcome .icon [opacity]')).opacity`); accent != "#008477" || tint != "0.3" {
		t.Errorf("after the new look the accent is %v and an icon's fill %v", accent, tint)
	}

	// A revoked kiosk: the next request sends the page to the attention page.
	kiosks, err := f.store.Kiosks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.RevokeKiosk(t.Context(), kiosks[0].ID, f.now); err != nil {
		t.Fatal(err)
	}
	b.screen("welcome")
	b.click(`[data-go=checkout]`)
	b.wait("the attention page", `document.querySelector('h1').textContent === 'This kiosk needs attention'`, 5*time.Second)

	report, err := f.store.Verify(t.Context(), nil)
	if err != nil || !report.OK() {
		t.Errorf("verify: %+v, %v", report, err)
	}
}
