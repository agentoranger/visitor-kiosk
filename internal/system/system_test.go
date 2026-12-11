package system

import (
	"crypto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentoranger/visitor-kiosk/internal/certs"
)

func problem(err error) string {
	if p, ok := err.(Problem); ok {
		return string(p)
	}
	return ""
}

// The file in the repository is what the defaults make: an installation
// nobody changed and one whose choices are the defaults run the same text.
func TestTheRepositorysCaddyfileIsTheDefaults(t *testing.T) {
	file, err := os.ReadFile("../../deploy/caddy/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	if string(file) != Defaults().Web.Caddyfile() {
		t.Errorf("deploy/caddy/Caddyfile is not what the defaults make, which is:\n%s", Defaults().Web.Caddyfile())
	}
	if _, err := Defaults().Clean(); err != nil {
		t.Errorf("the defaults: %v", err)
	}
}

func TestTheChoicesAndWhatTheyMake(t *testing.T) {
	web, err := Web{
		TLS12: true, HTTP3: true, Restrict: true,
		Groups:   []string{"secp256r1", "x25519mlkem768", "secp256r1"},
		Suites:   []string{"TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384", "TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256"},
		Compress: nil,
		Names:    []string{" Visitor.Example.com ", "192.0.2.5", "", "visitor.example.com"},
	}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	text := web.Caddyfile()
	for _, want := range []string{
		"\t\tprotocols h1 h2 h3\n",
		"\t\tprotocols tls1.2 tls1.3\n",
		// In the list's order, whatever order they came in.
		"\t\tcurves x25519mlkem768 secp256r1\n",
		"\t\tciphers TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256 TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384\n",
		"\t@stranger not host visitor.example.com 192.0.2.5\n\tabort @stranger\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the configuration lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "encode") {
		t.Error("compression that was turned off")
	}
	if text := Defaults().Web.Caddyfile(); strings.Contains(text, "ciphers") || strings.Contains(text, "@stranger") || strings.Contains(text, "tls1.2") {
		t.Errorf("the defaults:\n%s", text)
	}

	base := Defaults().Web
	for want, edit := range map[string]func(*Web){
		"key exchange groups is not one":  func(w *Web) { w.Groups = []string{"x25519", "sect571r1"} },
		"At least one key exchange group": func(w *Web) { w.Groups = nil },
		"cipher suites is not one":        func(w *Web) { w.Suites = []string{"TLS_RSA_WITH_AES_128_CBC_SHA"} },
		"at least one of its cipher":      func(w *Web) { w.TLS12, w.Suites = true, nil },
		"ways to compress is not one":     func(w *Web) { w.Compress = []string{"br"} },
		"needs at least one name":         func(w *Web) { w.Restrict = true },
		"more names than": func(w *Web) {
			for i := range MaxNames + 1 {
				w.Names = append(w.Names, string(rune('a'+i))+".example")
			}
		},
	} {
		w := base
		edit(&w)
		if _, err := w.Clean(); !strings.Contains(problem(err), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// Nothing that is not a name stands in the configuration.
	for _, name := range []string{"a b", "a.example {", "a.example\nabort", "https://a.example", "a.example/x", "*.example.com", "::1", "a_b.example", "{$HOME}", "a.example;"} {
		w := base
		w.Names = []string{name}
		if _, err := w.Clean(); !strings.Contains(problem(err), "is not a host name") {
			t.Errorf("the name %q: %v", name, err)
		}
	}
}

func TestTheSchedule(t *testing.T) {
	zone := time.FixedZone("here", -8*3600)
	// 10 December 2026 is a Thursday.
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, zone) }
	nightly := Defaults().Updates
	weekend := Updates{Automatic: true, Hour: 23, Days: []string{"sat", "sun"}}
	off := Updates{Hour: 2, Days: []string{"mon"}}
	tests := []struct {
		name    string
		updates Updates
		now     time.Time
		started string
		due     bool
		next    string
	}{
		{"before the hour", nightly, at(10, 1, 59), "2026-12-09", false, "2026-12-10 02:00"},
		{"at the hour", nightly, at(10, 2, 0), "2026-12-09", true, "2026-12-11 02:00"},
		{"later that day, started already", nightly, at(10, 15, 0), "2026-12-10", false, "2026-12-11 02:00"},
		{"later that day, after a missed start", nightly, at(10, 15, 0), "2026-12-09", true, "2026-12-11 02:00"},
		{"a weekday, for the weekend's schedule", weekend, at(10, 23, 30), "", false, "2026-12-12 23:00"},
		{"Saturday night", weekend, at(12, 23, 0), "2026-12-06", true, "2026-12-13 23:00"},
		{"Sunday before the hour", weekend, at(13, 9, 0), "2026-12-12", false, "2026-12-13 23:00"},
		{"turned off", off, at(14, 3, 0), "", false, ""},
	}
	for _, test := range tests {
		if got := test.updates.Due(test.now, test.started); got != test.due {
			t.Errorf("%s: due %v", test.name, got)
		}
		next, ok := test.updates.Next(test.now)
		if got := next.Format("2006-01-02 15:04"); ok != (test.next != "") || ok && got != test.next {
			t.Errorf("%s: next %s %v", test.name, got, ok)
		}
	}
	for want, updates := range map[string]Updates{
		"not a day of the week": {Automatic: true, Days: []string{"someday"}},
		"between 0 and 23":      {Automatic: true, Hour: 24, Days: []string{"mon"}},
		"at least one day":      {Automatic: true, Hour: 2},
	} {
		if _, err := updates.Clean(); !strings.Contains(problem(err), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestTheServicesSide(t *testing.T) {
	folder := t.TempDir()
	answers := filepath.Join(folder, "answers")
	if err := os.MkdirAll(filepath.Join(folder, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(answers, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(folder, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	desk, err := Open(root, answers)
	if err != nil {
		t.Fatal(err)
	}

	// Nothing asked: the defaults, and nothing to wait for.
	if request := desk.Request(); request.Serial != 0 || request.Web.TLS12 || !request.Updates.Automatic || desk.Waiting() {
		t.Errorf("before anything: %+v", request)
	}
	if leaf, _ := desk.Served(); leaf != nil || desk.Status().Serial != 0 || desk.UpdateNotes() != nil {
		t.Error("answers before root gave any")
	}

	web := Defaults().Web
	web.TLS12 = true
	if err := desk.SaveWeb(web); err != nil {
		t.Fatal(err)
	}
	if err := desk.SaveUpdates(Updates{Automatic: true, Hour: 4, Days: []string{"sun", "sat"}}); err != nil {
		t.Fatal(err)
	}
	if err := desk.UpdateNow(); err != nil {
		t.Fatal(err)
	}
	request := desk.Request()
	if request.Serial != 3 || request.UpdateNow != 3 || !request.Web.TLS12 || request.Updates.Hour != 4 || strings.Join(request.Updates.Days, " ") != "sat sun" || !desk.Waiting() {
		t.Errorf("after three changes: %+v", request)
	}
	// A choice that is refused changes nothing.
	web.Groups = []string{"none"}
	if err := desk.SaveWeb(web); problem(err) == "" || desk.Request().Serial != 3 {
		t.Errorf("a refused choice: %v", err)
	}
	// What is in the file is what both sides read, strictly.
	text, _ := os.ReadFile(filepath.Join(folder, "data", Folder, RequestFile))
	if _, err := ReadRequest(text); err != nil {
		t.Errorf("the file read back: %v\n%s", err, text)
	}
	for _, bad := range []string{`{"serial":1,"web":{"groups":["x25519"],"extra":true}}`, `{"serial":1,"shell":"rm"}`, `{"serial":-1}`, `{"serial":1,"update_now":2,"web":{"groups":["x25519"]}}`, `nothing`, `{"serial":1}{"serial":2}`, `{"serial":1}}`} {
		if _, err := ReadRequest([]byte(bad)); err == nil {
			t.Errorf("read as a request: %s", bad)
		}
	}
	// A request nobody could have written reads as the defaults.
	if err := os.WriteFile(filepath.Join(folder, "data", Folder, RequestFile), []byte(`{"serial":9,"web":{"groups":["sect571r1"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if request := desk.Request(); request.Serial != 0 {
		t.Errorf("a file that is not a request: %+v", request)
	}

	// A certificate for root to take: one file, for the service alone.
	now := time.Now()
	bundle, err := certs.SelfSigned([]string{"visitor.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := desk.Offer(bundle); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{Offered} {
		info, err := os.Stat(filepath.Join(folder, "data", Folder, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if desk.Request().Serial != 1 {
		t.Errorf("an offer counts as a change: %d", desk.Request().Serial)
	}

	// A signing request waits with its key, and goes.
	key, csr, err := certs.Request([]string{"visitor.example.com"}, "", certs.KeyECDSA)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := desk.Pending(); ok {
		t.Error("a request before one was made")
	}
	if err := desk.SetPending(key, csr); err != nil {
		t.Fatal(err)
	}
	if text, back, ok := desk.Pending(); !ok || string(text) != string(csr) || !key.Public().(interface{ Equal(crypto.PublicKey) bool }).Equal(back.Public()) {
		t.Error("the waiting request read back")
	}
	if err := desk.DropPending(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := desk.Pending(); ok || desk.DropPending() != nil {
		t.Error("the request after it was dropped")
	}

	// Root's answers.
	certificate, _, _ := bundle.PEM()
	for name, body := range map[string]string{
		StatusFile: `{"serial":1,"at":"2026-12-10T10:00:00Z","caddy":"v2.11.9","problem":"refused"}`,
		ServedFile: string(certificate),
		UpdateFile: "2026-12-10 02:11:40 -0800\nbuilt v0.4.0 in 35 seconds\n\nv0.4.0 is running\n",
	} {
		if err := os.WriteFile(filepath.Join(answers, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if status := desk.Status(); status.Serial != 1 || status.Caddy != "v2.11.9" || status.Problem != "refused" || desk.Waiting() {
		t.Errorf("the answer: %+v", status)
	}
	if leaf, chain := desk.Served(); leaf == nil || !leaf.Equal(bundle.Leaf) || len(chain) != 0 {
		t.Error("the served certificate")
	}
	if notes := desk.UpdateNotes(); len(notes) != 3 || notes[2] != "v0.4.0 is running" {
		t.Errorf("the update's notes: %q", notes)
	}
}
