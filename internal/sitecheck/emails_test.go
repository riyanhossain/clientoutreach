package sitecheck_test

import (
	"io"
	"net/http"
	"slices"
	"testing"
)

// bakeryHome links to its contact page after a link to another site that
// mentions contact, which must be passed over.
const bakeryHome = `<html><head><meta name="viewport" content="width=device-width"></head><body>
<a href="mailto:Info@Bakery.example?subject=Hello">Write to us</a>
<p>Owner: owner.bakery@gmail.com</p>
<p>Supplier: sales@flour-supplier.example</p>
<p>Template text: you@example.com, name@domain.com, hello@email.com</p>
<p>Image: logo@2x.png</p>
<a href="https://social.example/bakery/contact">Our page</a>
<a href="/kontakt">Kontakt</a>
<a href="mailto:info@bakery.example">Email</a>
</body></html>`

const bakeryContact = `<html><body>
<h1>Contact</h1><p>Orders: orders@bakery.example or info@bakery.example</p>
</body></html>`

func TestEmailsFromHomeAndContactPage(t *testing.T) {
	plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, bakeryHome)
		case "/kontakt":
			io.WriteString(w, bakeryContact)
		default:
			http.NotFound(w, r)
		}
	})
	ck, _ := newChecker(serveSite(t, "bakery.example", nil, plain))

	r := mustCheck(t, ck, "bakery.example")

	want := []string{"info@bakery.example", "owner.bakery@gmail.com", "orders@bakery.example"}
	if !slices.Equal(r.Emails, want) {
		t.Errorf("emails = %v, want %v", r.Emails, want)
	}
}

func TestEmailsAreAtMostFive(t *testing.T) {
	plain := page(`<html><body>a@bakery.example b@bakery.example c@bakery.example
d@bakery.example e@bakery.example f@bakery.example</body></html>`, nil)
	ck, _ := newChecker(serveSite(t, "bakery.example", nil, plain))

	r := mustCheck(t, ck, "bakery.example")

	want := []string{"a@bakery.example", "b@bakery.example", "c@bakery.example", "d@bakery.example", "e@bakery.example"}
	if !slices.Equal(r.Emails, want) {
		t.Errorf("emails = %v, want %v", r.Emails, want)
	}
}
