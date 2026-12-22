package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseOptions(t *testing.T) {
	o, err := parseOptions([]string{"--http", "8080", "--https", "127.0.0.1:8443", "--settings"})
	if err != nil || o.http != "0.0.0.0:8080" || o.https != "127.0.0.1:8443" || !o.settings || o.resolver != "auto" {
		t.Fatalf("local options = %+v, %v", o, err)
	}
	if !slices.Equal(o.addresses(), []string{"0.0.0.0:8080", "127.0.0.1:8443"}) {
		t.Fatalf("local listeners = %v", o.addresses())
	}
	o, err = parseOptions([]string{"--public", "--shared-library", "--http", "127.0.0.1:9000", "--url-prefix", "/app/"})
	if err != nil || o.https != "" || o.urlPrefix != "/app" || !slices.Equal(o.addresses(), []string{"127.0.0.1:9000"}) || port(o.https) != "" {
		t.Fatalf("public options = %+v, %v", o, err)
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"/", ""},
		{"/app", "/app"},
		{"/app/", "/app"},
		{"/a/b-c_1.2~3", "/a/b-c_1.2~3"},
	} {
		o, err = parseOptions([]string{"--public", "--url-prefix", tc.raw})
		if err != nil || o.urlPrefix != tc.want {
			t.Fatalf("parseOptions(--url-prefix %q) = %q, %v (want %q)", tc.raw, o.urlPrefix, err, tc.want)
		}
	}
	for _, args := range [][]string{
		{"--public", "--debug"},
		{"--public", "--store-admin"},
		{"--public", "--https", "8443"},
		{"--shared-library"},
		{"--url-prefix", "/app"},
		{"--public", "--url-prefix", ""},
		{"--public", "--url-prefix", "relative"},
		{"--public", "--url-prefix", "/a/../b"},
		{"--public", "--url-prefix", "/a/./b"},
		{"--public", "--url-prefix", "/a//b"},
		{"--public", "--url-prefix", "/a//"},
		{"--public", "--url-prefix", "/a?x=1"},
		{"--public", "--url-prefix", "/a#frag"},
		{"--public", "--url-prefix", "/a b"},
		{"--http", "localhost:80"},
		{"--https", "70000"},
		{"extra"},
		{"--localhost-resolver", "other"},
		{"--localhost-resolver", ""},
		{"--data", ""},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%q) accepted invalid options", args)
		}
	}
	if _, err := parseOptions([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help = %v", err)
	}
	o, err = parseOptions([]string{"--version"})
	if err != nil || !o.version {
		t.Fatalf("version options = %+v, %v", o, err)
	}
	if _, err := parseOptions([]string{"--version", "extra"}); err == nil {
		t.Fatal("parseOptions accepted --version with positional argument")
	}
	for _, args := range [][]string{{"--version", "--public"}, {"--version", "--http", "8080"}} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%q) accepted --version with other flags", args)
		}
	}
	for _, resolver := range []string{"auto", "bonjour", "nip"} {
		o, err = parseOptions([]string{"--localhost-resolver=" + resolver})
		if err != nil || string(o.resolver) != resolver {
			t.Fatalf("--localhost-resolver=%s options = %+v, %v", resolver, o, err)
		}
	}
	o, err = parseOptions([]string{"--store-admin"})
	if err != nil || !o.storeAdmin {
		t.Fatalf("store-admin options = %+v, %v", o, err)
	}
	o, err = parseOptions([]string{"--idle-timeout", "5m"})
	if err != nil || o.idleTimeout != 5*time.Minute {
		t.Fatalf("idle-timeout options = %+v, %v", o, err)
	}
	for _, args := range [][]string{{"--idle-timeout", "-1s"}, {"--idle-timeout", "notaduration"}} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%q) accepted invalid idle-timeout", args)
		}
	}
	var helpText bytes.Buffer
	usage(&helpText)
	if !strings.Contains(helpText.String(), "--idle-timeout") {
		t.Fatal("usage must document --idle-timeout")
	}
	if !strings.Contains(helpText.String(), "--localhost-resolver auto|bonjour|nip") {
		t.Fatal("usage must document --localhost-resolver auto|bonjour|nip")
	}
	if strings.Contains(helpText.String(), "--launcher") {
		t.Fatal("usage must not mention internal --launcher flag")
	}
	usage(io.Discard)
}

func TestPublicDebugOptions(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		want  debugMode
		valid bool
	}{
		{nil, "", true},
		{[]string{"--debug=raw"}, debugRaw, true},
		{[]string{"--debug=raw", "--shared-library"}, debugRaw, true},
		{[]string{"--debug=false"}, "", true},
		{[]string{"--debug"}, "", false},
		{[]string{"--debug=web"}, "", false},
		{[]string{"--debug=true"}, "", false},
		{[]string{"--debug=raw", "--https", "8443"}, "", false},
	} {
		args := append([]string{"--public"}, tc.args...)
		o, err := parseOptions(args)
		if (err == nil) != tc.valid {
			t.Fatalf("parseOptions(%q): %v", args, err)
		}
		if tc.valid && (o.debug != tc.want || !o.public || o.https != "") {
			t.Fatalf("parseOptions(%q) = %+v", args, o)
		}
	}
}
