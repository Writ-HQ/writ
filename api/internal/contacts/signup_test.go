package contacts

import (
	"errors"
	"testing"
)

func TestCheckSignupNamesFieldsAsTheFormDoes(t *testing.T) {
	tests := []struct {
		name, email, phone, wantField string
	}{
		{"no address", "", "", "email"},
		{"not an address", "not-an-address", "", "email"},
		{"not a phone number", "lea.tremblay@example.test", "12", "phone"},
		{"no first name", "lea.tremblay@example.test", "", "first_name"},
	}
	for _, tt := range tests {
		first := "Léa"
		if tt.wantField == "first_name" {
			first = "  "
		}
		_, err := CheckSignup(first, "Tremblay", tt.email, tt.phone, LanguageFrench)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.wantField {
			t.Errorf("%s: error = %v, want field %s", tt.name, err, tt.wantField)
			continue
		}
		if invalidErr.Message == "" || containsAny(invalidErr.Message, "emails[", "phones[") {
			t.Errorf("%s: message = %q", tt.name, invalidErr.Message)
		}
	}

	p, err := CheckSignup(" Léa ", "Tremblay", " lea.tremblay@example.test ", "613 555 0142", LanguageFrench)
	if err != nil {
		t.Fatalf("CheckSignup() = %v", err)
	}
	if first, last := p.Names(); first != "Léa" || last != "Tremblay" {
		t.Errorf("names = %q %q", first, last)
	}
	if got := p.Emails(); len(got) != 1 || got[0] != "lea.tremblay@example.test" {
		t.Errorf("emails = %v", got)
	}
	if got := p.Phones(); len(got) != 1 || got[0].Number != "+16135550142" {
		t.Errorf("phones = %v", got)
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
