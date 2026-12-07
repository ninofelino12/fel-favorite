package handler

import (
	"net/http/httptest"
	"os"
	"testing"
)

func TestParseID(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint
		bad   bool
	}{
		{input: "1", want: 1},
		{input: "42", want: 42},
		{input: "", bad: true},
		{input: "0", bad: true},
		{input: "-1", bad: true},
		{input: "abc", bad: true},
	} {
		got, err := parseID(tc.input)
		if tc.bad && err == nil {
			t.Errorf("parseID(%q) expected error", tc.input)
		}
		if !tc.bad && (err != nil || got != tc.want) {
			t.Errorf("parseID(%q) = %d, %v; want %d", tc.input, got, err, tc.want)
		}
	}
}

func TestValidateURL(t *testing.T) {
	valid := []string{"https://example.com", "http://localhost:8080/path?q=1"}
	for _, value := range valid {
		if err := validateURL(value); err != nil {
			t.Errorf("validateURL(%q): %v", value, err)
		}
	}
	invalid := []string{"", "example.com", "ftp://example.com", "https:///missing-host", "javascript:alert(1)"}
	for _, value := range invalid {
		if err := validateURL(value); err == nil {
			t.Errorf("validateURL(%q) expected error", value)
		}
	}
}

func TestAuthorized(t *testing.T) {
	t.Setenv("API_TOKEN", "test-token")
	cases := []struct {
		name   string
		header string
		want   bool
	}{
		{name: "valid", header: "Bearer test-token", want: true},
		{name: "wrong", header: "Bearer nope"},
		{name: "missing", header: ""},
		{name: "wrong scheme", header: "Basic test-token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/links", nil)
			if tc.header != "" {
				r.Header.Set("Authorization", tc.header)
			}
			if got := authorized(r); got != tc.want {
				t.Errorf("authorized() = %v, want %v", got, tc.want)
			}
		})
	}
	if err := os.Unsetenv("API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if authorized(httptest.NewRequest("GET", "/", nil)) {
		t.Fatal("authorized() must fail when API_TOKEN is unset")
	}
}
