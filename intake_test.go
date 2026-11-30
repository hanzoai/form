package form

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// website is a form on an installer's own site: it takes a typed address and a
// phone number, asks for consent to be contacted, and files each response as a
// person and an opportunity on arrival.
var website = map[string]any{
	"slug": "enquiry", "title": "Get a quote",
	"fields": []any{
		map[string]any{"ref": "name", "type": "short_text", "title": "Your name"},
		map[string]any{"ref": "email", "type": "email", "title": "Your email"},
		map[string]any{"ref": "phone", "type": "phone", "title": "Your phone"},
		map[string]any{"ref": "ok", "type": "yes_no", "title": "May we contact you about this enquiry?"},
	},
	"sinks": map[string]any{"events": false, "crm": map[string]any{"email": "email", "name": "name", "phone": "phone", "consent": "ok", "intake": true}},
}

// with is a copy of base with the keys of set laid over it.
func with(base map[string]any, set map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range set {
		out[k] = v
	}
	return out
}

func enquiry(token string, ok any) map[string]any {
	answers := []any{
		map[string]any{"field": "name", "text": "Ada Lovelace"},
		map[string]any{"field": "email", "text": "Ada@Example.com"},
		map[string]any{"field": "phone", "text": "087 123 4567"},
	}
	if ok != nil {
		answers = append(answers, map[string]any{"field": "ok", "boolean": ok})
	}
	return map[string]any{"token": token, "answers": answers}
}

func TestAnIntakeFilingCarriesWhatTheHostNeedsToMakeAPerson(t *testing.T) {
	r := mount(t)
	if code, body := r.do("POST", "/v1/form/forms", "acme", website); code != http.StatusCreated {
		t.Fatalf("make: %d %s", code, body)
	}
	if code, body := r.do("POST", "/v1/form/public/acme.enquiry/responses", "", enquiry("enq_00000001", true)); code != http.StatusCreated {
		t.Fatalf("submit: %d %s", code, body)
	}
	r.wait(func() bool { return len(r.filed) == 1 })
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.filed[0]
	if !f.Intake || f.Verified || f.Phone != "087 123 4567" || f.Name != "Ada Lovelace" || f.Email != "ada@example.com" {
		t.Fatalf("an intake filing names the person it would create: %+v", f)
	}
	if f.Consent == nil || f.Consent.Question != "May we contact you about this enquiry?" || f.Consent.Answer != "Yes" {
		t.Fatalf("the consent is the answer as given: %+v", f.Consent)
	}
}

func TestConsentIsAsGivenAndNeverInvented(t *testing.T) {
	r := mount(t)
	r.do("POST", "/v1/form/forms", "acme", website)
	r.do("POST", "/v1/form/public/acme.enquiry/responses", "", enquiry("enq_00000002", false))
	r.do("POST", "/v1/form/public/acme.enquiry/responses", "", enquiry("enq_00000003", nil))
	r.wait(func() bool { return len(r.filed) == 2 })
	r.mu.Lock()
	defer r.mu.Unlock()
	var no, silent *Filing
	for i := range r.filed {
		if r.filed[i].Consent != nil {
			no = &r.filed[i]
		} else {
			silent = &r.filed[i]
		}
	}
	if no == nil || no.Consent.Answer != "No" {
		t.Fatalf("a refusal is filed as the refusal it is: %+v", r.filed)
	}
	if silent == nil {
		t.Fatalf("an unanswered consent is filed as none: %+v", r.filed)
	}
}

func TestAFormWithoutIntakeFilesNoIntake(t *testing.T) {
	r := mount(t)
	plain := with(website, map[string]any{"sinks": map[string]any{"crm": map[string]any{"email": "email"}}})
	r.do("POST", "/v1/form/forms", "acme", plain)
	r.do("POST", "/v1/form/public/acme.enquiry/responses", "", enquiry("enq_00000004", true))
	r.wait(func() bool { return len(r.filed) == 1 })
	r.mu.Lock()
	defer r.mu.Unlock()
	if f := r.filed[0]; f.Intake || f.Consent != nil || f.Phone != "" {
		t.Fatalf("a form that names no intake, phone or consent field files none: %+v", f)
	}
}

func TestIntakeAsksWhatItNeeds(t *testing.T) {
	r := mount(t)
	for name, form := range map[string]map[string]any{
		"a verified form takes no typed address": with(website, map[string]any{"settings": map[string]any{"identity": "verified"}}),
		"no address or phone to know them by": with(website, map[string]any{
			"fields": []any{map[string]any{"ref": "name", "type": "short_text", "title": "Name"}},
			"sinks":  map[string]any{"crm": map[string]any{"intake": true}},
		}),
		"a consent field is a yes_no": with(website, map[string]any{"sinks": map[string]any{"crm": map[string]any{"email": "email", "consent": "name", "intake": true}}}),
		"a phone field is a phone":    with(website, map[string]any{"sinks": map[string]any{"crm": map[string]any{"email": "email", "phone": "name", "intake": true}}}),
	} {
		if code, body := r.do("POST", "/v1/form/forms", "acme", form); code != http.StatusBadRequest || !strings.Contains(body, "sinks.crm") && !strings.Contains(body, "intake") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	st := Defaults()
	st.Sinks.CRM.Intake = true
	if _, p := st.Check(); len(p) != 1 || !strings.Contains(p[0], "intake") {
		t.Fatalf("the platform's defaults file no intake: %v", p)
	}
}

func TestOriginsAreNormalisedAndChecked(t *testing.T) {
	r := mount(t)
	good := with(website, map[string]any{"settings": map[string]any{"origins": []any{"https://Solar.Example.com", "https://solar.example.com/", "http://localhost:3000"}}})
	code, body := r.do("POST", "/v1/form/forms", "acme", good)
	if code != http.StatusCreated || !strings.Contains(body, `"origins":["https://solar.example.com","http://localhost:3000"]`) {
		t.Fatalf("the list is stored lowercase and once: %d %s", code, body)
	}
	for _, bad := range []string{"solar.example.com", "https://solar.example.com/quote", "ftp://solar.example.com", "https://u:p@solar.example.com", "https://solar.example.com?x=1", "*", "null"} {
		f := with(website, map[string]any{"slug": "other", "settings": map[string]any{"origins": []any{bad}}})
		if code, body := r.do("POST", "/v1/form/forms", "acme", f); code != http.StatusBadRequest || !strings.Contains(body, "origins") {
			t.Errorf("%q: %d %s", bad, code, body)
		}
	}
}

func TestAnUnlistedOriginIsRefused(t *testing.T) {
	r := mount(t)
	listed := with(website, map[string]any{"settings": map[string]any{"origins": []any{"https://solar.example.com"}}})
	r.do("POST", "/v1/form/forms", "acme", listed)
	open := with(website, map[string]any{"slug": "open"})
	r.do("POST", "/v1/form/forms", "acme", open)

	for i, tc := range []struct {
		name, public, origin string
		want                 int
	}{
		{"a listed origin is answered", "acme.enquiry", "https://solar.example.com", http.StatusCreated},
		{"case is not a different origin", "acme.enquiry", "https://SOLAR.example.com", http.StatusCreated},
		{"another site is refused", "acme.enquiry", "https://evil.example.com", http.StatusForbidden},
		{"a sibling host is refused", "acme.enquiry", "https://www.solar.example.com", http.StatusForbidden},
		{"another scheme is refused", "acme.enquiry", "http://solar.example.com", http.StatusForbidden},
		{"no origin is refused where a list is set", "acme.enquiry", "", http.StatusForbidden},
		{"the null origin is refused", "acme.enquiry", "null", http.StatusForbidden},
		{"no list is today's behaviour, any origin", "acme.open", "https://evil.example.com", http.StatusCreated},
		{"no list is today's behaviour, no origin", "acme.open", "", http.StatusCreated},
	} {
		code, body := r.do("POST", "/v1/form/public/"+tc.public+"/responses", "", enquiry(fmt.Sprintf("enq_case%04d", i), true), "X-Test-Origin", tc.origin)
		if code != tc.want {
			t.Errorf("%s: %d %s", tc.name, code, body)
		}
		if tc.want == http.StatusForbidden && !strings.Contains(body, "does not answer submissions from this origin") {
			t.Errorf("%s: the refusal says nothing: %s", tc.name, body)
		}
	}
	if n := r.count("acme", Responses); n != 4 {
		t.Fatalf("a refused submission is kept nowhere: want the 2 answered on the listed form and the 2 on the open one, got %d", n)
	}
}
