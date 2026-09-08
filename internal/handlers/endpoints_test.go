package handlers

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/onatakduman/gatus-admin/internal/configio"
)

// postForm builds a request the way the endpoint form submits one.
func postForm(t *testing.T, form url.Values) configio.Endpoint {
	t.Helper()
	r := httptest.NewRequest("POST", "/admin/endpoints/x", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	e, err := parseEndpointForm(r)
	if err != nil {
		t.Fatalf("parseEndpointForm: %v", err)
	}
	return e
}

// An endpoint wired to two providers must survive a trip through the form.
// Before alerts were indexed rows, saving kept only one and silently dropped
// the rest.
func TestParseEndpointFormKeepsEveryAlert(t *testing.T) {
	e := postForm(t, url.Values{
		"name":                     {"doon.studio"},
		"url":                      {"https://doon.studio"},
		"alert_0_type":             {"ntfy"},
		"alert_0_description":      {"Servis erisilemez"},
		"alert_0_enabled":          {"on"},
		"alert_0_send_on_resolved": {"on"},
		"alert_1_type":             {"telegram"},
		"alert_1_description":      {"Servis erisilemez"},
		"alert_1_enabled":          {"on"},
	})

	if len(e.Alerts) != 2 {
		t.Fatalf("got %d alerts, want 2: %+v", len(e.Alerts), e.Alerts)
	}
	if e.Alerts[0].Type != "ntfy" || e.Alerts[1].Type != "telegram" {
		t.Errorf("types = %q, %q; want ntfy, telegram", e.Alerts[0].Type, e.Alerts[1].Type)
	}
	if e.Alerts[0].SendOnResolved == nil || !*e.Alerts[0].SendOnResolved {
		t.Error("ntfy send-on-resolved should be true")
	}
	if e.Alerts[1].SendOnResolved != nil {
		t.Error("telegram send-on-resolved should stay unset when the box is off")
	}
	for i, a := range e.Alerts {
		if a.Enabled != nil {
			t.Errorf("alert %d: enabled = %v; a checked box should be left implicit", i, *a.Enabled)
		}
	}
}

func TestParseEndpointFormAlertOptionalFields(t *testing.T) {
	e := postForm(t, url.Values{
		"name":                              {"x"},
		"url":                               {"https://example.com"},
		"alert_0_type":                      {"telegram"},
		"alert_0_failure_threshold":         {"5"},
		"alert_0_success_threshold":         {"1"},
		"alert_0_minimum_reminder_interval": {"1h"},
		// enabled deliberately absent: the operator unchecked it
	})

	if len(e.Alerts) != 1 {
		t.Fatalf("got %d alerts, want 1", len(e.Alerts))
	}
	a := e.Alerts[0]
	if a.FailureThreshold != 5 || a.SuccessThreshold != 1 {
		t.Errorf("thresholds = %d/%d; want 5/1", a.FailureThreshold, a.SuccessThreshold)
	}
	if a.MinimumReminderInterval != "1h" {
		t.Errorf("minimum-reminder-interval = %q; want 1h", a.MinimumReminderInterval)
	}
	if a.Enabled == nil || *a.Enabled {
		t.Error("an unchecked Enabled box must be written as enabled: false")
	}
}

// Blank rows are always rendered, so the parser has to ignore them — and a gap
// left by an emptied middle row must not truncate the rows after it.
func TestParseEndpointFormSkipsBlankAndGappedRows(t *testing.T) {
	e := postForm(t, url.Values{
		"name":                {"x"},
		"url":                 {"https://example.com"},
		"alert_0_type":        {"ntfy"},
		"alert_1_type":        {""},
		"alert_1_description": {"leftover text from a cleared row"},
		"alert_2_type":        {"telegram"},
		"alert_3_type":        {""},
	})

	if len(e.Alerts) != 2 {
		t.Fatalf("got %d alerts, want 2: %+v", len(e.Alerts), e.Alerts)
	}
	if e.Alerts[0].Type != "ntfy" || e.Alerts[1].Type != "telegram" {
		t.Errorf("types = %q, %q; want ntfy, telegram", e.Alerts[0].Type, e.Alerts[1].Type)
	}
}

func TestParseEndpointFormNoAlerts(t *testing.T) {
	e := postForm(t, url.Values{
		"name":         {"x"},
		"url":          {"https://example.com"},
		"alert_0_type": {""},
		"alert_1_type": {""},
	})
	if e.Alerts != nil {
		t.Errorf("alerts = %+v; want nil so the key stays out of the YAML", e.Alerts)
	}
}

// A type this build does not know about still has to come back as a selectable
// option, otherwise opening the endpoint in the editor would reset it.
func TestBuildAlertRowsPreservesUnknownType(t *testing.T) {
	rows := buildAlertRows([]configio.Alert{{Type: "some-future-provider"}}, 2)
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 1 alert + 2 blanks", len(rows))
	}
	if rows[0].Types[0] != "some-future-provider" {
		t.Errorf("unknown type missing from the option list: %v", rows[0].Types[:3])
	}
	for i, row := range rows {
		if row.Index != i {
			t.Errorf("row %d has Index %d; field names would collide", i, row.Index)
		}
	}
	if rows[1].Alert.Type != "" || rows[2].Alert.Type != "" {
		t.Error("trailing rows should be blank")
	}
}

func TestBuildAlertRowsKnownTypeNotDuplicated(t *testing.T) {
	rows := buildAlertRows([]configio.Alert{{Type: "telegram"}}, 0)
	seen := 0
	for _, t2 := range rows[0].Types {
		if t2 == "telegram" {
			seen++
		}
	}
	if seen != 1 {
		t.Errorf("telegram appears %d times in the option list; want 1", seen)
	}
}
