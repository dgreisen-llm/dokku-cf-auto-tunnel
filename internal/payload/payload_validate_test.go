package payload_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

func validPrivateEntry() payload.Entry {
	return payload.Entry{
		Hostname:     "app.example.com",
		State:        payload.StatePrivate,
		Policy:       "policy-uuid",
		LocalService: "http://localhost:80",
		Note:         "from app myapp",
	}
}

func validPublicEntry() payload.Entry {
	return payload.Entry{
		Hostname:     "app.example.com",
		State:        payload.StatePublic,
		LocalService: "http://localhost:80",
	}
}

func Test_Entry_Validate_where_well_formed_private_expect_ok(t *testing.T) {
	if err := validPrivateEntry().Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func Test_Entry_Validate_where_well_formed_public_expect_ok(t *testing.T) {
	if err := validPublicEntry().Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func Test_Entry_Validate_where_state_is_unknown_expect_named_error(t *testing.T) {
	e := validPrivateEntry()
	e.State = 0
	err := e.Validate()
	if !errors.Is(err, payload.ErrInvalidState) {
		t.Fatalf("err = %v, want ErrInvalidState", err)
	}
}

func Test_Entry_Validate_where_hostname_is_empty_expect_named_error(t *testing.T) {
	e := validPrivateEntry()
	e.Hostname = ""
	err := e.Validate()
	if !errors.Is(err, payload.ErrEmptyHostname) {
		t.Fatalf("err = %v, want ErrEmptyHostname", err)
	}
}

func Test_Entry_Validate_where_hostname_is_not_dns_shaped_expect_named_error(t *testing.T) {
	cases := []string{"not-a-host", ".example.com", "example.com.", "192.168.1.1", "has space.com"}
	for _, host := range cases {
		e := validPrivateEntry()
		e.Hostname = host
		err := e.Validate()
		if !errors.Is(err, payload.ErrInvalidHostname) {
			t.Fatalf("hostname %q: err = %v, want ErrInvalidHostname", host, err)
		}
	}
}

func Test_Entry_Validate_where_state_private_and_policy_empty_expect_named_error(t *testing.T) {
	e := validPrivateEntry()
	e.Policy = ""
	err := e.Validate()
	if !errors.Is(err, payload.ErrPrivateNeedsPolicy) {
		t.Fatalf("err = %v, want ErrPrivateNeedsPolicy", err)
	}
}

func Test_Entry_Validate_where_state_public_and_policy_set_expect_named_error(t *testing.T) {
	e := validPublicEntry()
	e.Policy = "should-not-be-set"
	err := e.Validate()
	if !errors.Is(err, payload.ErrPublicHasPolicy) {
		t.Fatalf("err = %v, want ErrPublicHasPolicy", err)
	}
}

func Test_Entry_Validate_where_local_service_is_empty_expect_named_error(t *testing.T) {
	e := validPrivateEntry()
	e.LocalService = ""
	err := e.Validate()
	if !errors.Is(err, payload.ErrEmptyLocalService) {
		t.Fatalf("err = %v, want ErrEmptyLocalService", err)
	}
}

func Test_DesiredSet_Validate_where_two_entries_share_a_hostname_expect_named_error_listing_both_sources(t *testing.T) {
	ds := payload.DesiredSet{Entries: []payload.Entry{
		{Hostname: "dup.example.com", State: payload.StatePublic, LocalService: "http://localhost:80", Note: "from app a"},
		{Hostname: "dup.example.com", State: payload.StatePublic, LocalService: "http://localhost:80", Note: "from app b"},
	}}
	err := ds.Validate()
	if !errors.Is(err, payload.ErrDuplicateHostname) {
		t.Fatalf("err = %v, want ErrDuplicateHostname", err)
	}
	if !strings.Contains(err.Error(), "from app a") || !strings.Contains(err.Error(), "from app b") {
		t.Fatalf("err should list both sources: %v", err)
	}
}

func Test_DesiredSet_Validate_where_empty_expect_ok(t *testing.T) {
	if err := (payload.DesiredSet{}).Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func Test_State_String_where_each_value_expect_lowercase_word(t *testing.T) {
	if got, want := payload.StatePrivate.String(), "private"; got != want {
		t.Fatalf("StatePrivate.String() = %q, want %q", got, want)
	}
	if got, want := payload.StatePublic.String(), "public"; got != want {
		t.Fatalf("StatePublic.String() = %q, want %q", got, want)
	}
}
