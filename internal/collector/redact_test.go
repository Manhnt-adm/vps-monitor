package collector

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRedactCmdline(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "empty and whitespace",
			raw:  "  \x00 \t ",
			want: "",
		},
		{
			name: "nul bytes collapsed",
			raw:  "/usr/bin/nginx\x00-g\x00daemon off;",
			want: "/usr/bin/nginx -g daemon off;",
		},
		{
			name: "sensitive flags equals and space forms",
			raw:  "app --token=tok1 --password pass2 --passwd=p3 --pass p4 --secret=s5 --api-key k6 --apikey=k7 --auth a8 --key=k9 -p p10 -k k11",
			want: "app --token=*** --password *** --passwd=*** --pass *** --secret=*** --api-key *** --apikey=*** --auth *** --key=*** -p *** -k ***",
		},
		{
			name: "bearer token",
			raw:  "curl -H \"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig\" https://api.example.com",
			want: "curl -H \"Authorization: Bearer ***\" https://api.example.com",
		},
		{
			name: "url credentials",
			raw:  "psql postgres://admin:s3cr3tPass@db.internal:5432/app redis://:onlypass@cache:6379/0",
			want: "psql postgres://***:***@db.internal:5432/app redis://***:***@cache:6379/0",
		},
		{
			name: "inline env secrets",
			raw:  "env GITHUB_TOKEN=ghp_12345 API_KEY=ak_999 DB_PASSWORD=pw AUTH=xyz PRIVATE_KEY=pk normal=keep",
			want: "env GITHUB_TOKEN=*** API_KEY=*** DB_PASSWORD=*** AUTH=*** PRIVATE_KEY=*** normal=keep",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactCmdline(tc.raw)
			if got != tc.want {
				t.Errorf("RedactCmdline() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRedactCmdline_TruncatesTo160Runes(t *testing.T) {
	longASCII := "cmd " + strings.Repeat("a", 200)
	got := RedactCmdline(longASCII)
	if utf8.RuneCountInString(got) != 160 {
		t.Fatalf("RuneCount = %d, want 160", utf8.RuneCountInString(got))
	}
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("expected ... suffix, got %q", got)
	}

	longUTF8 := strings.Repeat("á", 170)
	gotUTF8 := RedactCmdline(longUTF8)
	if utf8.RuneCountInString(gotUTF8) != 160 {
		t.Fatalf("UTF8 RuneCount = %d, want 160", utf8.RuneCountInString(gotUTF8))
	}
	if !utf8.ValidString(gotUTF8) {
		t.Fatal("truncated string is not valid UTF-8")
	}
}
